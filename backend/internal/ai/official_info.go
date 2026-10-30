package ai

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// 出品のときの「公式の情報をAIで調べる」（POST /api/ai/official-info）。
//
//  1. ブランド（必須）・商品名・カテゴリ・型番を受け取り、Gemini に Google 検索で「その型の公式の情報」
//     （素材・定価・発売時期など）を調べてもらう
//  2. 答えは 1 行に 1 つ「【項目】値」の形で書いてもらい、厳しく読む（形が違う行・決めた項目以外は捨てる）。
//     JSON（スキーマ指定も、文章の中の JSON も）で書かせると、根拠の情報（groundingChunks・groundingSupports）が
//     返ってこなかった（2026-10-30 に手元で確かめた）ので、ふつうの文に近いこの形にしている
//  3. Google 検索の根拠（groundingSupports）と結び付かない行は捨てる。出典の URL は Gemini の文章からではなく、
//     根拠の情報（groundingChunks）から取る（作り話の URL を出さないため）
//  4. 画面では「AIが調べた公式の情報（確認してください）」として見せ、出品者がチェックしたものだけ説明文に足す。
//     DM の AI 自動回答（dm_answer.go）はウェブを検索しない。説明文に足された情報なら、DM でも使える
//
// 料金：Gemini 3 の Google 検索は、月 5,000 回の検索まで無料（それを超えると有料）。数えるのは「呼び出し」ではなく
// Gemini が実際に検索した回数で、1 回の呼び出しで 0〜5 回検索した（手元で確かめた）。多めに 5 回とみて、
// 全員で 1 日 30 回まで（月 31 日 × 30 回 × 5 ≒ 4,650 回の検索）にしている。

const (
	JobOfficialInfo           = "official_info"
	officialInfoPromptVersion = "official-info-v1"
	officialInfoPerUserHour   = 10               // 1 人 1 時間あたりの回数
	officialInfoPerDay        = 30               // 全員で 1 日（日本時間）あたりの回数
	officialInfoTimeout       = 60 * time.Second // 検索してから答えるので長め（ふつう 5〜15 秒）
	maxOfficialFacts          = 8
	maxFactLabelLength        = 20
	maxFactValueLength        = 120
	maxModelNumberLength      = 50
)

// officialFactLabels は答えてもらう項目（この順に画面に並べる。これ以外の項目は捨てる）。
var officialFactLabels = []string{"正式な商品名", "型番", "素材", "定価", "発売時期・シーズン", "原産国", "サイズ表", "重さ", "機能・特徴"}

// factLabelAliases は Gemini が少し違う名前で書いたときの読みかえ。
var factLabelAliases = map[string]string{
	"商品名": "正式な商品名", "品番": "型番", "モデル番号": "型番", "価格": "定価", "希望小売価格": "定価",
	"発売時期": "発売時期・シーズン", "発売日": "発売時期・シーズン", "シーズン": "発売時期・シーズン",
	"生産国": "原産国", "製造国": "原産国", "サイズ": "サイズ表", "重量": "重さ", "機能": "機能・特徴", "特徴": "機能・特徴",
}

// tokyo は「1 日」の区切り（日本時間の 0 時）。
var tokyo = time.FixedZone("Asia/Tokyo", 9*60*60)

var (
	// ErrOfficialInfoUserLimit は 1 人 1 時間の回数を超えたこと（→ 429 RATE_LIMITED）。
	ErrOfficialInfoUserLimit = errors.New("official info: per-user limit reached")
	// ErrOfficialInfoDailyLimit はアプリ全体の 1 日の回数を超えたこと（→ 429 DAILY_LIMIT_REACHED）。
	ErrOfficialInfoDailyLimit = errors.New("official info: daily limit reached")
)

// OfficialInfoInput は POST /api/ai/official-info の入力。
type OfficialInfoInput struct {
	Brand        string `json:"brand"`        // 必須
	Title        string `json:"title"`        // 出品者が書いた商品名（任意）
	CategoryCode string `json:"categoryCode"` // 子カテゴリのコード（任意）
	ModelNumber  string `json:"modelNumber"`  // 型番・モデル名（任意）
}

// OfficialFact は調べた公式の情報 1 つ。出典は Google 検索の根拠から取ったもの。
type OfficialFact struct {
	Label       string `json:"label"`
	Value       string `json:"value"`
	SourceTitle string `json:"sourceTitle"`
	SourceURL   string `json:"sourceUrl"`
}

// SearchSuggestions は Google 検索の候補（Google の決まりで、根拠つきの答えと一緒に必ず見せる）。
type SearchSuggestions struct {
	RenderedContent  string   `json:"renderedContent"` // 画面はこの HTML を変えずに、sandbox の iframe の中に出す
	WebSearchQueries []string `json:"webSearchQueries"`
}

