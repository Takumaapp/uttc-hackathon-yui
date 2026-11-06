package ai

// 声で探す（POST /api/ai/voice-search）。
//
// 短い音声（日本語）を 1 回の Gemini の呼び出しで「文字起こし」と「絞り込み条件」に直す。
// 条件の言葉・コードは検索の正規化（normalize.go）と同じマスタを使う。
//
//   - 音声は保存しない（メモリの上だけ。DB にも Cloud Storage にも置かない）。ai_jobs にも書かない
//   - 需要の記録はここではしない。画面が返ってきた条件で、ふつうの検索（GET /api/items）を実行する。そこで入力した検索と
//     同じように search_events に 1 回だけ記録される（二重に記録しない）
//   - Gemini はリクエストの中で呼ぶ（Cloud Run は応答のあと CPU を止めるため）。15 秒で打ち切る
//   - 使いすぎ対策：1 人 1 分に 10 回まで（メモリの上で数える。インスタンスをまたがないので「目安」）

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"log/slog"
	"slices"
	"strconv"
	"strings"
	"sync"
	"time"
	"unicode/utf8"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

const (
	VoiceMaxAudioBytes = 2 << 20          // 音声の大きさの上限（15 秒ぶんなら十分）
	voiceMinAudioBytes = 600              // これより小さいのは無音・空のもの（Gemini を呼ばない）
	voiceTimeout       = 15 * time.Second // Gemini を待つ上限
	voiceRatePerMinute = 10               // 1 人 1 分あたりの回数
	maxVoiceKeyword    = 60
	maxVoicePrice      = 1_000_000
)

var (
	// ErrVoiceNotUnderstood は何も聞き取れなかった・条件が 1 つも読み取れなかったこと（→ 422）。
	ErrVoiceNotUnderstood = errors.New("voice not understood")
	// ErrVoiceRateLimited は 1 分の回数の上限を超えたこと（→ 429）。
	ErrVoiceRateLimited = errors.New("voice search rate limited")
	// ErrVoiceAudio は音声の形式がおかしい・空であること（→ 400）。
	ErrVoiceAudio = errors.New("invalid voice audio")
)

// VoiceFilters は画面の絞り込み（frontend の Filters）と同じ形。Keyword は検索窓の言葉（q）になる。
type VoiceFilters struct {
	Category     *string  `json:"category"`
	Colors       []string `json:"colors"`
	Materials    []string `json:"materials"`
	Gender       *string  `json:"gender"` // mens / womens
	Height       *int     `json:"height"`
	ConditionMin *int     `json:"conditionMin"`
	PriceMin     *int     `json:"priceMin"`
	PriceMax     *int     `json:"priceMax"`
	Keyword      string   `json:"keyword"`
}

// VoiceSearchResult は POST /api/ai/voice-search のレスポンス。
type VoiceSearchResult struct {
	Transcript string       `json:"transcript"`
	Filters    VoiceFilters `json:"filters"`
	Summary    string       `json:"summary"` // 「黒・ジャケット・170cm前後・1万円まで」
}

// VoiceMasterSource はマスタ（カテゴリ・色・素材）を読むもの（ai の Repository が満たす）。
type VoiceMasterSource interface {
	NormalizeMasters(ctx context.Context) (NormalizeMasters, error)
}

// VoiceSearcher は声の検索をする。
type VoiceSearcher struct {
	masters VoiceMasterSource
	gen     gemini.Generator // nil なら AI を使えない設定（→ 502）
	now     func() time.Time
	timeout time.Duration

	mu     sync.Mutex
	codes  *NormalizeMasters // 最初の 1 回だけ読む（マスタはマイグレーションでしか変わらない）
	recent map[string][]time.Time
}

func NewVoiceSearcher(masters VoiceMasterSource, gen gemini.Generator) *VoiceSearcher {
	return &VoiceSearcher{masters: masters, gen: gen, now: time.Now, timeout: voiceTimeout, recent: map[string][]time.Time{}}
}

// allowedVoiceMIME は受け付ける音声の形式（codecs などの付録は取ってから比べる）。
var allowedVoiceMIME = []string{"audio/webm", "audio/mp4", "audio/aac", "audio/mpeg", "audio/wav", "audio/x-wav", "audio/ogg", "audio/m4a", "audio/x-m4a"}

