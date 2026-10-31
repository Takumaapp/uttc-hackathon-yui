package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/uttc-hackathon/backend/internal/comment"
	"github.com/uttc-hackathon/backend/internal/dm"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// 公開の「質問・コメント」の、投稿の前のチェックと AI の回答（comment.AIChecker を満たす）。
//
//   - 買い手の質問（いちばん上の段）：チェックと回答を 1 回の Gemini の呼び出しでまとめて行う（comment_answer）。
//     答え方は DM の自動回答（dm_answer.go）と同じ：材料は商品のデータだけ（ウェブは検索しない）、
//     データにはっきり書かれているときだけ答える、材料にない数字が入った答えは出さない（作り話を出さない）
//   - 出品者の書き込み・返信のうち、決まったルールでは止まらないが、あやしい目印のあるもの：チェックだけ（comment_moderation）
//   - どちらも ai_jobs に記録する。1 人 1 時間の回数を超えたら Gemini を呼ばずにエラー（comment はルールの結果だけで通す）
//
// 決まったルール（正規表現）でのチェックは comment モジュール（moderation.go）が先に行うので、ここには来ない。

const (
	JobCommentAnswer          = "comment_answer"
	JobCommentModeration      = "comment_moderation"
	commentAnswerPromptVer    = "comment-answer-v1"
	commentModerationPromptV  = "comment-moderation-v1"
	commentAnswerRatePerHour  = 20 // 投稿の上限（1 時間 20 件）と同じ
	commentModerationPerHour  = 30
	maxCommentAnswerLength    = 300
	commentReviewTimeout      = 15 * time.Second
	commentReviewDecisionNone = "none"
)

// errCommentAIRateLimited は 1 人 1 時間の回数を超えた（comment はルールだけで通す）。
var errCommentAIRateLimited = errors.New("comment ai rate limited")

// CommentReviewer は公開コメントのチェックと回答をする。
type CommentReviewer struct {
	repo    JobLog
	gen     gemini.Generator
	timeout time.Duration
	now     func() time.Time
}

func NewCommentReviewer(repo JobLog, gen gemini.Generator) *CommentReviewer {
	return &CommentReviewer{repo: repo, gen: gen, timeout: commentReviewTimeout, now: time.Now}
}

func (a *CommentReviewer) Review(ctx context.Context, req comment.AIRequest) (comment.AIReview, error) {
	if a.gen == nil {
		return comment.AIReview{}, errors.New("gemini is not configured")
	}
	body := strings.TrimSpace(req.Body)
	jobType, limit, version := JobCommentModeration, commentModerationPerHour, commentModerationPromptV
	if req.WantAnswer {
		jobType, limit, version = JobCommentAnswer, commentAnswerRatePerHour, commentAnswerPromptVer
	}
	recent, err := a.repo.CountRecentJobs(ctx, req.UserID, jobType, a.now().Add(-time.Hour))
	if err != nil {
		return comment.AIReview{}, fmt.Errorf("count comment ai jobs: %w", err)
	}
	if recent >= limit {
		return comment.AIReview{}, errCommentAIRateLimited
	}

	// 材料の作り方は DM の自動回答と同じ（comment.ItemFacts は dm.ItemFacts と同じ形）
	factsJSON, _ := json.Marshal(dmFacts(dm.ItemFacts(req.Item)))
	input, _ := json.Marshal(map[string]any{"itemId": req.ItemID, "body": body, "isSeller": req.IsSeller})
	jobID, err := a.repo.CreateJob(ctx, JobStart{UserID: req.UserID, JobType: jobType, Model: a.gen.Model(),
		PromptVersion: version, Input: input})
	if err != nil {
		return comment.AIReview{}, fmt.Errorf("create comment ai job: %w", err)
	}

	writer := "購入を考えている人"
	if req.IsSeller {
		writer = "この商品の出品者"
	}
	gr := gemini.Request{
		Prompt: "商品のデータ:\n" + string(factsJSON) + "\n\n書いた人: " + writer + "\n\n投稿:\n" + body,
		Fast:   true,
	}
	if req.WantAnswer {
		gr.System, gr.Schema = commentAnswerSystemPrompt(), commentAnswerSchema()
	} else {
		gr.System, gr.Schema = commentModerationSystemPrompt(), commentModerationSchema()
	}

	start := time.Now()
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	res, genErr := a.gen.GenerateJSON(callCtx, gr)
	cancel()
	latency := int(time.Since(start).Milliseconds())

	var out comment.AIReview
	var decision string
	if genErr == nil {
		out, decision, genErr = decideCommentReview(res.JSON, req.WantAnswer, string(factsJSON)+body)
	}
	finish := JobFinish{ID: jobID, LatencyMs: latency}
	if res.InputTokens > 0 || res.OutputTokens > 0 {
		finish.InputTokens, finish.OutputTokens = &res.InputTokens, &res.OutputTokens
	}
	raw := json.RawMessage(res.JSON)
	if !json.Valid(raw) {
		raw = json.RawMessage(`null`)
	}
	if genErr != nil {
		e := genErr.Error()
		finish.Status, finish.ErrorMessage = StatusFailed, &e
		finish.Output, _ = json.Marshal(map[string]any{"raw": raw})
	} else {
		finish.Status = StatusSucceeded
		finish.Output, _ = json.Marshal(map[string]any{"raw": raw, "decision": decision, "violation": out.Violation, "answered": out.Answer != ""})
	}
	if err := a.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		slog.WarnContext(ctx, "finish comment ai job", "err", err)
	}
	if genErr != nil {
		return comment.AIReview{}, genErr
	}
	out.JobID = &jobID
	return out, nil
}

