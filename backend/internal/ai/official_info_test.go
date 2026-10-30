package ai

import (
	"context"
	"encoding/json"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// fakeOfficialRepo は ai_jobs の偽物に「全員の回数」を足したもの。
type fakeOfficialRepo struct {
	*fakeRepository
	today      int       // CountJobsByTypeSince が返す数
	todaySince time.Time // 最後に聞かれた「いつから」
}

func (f *fakeOfficialRepo) CountJobsByTypeSince(_ context.Context, _ string, since time.Time) (int, error) {
	f.todaySince = since
	return f.today, nil
}

// fakeSearcher は Google 検索つきの Gemini の偽物。
type fakeSearcher struct {
	res   gemini.SearchResult
	err   error
	got   gemini.SearchRequest
	calls int
}

func (s *fakeSearcher) Model() string { return "fake-flash" }

func (s *fakeSearcher) SearchWeb(_ context.Context, req gemini.SearchRequest) (gemini.SearchResult, error) {
	s.calls++
	s.got = req
	return s.res, s.err
}

// groundedAnswer は lines を 1 行ずつ並べた答えを作る。grounded[i] が true の行には、根拠（ページ i）を付ける。
func groundedAnswer(lines []string, grounded []bool) gemini.SearchResult {
	res := gemini.SearchResult{
		SuggestionsHTML: `<div class="container">検索候補</div>`,
		Queries:         []string{"THE NORTH FACE NP62236 素材"},
		InputTokens:     100, OutputTokens: 50,
	}
	pos := 0
	for i, l := range lines {
		res.Sources = append(res.Sources, gemini.SearchSource{Title: "example.com", Domain: "example.com",
			URL: "https://vertexaisearch.cloud.google.com/grounding-api-redirect/" + string(rune('A'+i))})
		if i < len(grounded) && grounded[i] {
			// 実際の Gemini のように、行の一部（値のあたり）だけを指す
			start := pos + strings.Index(l, `"value"`)
			res.Supports = append(res.Supports, gemini.SearchSupport{Start: start, End: pos + len(l), SourceIndexes: []int{i}})
		}
		res.Text += l + "\n"
		pos += len(l) + 1
	}
	return res
}

func newOfficialEnv() (*OfficialInfoFinder, *fakeOfficialRepo, *fakeSearcher, uuid.UUID) {
	repo := &fakeOfficialRepo{fakeRepository: newFakeRepository()}
	s := &fakeSearcher{res: groundedAnswer([]string{
		`{"label":"素材","value":"表地：ナイロン100%"}`,
		`{"label":"定価","value":"41,800円（税込）"}`,
	}, []bool{true, true})}
	alice := uuid.New()
	f := NewOfficialInfoFinder(repo, fakeUsers{"uid-alice": alice}, &fakeCatalog{}, s)
	f.now = func() time.Time { return time.Date(2026, 10, 30, 1, 0, 0, 0, time.UTC) } // 日本時間 10 時
	return f, repo, s, alice
}

func TestOfficialInfoReturnsGroundedFacts(t *testing.T) {
	f, repo, s, alice := newOfficialEnv()
	res, err := f.Find(context.Background(), "uid-alice",
		OfficialInfoInput{Brand: " THE NORTH FACE ", Title: "マウンテンライトジャケット", CategoryCode: "jacket", ModelNumber: "NP62236"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Facts) != 2 || res.Facts[0].Label != "素材" || res.Facts[1].Value != "41,800円（税込）" {
		t.Fatalf("facts = %+v", res.Facts)
	}
	// 出典の URL は根拠の情報から（Gemini の文章からではない）
	if res.Facts[0].SourceURL != s.res.Sources[0].URL || res.Facts[0].SourceTitle != "example.com" {
		t.Errorf("source = %+v", res.Facts[0])
	}
	if res.SearchSuggestions == nil || res.SearchSuggestions.RenderedContent != s.res.SuggestionsHTML ||
		len(res.SearchSuggestions.WebSearchQueries) != 1 {
		t.Errorf("suggestions = %+v", res.SearchSuggestions)
	}
	// 指示に入力が入っている（ブランドは前後の空白を取る）・カテゴリは日本語名
	if !strings.Contains(s.got.Prompt, "ブランド：THE NORTH FACE\n") || !strings.Contains(s.got.Prompt, "NP62236") ||
		!strings.Contains(s.got.Prompt, "ジャケット（アウター）") {
		t.Errorf("prompt = %q", s.got.Prompt)
	}
	// ai_jobs に official_info として記録し、成功で終える
	if len(repo.starts) != 1 || repo.starts[0].JobType != JobOfficialInfo || repo.starts[0].UserID != alice {
		t.Fatalf("starts = %+v", repo.starts)
	}
	fin := repo.finishes[0]
	if fin.Status != StatusSucceeded || fin.InputTokens == nil || *fin.InputTokens != 100 || res.JobID != fin.ID {
		t.Errorf("finish = %+v", fin)
	}
	var out map[string]any
	if err := json.Unmarshal(fin.Output, &out); err != nil || out["raw"] == nil || out["dropped"].(float64) != 0 {
		t.Errorf("output = %s", fin.Output)
	}
}

func TestOfficialInfoDropsFactsWithoutSource(t *testing.T) {
	f, repo, s, _ := newOfficialEnv()
	s.res = groundedAnswer([]string{
		`{"label":"素材","value":"表地：ナイロン100%"}`, // 根拠あり
		`{"label":"定価","value":"41,800円（税込）"}`, // 根拠なし → 捨てる
		`{"label":"原産国","value":"ベトナム"}`,       // 根拠あり
	}, []bool{true, false, true})
	res, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "THE NORTH FACE"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Facts) != 2 || res.Facts[0].Label != "素材" || res.Facts[1].Label != "原産国" {
		t.Fatalf("facts = %+v", res.Facts)
	}
	if res.Facts[1].SourceURL != s.res.Sources[2].URL {
		t.Errorf("原産国 should cite source 2: %+v", res.Facts[1])
	}
	var out map[string]any
	_ = json.Unmarshal(repo.finishes[0].Output, &out)
	if out["dropped"].(float64) != 1 {
		t.Errorf("dropped = %v", out["dropped"])
	}
}

func TestOfficialInfoNoGroundingMeansNoFacts(t *testing.T) {
	f, _, s, _ := newOfficialEnv()
	// 検索しないで答えた（根拠の情報がまったくない）→ どの行も出さない
	s.res = gemini.SearchResult{Text: `{"label":"素材","value":"ナイロン100%"}` + "\n"}
	res, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "X"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Facts) != 0 || res.Facts == nil || res.SearchSuggestions != nil {
		t.Errorf("got %+v", res)
	}
}

