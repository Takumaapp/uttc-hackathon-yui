package ai

// キーワードの正規化（api-design.md 4.4・4.11、db-design.md 1.9）。
// 「黒 ジャケット 170cm」「革のライダース」「ボルドーのニット」のような自由な言葉を、
// マスタのコード（カテゴリ・色・素材）と身長・対象に直す。検索（GET /api/items）の途中で呼ばれるので、速さを優先する：
//
//  1. ルール（辞書）：色名・素材名・カテゴリ名・メンズ/レディース・「170cm」を読み取る。全部わかれば Gemini は呼ばない
//  2. キャッシュ（search_keyword_normalizations）：前に Gemini が読み取った同じキーワードなら、それを使う
//  3. Gemini：ルールでわからない言葉が残ったときだけ。2 秒で打ち切り、だめならルールの結果だけで検索を続ける
//
// Gemini を呼ぶのはログイン中の人だけ（1 人 1 時間 60 回まで）。呼んだ記録は ai_jobs（job_type = search_normalize）に残す。

import (
	"context"
	"encoding/json"
	"fmt"
	"log/slog"
	"regexp"
	"slices"
	"sort"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"
	"golang.org/x/text/unicode/norm"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

const (
	JobSearchNormalize = "search_normalize"

	normalizeTimeout       = 2 * time.Second // 検索を待たせる上限（api-design.md 4.4）
	normalizeRatePerHour   = 60              // 1 人 1 時間あたりの Gemini での正規化の回数
	normalizePromptVersion = "search-normalize-v1"
	maxNormalizeKeyword    = 100 // キーワードの長さの上限（GET /api/items の q と同じ）

	FromRule  = "rule"
	FromCache = "cache"
	FromAI    = "ai"
)

// NormalizeMasters は正規化に使うマスタ（コード → 日本語名）。カテゴリは子カテゴリだけ（需要の粒度）。
type NormalizeMasters struct {
	Categories []item.CodeName
	Colors     []item.CodeName
	Materials  []item.CodeName
}

// NormalizeRepository は Normalizer が DB に頼むこと。
type NormalizeRepository interface {
	CreateJob(ctx context.Context, j JobStart) (uuid.UUID, error)
	FinishJob(ctx context.Context, j JobFinish) error
	CountRecentJobs(ctx context.Context, userID uuid.UUID, jobType string, since time.Time) (int, error)
	// CachedNormalization は前に Gemini が読み取った結果。なければ found = false。
	CachedNormalization(ctx context.Context, key string) (n item.Normalization, found bool, err error)
	SaveNormalization(ctx context.Context, key string, n item.Normalization, jobID uuid.UUID) error
	NormalizeMasters(ctx context.Context) (NormalizeMasters, error)
}

// Normalizer はキーワードの正規化をする（item.KeywordNormalizer を満たす。main.go で item に渡す）。
type Normalizer struct {
	repo    NormalizeRepository
	gen     gemini.Generator // nil なら Gemini を使わない（ルールとキャッシュだけ）
	timeout time.Duration
	now     func() time.Time

	mu    sync.Mutex
	rules *ruleSet // マスタから作った辞書（最初の 1 回だけ作る）
	codes NormalizeMasters
}

func NewNormalizer(repo NormalizeRepository, gen gemini.Generator) *Normalizer {
	return &Normalizer{repo: repo, gen: gen, timeout: normalizeTimeout, now: time.Now}
}

// Normalize はキーワードを正規化する。Gemini の失敗・時間切れ・使いすぎではエラーにせず、ルールで読み取れた分を返す。
func (n *Normalizer) Normalize(ctx context.Context, userID *uuid.UUID, keyword string) (item.Normalization, error) {
	rules, err := n.ruleSet(ctx)
	if err != nil {
		return item.Normalization{}, err
	}
	key := KeywordKey(keyword)
	res, unknown := rules.apply(key)
	if len(unknown) == 0 {
		return res, nil // ルールだけで全部わかった
	}

	cached, found, err := n.repo.CachedNormalization(ctx, key)
	if err != nil {
		slog.WarnContext(ctx, "read normalization cache", "err", err)
	} else if found {
		cached.From = FromCache
		return cached, nil
	}

	if n.gen == nil || userID == nil {
		return res, nil // AI を使えない設定・未ログインの人はルールの結果だけ
	}
	recent, err := n.repo.CountRecentJobs(ctx, *userID, JobSearchNormalize, n.now().Add(-time.Hour))
	if err != nil {
		slog.WarnContext(ctx, "count normalize jobs", "err", err)
		return res, nil
	}
	if recent >= normalizeRatePerHour {
		return res, nil
	}

	got, err := n.callGemini(ctx, *userID, key)
	if err != nil {
		slog.WarnContext(ctx, "gemini normalize failed; falling back to rules", "err", err)
		return res, nil
	}
	return got, nil
}

// callGemini は Gemini に聞き、ai_jobs に記録し、キャッシュに入れる。
func (n *Normalizer) callGemini(ctx context.Context, userID uuid.UUID, key string) (item.Normalization, error) {
	input, _ := json.Marshal(map[string]string{"keyword": key})
	jobID, err := n.repo.CreateJob(ctx, JobStart{UserID: userID, JobType: JobSearchNormalize, Model: n.gen.Model(),
		PromptVersion: normalizePromptVersion, Input: input})
	if err != nil {
		return item.Normalization{}, fmt.Errorf("create ai job: %w", err)
	}

	start := n.now()
	callCtx, cancel := context.WithTimeout(ctx, n.timeout)
	res, genErr := n.gen.GenerateJSON(callCtx, gemini.Request{
		System: normalizeSystemPrompt(n.codes),
		Prompt: "キーワード: " + key,
		Schema: normalizeSchema(n.codes),
		Fast:   true,
	})
	cancel()
	latency := int(n.now().Sub(start).Milliseconds())

	var out item.Normalization
	if genErr == nil {
		out, genErr = parseNormalization(res.JSON, n.codes)
	}

	// 記録は検索の取り消しに引きずられないように（打ち切りのあとでも書けるように）
	logCtx := context.WithoutCancel(ctx)
	finish := JobFinish{ID: jobID, LatencyMs: latency}
	if res.InputTokens > 0 || res.OutputTokens > 0 {
		finish.InputTokens, finish.OutputTokens = &res.InputTokens, &res.OutputTokens
	}
	if genErr != nil {
		msg := genErr.Error()
		finish.Status, finish.ErrorMessage = StatusFailed, &msg
		if err := n.repo.FinishJob(logCtx, finish); err != nil {
			slog.WarnContext(ctx, "finish ai job", "err", err)
		}
		return item.Normalization{}, genErr
	}
	finish.Status = StatusSucceeded
	finish.Output, _ = json.Marshal(map[string]any{"raw": json.RawMessage(res.JSON), "normalized": out})
	if err := n.repo.FinishJob(logCtx, finish); err != nil {
		slog.WarnContext(ctx, "finish ai job", "err", err)
	}
	if err := n.repo.SaveNormalization(logCtx, key, out, jobID); err != nil {
		slog.WarnContext(ctx, "save normalization cache", "err", err)
	}
	out.From = FromAI
	return out, nil
}

// ruleSet はマスタから辞書を作る（最初の 1 回だけ。マスタはマイグレーションでしか変わらない）。
func (n *Normalizer) ruleSet(ctx context.Context) (*ruleSet, error) {
	n.mu.Lock()
	defer n.mu.Unlock()
	if n.rules != nil {
		return n.rules, nil
	}
	m, err := n.repo.NormalizeMasters(ctx)
	if err != nil {
		return nil, fmt.Errorf("load masters: %w", err)
	}
	n.codes = m
	n.rules = newRuleSet(m)
	return n.rules, nil
}

// KeywordKey はキャッシュのキー：全角半角をそろえ（NFKC）、小文字にし、空白を 1 つにする（db-design.md 1.9）。
func KeywordKey(s string) string {
	s = strings.ToLower(norm.NFKC.String(s))
	return strings.Join(strings.Fields(s), " ")
}

// =========================================================
// ルール（辞書）
// =========================================================

type hintKind int

const (
	hintCategory hintKind = iota
	hintColor
	hintMaterial
	hintGender
)

type dictEntry struct {
	word  string // ひらがなをカタカナにそろえた形
	kind  hintKind
	code  string
	ascii bool // 英字だけの言葉は、言葉全体が一致したときだけ使う（"red" が "redwing" に当たらないように）
}

type ruleSet struct {
	entries []dictEntry // 長い言葉から先に試す（「ダウンジャケット」を「ジャケット」より先に）
}

// 辞書に足す言いかえ。ボルドー・キャメル・アイボリーのような「近い色」はあえて入れず、Gemini にまとめてもらう
// （requirements.md「ボルドー→レッドのような近い色は Gemini の正規化でまとめる」）。
var (
	colorSynonyms = map[string][]string{
		"black": {"黒", "くろ", "黒色"}, "white": {"白", "しろ", "白色"}, "gray": {"灰色", "グレイ", "grey"},
		"navy": {"紺", "紺色"}, "blue": {"青", "あお", "青色", "水色"}, "green": {"緑", "みどり"},
		"brown": {"茶", "茶色"}, "red": {"赤", "あか", "赤色"}, "yellow": {"黄色", "黄"}, "purple": {"紫"},
		"silver": {"銀", "銀色"}, "gold": {"金色"}, "multi": {"マルチ"},
	}
	materialSynonyms = map[string][]string{
		"leather": {"革", "本革"}, "suede": {"スエード"}, "cotton": {"綿"}, "cashmere": {"カシミア"},
		"linen": {"麻"}, "corduroy": {"コール天"},
	}
	categorySynonyms = map[string][]string{
		"jacket": {"ジャケ"}, "down_jacket": {"ダウン"}, "mountain_parka": {"マンパ"},
		"tshirt": {"ティーシャツ", "tee"}, "hoodie": {"フーディー", "スウェットパーカー"},
		"pants": {"スラックス", "ズボン"}, "one_piece": {"ドレス"}, "leather_shoes": {"ローファー"},
	}
	genderWords = map[string][]string{
		"mens":   {"メンズ", "男性", "男性用", "mens", "men's", "men"},
		"womens": {"レディース", "レディス", "女性", "女性用", "womens", "women's", "ladies", "women"},
		"unisex": {"ユニセックス", "男女兼用", "unisex"},
	}
	// 言葉の間の「の」「っぽい」など、捨ててよい小さな言葉（カタカナにそろえたあとの形）
	fillerWords = []string{"ノ", "ナ", "ト", "ヤ", "ッポイ", "系", "色", "カラー", "クライ", "グライ", "前後", "クライノ"}

	heightPattern = regexp.MustCompile(`(\d+)\s*(cm|センチ)?`)
)

func newRuleSet(m NormalizeMasters) *ruleSet {
	rs := &ruleSet{}
	add := func(kind hintKind, code, word string) {
		w := toKatakana(KeywordKey(word))
		if w == "" {
			return
		}
		rs.entries = append(rs.entries, dictEntry{word: w, kind: kind, code: code, ascii: isASCII(w)})
	}
	for _, c := range m.Categories {
		add(hintCategory, c.Code, c.Code)
		for _, part := range strings.Split(c.NameJa, "・") { // 「ニット・セーター」→ ニット、セーター
			add(hintCategory, c.Code, part)
		}
		for _, s := range categorySynonyms[c.Code] {
			add(hintCategory, c.Code, s)
		}
	}
	for _, c := range m.Colors {
		add(hintColor, c.Code, c.Code)
		add(hintColor, c.Code, c.NameJa)
		for _, s := range colorSynonyms[c.Code] {
			add(hintColor, c.Code, s)
		}
	}
	for _, c := range m.Materials {
		if c.Code == "other" {
			continue
		}
		add(hintMaterial, c.Code, c.Code)
		add(hintMaterial, c.Code, c.NameJa)
		for _, s := range materialSynonyms[c.Code] {
			add(hintMaterial, c.Code, s)
		}
	}
	for code, words := range genderWords {
		for _, w := range words {
			add(hintGender, code, w)
		}
	}
	// 長い言葉から先に。同じ長さなら毎回同じ順になるように言葉の順
	sort.SliceStable(rs.entries, func(i, j int) bool {
		a, b := utf8.RuneCountInString(rs.entries[i].word), utf8.RuneCountInString(rs.entries[j].word)
		if a != b {
			return a > b
		}
		return rs.entries[i].word < rs.entries[j].word
	})
	return rs
}

// apply はキーワード（KeywordKey 済み）を辞書で読み取る。わからなかった言葉は unknown に入れる（残りのキーワードにもなる）。
func (rs *ruleSet) apply(key string) (item.Normalization, []string) {
	out := item.Normalization{ColorCodes: []string{}, MaterialCodes: []string{}, From: FromRule}
	text := toKatakana(key)

	// 身長：「170cm」「170センチ」「170」（3 桁で 100〜230 の数字。「27.0cm」のような靴のサイズは 3 桁ではないので当たらない）
	text = heightPattern.ReplaceAllStringFunc(text, func(m string) string {
		digits := heightPattern.FindStringSubmatch(m)[1]
		v, err := strconv.Atoi(digits)
		if err != nil || len(digits) != 3 || v < 100 || v > 230 || out.HeightCm != nil {
			return m
		}
		out.HeightCm = &v
		return " "
	})

	var unknown []string
	for _, token := range strings.Fields(text) {
		fragments := []string{token}
		for _, e := range rs.entries {
			var next []string
			for _, f := range fragments {
				if e.ascii {
					if f == e.word {
						addHint(&out, e)
						continue
					}
					next = append(next, f)
					continue
				}
				if !strings.Contains(f, e.word) {
					next = append(next, f)
					continue
				}
				addHint(&out, e)
				for _, rest := range strings.Split(f, e.word) {
					if rest != "" {
						next = append(next, rest)
					}
				}
			}
			fragments = next
		}
		for _, f := range fragments {
			if f = strings.TrimSpace(f); f != "" && !slices.Contains(fillerWords, f) {
				unknown = append(unknown, f)
			}
		}
	}
	out.RemainingKeyword = strings.Join(unknown, " ")
	return out, unknown
}
