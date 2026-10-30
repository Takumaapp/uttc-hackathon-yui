package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// 2026-10-30（金）12:00 日本時間
var priceNow = time.Date(2026, 10, 30, 3, 0, 0, 0, time.UTC)

func baseFacts(days int) PriceFacts {
	return PriceFacts{
		ItemID: uuid.New(), SellerID: uuid.New(), Status: "listed", Title: "黒のジャケット", Price: 9800,
		Genre: "ブラック・ジャケット", ListedAt: priceNow.Add(-time.Duration(days) * 24 * time.Hour),
	}
}

func TestDecidePriceThinDataKeeps(t *testing.T) {
	f := baseFacts(1)
	f.Views = 2
	d := decidePrice(f, priceNow)
	if d.Action != ActionKeep || d.Suggested != 9800 || d.Why != "thin" || d.Confidence != ConfidenceLow || d.Timing != nil {
		t.Errorf("thin: %+v", d)
	}
}

func TestDecidePriceLowerToBudget(t *testing.T) {
	f := baseFacts(12)
	f.Views, f.Likes, f.Saves = 30, 1, 0 // 見られているのに欲しい人が少ない
	f.PeopleNow, f.PeoplePrev = 6, 8
	f.BudgetPeople, f.BudgetMedian = 5, 8800
	d := decidePrice(f, priceNow)
	if d.Action != ActionLower || d.Suggested != 8800 || d.Why != "low_interest" || d.Timing == nil {
		t.Fatalf("lower: %+v", d)
	}
	// 根拠に予算の中心が入る
	found := false
	for _, r := range d.Reasons {
		if r.Key == "budget" && r.Value == "¥8,800" {
			found = true
		}
	}
	if !found {
		t.Errorf("reasons: %+v", d.Reasons)
	}
}

func TestDecidePriceLowerIsCappedAndRespectsNegotiationMin(t *testing.T) {
	f := baseFacts(20)
	f.Views, f.Likes = 40, 4 // いいねはあるのに売れない
	f.BudgetPeople, f.BudgetMedian = 4, 3000
	d := decidePrice(f, priceNow)
	// 予算の中心は ¥3,000 だが、一度に下げるのは 15% まで → 8,330 → 切り上げて 8,400
	if d.Action != ActionLower || d.Suggested != 8400 || d.Why != "watched_not_bought" {
		t.Fatalf("capped: %+v", d)
	}
	m := 9000
	f.NegotiationMin = &m
	if d := decidePrice(f, priceNow); d.Suggested != 9000 {
		t.Errorf("negotiation min: %+v", d)
	}
}

func TestDecidePriceRaiseWhenDemandRises(t *testing.T) {
	f := baseFacts(3)
	f.Views, f.Likes = 12, 2
	f.PeopleNow, f.PeoplePrev = 12, 5
	f.BudgetPeople, f.BudgetMedian = 6, 20000 // 予算の中心がずっと高くても +30% まで
	d := decidePrice(f, priceNow)
	if d.Action != ActionRaise || d.Suggested != 12700 || d.Why != "rising" || d.Timing == nil {
		t.Fatalf("raise: %+v", d)
	}
	// 予算の中心がいまの価格より低ければ上げない
	f.BudgetMedian = 8000
	if d := decidePrice(f, priceNow); d.Action == ActionRaise {
		t.Errorf("raise despite low budget: %+v", d)
	}
}

func TestDecidePriceAlreadyCheapKeeps(t *testing.T) {
	f := baseFacts(15)
	f.Views = 25
	f.Competitors, f.CompetitorMedian = 5, 12000
	d := decidePrice(f, priceNow)
	if d.Action != ActionKeep || d.Why != "already_cheap" {
		t.Errorf("cheap: %+v", d)
	}
}

func TestClampPrice(t *testing.T) {
	f := baseFacts(10)
	if p, ok := clampPrice(f, 1000); !ok || p != 6900 { // -30% = 6,860 → 切り上げ 6,900
		t.Errorf("floor: %d %v", p, ok)
	}
	if p, ok := clampPrice(f, 99999); !ok || p != 12700 { // +30% = 12,740 → 切り捨て 12,700
		t.Errorf("ceil: %d %v", p, ok)
	}
	if _, ok := clampPrice(f, 9700); ok { // 100 円・1% の変更は小さすぎる
		t.Error("tiny change should be rejected")
	}
	f.Price = 400
	if p, _ := clampPrice(f, 250); p != 300 {
		t.Errorf("min price: %d", p)
	}
}