func TestOfficialInfoNoneAnswer(t *testing.T) {
	f, _, s, _ := newOfficialEnv()
	s.res = gemini.SearchResult{Text: "NONE", SuggestionsHTML: "<div>候補</div>", Queries: []string{"q"}}
	res, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "無名のブランド"})
	if err != nil {
		t.Fatal(err)
	}
	if len(res.Facts) != 0 || res.SearchSuggestions == nil {
		t.Errorf("got %+v", res)
	}
}

func TestOfficialInfoValidation(t *testing.T) {
	cases := []struct {
		name  string
		in    OfficialInfoInput
		field string
		want  string
	}{
		{"brand empty", OfficialInfoInput{Brand: ""}, "brand", "required"},
		{"brand blank", OfficialInfoInput{Brand: " \n\t "}, "brand", "required"},
		{"brand too long", OfficialInfoInput{Brand: strings.Repeat("あ", 51)}, "brand", "too_long"},
		{"title too long", OfficialInfoInput{Brand: "A", Title: strings.Repeat("あ", 41)}, "title", "too_long"},
		{"model too long", OfficialInfoInput{Brand: "A", ModelNumber: strings.Repeat("a", 51)}, "modelNumber", "too_long"},
		{"unknown category", OfficialInfoInput{Brand: "A", CategoryCode: "outerwear"}, "categoryCode", "invalid"}, // 親は選べない
	}
	for _, c := range cases {
		f, repo, s, _ := newOfficialEnv()
		_, err := f.Find(context.Background(), "uid-alice", c.in)
		var verr *ValidationError
		if !errors.As(err, &verr) || verr.Fields[c.field] != c.want {
			t.Errorf("%s: err = %v", c.name, err)
		}
		if s.calls != 0 || len(repo.starts) != 0 {
			t.Errorf("%s: must not call Gemini nor log a job", c.name)
		}
	}
}

func TestOfficialInfoLimits(t *testing.T) {
	// 1 人 1 時間 10 回まで
	f, repo, s, _ := newOfficialEnv()
	repo.recent = officialInfoPerUserHour
	if _, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "A"}); !errors.Is(err, ErrOfficialInfoUserLimit) {
		t.Errorf("per-user: err = %v", err)
	}
	if s.calls != 0 || len(repo.starts) != 0 {
		t.Error("per-user: must not call Gemini")
	}

	// 全員で 1 日 40 回まで。「1 日」は日本時間の 0 時から
	f, repo, s, _ = newOfficialEnv()
	repo.recent = officialInfoPerUserHour - 1
	repo.today = officialInfoPerDay
	if _, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "A"}); !errors.Is(err, ErrOfficialInfoDailyLimit) {
		t.Errorf("daily: err = %v", err)
	}
	if s.calls != 0 {
		t.Error("daily: must not call Gemini")
	}
	if want := time.Date(2026, 10, 29, 15, 0, 0, 0, time.UTC); !repo.todaySince.Equal(want) {
		t.Errorf("since = %v, want %v (日本時間の 0 時)", repo.todaySince, want)
	}

	// ちょうど 1 回分残っていれば呼べる
	f, repo, s, _ = newOfficialEnv()
	repo.today = officialInfoPerDay - 1
	if _, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "A"}); err != nil || s.calls != 1 {
		t.Errorf("last one: err = %v, calls = %d", err, s.calls)
	}
}

