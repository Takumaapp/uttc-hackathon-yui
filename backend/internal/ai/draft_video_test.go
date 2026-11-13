package ai

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/storage"
)

// goodVideoAnswer は写真の答えに「話した内容」を足したもの。
var goodVideoAnswer = strings.Replace(goodAnswer, `"title":`,
	`"transcript":"去年買ったジャケットです。サイズはMで、170cmの自分でちょうどでした。","title":`, 1)

// gsStore は本番（Cloud Storage）の置き場所の偽物。gs:// の住所を作れる。中身は読まない（読んだらテストを失敗にする）。
type gsStore struct{ reads int }

func (s *gsStore) Read(context.Context, string, int64) ([]byte, error) {
	s.reads++
	return nil, errors.New("must not download the video")
}

func (s *gsStore) GSURI(key string) string { return "gs://test-bucket/" + key }

// tooLargeStore は手元の置き場所で、動画が 20MB を超えているときの偽物。
type tooLargeStore struct{}

func (tooLargeStore) Read(context.Context, string, int64) ([]byte, error) {
	return nil, storage.ErrTooLarge
}

// addVideo は動画の行を置く。
func (e *testEnv) addVideo(owner uuid.UUID, status string) uuid.UUID {
	id := e.catalog.add(owner, item.MediaVideo, status)
	m := e.catalog.media[id]
	m.ContentType = "video/mp4"
	m.StoragePath = "media/" + owner.String() + "/" + id.String() + ".mp4"
	d := 24
	m.DurationSec = &d
	e.catalog.media[id] = m
	return id
}

func TestDraftFromVideoOnGCSPassesURI(t *testing.T) {
	e := newTestEnv()
	gs := &gsStore{}
	e.uc.store = gs
	e.gen.json = goodVideoAnswer
	video := e.addVideo(e.alice, "uploaded")

	res, err := e.uc.DraftFromVideo(context.Background(), "uid-alice", video.String(), nil)
	if err != nil {
		t.Fatal(err)
	}
	// Cloud Storage の動画は gs:// の住所のまま渡し、Go はダウンロードしない
	got := e.gen.got
	if gs.reads != 0 || len(got.Images) != 0 || len(got.Files) != 1 ||
		got.Files[0].URI != "gs://test-bucket/media/"+e.alice.String()+"/"+video.String()+".mp4" || got.Files[0].MIMEType != "video/mp4" {
		t.Errorf("request files=%+v images=%d reads=%d", got.Files, len(got.Images), gs.reads)
	}
	if got.Timeout != videoGeminiTimeout || got.System != systemPromptVideo || !strings.Contains(got.Prompt, "約24秒") {
		t.Errorf("request: timeout=%v prompt=%q", got.Timeout, got.Prompt)
	}
	if _, ok := got.Schema["properties"].(map[string]any)["transcript"]; !ok {
		t.Error("schema must ask for the transcript")
	}
	if res.Status != StatusSucceeded || res.MediaID != video || *res.Draft.CategoryCode != "jacket" ||
		!strings.Contains(res.Transcript, "170cm") {
		t.Errorf("result: %+v", res)
	}

	// ai_jobs に listing_draft_video として記録し、出品にも使える
	s := e.repo.starts[0]
	if s.JobType != JobListingDraftVideo || s.PromptVersion != promptVersionVideo || !strings.Contains(string(s.Input), `"via":"gs_uri"`) {
		t.Errorf("start: %+v input=%s", s, s.Input)
	}
	f := e.repo.finishes[0]
	var output map[string]any
	if err := json.Unmarshal(f.Output, &output); err != nil || f.Status != StatusSucceeded || output["transcript"] == nil {
		t.Errorf("finish: %+v output=%s", f, f.Output)
	}
	if ok, _ := e.uc.ListingDraftUsable(context.Background(), e.alice, res.JobID); !ok {
		t.Error("video draft job should be usable for listing")
	}
}

func TestDraftFromVideoOnLocalSendsBytes(t *testing.T) {
	e := newTestEnv() // fakeStore は GSURI を持たない（手元の Local と同じ）
	e.gen.json = goodVideoAnswer
	video := e.addVideo(e.alice, "uploaded")
	if _, err := e.uc.DraftFromVideo(context.Background(), "uid-alice", video.String(), nil); err != nil {
		t.Fatal(err)
	}
	if len(e.gen.got.Images) != 1 || e.gen.got.Images[0].MIMEType != "video/mp4" || len(e.gen.got.Files) != 0 {
		t.Errorf("request: %+v", e.gen.got)
	}
	if !strings.Contains(string(e.repo.starts[0].Input), `"via":"inline"`) {
		t.Errorf("input: %s", e.repo.starts[0].Input)
	}

	// 手元で 20MB を超える動画は、Gemini を呼ばずに 502
	e2 := newTestEnv()
	e2.uc.store = tooLargeStore{}
	_, err := e2.uc.DraftFromVideo(context.Background(), "uid-alice", e2.addVideo(e2.alice, "uploaded").String(), nil)
	if !errors.Is(err, ErrUnavailable) || len(e2.repo.starts) != 0 {
		t.Errorf("got %v (jobs=%d)", err, len(e2.repo.starts))
	}
}