// NormalizeVoiceMIME は "audio/webm;codecs=opus" を "audio/webm" にし、受け付けない形式なら ok = false。
func NormalizeVoiceMIME(contentType string) (string, bool) {
	m, _, _ := strings.Cut(contentType, ";")
	m = strings.ToLower(strings.TrimSpace(m))
	if m == "video/webm" { // 一部のブラウザは音声だけでも video/webm と名乗る
		m = "audio/webm"
	}
	return m, slices.Contains(allowedVoiceMIME, m)
}

// allow は 1 分の回数の上限を確かめ、数える。
func (v *VoiceSearcher) allow(uid string) bool {
	v.mu.Lock()
	defer v.mu.Unlock()
	now := v.now()
	cut := now.Add(-time.Minute)
	keep := func(ts []time.Time) []time.Time {
		i := 0
		for i < len(ts) && !ts[i].After(cut) {
			i++
		}
		return ts[i:]
	}
	ts := keep(v.recent[uid])
	if len(ts) >= voiceRatePerMinute {
		v.recent[uid] = ts
		return false
	}
	v.recent[uid] = append(ts, now)
	if len(v.recent) > 1000 { // たまった古い人を掃除する
		for k, t := range v.recent {
			if t = keep(t); len(t) == 0 {
				delete(v.recent, k)
			} else {
				v.recent[k] = t
			}
		}
	}
	return true
}

func (v *VoiceSearcher) loadMasters(ctx context.Context) (NormalizeMasters, error) {
	v.mu.Lock()
	defer v.mu.Unlock()
	if v.codes != nil {
		return *v.codes, nil
	}
	m, err := v.masters.NormalizeMasters(ctx)
	if err != nil {
		return NormalizeMasters{}, fmt.Errorf("load masters: %w", err)
	}
	v.codes = &m
	return m, nil
}