// OfficialInfoResult は POST /api/ai/official-info のレスポンス。
type OfficialInfoResult struct {
	JobID             uuid.UUID          `json:"jobId"`
	Facts             []OfficialFact     `json:"facts"`             // 見つからなければ []
	SearchSuggestions *SearchSuggestions `json:"searchSuggestions"` // Google が候補を返さなかったときは null
}

// OfficialInfoRepository は ai_jobs への記録と、1 人・全員の回数。
type OfficialInfoRepository interface {
	JobLog
	CountJobsByTypeSince(ctx context.Context, jobType string, since time.Time) (int, error)
}

// MasterReader はカテゴリの名前を調べるもの（item モジュールが満たす）。
type MasterReader interface {
	Masters(ctx context.Context) (item.Masters, error)
}

// OfficialInfoFinder は公式の情報を調べる。
type OfficialInfoFinder struct {
	repo    OfficialInfoRepository
	users   UserDirectory
	masters MasterReader
	search  gemini.Searcher // nil なら AI を使えない設定（→ 502）
	timeout time.Duration
	now     func() time.Time
}

func NewOfficialInfoFinder(repo OfficialInfoRepository, users UserDirectory, masters MasterReader, search gemini.Searcher) *OfficialInfoFinder {
	return &OfficialInfoFinder{repo: repo, users: users, masters: masters, search: search, timeout: officialInfoTimeout, now: time.Now}
}

// Find は公式の情報を調べる。
func (f *OfficialInfoFinder) Find(ctx context.Context, uid string, in OfficialInfoInput) (OfficialInfoResult, error) {
	in, err := cleanOfficialInfoInput(in)
	if err != nil {
		return OfficialInfoResult{}, err
	}
	userID, found, err := f.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return OfficialInfoResult{}, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return OfficialInfoResult{}, ErrNotRegistered
	}
	categoryName := ""
	if in.CategoryCode != "" {
		m, err := f.masters.Masters(ctx)
		if err != nil {
			return OfficialInfoResult{}, fmt.Errorf("load masters: %w", err)
		}
		categoryName = childCategoryName(m, in.CategoryCode)
		if categoryName == "" {
			return OfficialInfoResult{}, &ValidationError{Fields: map[string]string{"categoryCode": "invalid"}}
		}
	}

	// 使いすぎ防止（失敗した回・実行中の回も数える）。全員の回数は同時に来ると数回だけ超えることがあるが、
	// 無料の範囲（月 5,000 回の検索）まで十分に余裕を残しているので、行のロックまではしない
	now := f.now()
	n, err := f.repo.CountRecentJobs(ctx, userID, JobOfficialInfo, now.Add(-time.Hour))
	if err != nil {
		return OfficialInfoResult{}, fmt.Errorf("count recent ai jobs: %w", err)
	}
	if n >= officialInfoPerUserHour {
		return OfficialInfoResult{}, ErrOfficialInfoUserLimit
	}
	total, err := f.repo.CountJobsByTypeSince(ctx, JobOfficialInfo, startOfDayTokyo(now))
	if err != nil {
		return OfficialInfoResult{}, fmt.Errorf("count today's ai jobs: %w", err)
	}
	if total >= officialInfoPerDay {
		slog.Warn("official info daily limit reached", "count", total)
		return OfficialInfoResult{}, ErrOfficialInfoDailyLimit
	}

	if f.search == nil {
		slog.Warn("official info requested but Gemini is not configured (GOOGLE_CLOUD_PROJECT is empty)")
		return OfficialInfoResult{}, ErrUnavailable
	}

	input, _ := json.Marshal(in)
	jobID, err := f.repo.CreateJob(ctx, JobStart{UserID: userID, JobType: JobOfficialInfo, Model: f.search.Model(),
		PromptVersion: officialInfoPromptVersion, Input: input})
	if err != nil {
		return OfficialInfoResult{}, fmt.Errorf("create ai job: %w", err)
	}

	callCtx, cancel := context.WithTimeout(ctx, f.timeout)
	defer cancel()
	start := f.now()
	res, genErr := f.search.SearchWeb(callCtx, gemini.SearchRequest{
		System: officialInfoSystemPrompt,
		Prompt: officialInfoPrompt(in, categoryName),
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
		slog.Warn("official info failed", "jobId", jobID, "latencyMs", finish.LatencyMs, "err", genErr)
		return OfficialInfoResult{}, fmt.Errorf("%w: %v", ErrUnavailable, genErr)
	}

	facts, dropped := groundedFacts(res)
	out := OfficialInfoResult{JobID: jobID, Facts: facts}
	if res.SuggestionsHTML != "" {
		out.SearchSuggestions = &SearchSuggestions{RenderedContent: res.SuggestionsHTML, WebSearchQueries: nonNil(res.Queries)}
	}

	finish.Status = StatusSucceeded
	finish.Output, _ = json.Marshal(map[string]any{
		"raw":          res.Text,    // Gemini の生の答え（プロンプトを直すときに比べる用）
		"facts":        facts,       // 根拠と結び付いて画面に返したもの
		"dropped":      dropped,     // 捨てた行の数（形が違う・項目が違う・根拠がない）
		"queries":      res.Queries, // Gemini が検索した言葉（無料の上限は検索の回数で数えられる）
		"sources":      len(res.Sources),
		"modelVersion": res.ModelVersion,
	})
	if err := f.repo.FinishJob(context.WithoutCancel(ctx), finish); err != nil {
		slog.Error("finish ai job", "jobId", jobID, "err", err) // 答えは返せるので、記録の失敗はログだけ
	}
	return out, nil
}