func TestDraftFromVideoInputErrors(t *testing.T) {
	e := newTestEnv()
	video := e.addVideo(e.alice, "uploaded")
	pending := e.addVideo(e.alice, "pending")
	photo := e.catalog.add(e.alice, item.MediaPhoto, "uploaded")
	bobs := e.addVideo(e.bob, "uploaded")

	tests := []struct {
		name      string
		uid       string
		mediaID   string
		wantErr   error
		wantField string
	}{
		{"empty", "uid-alice", "", nil, "required"},
		{"not a uuid", "uid-alice", "x", nil, "invalid"},
		{"photo", "uid-alice", photo.String(), nil, "video_only"},
		{"not uploaded", "uid-alice", pending.String(), nil, "not_uploaded"},
		{"someone else's video", "uid-alice", bobs.String(), ErrForbidden, ""},
		{"unknown video", "uid-alice", uuid.NewString(), ErrForbidden, ""},
		{"not registered", "uid-nobody", video.String(), ErrNotRegistered, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.uc.DraftFromVideo(context.Background(), tt.uid, tt.mediaID, nil)
			var verr *ValidationError
			switch {
			case tt.wantErr != nil && !errors.Is(err, tt.wantErr):
				t.Errorf("got %v, want %v", err, tt.wantErr)
			case tt.wantField != "" && (!errors.As(err, &verr) || verr.Fields["mediaId"] != tt.wantField):
				t.Errorf("got %v, want mediaId=%s", err, tt.wantField)
			}
		})
	}
	if len(e.repo.starts) != 0 {
		t.Errorf("no job should be created: %d", len(e.repo.starts))
	}
}

func TestDraftFromVideoRateLimit(t *testing.T) {
	e := newTestEnv()
	e.repo.recent = videoRateLimitPerHour
	_, err := e.uc.DraftFromVideo(context.Background(), "uid-alice", e.addVideo(e.alice, "uploaded").String(), nil)
	if !errors.Is(err, ErrVideoRateLimited) || len(e.repo.starts) != 0 {
		t.Errorf("got %v (jobs=%d)", err, len(e.repo.starts))
	}
}

func TestDraftFromVideoGeminiFailureIsRecorded(t *testing.T) {
	for name, gen := range map[string]*fakeGenerator{
		"gemini error": {err: errGemini},
		"not JSON":     {json: "すみません"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv()
			e.uc.gen = gen
			_, err := e.uc.DraftFromVideo(context.Background(), "uid-alice", e.addVideo(e.alice, "uploaded").String(), nil)
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("got %v, want ErrUnavailable", err)
			}
			if len(e.repo.starts) != 1 || e.repo.starts[0].JobType != JobListingDraftVideo {
				t.Fatalf("starts: %+v", e.repo.starts)
			}
			f := e.repo.finishes[0]
			if f.Status != StatusFailed || f.ErrorMessage == nil {
				t.Errorf("finish: %+v", f)
			}
			if ok, _ := e.uc.ListingDraftUsable(context.Background(), e.alice, f.ID); ok {
				t.Error("failed job must not be usable")
			}
		})
	}
}

func TestVideoHandlerStatusCodes(t *testing.T) {
	e := newTestEnv()
	e.gen.json = goodVideoAnswer
	h := NewHandler(e.uc)
	mine := e.addVideo(e.alice, "uploaded")
	bobs := e.addVideo(e.bob, "uploaded")
	body := func(id uuid.UUID) string { return `{"mediaId":"` + id.String() + `"}` }

	tests := []struct {
		name     string
		uid      string
		body     string
		setup    func()
		want     int
		wantCode string
	}{
		{"ok", "uid-alice", body(mine), nil, http.StatusOK, ""},
		{"no login", "", body(mine), nil, http.StatusUnauthorized, "UNAUTHENTICATED"},
		{"unknown field", "uid-alice", `{"mediaIds":["x"]}`, nil, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"other's video", "uid-alice", body(bobs), nil, http.StatusForbidden, "FORBIDDEN"},
		{"rate limited", "uid-alice", body(mine), func() { e.repo.recent = 99 }, http.StatusTooManyRequests, "RATE_LIMITED"},
		{"gemini down", "uid-alice", body(mine), func() { e.repo.recent = 0; e.gen.err = errGemini }, http.StatusBadGateway, "AI_UNAVAILABLE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup()
			}
			req := httptest.NewRequest("POST", "/api/ai/listing-drafts/video", strings.NewReader(tt.body))
			if tt.uid != "" {
				req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UID: tt.uid}))
			}
			rec := httptest.NewRecorder()
			h.DraftFromVideo(rec, req)
			var got map[string]any
			if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
				t.Fatalf("not JSON: %q", rec.Body.String())
			}
			if rec.Code != tt.want {
				t.Fatalf("status %d, want %d: %v", rec.Code, tt.want, got)
			}
			if tt.wantCode != "" && got["error"].(map[string]any)["code"] != tt.wantCode {
				t.Errorf("code: %v", got)
			}
			if tt.want == http.StatusOK && (got["status"] != "succeeded" || got["transcript"] == "" || got["draft"] == nil) {
				t.Errorf("body: %v", got)
			}
		})
	}
}
