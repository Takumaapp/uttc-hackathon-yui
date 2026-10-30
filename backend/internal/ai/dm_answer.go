package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/dm"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// DM の AI 自動回答（dm.AutoAnswerer を満たす）。
//
//  1. 値下げ交渉を「受け付けない」商品で、値下げのお願い（「値下げ」「安く」「値引き」「まけて」など）なら、
//     Gemini を呼ばずに決まった文でていねいに断る
//  2. それ以外は Gemini に「商品のデータだけで答えられるか」を決めてもらう（構造化出力）。
//     - 値下げのお願いで、希望の価格が「〇円まで」の下限より低い → 決まった文で断る（下限の金額は言わない）
//     - 値下げのお願いで、それ以外 → 答えない（出品者が決める）
//     - 商品のデータで答えられる質問 → 答える。ただし材料にない数字が入っていたら答えない（作り話を出さない）
//     - 答えられない → 答えない（AI のメッセージは入れない）
//  3. 呼び出しは ai_jobs に dm_auto_answer として記録する。1 人 1 時間 20 回まで（超えたら答えない）

const (
	JobDMAutoAnswer       = "dm_auto_answer"
	dmAnswerPromptVersion = "dm-answer-v1"
	dmAnswerTimeout       = 15 * time.Second
	dmAnswerRatePerHour   = 20
	maxDMAnswerLength     = 300
)

// 値下げのお願いらしい言葉（Gemini を呼ばずに断るときの判定）。
var discountRe = regexp.MustCompile(`値下げ|値引|安く|まけ|負け|割引|お値段.*(相談|交渉)|価格.*(相談|交渉)|値段.*(相談|交渉)|[0-9０-９,，]+\s*円(に|で)(なり|して|でき|お願い)`)

// JobLog は ai_jobs への記録と回数（PostgresRepository が満たす）。
type JobLog interface {
	CreateJob(ctx context.Context, j JobStart) (uuid.UUID, error)
	FinishJob(ctx context.Context, j JobFinish) error
	CountRecentJobs(ctx context.Context, userID uuid.UUID, jobType string, since time.Time) (int, error)
}

// DMAnswerer は DM の自動回答を作る。
type DMAnswerer struct {
	repo    JobLog
	gen     gemini.Generator
	timeout time.Duration
	now     func() time.Time
}

func NewDMAnswerer(repo JobLog, gen gemini.Generator) *DMAnswerer {
	return &DMAnswerer{repo: repo, gen: gen, timeout: dmAnswerTimeout, now: time.Now}
}

// declineNone は値下げ交渉を受け付けない商品への、値下げのお願いへの答え。
func declineNone(f dm.ItemFacts) string {
	price := ""
	if f.Price != nil {
		price = "（¥" + yen(*f.Price) + "）"
	}
	return "お問い合わせありがとうございます。この商品は、出品者が「値下げ交渉は受け付けない」と設定しています。申し訳ありませんが、いまの価格" + price + "でご検討ください。"
}

// declineBelowMin は希望の価格が下限より低いときの答え（下限の金額は出さない）。
func declineBelowMin(requested int) string {
	return "お問い合わせありがとうございます。ご希望の ¥" + yen(requested) + " へのお値下げは難しいと、出品者が設定しています。金額を変えてのご相談は、出品者からの返信をお待ちください。"
}

func (a *DMAnswerer) Answer(ctx context.Context, q dm.AutoQuestion) (dm.AutoAnswer, error) {
	question := strings.TrimSpace(q.Question)
	if question == "" {
		return dm.AutoAnswer{}, nil
	}
	if q.Item.PriceNegotiation == "none" && discountRe.MatchString(question) {
		return dm.AutoAnswer{Answer: true, Body: declineNone(q.Item)}, nil
	}
	if a.gen == nil {
		return dm.AutoAnswer{}, nil
	}
	recent, err := a.repo.CountRecentJobs(ctx, q.BuyerID, JobDMAutoAnswer, a.now().Add(-time.Hour))
	if err != nil {
		return dm.AutoAnswer{}, fmt.Errorf("count dm answer jobs: %w", err)
	}
	if recent >= dmAnswerRatePerHour {
		return dm.AutoAnswer{}, nil
	}

	factsJSON, _ := json.Marshal(dmFacts(q.Item))
	input, _ := json.Marshal(map[string]any{"threadId": q.ThreadID, "question": question})
	jobID, err := a.repo.CreateJob(ctx, JobStart{UserID: q.BuyerID, JobType: JobDMAutoAnswer, Model: a.gen.Model(),
		PromptVersion: dmAnswerPromptVersion, Input: input})
	if err != nil {
		return dm.AutoAnswer{}, fmt.Errorf("create dm answer job: %w", err)
	}

	start := time.Now()
	callCtx, cancel := context.WithTimeout(ctx, a.timeout)
	res, genErr := a.gen.GenerateJSON(callCtx, gemini.Request{
		System: dmAnswerSystemPrompt(),
		Prompt: "商品のデータ:\n" + string(factsJSON) + "\n\n購入希望者のメッセージ:\n" + question,
		Schema: dmAnswerSchema(),
		Fast:   true,
	})
	cancel()
	latency := int(time.Since(start).Milliseconds())

	var out dm.AutoAnswer
	var decision string
	if genErr == nil {
		out, decision, genErr = decideDMAnswer(res.JSON, q.Item, string(factsJSON)+question)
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
		finish.Output, _ = json.Marshal(map[string]any{"raw": raw, "decision": decision, "answered": out.Answer})
	}
	if err := a.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		slog.WarnContext(ctx, "finish dm answer job", "err", err)
	}
	if genErr != nil {
		return dm.AutoAnswer{}, genErr
	}
	return out, nil
}