// cleanOfficialInfoInput は入力を整えて確かめる（ブランドは必須。長すぎる項目は 400）。
func cleanOfficialInfoInput(in OfficialInfoInput) (OfficialInfoInput, error) {
	errs := map[string]string{}
	check := func(field, raw string, max int) string {
		s := cleanText(raw, 1000, false)
		if utf8.RuneCountInString(s) > max {
			errs[field] = "too_long"
		}
		return s
	}
	out := OfficialInfoInput{
		Brand:        check("brand", in.Brand, maxBrandLength),
		Title:        check("title", in.Title, maxTitleLength),
		CategoryCode: strings.TrimSpace(in.CategoryCode),
		ModelNumber:  check("modelNumber", in.ModelNumber, maxModelNumberLength),
	}
	if out.Brand == "" {
		errs["brand"] = "required"
	}
	if len(errs) > 0 {
		return OfficialInfoInput{}, &ValidationError{Fields: errs}
	}
	return out, nil
}

// childCategoryName は子カテゴリのコードの日本語名（「ジャケット（アウター）」）。なければ ""。
func childCategoryName(m item.Masters, code string) string {
	codes, lines := childCategories(m)
	i := slices.Index(codes, code)
	if i < 0 {
		return ""
	}
	return strings.TrimPrefix(lines[i], "- "+code+": ")
}

func startOfDayTokyo(t time.Time) time.Time {
	y, mo, d := t.In(tokyo).Date()
	return time.Date(y, mo, d, 0, 0, 0, 0, tokyo)
}

// officialInfoSystemPrompt は Gemini の役割とルール。答えの形は「1 行に 1 つ【項目】値」
// （JSON で書かせると根拠の対応が返ってこないため。上の説明と search.go を参照）。
const officialInfoSystemPrompt = `あなたは日本のフリマアプリで、服や靴の出品を手伝うアシスタントです。
出品者が売りたい商品について、Google 検索でブランドの公式サイト・公式オンラインストア・正規販売店のページを調べ、
その商品の「型（モデル）」の公式の情報を書き出します。出品者があとで 1 つずつ確認し、選んだものだけを説明文に使います。

守ること：
- 書くのは、その型の商品一般についての公式の情報だけ。出品される中古の 1 点の状態・色・サイズ・使い心地は書かない。
- 検索で見つけたページにはっきり書かれていることだけを書く。推測・記憶・「〜と思われる」「〜のはず」は書かない。
- 型が決められない（同じ名前の商品がいくつもあり、どれか分からない）ときや、見つからないときは、NONE とだけ答える。
- 項目は次のどれか：正式な商品名、型番、素材、定価、発売時期・シーズン、原産国、サイズ表、重さ、機能・特徴。
  分からない項目は書かない（「不明」とも書かない）。同じ項目は 1 回だけ（素材の表地・裏地のように分けたいときは 1 つの値にまとめる）。
- 値は短く（60 文字くらいまで）。定価は「税込」「税抜」など、ページに書かれた形のまま書く。日本の定価が見つからなければ書かない（外国の値段を円に直さない）。
- やさしい日本語で。宣伝の言葉（「大人気」「最高の」「必見」など）は使わない。
- 全部で 8 つまで。

答えの形（これ以外は何も書かない。前置き・まとめ・箇条書きの記号・マークダウン・太字は使わない）：
1 行に 1 つ、【項目】のすぐ後ろに値を書く。1 つの行に 2 つ以上の項目を書かない。
【素材】表地：ナイロン100%、裏地：ポリエステル100%
【定価】41,800円（税込）
見つからないときは、1 行目に NONE とだけ書く。`