// decideCommentReview は Gemini の答えを読み、止めるか・答えるかを決める（decision は ai_jobs に残す理由）。
func decideCommentReview(raw string, wantAnswer bool, known string) (comment.AIReview, string, error) {
	var got struct {
		Violation  string `json:"violation"`
		Intent     string `json:"intent"`
		Answerable bool   `json:"answerable"`
		Answer     string `json:"answer"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return comment.AIReview{}, "", fmt.Errorf("parse gemini output: %w", err)
	}
	switch got.Violation {
	case "contact":
		return comment.AIReview{Violation: comment.ViolationContact}, "violation_contact", nil
	case "discount":
		return comment.AIReview{Violation: comment.ViolationDiscount}, "violation_discount", nil
	case "abusive":
		return comment.AIReview{Violation: comment.ViolationAbusive}, "violation_abusive", nil
	}
	if !wantAnswer {
		return comment.AIReview{}, "ok", nil
	}
	if got.Intent != "question" {
		return comment.AIReview{}, "not_question", nil
	}
	ans := strings.TrimSpace(got.Answer)
	switch {
	case !got.Answerable || ans == "":
		return comment.AIReview{}, "not_answerable", nil
	case utf8.RuneCountInString(ans) > maxCommentAnswerLength:
		return comment.AIReview{}, "too_long", nil
	}
	if n := unknownNumber(ans, known); n != "" {
		return comment.AIReview{}, "unknown_number:" + n, nil
	}
	return comment.AIReview{Answer: ans}, "answered", nil
}

const commentViolationRules = `- violation：投稿してはいけない内容なら、その種類。どれでもなければ none。
  contact = 電話番号・メールアドレス・LINE や SNS の ID・ほかのサイトの URL などの連絡先（数字やカタカナでの言い換え・分けて書いたものも含む）、またはアプリの外での取引（直接取引・振込・手渡しなど）の誘い
  discount = 値下げ・値引き・価格の交渉のお願い（「〇円になりますか」「お安くなりませんか」なども）。出品者の書き込みでは使わない
  abusive = 乱暴な言葉・悪口・相手を傷つける言い方・脅し
  商品についてのふつうの質問・感想・あいさつ・出品者の説明は none`

func commentAnswerSystemPrompt() string {
	return strings.Join([]string{
		"あなたはフリマアプリ（服と靴）の商品ページにある、だれでも読める公開の「質問・コメント」の係です。",
		"投稿の前のチェックと、出品者の代わりの回答をします。渡された「商品のデータ」と「投稿」だけを見て、次の項目を決めてください。",
		commentViolationRules,
		"- intent：商品についての質問なら question、それ以外（感想・あいさつ・値下げのお願いなど）は other",
		"- answerable：question で、商品のデータに答えがはっきり書かれているときだけ true。推測が必要・データにない（例：説明文にない寸法・発送日・追加の写真・取り置き）なら false",
		"- answer：answerable が true のときだけ、です・ます調で 1〜2 文。データに書かれた数字・言葉だけを使い、新しい数字は作らない。みんなが読むので、呼びかけやあいさつは付けない。false なら空文字",
	}, "\n")
}

func commentAnswerSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"violation":  map[string]any{"type": "string", "enum": []string{commentReviewDecisionNone, "contact", "discount", "abusive"}},
			"intent":     map[string]any{"type": "string", "enum": []string{"question", "other"}},
			"answerable": map[string]any{"type": "boolean"},
			"answer":     map[string]any{"type": "string"},
		},
		"required": []string{"violation", "intent", "answerable", "answer"},
	}
}

func commentModerationSystemPrompt() string {
	return strings.Join([]string{
		"あなたはフリマアプリ（服と靴）の商品ページにある、だれでも読める公開の「質問・コメント」で、投稿の前にチェックする係です。",
		"渡された「投稿」を見て、次の項目を決めてください（商品のデータは参考です）。",
		commentViolationRules,
	}, "\n")
}

func commentModerationSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"violation": map[string]any{"type": "string", "enum": []string{commentReviewDecisionNone, "contact", "discount", "abusive"}},
		},
		"required": []string{"violation"},
	}
}

var _ comment.AIChecker = (*CommentReviewer)(nil)
