package ai

import (
	"context"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/comment"
)

func commentItem() comment.ItemFacts {
	p := 9800
	return comment.ItemFacts{Title: "黒のレザージャケット", Description: "肩幅48cm 身幅56cm。2回着用。", Category: "ジャケット",
		Color: "ブラック", Size: "M", Condition: 3, Price: &p, ShippingMethod: "courier", GenderTarget: "mens", PriceNegotiation: "ok"}
}

func newCommentReviewer(gen *fakeGenerator) (*CommentReviewer, *fakeRepository) {
	repo := newFakeRepository()
	a := NewCommentReviewer(repo, gen)
	a.now = func() time.Time { return priceNow }
	return a, repo
}

func TestCommentReviewAnswer(t *testing.T) {
	gen := &fakeGenerator{json: `{"violation":"none","intent":"question","answerable":true,"answer":"肩幅は48cmです。"}`}
	a, repo := newCommentReviewer(gen)
	got, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "肩幅は？", WantAnswer: true})
	if err != nil || got.Answer != "肩幅は48cmです。" || got.Violation != "" || got.JobID == nil {
		t.Fatalf("%+v %v", got, err)
	}
	if repo.starts[0].JobType != JobCommentAnswer || repo.finishes[0].Status != StatusSucceeded {
		t.Errorf("job: %+v", repo.starts)
	}
	// 材料は DM と同じ（商品のデータだけ）。スキーマは回答つき
	if !strings.Contains(gen.got.Prompt, "肩幅48cm") || !strings.Contains(gen.got.System, "公開") ||
		gen.got.Schema["required"].([]string)[1] != "intent" || !gen.got.Fast {
		t.Errorf("request: %+v", gen.got)
	}
}

func TestCommentReviewNoInventedAnswer(t *testing.T) {
	for name, js := range map[string]string{
		"not answerable": `{"violation":"none","intent":"question","answerable":false,"answer":""}`,
		"invented":       `{"violation":"none","intent":"question","answerable":true,"answer":"着丈は70cmです。"}`,
		"not question":   `{"violation":"none","intent":"other","answerable":true,"answer":"ありがとうございます"}`,
	} {
		a, _ := newCommentReviewer(&fakeGenerator{json: js})
		got, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "着丈は？", WantAnswer: true})
		if err != nil || got.Answer != "" || got.Violation != "" {
			t.Errorf("%s: %+v %v", name, got, err)
		}
	}
}

func TestCommentReviewViolations(t *testing.T) {
	for js, want := range map[string]string{
		`{"violation":"contact","intent":"other","answerable":false,"answer":""}`:  comment.ViolationContact,
		`{"violation":"discount","intent":"other","answerable":false,"answer":""}`: comment.ViolationDiscount,
		`{"violation":"abusive","intent":"other","answerable":false,"answer":""}`:  comment.ViolationAbusive,
	} {
		a, _ := newCommentReviewer(&fakeGenerator{json: js})
		got, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "x", WantAnswer: true})
		if err != nil || got.Violation != want || got.Answer != "" {
			t.Errorf("%s: %+v %v", want, got, err)
		}
	}
	// チェックだけ（出品者の書き込みなど）：別の種類の記録・回答の項目のないスキーマ
	gen := &fakeGenerator{json: `{"violation":"none"}`}
	a, repo := newCommentReviewer(gen)
	got, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "BEAMS です", IsSeller: true})
	if err != nil || got.Violation != "" || repo.starts[0].JobType != JobCommentModeration || len(gen.got.Schema["required"].([]string)) != 1 {
		t.Errorf("moderation: %+v %v %+v", got, err, repo.starts)
	}
}

func TestCommentReviewFailuresAndLimit(t *testing.T) {
	a, repo := newCommentReviewer(&fakeGenerator{err: errGemini})
	if _, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "x", WantAnswer: true}); err == nil {
		t.Error("want error")
	}
	if repo.finishes[0].Status != StatusFailed {
		t.Errorf("job: %+v", repo.finishes)
	}
	a, repo = newCommentReviewer(&fakeGenerator{json: `{}`})
	repo.recent = commentAnswerRatePerHour
	if _, err := a.Review(context.Background(), comment.AIRequest{UserID: uuid.New(), Item: commentItem(), Body: "x", WantAnswer: true}); err == nil || len(repo.starts) != 0 {
		t.Errorf("rate limit: %v starts=%d", err, len(repo.starts))
	}
	a = NewCommentReviewer(newFakeRepository(), nil)
	if _, err := a.Review(context.Background(), comment.AIRequest{Body: "x"}); err == nil {
		t.Error("no gemini: want error")
	}
}
