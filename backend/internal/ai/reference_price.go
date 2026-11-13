package ai

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// 新品参考価格（POST /api/ai/reference-price。requirements.md「新品参考価格の決定事項」）。
//
//  1. ブランド・商品名・カテゴリを受け取り、Gemini に Google 検索で「その商品の新品の一般的な小売価格（日本円・税込）」
//     を調べてもらう。Amazon のスクレイピング・API は使わない
//  2. 答えは「価格：12000」の 1 行か NONE。自信がなければ NONE（ブランド不明・古着専門・ヴィンテージなど）
//  3. 厳しく読む：整数 1 つだけ・500〜2,000,000 円。範囲（「1万〜2万円」）・外貨・文章は捨てて null にする
//  4. Google 検索を実際に使っていない答え（検索の言葉も根拠のページも返らない）は捨てる（記憶だけの値段は出さない）。
//     出典は根拠のページ（groundingChunks）が返ったときだけ、価格の行に結び付いたもの（なければ最初のもの）を付ける。
//     題名はドメイン名のことが多い。根拠のページが返らなければ出典なしの価格だけ（画面は「参考：」を出さない）
//  5. 呼んだ記録は ai_jobs（reference_price）に残す。出品の保存では、画面から送られた値ではなくこの記録から読む
//     （item.AIJobs.ReferencePriceFor。出品者が値を書きかえて「お得」を作れないようにするため）
//  6. Cloud Run は応答のあと CPU を止めるので、検索はこのリクエストの中で終える。上限は 15 秒。失敗しても出品はできる
//
// 料金：official_info と同じく、Gemini が実際に検索した回数が無料枠（月 5,000 回）に数えられる。
// 1 人 1 時間 20 回・全員で 1 日 50 回まで。

const (
	JobReferencePrice           = "reference_price"
	referencePricePromptVersion = "reference-price-v1"
	referencePricePerUserHour   = 20
	referencePricePerDay        = 50
	referencePriceTimeout       = 35 * time.Second // 検索 15 秒 + 待ち 1 秒 + 別のリージョンで 15 秒（gemini.searchAttemptTimeout）
	minReferencePrice           = 500
	maxReferencePrice           = 2_000_000
	maxReferenceTitle           = 40 // 画面の「参考：○○」に出す題名の長さ
	maxReferenceProductLength   = 100
)

// ReferencePriceInput は POST /api/ai/reference-price の入力。ブランドと商品名のどちらかは必須。
type ReferencePriceInput struct {
	Brand        string `json:"brand"`
	Title        string `json:"title"`
	CategoryCode string `json:"categoryCode"`
}

// ReferencePriceResult は POST /api/ai/reference-price のレスポンス。調べられなかったときも 200 で referencePrice は null。
type ReferencePriceResult struct {
	JobID          uuid.UUID `json:"jobId"` // 出品の保存で referencePriceJobId として送り返す
	ReferencePrice *int      `json:"referencePrice"`
	SourceTitle    *string   `json:"sourceTitle"`
	SourceURL      *string   `json:"sourceUrl"`
}

// referenceOutput は ai_jobs.output に入れる中身（ReferencePriceFor が読む）。
type referenceOutput struct {
	Price       *int   `json:"price"`
	SourceTitle string `json:"sourceTitle"`
	SourceURL   string `json:"sourceUrl"`
	Raw         string `json:"raw"`
}

// ReferencePriceFinder は新品参考価格を調べる。
type ReferencePriceFinder struct {
	repo    OfficialInfoRepository // ai_jobs への記録と回数の数え方は公式情報と同じ
	users   UserDirectory
	masters MasterReader
	search  gemini.Searcher // nil なら AI を使えない設定（→ 502）
	timeout time.Duration
	now     func() time.Time
}

func NewReferencePriceFinder(repo OfficialInfoRepository, users UserDirectory, masters MasterReader, search gemini.Searcher) *ReferencePriceFinder {
	return &ReferencePriceFinder{repo: repo, users: users, masters: masters, search: search, timeout: referencePriceTimeout, now: time.Now}
}

