package item

import (
	"context"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/google/uuid"
)

func feedRows(n int) []feedRow {
	rows := make([]feedRow, n)
	for i := range rows {
		d := 20 + i
		rows[i] = feedRow{
			FeedItem: FeedItem{ID: uuid.New(), Title: "動画の商品", Price: 3000, ListedAt: time.Now().Add(-time.Duration(i) * time.Hour),
				Video: FeedVideo{DurationSec: &d}, matchScore: 2 - i%3},
			VideoPath:  "media/u/v" + string(rune('a'+i)) + ".mp4",
			PosterPath: "media/u/p" + string(rune('a'+i)) + ".jpg",
		}
	}
	return rows
}

func TestVideoFeedUsesViewerBodyAndBuildsURLs(t *testing.T) {
	e := newTestEnv()
	h := 172
	e.uc.UseDemand(DemandDeps{Profiles: fakeProfiles{e.bob: {height: &h, gender: "female"}}})
	e.repo.feed = feedRows(3)

	got, err := e.uc.VideoFeed(context.Background(), "uid-bob", nil, 2)
	if err != nil {
		t.Fatal(err)
	}
	p := e.repo.lastFeed
	if p.ViewerID == nil || *p.ViewerID != e.bob || p.ViewerHeight == nil || *p.ViewerHeight != 172 ||
		p.ViewerTarget == nil || *p.ViewerTarget != "womens" || p.Limit != 3 {
		t.Errorf("params: %+v", p)
	}
	if len(got.Items) != 2 || got.Items[0].Video.URL != "https://cdn.example/media/u/va.mp4" ||
		got.Items[0].PosterURL == nil || *got.Items[0].PosterURL != "https://cdn.example/media/u/pa.jpg" {
		t.Fatalf("items: %+v", got.Items)
	}
	// 続きのカーソルには「合う点数・出品時刻・ID」が入る
	c, err := DecodeCursor(*got.NextCursor)
	if err != nil || c.Sort != sortFeed || c.Demand != e.repo.feed[1].matchScore || c.ID != e.repo.feed[1].ID ||
		!c.ListedAt.Equal(e.repo.feed[1].ListedAt) {
		t.Errorf("cursor: %+v %v", c, err)
	}

	// 最後のページなら nextCursor は null
	got, _ = e.uc.VideoFeed(context.Background(), "uid-bob", nil, 5)
	if got.NextCursor != nil || len(got.Items) != 3 {
		t.Errorf("last page: %+v", got)
	}
}

func TestVideoFeedWithoutLogin(t *testing.T) {
	e := newTestEnv()
	e.uc.UseDemand(DemandDeps{Profiles: fakeProfiles{}})
	got, err := e.uc.VideoFeed(context.Background(), "", nil, 10)
	if err != nil {
		t.Fatal(err)
	}
	if p := e.repo.lastFeed; p.ViewerID != nil || p.ViewerHeight != nil || p.ViewerTarget != nil {
		t.Errorf("anonymous params: %+v", p)
	}
	if got.Items == nil || got.NextCursor != nil {
		t.Errorf("empty feed must be [] with null cursor: %+v", got)
	}
}

func TestVideoFeedHandlerRejectsOtherCursors(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	get := func(query string) (int, map[string]any) {
		req := httptest.NewRequest("GET", "/api/feed/videos"+query, nil)
		rec := httptest.NewRecorder()
		h.VideoFeed(rec, req)
		var body map[string]any
		_ = json.Unmarshal(rec.Body.Bytes(), &body)
		return rec.Code, body
	}
	other := EncodeCursor(Cursor{Sort: sortReacted, ID: uuid.New()})
	status, body := get("?cursor=" + other)
	if _, fields := errorOf(t, body); status != http.StatusBadRequest || fields["cursor"] != "invalid" {
		t.Errorf("cursor: %d %v", status, body)
	}
	if status, _ := get("?limit=21"); status != http.StatusBadRequest {
		t.Errorf("limit 21: %d", status)
	}
	if status, body := get(""); status != http.StatusOK || body["items"] == nil {
		t.Errorf("ok: %d %v", status, body)
	}
}
