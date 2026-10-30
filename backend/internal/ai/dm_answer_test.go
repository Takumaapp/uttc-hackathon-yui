package ai

import (
	"context"
	"errors"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/dm"
)

func dmItem(negotiation string, min *int) dm.ItemFacts {
	p := 9800
	return dm.ItemFacts{Title: "黒のレザージャケット", Description: "肩幅48cm 身幅56cm。2回着用。", Category: "ジャケット",
		Color: "ブラック", Size: "M", Condition: 3, Price: &p, ShippingMethod: "courier", GenderTarget: "mens",
		PriceNegotiation: negotiation, PriceNegotiationMin: min}
}

func newDMAnswerer(gen *fakeGenerator) (*DMAnswerer, *fakeRepository) {
	repo := newFakeRepository()
	a := NewDMAnswerer(repo, gen)
	if gen == nil {
		a.gen = nil
	}
	a.now = func() time.Time { return priceNow }
	return a, repo
}

func TestDMAnswerAnswerableQuestion(t *testing.T) {
	gen := &fakeGenerator{json: `{"intent":"question","requestedPrice":null,"answerable":true,"answer":"説明文によると、肩幅は48cmです。"}`}
	a, repo := newDMAnswerer(gen)
	got, err := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", nil), Question: "肩幅は何cmですか？"})
	if err != nil || !got.Answer || got.Body != "説明文によると、肩幅は48cmです。" {
		t.Fatalf("got %+v %v", got, err)
	}
	if len(repo.starts) != 1 || repo.starts[0].JobType != JobDMAutoAnswer || repo.finishes[0].Status != StatusSucceeded {
		t.Errorf("job: %+v %+v", repo.starts, repo.finishes)
	}
	if !strings.Contains(gen.got.Prompt, "肩幅48cm") || gen.got.Schema == nil {
		t.Errorf("prompt: %q", gen.got.Prompt)
	}
}

func TestDMAnswerNotAnswerableOrInvented(t *testing.T) {
	for name, js := range map[string]string{
		"not answerable": `{"intent":"question","requestedPrice":null,"answerable":false,"answer":""}`,
		"invented":       `{"intent":"question","requestedPrice":null,"answerable":true,"answer":"着丈は70cmです。"}`,
		"other":          `{"intent":"other","requestedPrice":null,"answerable":false,"answer":""}`,
	} {
		a, _ := newDMAnswerer(&fakeGenerator{json: js})
		got, err := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", nil), Question: "着丈は？"})
		if err != nil || got.Answer {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
	// Gemini の失敗はエラー（dm 側でログだけ）
	a, repo := newDMAnswerer(&fakeGenerator{err: errors.New("503")})
	if _, err := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", nil), Question: "着丈は？"}); err == nil {
		t.Error("want error")
	}
	if repo.finishes[0].Status != StatusFailed {
		t.Errorf("job: %+v", repo.finishes)
	}
}

func TestDMAnswerDiscount(t *testing.T) {
	// 受け付けない：Gemini を呼ばずに断る
	a, repo := newDMAnswerer(&fakeGenerator{json: `{}`})
	got, _ := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("none", nil), Question: "値下げできますか？"})
	if !got.Answer || !strings.Contains(got.Body, "受け付けない") || !strings.Contains(got.Body, "¥9,800") || len(repo.starts) != 0 {
		t.Errorf("none: %+v starts=%d", got, len(repo.starts))
	}
	// 受け付けない・言い回しが辞書にない → Gemini が discount と判断して断る
	a, _ = newDMAnswerer(&fakeGenerator{json: `{"intent":"discount","requestedPrice":8000,"answerable":false,"answer":""}`})
	got, _ = a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("none", nil), Question: "8000でどうでしょう"})
	if !got.Answer || !strings.Contains(got.Body, "受け付けない") {
		t.Errorf("none via gemini: %+v", got)
	}
	// 「〇円まで」より低い希望 → 断る（下限は出さない）
	min := 9000
	a, _ = newDMAnswerer(&fakeGenerator{json: `{"intent":"discount","requestedPrice":8000,"answerable":false,"answer":""}`})
	got, _ = a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", &min), Question: "8000円になりますか？"})
	if !got.Answer || !strings.Contains(got.Body, "¥8,000") || strings.Contains(got.Body, "9,000") {
		t.Errorf("below min: %+v", got)
	}
	// 下限以上・下限なし → 出品者に任せる（答えない）
	for _, req := range []string{"9500", "null"} {
		a, _ = newDMAnswerer(&fakeGenerator{json: `{"intent":"discount","requestedPrice":` + req + `,"answerable":false,"answer":""}`})
		got, _ = a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", &min), Question: "値下げできますか？"})
		if got.Answer {
			t.Errorf("left to seller (%s): %+v", req, got)
		}
	}
}

func TestDMAnswerRateLimitAndNoGemini(t *testing.T) {
	a, repo := newDMAnswerer(&fakeGenerator{json: `{}`})
	repo.recent = dmAnswerRatePerHour
	if got, err := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("ok", nil), Question: "肩幅は？"}); err != nil || got.Answer || len(repo.starts) != 0 {
		t.Errorf("rate limit: %+v %v", got, err)
	}
	a, _ = newDMAnswerer(nil)
	if got, _ := a.Answer(context.Background(), dm.AutoQuestion{BuyerID: uuid.New(), Item: dmItem("none", nil), Question: "安くなりませんか"}); !got.Answer {
		t.Errorf("rule decline should work without gemini: %+v", got)
	}
}