// Find は新品参考価格を調べる。
func (f *ReferencePriceFinder) Find(ctx context.Context, uid string, in ReferencePriceInput) (ReferencePriceResult, error) {
	in, err := cleanReferencePriceInput(in)
	if err != nil {
		return ReferencePriceResult{}, err
	}
	userID, found, err := f.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return ReferencePriceResult{}, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return ReferencePriceResult{}, ErrNotRegistered
	}
	categoryName := ""
	if in.CategoryCode != "" {
		m, err := f.masters.Masters(ctx)
		if err != nil {
			return ReferencePriceResult{}, fmt.Errorf("load masters: %w", err)
		}
		if categoryName = childCategoryName(m, in.CategoryCode); categoryName == "" {
			return ReferencePriceResult{}, &ValidationError{Fields: map[string]string{"categoryCode": "invalid"}}
		}
	}

	now := f.now()
	n, err := f.repo.CountRecentJobs(ctx, userID, JobReferencePrice, now.Add(-time.Hour))
	if err != nil {
		return ReferencePriceResult{}, fmt.Errorf("count recent ai jobs: %w", err)
	}
	if n >= referencePricePerUserHour {
		return ReferencePriceResult{}, ErrOfficialInfoUserLimit
	}
	total, err := f.repo.CountJobsByTypeSince(ctx, JobReferencePrice, startOfDayTokyo(now))
	if err != nil {
		return ReferencePriceResult{}, fmt.Errorf("count today's ai jobs: %w", err)
	}
	if total >= referencePricePerDay {
		slog.Warn("reference price daily limit reached", "count", total)
		return ReferencePriceResult{}, ErrOfficialInfoDailyLimit
	}
	if f.search == nil {
		slog.Warn("reference price requested but Gemini is not configured (GOOGLE_CLOUD_PROJECT is empty)")
		return ReferencePriceResult{}, ErrUnavailable
	}

	input, _ := json.Marshal(in)
	jobID, err := f.repo.CreateJob(ctx, JobStart{UserID: userID, JobType: JobReferencePrice, Model: f.search.Model(),
		PromptVersion: referencePricePromptVersion, Input: input})
	if err != nil {
		return ReferencePriceResult{}, fmt.Errorf("create ai job: %w", err)
	}

	callCtx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	start := f.now()
	res, genErr := f.search.SearchWeb(callCtx, gemini.SearchRequest{
		System: referencePriceSystemPrompt,
		Prompt: referencePricePrompt(in, categoryName),
	})
	finish := JobFinish{ID: jobID, LatencyMs: int(f.now().Sub(start).Milliseconds())}
	if res.InputTokens > 0 || res.OutputTokens > 0 {
		finish.InputTokens, finish.OutputTokens = &res.InputTokens, &res.OutputTokens
	}
	if genErr != nil {
		msg := genErr.Error()
		finish.Status, finish.ErrorMessage = StatusFailed, &msg
		if err := f.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
			slog.Error("finish ai job", "jobId", jobID, "err", err)
		}
		slog.Warn("reference price failed", "jobId", jobID, "latencyMs", finish.LatencyMs, "err", genErr)
		return ReferencePriceResult{}, fmt.Errorf("%w: %v", ErrUnavailable, genErr)
	}

	out := ParseReferencePrice(res)
	finish.Status = StatusSucceeded
	finish.Output, _ = json.Marshal(referenceOutput{Price: out.Price, SourceTitle: out.SourceTitle, SourceURL: out.SourceURL, Raw: res.Text})
	if err := f.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		slog.Error("finish ai job", "jobId", jobID, "err", err) // 答えは返せるので、記録の失敗はログだけ
	}

	result := ReferencePriceResult{JobID: jobID, ReferencePrice: out.Price}
	if out.Price != nil {
		if out.SourceTitle != "" {
			result.SourceTitle = &out.SourceTitle
		}
		if out.SourceURL != "" {
			result.SourceURL = &out.SourceURL
		}
	}
	return result, nil
}

func cleanReferencePriceInput(in ReferencePriceInput) (ReferencePriceInput, error) {
	errs := map[string]string{}
	check := func(field, raw string, max int) string {
		s := cleanText(raw, 1000, false)
		if utf8.RuneCountInString(s) > max {
			errs[field] = "too_long"
		}
		return s
	}
	out := ReferencePriceInput{
		Brand:        check("brand", in.Brand, maxBrandLength),
		Title:        check("title", in.Title, maxReferenceProductLength),
		CategoryCode: strings.TrimSpace(in.CategoryCode),
	}
	if out.Brand == "" && out.Title == "" {
		errs["title"] = "required"
	}
	if len(errs) > 0 {
		return ReferencePriceInput{}, &ValidationError{Fields: errs}
	}
	return out, nil
}

const referencePriceSystemPrompt = `あなたは日本のフリマアプリで、買い手と出品者に「新品だといくらくらいか」の目安を伝えるアシスタントです。
Google 検索で、ブランドの公式オンラインストア・正規販売店のページを調べ、その商品の新品の一般的な小売価格（日本円・税込）を 1 つ答えます。
答える前に、必ず Google 検索を実行してください（記憶だけで答えてはいけません。検索せずに書いた価格は使われません）。

守ること：
- 答えるのは、日本で売られている新品の一般的な価格 1 つだけ。セール価格・中古価格・フリマの価格・外国の価格は使わない。
  価格に幅があるときは、通常価格（定価）を選ぶ。
- 検索で見つけたページにはっきり書かれている価格だけを使う。推測・記憶・計算で作った値は答えない。
- 自信がないときは NONE とだけ答える。たとえば、ブランドが分からない・商品が特定できない・同じ名前の商品が複数あって決められない・
  すでに新品では売られていない（ヴィンテージ・古着専門・廃番）・個人の手作り品、のとき。
- 日本円で書く。ドルなど外貨のページしか見つからなければ NONE（円に換算しない）。

答えの形（これ以外は何も書かない。前置き・理由・マークダウンは使わない）：
価格：12000
見つからないときは NONE とだけ書く。`

