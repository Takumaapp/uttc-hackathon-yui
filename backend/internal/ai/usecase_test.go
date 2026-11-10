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
)

func ids(us ...uuid.UUID) []string {
	out := make([]string, len(us))
	for i, u := range us {
		out[i] = u.String()
	}
	return out
}

func TestDraftFromPhotosSuccess(t *testing.T) {
	e := newTestEnv()
	var photos []uuid.UUID
	for range 6 {
		photos = append(photos, e.catalog.add(e.alice, item.MediaPhoto, "uploaded"))
	}

	res, err := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(photos...), nil)
	if err != nil {
		t.Fatal(err)
	}
	// 先頭の 4 枚だけを Gemini に渡す
	if len(e.gen.got.Images) != 4 || len(res.UsedMediaIDs) != 4 || res.UsedMediaIDs[0] != photos[0] || res.UsedMediaIDs[3] != photos[3] {
		t.Errorf("used: %v images=%d", res.UsedMediaIDs, len(e.gen.got.Images))
	}
	if e.gen.got.Schema == nil || e.gen.got.System == "" || !strings.Contains(e.gen.got.Prompt, "写真が4枚") {
		t.Errorf("request: %+v", e.gen.got.Prompt)
	}
	if *res.Draft.CategoryCode != "jacket" {
		t.Errorf("draft: %+v", res.Draft)
	}

	// ai_jobs に記録：実行中で作り → 成功・トークン数つきで終える
	if len(e.repo.starts) != 1 || e.repo.starts[0].Model != "fake-flash" || e.repo.starts[0].PromptVersion != promptVersion ||
		e.repo.starts[0].JobType != JobListingDraftPhoto || e.repo.starts[0].UserID != e.alice {
		t.Fatalf("starts: %+v", e.repo.starts)
	}
	var input map[string]any
	if err := json.Unmarshal(e.repo.starts[0].Input, &input); err != nil || len(input["mediaIds"].([]any)) != 6 {
		t.Errorf("input: %s", e.repo.starts[0].Input)
	}
	f := e.repo.finishes[0]
	if f.ID != res.JobID || f.Status != StatusSucceeded || *f.InputTokens != 1500 || *f.OutputTokens != 300 || f.ErrorMessage != nil {
		t.Errorf("finish: %+v", f)
	}
	var output map[string]any
	if err := json.Unmarshal(f.Output, &output); err != nil || output["raw"] == nil || output["draft"] == nil {
		t.Errorf("output: %s", f.Output)
	}

	// この下書きは alice 本人だけが出品に使える
	if ok, _ := e.uc.ListingDraftUsable(context.Background(), e.alice, res.JobID); !ok {
		t.Error("alice should be able to use her job")
	}
	if ok, _ := e.uc.ListingDraftUsable(context.Background(), e.bob, res.JobID); ok {
		t.Error("bob must not use alice's job")
	}
	if ok, _ := NewJobChecker(e.repo).ListingDraftUsable(context.Background(), e.alice, uuid.New()); ok {
		t.Error("unknown job must not be usable")
	}
}

func TestDraftFromPhotosInputErrors(t *testing.T) {
	e := newTestEnv()
	mine := e.catalog.add(e.alice, item.MediaPhoto, "uploaded")
	pending := e.catalog.add(e.alice, item.MediaPhoto, "pending")
	video := e.catalog.add(e.alice, item.MediaVideo, "uploaded")
	bobs := e.catalog.add(e.bob, item.MediaPhoto, "uploaded")
	eleven := make([]string, 11)
	for i := range eleven {
		eleven[i] = uuid.NewString()
	}

	tests := []struct {
		name      string
		uid       string
		mediaIDs  []string
		wantErr   error
		wantField string
	}{
		{"no photos", "uid-alice", nil, nil, "photo_required"},
		{"too many", "uid-alice", eleven, nil, "too_many_photos"},
		{"not a uuid", "uid-alice", []string{"x"}, nil, "invalid"},
		{"duplicate", "uid-alice", ids(mine, mine), nil, "duplicate"},
		{"not uploaded", "uid-alice", ids(mine, pending), nil, "not_uploaded"},
		{"video", "uid-alice", ids(video), nil, "photo_only"},
		{"someone else's photo", "uid-alice", ids(mine, bobs), ErrForbidden, ""},
		{"unknown photo", "uid-alice", ids(uuid.New()), ErrForbidden, ""},
		{"not registered", "uid-nobody", ids(mine), ErrNotRegistered, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			_, err := e.uc.DraftFromPhotos(context.Background(), tt.uid, tt.mediaIDs, nil)
			var verr *ValidationError
			switch {
			case tt.wantErr != nil && !errors.Is(err, tt.wantErr):
				t.Errorf("got %v, want %v", err, tt.wantErr)
			case tt.wantField != "" && (!errors.As(err, &verr) || verr.Fields["mediaIds"] != tt.wantField):
				t.Errorf("got %v, want mediaIds=%s", err, tt.wantField)
			}
		})
	}
	// 入力がおかしいときは Gemini を呼ばず、記録もしない
	if len(e.repo.starts) != 0 {
		t.Errorf("no job should be created: %d", len(e.repo.starts))
	}
}