// officialInfoPrompt は調べてほしい商品（出品者の入力）。値は 1 行に整えてから入れる。
func officialInfoPrompt(in OfficialInfoInput, categoryName string) string {
	var b strings.Builder
	b.WriteString("次の商品の公式の情報を調べてください。\n")
	fmt.Fprintf(&b, "- ブランド：%s\n", in.Brand)
	if in.ModelNumber != "" {
		fmt.Fprintf(&b, "- 型番・モデル名：%s\n", in.ModelNumber)
	}
	if in.Title != "" {
		fmt.Fprintf(&b, "- 出品者が付けた商品名：%s\n", in.Title)
	}
	if categoryName != "" {
		fmt.Fprintf(&b, "- 種類：%s\n", categoryName)
	}
	return b.String()
}

// groundedFacts は Gemini の答えを 1 行ずつ厳しく読み、Google 検索の根拠と結び付いた行だけを返す。
// dropped は捨てた行の数（空行と NONE は数えない）。
func groundedFacts(res gemini.SearchResult) (facts []OfficialFact, dropped int) {
	facts = []OfficialFact{}
	seen := map[string]bool{}
	pos := 0
	for _, line := range strings.SplitAfter(res.Text, "\n") {
		lineStart := pos
		pos += len(line)
		trimmed := strings.TrimSpace(line)
		if trimmed == "" || trimmed == "NONE" {
			continue
		}
		label, value, valueOffset, ok := parseFactLine(trimmed)
		if !ok {
			dropped++
			continue
		}
		// 根拠は「値」の部分（】の後ろから行の終わりまで）に重なっていること
		lead := len(line) - len(strings.TrimLeft(line, " 	"))
		src, ok := sourceFor(res, lineStart+lead+valueOffset, lineStart+len(line))
		if !ok || len(facts) >= maxOfficialFacts || seen[label+"\x00"+value] {
			dropped++
			continue
		}
		seen[label+"\x00"+value] = true
		facts = append(facts, OfficialFact{Label: label, Value: value, SourceTitle: src.title, SourceURL: src.url})
	}
	// 画面で見やすいよう、決めた項目の順に並べる（同じ項目どうしは答えの順のまま）
	slices.SortStableFunc(facts, func(a, b OfficialFact) int {
		return slices.Index(officialFactLabels, a.Label) - slices.Index(officialFactLabels, b.Label)
	})
	return facts, dropped
}

// parseFactLine は 1 行「【項目】値」を読む。valueOffset は line の中で値が始まるバイトの位置。
// 【 で始まらない行・決めた項目以外・値が空・1 行に 2 つの項目は ok = false。
func parseFactLine(line string) (label, value string, valueOffset int, ok bool) {
	const open, close = "【", "】"
	end := strings.Index(line, close)
	if !strings.HasPrefix(line, open) || end < 0 {
		return "", "", 0, false
	}
	label = cleanText(line[len(open):end], maxFactLabelLength, false)
	if alias, found := factLabelAliases[label]; found {
		label = alias
	}
	if !slices.Contains(officialFactLabels, label) {
		return "", "", 0, false
	}
	valueOffset = end + len(close)
	rest := line[valueOffset:]
	if strings.Contains(rest, open) {
		return "", "", 0, false
	}
	value = cleanText(strings.TrimLeft(rest, "：: "), 1000, false)
	if value == "" || value == "不明" || value == "NONE" {
		return "", "", 0, false
	}
	if utf8.RuneCountInString(value) > maxFactValueLength {
		value = strings.TrimSpace(string([]rune(value)[:maxFactValueLength-1])) + "…"
	}
	return label, value, valueOffset, true
}

type factSource struct{ title, url string }

// sourceFor は答えの [start, end) のバイトの範囲に重なる根拠のうち、最初の https のページを返す。
func sourceFor(res gemini.SearchResult, start, end int) (factSource, bool) {
	for _, sp := range res.Supports {
		if sp.Start >= end || sp.End <= start {
			continue
		}
		for _, i := range sp.SourceIndexes {
			if i < 0 || i >= len(res.Sources) {
				continue
			}
			s := res.Sources[i]
			if !strings.HasPrefix(s.URL, "https://") {
				continue
			}
			title := cleanText(s.Title, 100, false)
			if title == "" {
				title = cleanText(s.Domain, 100, false)
			}
			if title == "" {
				title = "出典"
			}
			return factSource{title: title, url: s.URL}, true
		}
	}
	return factSource{}, false
}

func nonNil(s []string) []string {
	if s == nil {
		return []string{}
	}
	return s
}
