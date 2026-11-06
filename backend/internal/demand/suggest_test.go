package demand

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeSuggestSource は候補の材料の偽物。
type fakeSuggestSource struct {
	queries []SuggestQueryRow
	brands  []SuggestBrandRow
	cats    []SuggestCategoryRow
	calls   int
}

func (f *fakeSuggestSource) SuggestQueries(context.Context) ([]SuggestQueryRow, error) {
	f.calls++
	return f.queries, nil
}
func (f *fakeSuggestSource) SuggestBrands(context.Context) ([]SuggestBrandRow, error) {
	return f.brands, nil
}
func (f *fakeSuggestSource) SuggestCategories(context.Context) ([]SuggestCategoryRow, error) {
	return f.cats, nil
}

func suggestEnv() (*Usecase, *fakeSuggestSource) {
	navy := blackJacket(5)
	navy.Rank, navy.ColorCode, navy.ColorName, navy.HeightBucket = 2, ptr("navy"), ptr("ネイビー"), ptr(175)
	few := blackJacket(2) // 2 人：候補に出してはいけない
	few.Rank, few.CategoryCode, few.CategoryName = 3, "knit", "ニット・セーター"
	repo := &fakeRepository{
		latestAt: time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC), hasSnapshot: true,
		snapshot: []Genre{blackJacket(12), navy, few},
	}
	uc := NewUsecase(repo, nil)
	src := &fakeSuggestSource{
		queries: []SuggestQueryRow{{"古着 ワークジャケット", 4}, {"ユニクロ ダウン", 3}, {"秘密のワード", 2}},
		brands:  []SuggestBrandRow{{"ユニクロ", 9}, {"Nike", 3}},
		cats:    []SuggestCategoryRow{{"jacket", "ジャケット", 20}, {"knit", "ニット・セーター", 5}},
	}
	uc.UseSuggest(src)
	return uc, src
}

func texts(r SuggestResult) []string {
	var out []string
	for _, it := range r.Items {
		out = append(out, it.Text)
	}
	return out
}

func TestSuggest(t *testing.T) {
	tests := []struct {
		name  string
		q     string
		limit int
		want  []string
	}{
		{"alias 黒 finds ブラック genre", "黒 ジャケット", 8,
			[]string{"ブラック ジャケット メンズ 170cm前後"}},
		{"genres (12, 5 people) before query (4), category (no people) last", "ジャケット", 8,
			[]string{"ブラック ジャケット メンズ 170cm前後", "ネイビー ジャケット メンズ 175cm前後", "古着 ワークジャケット", "ジャケット"}},
		{"katakana / hiragana insensitive", "ゆにくろ", 8, []string{"ユニクロ ダウン", "ユニクロ"}},
		{"full-width and upper case", "ＮＩＫＥ", 8, []string{"Nike"}},
		{"all tokens must match (any order)", "ダウン ユニクロ", 8, []string{"ユニクロ ダウン"}},
		{"query seen by only 2 people never appears", "秘密", 8, nil},
		{"genre of only 2 people never appears", "ニット", 8, []string{"ニット・セーター"}},
		{"no match", "ぬぬぬ", 8, nil},
		{"empty q: trending = only items with 3+ people", "", 8,
			[]string{"ブラック ジャケット メンズ 170cm前後", "ネイビー ジャケット メンズ 175cm前後", "古着 ワークジャケット", "ユニクロ ダウン"}},
		{"limit", "", 2, []string{"ブラック ジャケット メンズ 170cm前後", "ネイビー ジャケット メンズ 175cm前後"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			uc, _ := suggestEnv()
			got, err := uc.Suggest(context.Background(), tt.q, tt.limit)
			if err != nil {
				t.Fatal(err)
			}
			if g := strings.Join(texts(got), "|"); g != strings.Join(tt.want, "|") {
				t.Errorf("got  %v\nwant %v", texts(got), tt.want)
			}
		})
	}
}

// 3 人未満の数字は、どの候補にも出さない（「少数」も出さない）。3 人以上だけ「N人」。
func TestSuggestPrivacyOfCounts(t *testing.T) {
	uc, _ := suggestEnv()
	got, err := uc.Suggest(context.Background(), "", 20)
	if err != nil {
		t.Fatal(err)
	}
	for _, it := range got.Items {
		if it.People == nil || *it.People < 3 || it.PeopleLabel == "" || it.PeopleLabel == "少数" {
			t.Errorf("%q: trending must carry a 3+ count, got people=%v label=%q", it.Text, it.People, it.PeopleLabel)
		}
	}
	got, _ = uc.Suggest(context.Background(), "ユニクロ", 20)
	for _, it := range got.Items {
		switch it.Kind {
		case "brand", "category":
			if it.People != nil || it.PeopleLabel != "" {
				t.Errorf("%q (%s) has no people count, got %v / %q", it.Text, it.Kind, it.People, it.PeopleLabel)
			}
		}
	}
	// 3 人ちょうどは出る
	if len(got.Items) == 0 || got.Items[0].Text != "ユニクロ ダウン" || got.Items[0].PeopleLabel != "3人" {
		t.Errorf("exactly 3 people should show: %+v", got.Items)
	}
}

