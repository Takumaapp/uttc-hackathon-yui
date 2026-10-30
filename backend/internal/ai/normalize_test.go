package ai

import (
	"context"
	"reflect"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/gemini"
)

// normalizeRepo は正規化用の偽物（ai_jobs の偽物に、キャッシュとマスタを足したもの）。
type normalizeRepo struct {
	*fakeRepository
	cache map[string]item.Normalization
	saved []string
}

func newNormalizeRepo() *normalizeRepo {
	return &normalizeRepo{fakeRepository: newFakeRepository(), cache: map[string]item.Normalization{}}
}

func (r *normalizeRepo) CachedNormalization(_ context.Context, key string) (item.Normalization, bool, error) {
	n, ok := r.cache[key]
	return n, ok, nil
}

func (r *normalizeRepo) SaveNormalization(_ context.Context, key string, n item.Normalization, _ uuid.UUID) error {
	r.cache[key] = n
	r.saved = append(r.saved, key)
	return nil
}

func (r *normalizeRepo) NormalizeMasters(context.Context) (NormalizeMasters, error) {
	return NormalizeMasters{
		Categories: []item.CodeName{
			{Code: "jacket", NameJa: "ジャケット"}, {Code: "down_jacket", NameJa: "ダウンジャケット"},
			{Code: "knit", NameJa: "ニット・セーター"}, {Code: "tshirt", NameJa: "Tシャツ・カットソー"},
			{Code: "shirt", NameJa: "シャツ・ブラウス"}, {Code: "sneakers", NameJa: "スニーカー"},
		},
		Colors: []item.CodeName{
			{Code: "black", NameJa: "ブラック"}, {Code: "white", NameJa: "ホワイト"}, {Code: "navy", NameJa: "ネイビー"},
			{Code: "red", NameJa: "レッド"}, {Code: "brown", NameJa: "ブラウン"},
		},
		Materials: []item.CodeName{
			{Code: "leather", NameJa: "レザー"}, {Code: "wool", NameJa: "ウール"}, {Code: "suede", NameJa: "スウェード"},
		},
	}, nil
}

func strp(s string) *string { return &s }
func intp(i int) *int       { return &i }

func TestKeywordKey(t *testing.T) {
	if got := KeywordKey("  ＢＬＡＣＫ　　ジャケット "); got != "black ジャケット" {
		t.Errorf("KeywordKey = %q", got)
	}
}

func TestNormalizeRulesOnly(t *testing.T) {
	tests := []struct {
		keyword string
		want    item.Normalization
	}{
		{"黒 ジャケット 170cm", item.Normalization{CategoryCode: strp("jacket"), ColorCodes: []string{"black"},
			MaterialCodes: []string{}, HeightCm: intp(170), From: FromRule}},
		{"くろのダウンジャケット メンズ", item.Normalization{CategoryCode: strp("down_jacket"), ColorCodes: []string{"black"},
			MaterialCodes: []string{}, GenderTarget: strp("mens"), From: FromRule}},
		{"白と紺の革スニーカー", item.Normalization{CategoryCode: strp("sneakers"), ColorCodes: []string{"white", "navy"},
			MaterialCodes: []string{"leather"}, From: FromRule}},
		{"Tシャツ", item.Normalization{CategoryCode: strp("tshirt"), ColorCodes: []string{}, MaterialCodes: []string{}, From: FromRule}},
	}
	for _, tt := range tests {
		t.Run(tt.keyword, func(t *testing.T) {
			gen := &fakeGenerator{err: errGemini}
			n := NewNormalizer(newNormalizeRepo(), gen)
			got, err := n.Normalize(context.Background(), ptrUUID(uuid.New()), tt.keyword)
			if err != nil {
				t.Fatal(err)
			}
			if !reflect.DeepEqual(got, tt.want) {
				t.Errorf("got  %+v\nwant %+v", got, tt.want)
			}
			if gen.got.Prompt != "" {
				t.Error("Gemini should not be called when the rules understand every word")
			}
		})
	}
}

