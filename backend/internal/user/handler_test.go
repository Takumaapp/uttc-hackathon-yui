package user

import (
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
)

// do は uid でログインしているつもりでハンドラーを呼ぶ（uid が空なら未ログイン）。
// 本物では auth.RequireAuth が context に入れるものを、ここでは直接入れる。
func do(t *testing.T, hf http.HandlerFunc, method, uid, body string) (int, map[string]any) {
	t.Helper()
	req := httptest.NewRequest(method, "/api/test", strings.NewReader(body))
	if uid != "" {
		req = req.WithContext(auth.WithIdentity(req.Context(), auth.Identity{UID: uid}))
	}
	rec := httptest.NewRecorder()
	hf(rec, req)

	var got map[string]any
	if err := json.Unmarshal(rec.Body.Bytes(), &got); err != nil {
		t.Fatalf("response is not JSON: %q", rec.Body.String())
	}
	return rec.Code, got
}

// errorOf は共通のエラー形式から code と fields を取り出す。
func errorOf(t *testing.T, body map[string]any) (string, map[string]any) {
	t.Helper()
	e, ok := body["error"].(map[string]any)
	if !ok {
		t.Fatalf("not an error response: %v", body)
	}
	fields, _ := e["fields"].(map[string]any)
	return e["code"].(string), fields
}

func TestHandlerRegisterFlow(t *testing.T) {
	h := NewHandler(NewUsecase(newFakeRepository()))

	// 登録前は 403 USER_NOT_REGISTERED（画面はこれを見て初期設定画面へ進む）
	status, body := do(t, h.GetMe, "GET", "uid-1", "")
	if code, _ := errorOf(t, body); status != http.StatusForbidden || code != "USER_NOT_REGISTERED" {
		t.Fatalf("before register: %d %v", status, body)
	}

	status, body = do(t, h.Register, "POST", "uid-1", `{"displayName":"たくま"}`)
	if status != http.StatusCreated {
		t.Fatalf("register: %d %v", status, body)
	}
	user := body["user"].(map[string]any)
	if user["displayName"] != "たくま" || user["onboarded"] != false || user["gender"] != "unspecified" ||
		user["heightCm"] != nil || user["notificationFrequency"] != "weekly" {
		t.Errorf("register body: %v", user)
	}

	// 2 回目は 200（何度呼んでも安全）
	if status, body = do(t, h.Register, "POST", "uid-1", `{"displayName":"たくま"}`); status != http.StatusOK {
		t.Fatalf("second register: %d %v", status, body)
	}

	status, body = do(t, h.UpdateMe, "PATCH", "uid-1", `{"heightCm":171,"gender":"male"}`)
	if status != http.StatusOK || body["user"].(map[string]any)["onboarded"] != true {
		t.Fatalf("update me: %d %v", status, body)
	}

	status, body = do(t, h.GetMe, "GET", "uid-1", "")
	if status != http.StatusOK || body["user"].(map[string]any)["heightCm"] != float64(171) {
		t.Fatalf("get me: %d %v", status, body)
	}

	status, body = do(t, h.UpdateSettings, "PATCH", "uid-1", `{"notificationFrequency":"daily","demandOptOut":true}`)
	settings, _ := body["settings"].(map[string]any)
	if status != http.StatusOK || settings["notificationFrequency"] != "daily" || settings["demandOptOut"] != true {
		t.Fatalf("update settings: %d %v", status, body)
	}
}

func TestHandlerErrors(t *testing.T) {
	newHandler := func() *Handler {
		repo := newFakeRepository()
		repo.users["registered"] = User{Gender: GenderUnspecified, NotificationFrequency: "weekly"}
		return NewHandler(NewUsecase(repo))
	}

	tests := []struct {
		name       string
		call       func(h *Handler) http.HandlerFunc
		method     string
		uid        string
		body       string
		wantStatus int
		wantCode   string
		wantField  string // fields に入っているはずの項目名
	}{
		{"no identity", func(h *Handler) http.HandlerFunc { return h.GetMe }, "GET", "", "",
			http.StatusUnauthorized, "UNAUTHENTICATED", ""},
		{"register empty body", func(h *Handler) http.HandlerFunc { return h.Register }, "POST", "new", "",
			http.StatusBadRequest, "VALIDATION_ERROR", "displayName"},
		{"register name too long", func(h *Handler) http.HandlerFunc { return h.Register }, "POST", "new",
			`{"displayName":"` + strings.Repeat("あ", 31) + `"}`, http.StatusBadRequest, "VALIDATION_ERROR", "displayName"},
		{"broken JSON", func(h *Handler) http.HandlerFunc { return h.Register }, "POST", "new", `{"displayName":`,
			http.StatusBadRequest, "VALIDATION_ERROR", "body"},
		{"unknown field", func(h *Handler) http.HandlerFunc { return h.UpdateMe }, "PATCH", "registered", `{"height":170}`,
			http.StatusBadRequest, "VALIDATION_ERROR", "height"},
		{"wrong type", func(h *Handler) http.HandlerFunc { return h.UpdateMe }, "PATCH", "registered", `{"heightCm":"170"}`,
			http.StatusBadRequest, "VALIDATION_ERROR", "heightCm"},
		{"height out of range", func(h *Handler) http.HandlerFunc { return h.UpdateMe }, "PATCH", "registered", `{"heightCm":250}`,
			http.StatusBadRequest, "VALIDATION_ERROR", "heightCm"},
		{"bad gender", func(h *Handler) http.HandlerFunc { return h.UpdateMe }, "PATCH", "registered", `{"gender":"mens"}`,
			http.StatusBadRequest, "VALIDATION_ERROR", "gender"},
		{"update before register", func(h *Handler) http.HandlerFunc { return h.UpdateMe }, "PATCH", "new", `{"heightCm":170}`,
			http.StatusForbidden, "USER_NOT_REGISTERED", ""},
		{"bad frequency", func(h *Handler) http.HandlerFunc { return h.UpdateSettings }, "PATCH", "registered",
			`{"notificationFrequency":"hourly"}`, http.StatusBadRequest, "VALIDATION_ERROR", "notificationFrequency"},
		{"opt-out not bool", func(h *Handler) http.HandlerFunc { return h.UpdateSettings }, "PATCH", "registered",
			`{"demandOptOut":"yes"}`, http.StatusBadRequest, "VALIDATION_ERROR", "demandOptOut"},
		{"settings before register", func(h *Handler) http.HandlerFunc { return h.UpdateSettings }, "PATCH", "new",
			`{"notificationFrequency":"off"}`, http.StatusForbidden, "USER_NOT_REGISTERED", ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			status, body := do(t, tt.call(newHandler()), tt.method, tt.uid, tt.body)
			if status != tt.wantStatus {
				t.Fatalf("status = %d, want %d (%v)", status, tt.wantStatus, body)
			}
			code, fields := errorOf(t, body)
			if code != tt.wantCode {
				t.Errorf("code = %q, want %q", code, tt.wantCode)
			}
			if tt.wantField != "" {
				if _, ok := fields[tt.wantField]; !ok {
					t.Errorf("fields should contain %q: %v", tt.wantField, fields)
				}
			}
		})
	}
}
