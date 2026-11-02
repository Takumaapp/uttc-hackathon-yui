package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// priceAnswer は text の答えに、根拠のページ（title・url）を 1 つ付けた SearchResult。withSource が false なら根拠なし。
func priceAnswer(text string, withSource bool) gemini.SearchResult {
	res := gemini.SearchResult{Text: text, InputTokens: 10, OutputTokens: 5, Queries: []string{"ユニクロ ウルトラライトダウン 価格 公式"}}
	if withSource {
		res.Sources = []gemini.SearchSource{{Title: "uniqlo.com", Domain: "uniqlo.com", URL: "https://vertexaisearch.cloud.google.com/grounding-api-redirect/X"}}
		res.Supports = []gemini.SearchSupport{{Start: 0, End: len(text), SourceIndexes: []int{0}}}
	}
	return res
}

func TestParseReferencePrice(t *testing.T) {
	cases := []struct {
		name string
		res  gemini.SearchResult
		want int // 0 = nil
	}{
		{"ふつう", priceAnswer("価格：12000\n", true), 12000},
		{"カンマ・円・全角コロン", priceAnswer("価格：12,000円", true), 12000},
		{"半角コロンと円記号", priceAnswer("価格: ¥5,990", true), 5990},
		{"NONE", priceAnswer("NONE", true), 0},
		{"範囲は捨てる", priceAnswer("価格：12000〜15000円", true), 0},
		{"文章は捨てる", priceAnswer("だいたい 12000 円です", true), 0},
		{"外貨は捨てる", priceAnswer("価格：$120", true), 0},
		{"小数は捨てる", priceAnswer("価格：12000.5", true), 0},
		{"0 は捨てる", priceAnswer("価格：0", true), 0},
		{"安すぎる（499）は捨てる", priceAnswer("価格：499", true), 0},
		{"500 は通す", priceAnswer("価格：500", true), 500},
		{"高すぎる（2,000,001）は捨てる", priceAnswer("価格：2000001", true), 0},
		{"2,000,000 は通す", priceAnswer("価格：2000000", true), 2000000},
		{"桁あふれは捨てる", priceAnswer("価格：99999999999999999999", true), 0},
		{"検索を使っていない答えは捨てる", gemini.SearchResult{Text: "価格：12000"}, 0},
		{"根拠のページが返らなくても、検索を使っていれば価格は読む", priceAnswer("価格：12000", false), 12000},
		{"空", priceAnswer("", true), 0},
		{"前に空行があっても読む", priceAnswer("\n\n価格：3000", true), 3000},
		{"最初の行が価格でなければ捨てる（あとの行は見ない）", priceAnswer("参考になります\n価格：3000", true), 0},
	}
	for _, c := range cases {
		t.Run(c.name, func(t *testing.T) {
			got := ParseReferencePrice(c.res)
			if c.want == 0 {
				if got.Price != nil {
					t.Fatalf("want nil, got %d", *got.Price)
				}
				return
			}
			if got.Price == nil || *got.Price != c.want {
				t.Fatalf("got %v, want %d", got.Price, c.want)
			}
		})
	}
}

func TestParseReferencePriceSource(t *testing.T) {
	res := priceAnswer("価格：12000", true)
	got := ParseReferencePrice(res)
	if got.SourceTitle != "uniqlo.com" || !strings.HasPrefix(got.SourceURL, "https://") {
		t.Fatalf("source = %q %q", got.SourceTitle, got.SourceURL)
	}
	// 対応づけ（supports）がなくても、最初の根拠を出典にする
	res.Supports = nil
	if got := ParseReferencePrice(res); got.Price == nil || got.SourceTitle != "uniqlo.com" {
		t.Fatalf("fallback source: %+v", got)
	}
	// https でない URL は出典にしない（価格だけ残る）
	res.Sources[0].URL = "http://example.com"
	if got := ParseReferencePrice(res); got.Price == nil || got.SourceURL != "" || got.SourceTitle != "" {
		t.Fatalf("non-https source must not be used: %+v", got)
	}
}