func TestNextPeak(t *testing.T) {
	// データが少ない → 金曜の夜。いまは金曜の昼なので「今日の夜」
	if got := nextPeak(nil, priceNow); got != "今日の夜（21時ごろ）" {
		t.Errorf("default: %q", got)
	}
	// 日曜の昼がいちばん多い
	times := []ViewTime{{Dow: 7, Hour: 13, N: 15}, {Dow: 2, Hour: 21, N: 6}}
	if got := nextPeak(times, priceNow); got != "今週の日曜の昼（12時ごろ）" {
		t.Errorf("peak: %q", got)
	}
	times = []ViewTime{{Dow: 2, Hour: 21, N: 25}}
	if got := nextPeak(times, priceNow); got != "来週の火曜の夜（21時ごろ）" {
		t.Errorf("next week: %q", got)
	}
}

func TestUnknownNumber(t *testing.T) {
	facts := `{"currentPrice":"¥9,800","suggestedPrice":"¥8,800","facts":[{"label":"この1週間で探している人","value":"12人"}]}`
	if n := unknownNumber("¥8,800 にすると、この1週間の12人に届きやすくなります。", facts); n != "" {
		t.Errorf("known numbers flagged: %q", n)
	}
	if n := unknownNumber("¥7,500 にしましょう", facts); n == "" {
		t.Error("invented number not flagged")
	}
	if n := unknownNumber("１５人が探しています", facts); n == "" {
		t.Error("full-width invented number not flagged")
	}
}

// ---- PriceAdvisor（Gemini の説明文・キャッシュ・失敗時の決まった文） ----

type fakePriceRepo struct {
	*fakeRepository
	facts  PriceFacts
	cached map[string][]byte
}

func (f *fakePriceRepo) PriceFacts(_ context.Context, id uuid.UUID) (PriceFacts, bool, error) {
	if id != f.facts.ItemID {
		return PriceFacts{}, false, nil
	}
	return f.facts, true, nil
}

func (f *fakePriceRepo) CachedJobOutput(_ context.Context, _, key string, _ time.Time) ([]byte, bool, error) {
	b, ok := f.cached[key]
	return b, ok, nil
}

func newPriceEnv(gen *fakeGenerator) (*PriceAdvisor, *fakePriceRepo, uuid.UUID) {
	seller := uuid.New()
	f := baseFacts(12)
	f.SellerID = seller
	f.Views, f.Likes = 30, 1
	f.BudgetPeople, f.BudgetMedian = 5, 8800
	repo := &fakePriceRepo{fakeRepository: newFakeRepository(), facts: f, cached: map[string][]byte{}}
	a := NewPriceAdvisor(repo, fakeUsers{"uid-seller": seller, "uid-other": uuid.New()}, gen)
	if gen == nil {
		a.gen = nil // 型つきの nil をインターフェースに入れると nil にならないので、空にし直す
	}
	a.now = func() time.Time { return priceNow }
	return a, repo, f.ItemID
}

func TestPriceAdvisorUsesGeminiAndLogsJob(t *testing.T) {
	gen := &fakeGenerator{json: `{"message":"見られてはいますが反応が少なめです。¥8,800 にすると予算の中心に合います。このままでも大丈夫です。"}`}
	a, repo, id := newPriceEnv(gen)
	res, err := a.Suggest(context.Background(), "uid-seller", id.String())
	if err != nil {
		t.Fatal(err)
	}
	if res.Action != ActionLower || res.SuggestedPrice != 8800 || res.MessageSource != "ai" || !strings.Contains(res.Message, "¥8,800") {
		t.Fatalf("res: %+v", res)
	}
	if len(repo.starts) != 1 || repo.starts[0].JobType != JobPriceSuggestion || len(repo.finishes) != 1 || repo.finishes[0].Status != StatusSucceeded {
		t.Errorf("job log: %+v %+v", repo.starts, repo.finishes)
	}
	if !strings.Contains(gen.got.Prompt, "¥8,800") || !gen.got.Fast {
		t.Errorf("prompt: %+v", gen.got)
	}
}