// decideDMAnswer は Gemini の答えを読み、出すかどうかを決める（decision は ai_jobs に残す理由）。
func decideDMAnswer(raw string, f dm.ItemFacts, known string) (dm.AutoAnswer, string, error) {
	var got struct {
		Intent         string `json:"intent"`
		Answerable     bool   `json:"answerable"`
		Answer         string `json:"answer"`
		RequestedPrice *int   `json:"requestedPrice"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return dm.AutoAnswer{}, "", fmt.Errorf("parse gemini output: %w", err)
	}
	switch got.Intent {
	case "discount":
		if f.PriceNegotiation == "none" {
			return dm.AutoAnswer{Answer: true, Body: declineNone(f)}, "discount_declined_none", nil
		}
		if r := got.RequestedPrice; r != nil && f.PriceNegotiationMin != nil && *r > 0 && *r < *f.PriceNegotiationMin {
			return dm.AutoAnswer{Answer: true, Body: declineBelowMin(*r)}, "discount_declined_below_min", nil
		}
		return dm.AutoAnswer{}, "discount_left_to_seller", nil
	case "question":
		ans := strings.TrimSpace(got.Answer)
		if !got.Answerable || ans == "" {
			return dm.AutoAnswer{}, "not_answerable", nil
		}
		if utf8.RuneCountInString(ans) > maxDMAnswerLength {
			return dm.AutoAnswer{}, "too_long", nil
		}
		if n := unknownNumber(ans, known); n != "" {
			return dm.AutoAnswer{}, "unknown_number:" + n, nil
		}
		return dm.AutoAnswer{Answer: true, Body: ans}, "answered", nil
	default:
		return dm.AutoAnswer{}, "other", nil
	}
}

var shippingNames = map[string]string{
	"anonymous_small": "匿名配送（小型）", "anonymous_large": "匿名配送（大型）", "postal": "郵便", "courier": "宅配便",
}

var conditionNames = map[int]string{1: "新品・未使用", 2: "未使用に近い", 3: "目立った傷や汚れなし", 4: "やや傷や汚れあり", 5: "傷や汚れあり", 6: "全体的に状態が悪い"}

var genderNames = map[string]string{"mens": "メンズ", "womens": "レディース", "unisex": "男女兼用"}

// dmFacts は Gemini に渡す商品のデータ（空の項目は「不明」として入れない）。
func dmFacts(f dm.ItemFacts) map[string]any {
	m := map[string]any{"商品名": f.Title, "カテゴリ": f.Category, "状態": conditionNames[f.Condition], "対象": genderNames[f.GenderTarget]}
	if f.Description != "" {
		m["説明文"] = f.Description
	}
	for k, v := range map[string]string{"色": f.Color, "素材": f.Material, "サイズ": f.Size, "ブランド": f.Brand, "配送方法": shippingNames[f.ShippingMethod]} {
		if v != "" {
			m[k] = v
		}
	}
	if f.Price != nil {
		m["価格"] = "¥" + yen(*f.Price)
	}
	if f.FitHeightMin != nil && f.FitHeightMax != nil {
		m["合う身長"] = fmt.Sprintf("%d〜%dcm", *f.FitHeightMin, *f.FitHeightMax)
	}
	if f.PriceNegotiation == "none" {
		m["値下げ交渉"] = "受け付けない"
	} else {
		m["値下げ交渉"] = "出品者と相談できる"
	}
	return m
}

func dmAnswerSystemPrompt() string {
	return strings.Join([]string{
		"あなたはフリマアプリ（服と靴）の DM で、出品者の代わりに購入希望者の質問に答える係です。",
		"渡された「商品のデータ」だけを根拠に、次の項目を決めてください。",
		"- intent：値下げ・値引き・価格の交渉のお願いなら discount、商品についての質問なら question、あいさつ・購入の連絡・その他は other",
		"- requestedPrice：discount で希望の金額がはっきり書かれていればその金額（円・数字だけ）、なければ null",
		"- answerable：question で、商品のデータに答えがはっきり書かれているときだけ true。推測が必要・データにない（例：説明文にない寸法・発送日・追加の写真・取り置き）なら false",
		"- answer：answerable が true のときだけ、です・ます調で 1〜2 文。データに書かれた数字・言葉だけを使い、新しい数字は作らない。最後に余計なあいさつは付けない。false なら空文字",
	}, "\n")
}

func dmAnswerSchema() map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"intent":         map[string]any{"type": "string", "enum": []string{"question", "discount", "other"}},
			"requestedPrice": map[string]any{"type": []string{"integer", "null"}},
			"answerable":     map[string]any{"type": "boolean"},
			"answer":         map[string]any{"type": "string"},
		},
		"required": []string{"intent", "requestedPrice", "answerable", "answer"},
	}
}

var _ dm.AutoAnswerer = (*DMAnswerer)(nil)