func newReferenceEnv(res gemini.SearchResult) (*ReferencePriceFinder, *fakeOfficialRepo, *fakeSearcher, uuid.UUID) {
	repo := &fakeOfficialRepo{fakeRepository: newFakeRepository()}
	s := &fakeSearcher{res: res}
	alice := uuid.New()
	f := NewReferencePriceFinder(repo, fakeUsers{"uid-alice": alice}, &fakeCatalog{}, s)
	f.now = func() time.Time { return time.Date(2026, 11, 2, 1, 0, 0, 0, time.UTC) }
	return f, repo, s, alice
}

func TestReferencePriceFindReturnsAndRecords(t *testing.T) {
	f, repo, s, alice := newReferenceEnv(priceAnswer("価格：12000", true))
	res, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "ユニクロ", Title: "ウルトラライトダウン"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ReferencePrice == nil || *res.ReferencePrice != 12000 || res.SourceTitle == nil || *res.SourceTitle != "uniqlo.com" || res.SourceURL == nil {
		t.Fatalf("res = %+v", res)
	}
	if !strings.Contains(s.got.Prompt, "ユニクロ") || !strings.Contains(s.got.Prompt, "ウルトラライトダウン") {
		t.Fatalf("prompt = %q", s.got.Prompt)
	}
	// 記録から、item が出品の保存で読める（本人だけ）
	ref, ok, err := referencePriceFor(context.Background(), repo, alice, res.JobID)
	if err != nil || !ok || ref.Price != 12000 || ref.SourceTitle != "uniqlo.com" {
		t.Fatalf("ref = %+v ok=%v err=%v", ref, ok, err)
	}
	if _, ok, _ := referencePriceFor(context.Background(), repo, uuid.New(), res.JobID); ok {
		t.Fatal("other user must not read the job")
	}
}

func TestReferencePriceFindNullWhenUnsure(t *testing.T) {
	f, repo, _, alice := newReferenceEnv(priceAnswer("NONE", true))
	res, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "謎のブランド"})
	if err != nil {
		t.Fatal(err)
	}
	if res.ReferencePrice != nil || res.SourceTitle != nil || res.SourceURL != nil {
		t.Fatalf("res = %+v", res)
	}
	if _, ok, _ := referencePriceFor(context.Background(), repo, alice, res.JobID); ok {
		t.Fatal("a null answer must not be usable as a reference price")
	}
}

func TestReferencePriceFindFailureIsUnavailable(t *testing.T) {
	f, repo, s, _ := newReferenceEnv(gemini.SearchResult{})
	s.err = errors.New("boom")
	_, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "ナイキ"})
	if !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
	if len(repo.finishes) != 1 || repo.finishes[0].Status != StatusFailed {
		t.Fatalf("finishes = %+v", repo.finishes)
	}
}

func TestReferencePriceFindValidationAndLimits(t *testing.T) {
	f, repo, s, _ := newReferenceEnv(priceAnswer("価格：12000", true))
	var verr *ValidationError
	if _, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{}); !errors.As(err, &verr) || verr.Fields["title"] != "required" {
		t.Fatalf("err = %v", err)
	}
	if _, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "A", CategoryCode: "nope"}); !errors.As(err, &verr) {
		t.Fatalf("err = %v", err)
	}
	if _, err := f.Find(context.Background(), "uid-nobody", ReferencePriceInput{Brand: "A"}); !errors.Is(err, ErrNotRegistered) {
		t.Fatalf("err = %v", err)
	}
	repo.recent = referencePricePerUserHour
	if _, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "A"}); !errors.Is(err, ErrOfficialInfoUserLimit) {
		t.Fatalf("err = %v", err)
	}
	repo.recent, repo.today = 0, referencePricePerDay
	if _, err := f.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "A"}); !errors.Is(err, ErrOfficialInfoDailyLimit) {
		t.Fatalf("err = %v", err)
	}
	if s.calls != 0 {
		t.Fatalf("Gemini must not be called when rejected, calls = %d", s.calls)
	}
	// Gemini なしの設定
	f2 := NewReferencePriceFinder(repo, fakeUsers{"uid-alice": uuid.New()}, &fakeCatalog{}, nil)
	repo.today = 0
	if _, err := f2.Find(context.Background(), "uid-alice", ReferencePriceInput{Brand: "A"}); !errors.Is(err, ErrUnavailable) {
		t.Fatalf("err = %v", err)
	}
}