func TestPriceAdvisorFallsBackToTemplate(t *testing.T) {
	for name, gen := range map[string]*fakeGenerator{
		"error":          {err: errors.New("gemini 503")},
		"invented price": {json: `{"message":"¥7,000 にすれば必ず売れます。"}`},
		"broken json":    {json: `{"msg":`},
	} {
		a, repo, id := newPriceEnv(gen)
		res, err := a.Suggest(context.Background(), "uid-seller", id.String())
		if err != nil {
			t.Fatalf("%s: %v", name, err)
		}
		if res.MessageSource != "template" || !strings.Contains(res.Message, "¥8,800") || !strings.Contains(res.Message, "このまま") {
			t.Errorf("%s: %+v", name, res)
		}
		if len(repo.finishes) != 1 || repo.finishes[0].Status != StatusFailed {
			t.Errorf("%s: job not failed: %+v", name, repo.finishes)
		}
	}
	// Gemini なし
	a, _, id := newPriceEnv(nil)
	a.gen = nil
	if res, _ := a.Suggest(context.Background(), "uid-seller", id.String()); res.MessageSource != "template" {
		t.Errorf("no gemini: %+v", res)
	}
}

func TestPriceAdvisorRateLimitAndCache(t *testing.T) {
	gen := &fakeGenerator{json: `{"message":"x"}`}
	a, repo, id := newPriceEnv(gen)
	repo.recent = priceRatePerHour
	if res, _ := a.Suggest(context.Background(), "uid-seller", id.String()); res.MessageSource != "template" || len(repo.starts) != 0 {
		t.Errorf("rate limit: %+v %d", res, len(repo.starts))
	}
	// キャッシュがあれば Gemini を呼ばない（キーは何でも当たるように全部に入れる代わりに、1 回目の input から取る）
	repo.recent = 0
	gen.json = `{"message":"いまの材料での説明です。"}`
	a.Suggest(context.Background(), "uid-seller", id.String())
	if len(repo.starts) != 1 {
		t.Fatalf("first call: %d", len(repo.starts))
	}
	key := strings.Split(strings.Split(string(repo.starts[0].Input), `"cacheKey":"`)[1], `"`)[0]
	repo.cached[key] = []byte(`{"message":"キャッシュの説明です。"}`)
	res, _ := a.Suggest(context.Background(), "uid-seller", id.String())
	if res.Message != "キャッシュの説明です。" || len(repo.starts) != 1 {
		t.Errorf("cache: %+v %d", res, len(repo.starts))
	}
}

func TestPriceAdvisorOwnerOnlyAndListedOnly(t *testing.T) {
	a, repo, id := newPriceEnv(nil)
	if _, err := a.Suggest(context.Background(), "uid-other", id.String()); !errors.Is(err, ErrPriceNotFound) {
		t.Errorf("other: %v", err)
	}
	if _, err := a.Suggest(context.Background(), "uid-seller", uuid.NewString()); !errors.Is(err, ErrPriceNotFound) {
		t.Errorf("missing: %v", err)
	}
	if _, err := a.Suggest(context.Background(), "uid-nobody", id.String()); !errors.Is(err, ErrNotRegistered) {
		t.Errorf("unregistered: %v", err)
	}
	repo.facts.Status = "sold"
	if _, err := a.Suggest(context.Background(), "uid-seller", id.String()); !errors.Is(err, ErrPriceNotListed) {
		t.Errorf("sold: %v", err)
	}
}

func TestDecidePriceRisingButFarAboveBudgetLowers(t *testing.T) {
	f := baseFacts(15)
	f.Views, f.Saves = 2, 1
	f.PeopleNow, f.PeoplePrev = 6, 3 // 増えている
	f.BudgetPeople, f.BudgetMedian = 6, 6250
	d := decidePrice(f, priceNow)
	// 予算の中心 ¥6,250 は 15% より下なので、一度に下げるのは 15%（8,330 → 8,400）まで
	if d.Action != ActionLower || d.Suggested != 8400 || d.Why != "rising_but_above_budget" {
		t.Errorf("rising but above budget: %+v", d)
	}
}