// SQL 側で 3 人未満を落としていても、Go でも 2 人以下の検索ワードは捨てる。
func TestSuggestDropsSmallQueryEvenIfSourceLeaks(t *testing.T) {
	uc, src := suggestEnv()
	src.queries = append(src.queries, SuggestQueryRow{"漏れ", 1})
	if got, _ := uc.Suggest(context.Background(), "漏れ", 8); len(got.Items) != 0 {
		t.Errorf("a 1-person query leaked: %+v", got.Items)
	}
}

func TestSuggestAppliesFiltersAndCaches(t *testing.T) {
	uc, src := suggestEnv()
	now := time.Date(2026, 11, 5, 3, 0, 0, 0, time.UTC)
	uc.now = func() time.Time { return now }
	got, _ := uc.Suggest(context.Background(), "黒", 8)
	a := got.Items[0].Query
	if got.Items[0].Kind != "genre" || a.Category != "jacket" || len(a.Colors) != 1 || a.Colors[0] != "black" ||
		a.Gender != "mens" || a.Height == nil || *a.Height != 170 {
		t.Errorf("genre must carry its filters: %+v", got.Items[0])
	}
	_, _ = uc.Suggest(context.Background(), "ユニ", 8)
	if src.calls != 1 {
		t.Errorf("materials must be cached for 60s: %d reads", src.calls)
	}
	now = now.Add(61 * time.Second)
	_, _ = uc.Suggest(context.Background(), "ユニ", 8)
	if src.calls != 2 {
		t.Errorf("materials must be reloaded after 60s: %d reads", src.calls)
	}
}

func TestSuggestHandler(t *testing.T) {
	uc, _ := suggestEnv()
	h := NewHandler(uc)
	tests := []struct {
		name   string
		url    string
		status int
		n      int
	}{
		{"ok", "/api/search/suggest?q=ユニ", http.StatusOK, 2},
		{"empty q is trending", "/api/search/suggest", http.StatusOK, 4},
		{"limit", "/api/search/suggest?limit=1", http.StatusOK, 1},
		{"limit too big", "/api/search/suggest?limit=99", http.StatusBadRequest, 0},
		{"limit not a number", "/api/search/suggest?limit=x", http.StatusBadRequest, 0},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodGet, tt.url, nil) // ログインなし（ゲスト）でも呼べる
			rec := httptest.NewRecorder()
			h.Suggest(rec, req)
			if rec.Code != tt.status {
				t.Fatalf("status = %d, want %d: %s", rec.Code, tt.status, rec.Body)
			}
			if tt.status != http.StatusOK {
				return
			}
			var body struct {
				Items []map[string]any `json:"items"`
			}
			if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
				t.Fatal(err)
			}
			if len(body.Items) != tt.n {
				t.Errorf("items = %d, want %d: %s", len(body.Items), tt.n, rec.Body)
			}
		})
	}
}

func TestNormalizeSuggest(t *testing.T) {
	for in, want := range map[string]string{
		"  ＵＮＩＱＬＯ　ダウン ": "uniqlo だうん",
		"ブラック":          "ぶらっく",
		"Tシャツ":          "tしゃつ",
	} {
		if got := normalizeSuggest(in); got != want {
			t.Errorf("normalizeSuggest(%q) = %q, want %q", in, got, want)
		}
	}
}

// 本物の DB：3 人以上が入力した検索ワードだけが材料になる（2 人・同じ人の繰り返しは出ない）。
func TestSuggestQueriesOnDB(t *testing.T) {
	pool := openTestDB(t)
	ctx := context.Background()
	ids := seedUsers(t, pool, 3)
	repo := NewRepository(pool)
	tag := uuid.NewString()[:8]
	three, two := "zzsuggest3 "+tag, "zzsuggest2 "+tag
	cat := "jacket"
	insert := func(uid uuid.UUID, kw string) {
		t.Helper()
		if err := repo.InsertEvent(ctx, EventRow{UserID: uid, EventType: EventFilteredSearch, CategoryCode: &cat,
			ColorCodes: []string{}, MaterialCodes: []string{}, RawKeyword: &kw}); err != nil {
			t.Fatal(err)
		}
	}
	for _, id := range ids {
		insert(id, three)
	}
	insert(ids[0], strings.ToUpper(two)) // 2 人（大文字小文字は同じワード。同じ人の繰り返しも 1 人）
	insert(ids[0], two)
	insert(ids[1], two)

	rows, err := repo.SuggestQueries(ctx)
	if err != nil {
		t.Fatal(err)
	}
	var got3 int
	for _, r := range rows {
		if strings.Contains(r.Keyword, "zzsuggest2") {
			t.Errorf("a 2-person keyword leaked: %+v", r)
		}
		if strings.EqualFold(r.Keyword, three) {
			got3 = r.People
		}
	}
	if got3 != 3 {
		t.Errorf("3-person keyword people = %d, want 3", got3)
	}
	if _, err := repo.SuggestBrands(ctx); err != nil {
		t.Error(err)
	}
	if cats, err := repo.SuggestCategories(ctx); err != nil || len(cats) == 0 {
		t.Errorf("categories: %v %v", cats, err)
	}
}