// Search は音声を文字にして、絞り込み条件に直す。uid は回数の数え方に使うだけ（保存しない）。
func (v *VoiceSearcher) Search(ctx context.Context, uid, mime string, audio []byte) (VoiceSearchResult, error) {
	mt, ok := NormalizeVoiceMIME(mime)
	if !ok || len(audio) == 0 {
		return VoiceSearchResult{}, ErrVoiceAudio
	}
	if len(audio) < voiceMinAudioBytes {
		return VoiceSearchResult{}, ErrVoiceNotUnderstood
	}
	if v.gen == nil {
		return VoiceSearchResult{}, ErrUnavailable
	}
	if !v.allow(uid) {
		return VoiceSearchResult{}, ErrVoiceRateLimited
	}
	m, err := v.loadMasters(ctx)
	if err != nil {
		return VoiceSearchResult{}, err
	}

	callCtx, cancel := context.WithTimeout(ctx, v.timeout)
	defer cancel()
	res, err := v.gen.GenerateJSON(callCtx, gemini.Request{
		System:  voiceSystemPrompt(m),
		Prompt:  "この音声を聞いて、文字起こしと探している服・靴の条件を JSON で答えてください。",
		Images:  []gemini.Image{{MIMEType: mt, Data: audio}},
		Schema:  voiceSchema(m),
		Fast:    true,
		Timeout: v.timeout,
	})
	if err != nil {
		slog.WarnContext(ctx, "gemini voice search failed", "err", err)
		return VoiceSearchResult{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	out, err := parseVoice(res.JSON, m)
	if errors.Is(err, ErrVoiceNotUnderstood) {
		return VoiceSearchResult{}, err
	}
	if err != nil {
		slog.WarnContext(ctx, "parse voice search output", "err", err)
		return VoiceSearchResult{}, fmt.Errorf("%w: %v", ErrUnavailable, err)
	}
	return out, nil
}

func voiceSystemPrompt(m NormalizeMasters) string {
	var b strings.Builder
	b.WriteString("あなたはフリマアプリ（服と靴）の「声で探す」係です。日本語の短い音声を聞き取り、探している物の条件に直します。\n")
	b.WriteString("ルール：\n")
	b.WriteString("- transcript は聞こえた言葉をそのまま文字にする。周りの雑音・他の人の話し声・音楽は無視する。聞き取れない・無音・服や靴と関係のない話なら transcript を空文字にし、他の項目も空にする\n")
	b.WriteString("- categoryCode・colorCodes・materialCodes は、下の一覧のコードだけを使う。話されていない項目は null か空の配列にする。作り足さない\n")
	b.WriteString("- 一覧にない色は、いちばん近い色にまとめる（例：ボルドー→red、キャメル→brown、アイボリー→white）。服の種類はいちばん近い子カテゴリにする（例：ライダース→jacket）\n")
	b.WriteString("- genderTarget はメンズ・レディースがはっきり話されたときだけ（mens / womens）。男女兼用は空\n")
	b.WriteString("- heightCm は着る人の身長が話されたときだけ（例：170cmくらい→170）。靴のサイズは入れない\n")
	b.WriteString("- conditionMin は状態の希望があるときだけ：1=新品・未使用、2=未使用に近い、3=目立った傷や汚れなし（「きれいめ」「状態がいい」）、4=やや傷や汚れあり。話されていなければ null\n")
	b.WriteString("- priceMin・priceMax は円。「1万円まで」→ priceMax=10000、「5千円から1万円」→ 5000 と 10000、「3000円以上」→ priceMin=3000。話されていなければ null\n")
	b.WriteString("- keyword には、上の項目で表せなかった言葉（ブランド名・型番・雰囲気）を空白区切りで入れる。項目に直せた言葉は入れない\n")
	b.WriteString("\nカテゴリ（code: 名前）:\n")
	for _, c := range m.Categories {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	b.WriteString("\n色:\n")
	for _, c := range m.Colors {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	b.WriteString("\n素材:\n")
	for _, c := range m.Materials {
		fmt.Fprintf(&b, "- %s: %s\n", c.Code, c.NameJa)
	}
	return b.String()
}

func voiceSchema(m NormalizeMasters) map[string]any {
	return map[string]any{
		"type": "object",
		"properties": map[string]any{
			"transcript":    map[string]any{"type": "string"},
			"categoryCode":  map[string]any{"type": []string{"string", "null"}, "enum": append(codesOf(m.Categories), "")},
			"colorCodes":    map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": codesOf(m.Colors)}},
			"materialCodes": map[string]any{"type": "array", "items": map[string]any{"type": "string", "enum": codesOf(m.Materials)}},
			"genderTarget":  map[string]any{"type": []string{"string", "null"}, "enum": []string{"mens", "womens", "unisex", ""}},
			"heightCm":      map[string]any{"type": []string{"integer", "null"}},
			"conditionMin":  map[string]any{"type": []string{"integer", "null"}},
			"priceMin":      map[string]any{"type": []string{"integer", "null"}},
			"priceMax":      map[string]any{"type": []string{"integer", "null"}},
			"keyword":       map[string]any{"type": "string"},
		},
		"required": []string{"transcript", "categoryCode", "colorCodes", "materialCodes", "genderTarget", "heightCm", "conditionMin", "priceMin", "priceMax", "keyword"},
	}
}

// parseVoice は Gemini の答えを読み、マスタにないコード・ありえない値を捨てる。何も読み取れなければ ErrVoiceNotUnderstood。
func parseVoice(raw string, m NormalizeMasters) (VoiceSearchResult, error) {
	var got struct {
		Transcript    string   `json:"transcript"`
		CategoryCode  *string  `json:"categoryCode"`
		ColorCodes    []string `json:"colorCodes"`
		MaterialCodes []string `json:"materialCodes"`
		GenderTarget  *string  `json:"genderTarget"`
		HeightCm      *int     `json:"heightCm"`
		ConditionMin  *int     `json:"conditionMin"`
		PriceMin      *int     `json:"priceMin"`
		PriceMax      *int     `json:"priceMax"`
		Keyword       string   `json:"keyword"`
	}
	if err := json.Unmarshal([]byte(raw), &got); err != nil {
		return VoiceSearchResult{}, fmt.Errorf("parse gemini output: %w", err)
	}
	f := VoiceFilters{Colors: []string{}, Materials: []string{}}
	if got.CategoryCode != nil && slices.Contains(codesOf(m.Categories), *got.CategoryCode) {
		f.Category = got.CategoryCode
	}
	for _, c := range got.ColorCodes {
		if slices.Contains(codesOf(m.Colors), c) && !slices.Contains(f.Colors, c) {
			f.Colors = append(f.Colors, c)
		}
	}
	for _, c := range got.MaterialCodes {
		if slices.Contains(codesOf(m.Materials), c) && !slices.Contains(f.Materials, c) {
			f.Materials = append(f.Materials, c)
		}
	}
	if got.GenderTarget != nil && (*got.GenderTarget == "mens" || *got.GenderTarget == "womens") {
		f.Gender = got.GenderTarget
	}
	if got.HeightCm != nil && *got.HeightCm >= minFitHeight && *got.HeightCm <= maxFitHeight {
		f.Height = got.HeightCm
	}
	if got.ConditionMin != nil && *got.ConditionMin >= 1 && *got.ConditionMin <= 6 {
		f.ConditionMin = got.ConditionMin
	}
	lo, hi := got.PriceMin, got.PriceMax
	if lo != nil && (*lo <= 0 || *lo > maxVoicePrice) {
		lo = nil
	}
	if hi != nil && (*hi <= 0 || *hi > maxVoicePrice) {
		hi = nil
	}
	if lo != nil && hi != nil && *lo > *hi {
		lo, hi = hi, lo
	}
	f.PriceMin, f.PriceMax = lo, hi
	f.Keyword = strings.Join(strings.Fields(got.Keyword), " ")
	if utf8.RuneCountInString(f.Keyword) > maxVoiceKeyword {
		f.Keyword = string([]rune(f.Keyword)[:maxVoiceKeyword])
	}

	transcript := strings.TrimSpace(got.Transcript)
	if utf8.RuneCountInString(transcript) > maxTranscriptLength {
		transcript = string([]rune(transcript)[:maxTranscriptLength])
	}
	summary := voiceSummary(f, m)
	if transcript == "" || summary == "" {
		return VoiceSearchResult{}, ErrVoiceNotUnderstood
	}
	return VoiceSearchResult{Transcript: transcript, Filters: f, Summary: summary}, nil
}

// voiceSummary は「黒・ジャケット・170cm前後・1万円まで」のような、読み取った条件の短い言い方。何もなければ ""。
func voiceSummary(f VoiceFilters, m NormalizeMasters) string {
	name := func(list []item.CodeName, code string) string {
		for _, c := range list {
			if c.Code == code {
				return c.NameJa
			}
		}
		return code
	}
	var parts []string
	for _, c := range f.Colors {
		parts = append(parts, name(m.Colors, c))
	}
	for _, c := range f.Materials {
		parts = append(parts, name(m.Materials, c))
	}
	if f.Category != nil {
		parts = append(parts, name(m.Categories, *f.Category))
	}
	if f.Gender != nil {
		parts = append(parts, map[string]string{"mens": "メンズ", "womens": "レディース"}[*f.Gender])
	}
	if f.Height != nil {
		parts = append(parts, strconv.Itoa(*f.Height)+"cm前後")
	}
	if f.ConditionMin != nil {
		parts = append(parts, map[int]string{1: "新品・未使用", 2: "未使用に近い", 3: "状態よし", 4: "やや傷や汚れあり", 5: "傷や汚れあり", 6: "状態問わず"}[*f.ConditionMin])
	}
	switch {
	case f.PriceMin != nil && f.PriceMax != nil:
		parts = append(parts, yenWord(*f.PriceMin)+"〜"+yenWord(*f.PriceMax))
	case f.PriceMax != nil:
		parts = append(parts, yenWord(*f.PriceMax)+"まで")
	case f.PriceMin != nil:
		parts = append(parts, yenWord(*f.PriceMin)+"以上")
	}
	if f.Keyword != "" {
		parts = append(parts, f.Keyword)
	}
	return strings.Join(parts, "・")
}

// yenWord は 10000 → 「1万円」、4500 → 「4,500円」。
func yenWord(n int) string {
	if n >= 10000 && n%10000 == 0 {
		return strconv.Itoa(n/10000) + "万円"
	}
	s := strconv.Itoa(n)
	for i := len(s) - 3; i > 0; i -= 3 {
		s = s[:i] + "," + s[i:]
	}
	return s + "円"
}