func referencePricePrompt(in ReferencePriceInput, categoryName string) string {
	var b strings.Builder
	b.WriteString("Google 検索で、次の商品の新品の一般的な小売価格（日本円・税込）を調べてください。まず「ブランド 商品名 価格 公式」などで検索してから答えてください。\n")
	if in.Brand != "" {
		fmt.Fprintf(&b, "- ブランド：%s\n", in.Brand)
	}
	if in.Title != "" {
		fmt.Fprintf(&b, "- 商品名：%s\n", in.Title)
	}
	if categoryName != "" {
		fmt.Fprintf(&b, "- 種類：%s\n", categoryName)
	}
	return b.String()
}

// ParsedReference は読み取った参考価格。使えない答えは Price が nil。
type ParsedReference struct {
	Price       *int
	SourceTitle string
	SourceURL   string
}

var referenceLineRE = regexp.MustCompile(`^価格\s*[：:]\s*[¥￥]?\s*([0-9][0-9,]*)\s*円?$`)

// ParseReferencePrice は Gemini の答えを厳しく読む。使えない答え（NONE・形が違う・範囲外・根拠なし）は Price が nil。
func ParseReferencePrice(res gemini.SearchResult) ParsedReference {
	// 最初の空でない行だけを見る
	pos := 0
	for _, line := range strings.SplitAfter(res.Text, "\n") {
		lineStart := pos
		pos += len(line)
		trimmed := strings.TrimSpace(line)
		if trimmed == "" {
			continue
		}
		m := referenceLineRE.FindStringSubmatch(trimmed)
		if m == nil {
			return ParsedReference{}
		}
		price, err := strconv.Atoi(strings.ReplaceAll(m[1], ",", ""))
		if err != nil || price < minReferencePrice || price > maxReferencePrice {
			return ParsedReference{}
		}
		// Google 検索を実際に使っていない答え（記憶だけの値段）は捨てる。検索の言葉（webSearchQueries）か根拠のページのどちらかが返っていれば、検索を使ったとみなす
		if len(res.Queries) == 0 && len(res.Sources) == 0 {
			return ParsedReference{}
		}
		// 出典は付けられるときだけ付ける（Vertex が根拠のページ groundingChunks を返さないことがある。2026-11-02 に手元で確かめた）
		out := ParsedReference{Price: &price}
		if src, ok := referenceSource(res, lineStart, lineStart+len(line)); ok {
			out.SourceTitle, out.SourceURL = src.title, src.url
		}
		return out
	}
	return ParsedReference{}
}

// referenceSource は価格の行に結び付いた根拠のページ。なければ最初の根拠（https のもの）。根拠が 1 つもなければ ok = false。
func referenceSource(res gemini.SearchResult, start, end int) (factSource, bool) {
	if s, ok := sourceFor(res, start, end); ok {
		s.title = cleanText(s.title, maxReferenceTitle, false)
		return s, true
	}
	for _, s := range res.Sources {
		if !strings.HasPrefix(s.URL, "https://") {
			continue
		}
		title := cleanText(s.Title, maxReferenceTitle, false)
		if title == "" {
			title = cleanText(s.Domain, maxReferenceTitle, false)
		}
		return factSource{title: title, url: s.URL}, true
	}
	return factSource{}, false
}

// referencePriceFor は jobID が「userID 本人の・成功した・参考価格のジョブ」なら、その答えを返す（item が出品の保存で呼ぶ）。
// 価格が null のジョブ・ほかの人のジョブ・ない ID は found = false。
func referencePriceFor(ctx context.Context, repo Repository, userID, jobID uuid.UUID) (item.ReferencePrice, bool, error) {
	job, found, err := repo.GetJob(ctx, jobID)
	if err != nil || !found {
		return item.ReferencePrice{}, false, err
	}
	if job.UserID == nil || *job.UserID != userID || job.Status != StatusSucceeded || job.JobType != JobReferencePrice {
		return item.ReferencePrice{}, false, nil
	}
	var out referenceOutput
	if err := json.Unmarshal(job.Output, &out); err != nil || out.Price == nil {
		return item.ReferencePrice{}, false, nil
	}
	if *out.Price < minReferencePrice || *out.Price > maxReferencePrice {
		return item.ReferencePrice{}, false, nil
	}
	at := time.Now()
	if job.FinishedAt != nil {
		at = *job.FinishedAt
	}
	return item.ReferencePrice{Price: *out.Price, SourceTitle: out.SourceTitle, SourceURL: out.SourceURL, At: at}, true, nil
}

// ReferencePriceFor は item.AIJobs を満たすための窓口（JobChecker 経由）。
func (c *JobChecker) ReferencePriceFor(ctx context.Context, userID, jobID uuid.UUID) (item.ReferencePrice, bool, error) {
	return referencePriceFor(ctx, c.repo, userID, jobID)
}