func ptrUUID(u uuid.UUID) *uuid.UUID { return &u }

func TestNormalizeCallsGeminiOnceThenUsesCache(t *testing.T) {
	repo := newNormalizeRepo()
	gen := &fakeGenerator{json: `{"categoryCode":"knit","colorCodes":["red"],"materialCodes":[],"heightCm":null,"genderTarget":null,"remainingKeyword":""}`}
	n := NewNormalizer(repo, gen)
	user := ptrUUID(uuid.New())

	first, err := n.Normalize(context.Background(), user, "ボルドーのニット")
	if err != nil {
		t.Fatal(err)
	}
	if first.From != FromAI || first.CategoryCode == nil || *first.CategoryCode != "knit" || !reflect.DeepEqual(first.ColorCodes, []string{"red"}) {
		t.Fatalf("first = %+v", first)
	}
	if !gen.got.Fast {
		t.Error("normalization should ask Gemini to answer fast (minimal thinking)")
	}
	if len(repo.starts) != 1 || repo.starts[0].JobType != JobSearchNormalize || repo.finishes[0].Status != StatusSucceeded {
		t.Errorf("ai_jobs: starts %+v finishes %+v", repo.starts, repo.finishes)
	}

	// 前後の空白・全角半角が違っても、同じキーになるのでキャッシュが当たる
	gen.got = gemini.Request{}
	again, err := n.Normalize(context.Background(), user, "  ボルドーのニット ")
	if err != nil {
		t.Fatal(err)
	}
	if again.From != FromCache || gen.got.Prompt != "" {
		t.Errorf("second call should use the cache without Gemini: %+v", again)
	}
}

func TestNormalizeFallsBackToRulesWhenGeminiFails(t *testing.T) {
	repo := newNormalizeRepo()
	n := NewNormalizer(repo, &fakeGenerator{err: errGemini})

	got, err := n.Normalize(context.Background(), ptrUUID(uuid.New()), "黒 ライダース")
	if err != nil {
		t.Fatal(err)
	}
	// 「黒」は辞書でわかる。「ライダース」は残りのキーワード（部分一致）として使う
	if got.From != FromRule || !reflect.DeepEqual(got.ColorCodes, []string{"black"}) || got.RemainingKeyword != "ライダース" {
		t.Errorf("got %+v", got)
	}
	if len(repo.saved) != 0 {
		t.Error("a failed call must not be cached")
	}
	if len(repo.finishes) != 1 || repo.finishes[0].Status != StatusFailed {
		t.Errorf("failure should be logged to ai_jobs: %+v", repo.finishes)
	}
}

func TestNormalizeDoesNotCallGeminiForAnonymousOrRateLimited(t *testing.T) {
	gen := &fakeGenerator{json: `{}`}
	repo := newNormalizeRepo()
	n := NewNormalizer(repo, gen)
	if _, err := n.Normalize(context.Background(), nil, "ヴィンテージ"); err != nil {
		t.Fatal(err)
	}
	repo.recent = normalizeRatePerHour
	if _, err := n.Normalize(context.Background(), ptrUUID(uuid.New()), "ヴィンテージ"); err != nil {
		t.Fatal(err)
	}
	if gen.got.Prompt != "" {
		t.Error("Gemini should not be called for anonymous users or over the rate limit")
	}
}

func TestParseNormalizationDropsUnknownCodes(t *testing.T) {
	m, _ := newNormalizeRepo().NormalizeMasters(context.Background())
	got, err := parseNormalization(`{"categoryCode":"outerwear","colorCodes":["red","bordeaux","red"],"materialCodes":["leather"],
		"heightCm":999,"genderTarget":"kids","remainingKeyword":"  schott   ワンスター "}`, m)
	if err != nil {
		t.Fatal(err)
	}
	want := item.Normalization{ColorCodes: []string{"red"}, MaterialCodes: []string{"leather"}, RemainingKeyword: "schott ワンスター"}
	if !reflect.DeepEqual(got, want) {
		t.Errorf("got %+v\nwant %+v", got, want)
	}
}