func TestOfficialInfoErrors(t *testing.T) {
	f, _, _, _ := newOfficialEnv()
	if _, err := f.Find(context.Background(), "uid-nobody", OfficialInfoInput{Brand: "A"}); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("not registered: %v", err)
	}

	f, repo, s, _ := newOfficialEnv()
	s.err = errors.New("503")
	if _, err := f.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "A"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("gemini error: %v", err)
	}
	if len(repo.finishes) != 1 || repo.finishes[0].Status != StatusFailed {
		t.Errorf("failed job must be logged: %+v", repo.finishes)
	}

	// AI なしの設定（GOOGLE_CLOUD_PROJECT がない）
	repo2 := &fakeOfficialRepo{fakeRepository: newFakeRepository()}
	f2 := NewOfficialInfoFinder(repo2, fakeUsers{"uid-alice": uuid.New()}, &fakeCatalog{}, nil)
	if _, err := f2.Find(context.Background(), "uid-alice", OfficialInfoInput{Brand: "A"}); !errors.Is(err, ErrUnavailable) {
		t.Errorf("no gemini: %v", err)
	}
}

func TestGroundedFactsStrictParsingAndCaps(t *testing.T) {
	lines := []string{
		"```json", // コードブロックの記号 → 捨てる
		`{"label":"素材","value":"ナイロン100%"}`,
		`- {"label":"定価","value":"1円"}`,                             // 前に記号 → 捨てる
		`{"label":"素材","value":"ナイロン100%"}`,                         // 重複 → 捨てる
		`{"label":"着心地","value":"とても良い"}`,                           // 決めた項目以外 → 捨てる
		`{"label":"定価","value":"1円","url":"https://evil.example"}`,  // 知らない項目つき → 捨てる
		`{"label":"定価","value":"2円"} おまけ`,                           // 後ろに文字 → 捨てる
		`{"label":"重さ","value":"不明"}`,                               // 不明 → 捨てる
		`{"label":"発売日","value":"2022年秋冬"}`,                         // 別名 → 発売時期・シーズン
		`{"label":"型番","value":"` + strings.Repeat("あ", 200) + `"}`, // 長すぎ → 切る
	}
	grounded := make([]bool, len(lines))
	for i := range grounded {
		grounded[i] = true
	}
	facts, dropped := groundedFacts(groundedAnswer(lines, grounded))
	if len(facts) != 3 || dropped != 7 {
		t.Fatalf("facts = %+v, dropped = %d", facts, dropped)
	}
	// 決めた項目の順（型番 → 素材 → 発売時期・シーズン）
	if facts[0].Label != "型番" || facts[1].Label != "素材" || facts[2].Label != "発売時期・シーズン" {
		t.Errorf("order = %+v", facts)
	}
	if n := len([]rune(facts[0].Value)); n != maxFactValueLength || !strings.HasSuffix(facts[0].Value, "…") {
		t.Errorf("long value = %d runes", n)
	}

	// 9 行以上あっても 8 つまで
	var many []string
	var g []bool
	for i := 0; i < 12; i++ {
		many = append(many, `{"label":"機能・特徴","value":"特徴`+string(rune('A'+i))+`"}`)
		g = append(g, true)
	}
	facts, _ = groundedFacts(groundedAnswer(many, g))
	if len(facts) != maxOfficialFacts {
		t.Errorf("cap: %d facts", len(facts))
	}
}

func TestGroundedFactsNeedsSupportOnValue(t *testing.T) {
	// 根拠が行の「label」の部分にしか重なっていなければ、値の根拠とはみなさない
	line := `{"label":"素材","value":"ナイロン100%"}`
	res := gemini.SearchResult{
		Text:     line + "\n",
		Sources:  []gemini.SearchSource{{Title: "a", URL: "https://example.com/a"}},
		Supports: []gemini.SearchSupport{{Start: 0, End: strings.Index(line, `"value"`), SourceIndexes: []int{0}}},
	}
	if facts, _ := groundedFacts(res); len(facts) != 0 {
		t.Errorf("label-only support must not count: %+v", facts)
	}
	// http（https ではない）の出典は使わない
	res.Supports[0].End = len(line)
	res.Sources[0].URL = "http://example.com/a"
	if facts, _ := groundedFacts(res); len(facts) != 0 {
		t.Errorf("non-https source must not count: %+v", facts)
	}
}