func TestDraftFromPhotosRateLimit(t *testing.T) {
	e := newTestEnv()
	e.repo.recent = rateLimitPerHour
	_, err := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(e.catalog.add(e.alice, item.MediaPhoto, "uploaded")), nil)
	if !errors.Is(err, ErrRateLimited) || len(e.repo.starts) != 0 {
		t.Errorf("got %v (jobs=%d)", err, len(e.repo.starts))
	}
}

func TestDraftFromPhotosGeminiFailureIsRecorded(t *testing.T) {
	for name, gen := range map[string]*fakeGenerator{
		"gemini error": {err: errGemini},
		"not JSON":     {json: "すみません"},
	} {
		t.Run(name, func(t *testing.T) {
			e := newTestEnv()
			e.gen = gen
			e.uc.gen = gen
			_, err := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(e.catalog.add(e.alice, item.MediaPhoto, "uploaded")), nil)
			if !errors.Is(err, ErrUnavailable) {
				t.Fatalf("got %v, want ErrUnavailable", err)
			}
			f := e.repo.finishes[0]
			if f.Status != StatusFailed || f.ErrorMessage == nil {
				t.Errorf("finish: %+v", f)
			}
			// 失敗したジョブは出品に使えない
			if ok, _ := e.uc.ListingDraftUsable(context.Background(), e.alice, f.ID); ok {
				t.Error("failed job must not be usable")
			}
		})
	}
}

func TestDraftFromPhotosWithoutGemini(t *testing.T) {
	e := newTestEnv()
	e.uc.gen = nil // GOOGLE_CLOUD_PROJECT がない設定
	_, err := e.uc.DraftFromPhotos(context.Background(), "uid-alice", ids(e.catalog.add(e.alice, item.MediaPhoto, "uploaded")), nil)
	if !errors.Is(err, ErrUnavailable) {
		t.Errorf("got %v, want ErrUnavailable", err)
	}
}

// ---- handler ----

func postDraft(t *testing.T, h *Handler, uid, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest("POST", "/api/ai/listing-drafts/photos", strings.NewReader(body))
	if uid != "" {
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UID: uid}))
	}
	rec := httptest.NewRecorder()
	h.DraftFromPhotos(rec, req)
	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("not JSON: %q", rec.Body.String())
	}
	return rec.Code, got
}

func TestHandlerStatusCodes(t *testing.T) {
	e := newTestEnv()
	h := NewHandler(e.uc)
	mine := e.catalog.add(e.alice, item.MediaPhoto, "uploaded")
	bobs := e.catalog.add(e.bob, item.MediaPhoto, "uploaded")
	body := func(us ...uuid.UUID) string {
		b, _ := json.Marshal(map[string]any{"mediaIds": ids(us...)})
		return string(b)
	}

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
		{"unknown field", "uid-alice", `{"mediaId":"x"}`, nil, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"empty", "uid-alice", `{}`, nil, http.StatusBadRequest, "VALIDATION_ERROR"},
		{"other's photo", "uid-alice", body(bobs), nil, http.StatusForbidden, "FORBIDDEN"},
		{"not registered", "uid-nobody", body(mine), nil, http.StatusForbidden, "USER_NOT_REGISTERED"},
		{"rate limited", "uid-alice", body(mine), func() { e.repo.recent = 99 }, http.StatusTooManyRequests, "RATE_LIMITED"},
		{"gemini down", "uid-alice", body(mine), func() { e.repo.recent = 0; e.gen.err = errGemini }, http.StatusBadGateway, "AI_UNAVAILABLE"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			if tt.setup != nil {
				tt.setup()
			}
			status, got := postDraft(t, h, tt.uid, tt.body)
			if status != tt.want {
				t.Fatalf("status %d, want %d: %v", status, tt.want, got)
			}
			if tt.wantCode != "" && got["error"].(map[string]any)["code"] != tt.wantCode {
				t.Errorf("code: %v", got)
			}
			if tt.want == http.StatusOK {
				if got["jobId"] == nil || got["draft"].(map[string]any)["categoryCode"] != "jacket" {
					t.Errorf("body: %v", got)
				}
			}
		})
	}
}
