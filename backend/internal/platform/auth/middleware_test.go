package auth

import (
	"context"
	"encoding/json"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"
)

// fakeVerifier は Google に問い合わせず、決めておいたトークンだけを本物とみなす偽物。
type fakeVerifier struct{}

func (fakeVerifier) Verify(_ context.Context, token string) (Identity, error) {
	switch token {
	case "good":
		return Identity{UID: "uid-1", Email: "a@example.com"}, nil
	case "broken-keys":
		return Identity{}, errors.New("certificate fetch failed")
	default:
		return Identity{}, ErrInvalidToken
	}
}

// echoUID は context に入った uid を返すだけのハンドラー（ミドルウェアの結果を確かめるため）。
var echoUID = http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
	id, ok := FromContext(r.Context())
	if !ok {
		w.Write([]byte("anonymous"))
		return
	}
	w.Write([]byte(id.UID + " " + id.Email))
})

func serve(mw func(http.Handler) http.Handler, authHeader string) *httptest.ResponseRecorder {
	req := httptest.NewRequest(http.MethodGet, "/api/users/me", nil)
	if authHeader != "" {
		req.Header.Set("Authorization", authHeader)
	}
	rec := httptest.NewRecorder()
	mw(echoUID).ServeHTTP(rec, req)
	return rec
}

func errorCode(t *testing.T, rec *httptest.ResponseRecorder) string {
	t.Helper()
	var body struct {
		Error struct {
			Code string `json:"code"`
		} `json:"error"`
	}
	if err := json.Unmarshal(rec.Body.Bytes(), &body); err != nil {
		t.Fatalf("response is not the shared error format: %q", rec.Body.String())
	}
	return body.Error.Code
}

func TestRequireAuth(t *testing.T) {
	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantCode   string
		wantBody   string
	}{
		{"no header", "", http.StatusUnauthorized, "UNAUTHENTICATED", ""},
		{"not bearer", "Basic abc", http.StatusUnauthorized, "UNAUTHENTICATED", ""},
		{"empty token", "Bearer ", http.StatusUnauthorized, "UNAUTHENTICATED", ""},
		{"invalid token", "Bearer fake", http.StatusUnauthorized, "UNAUTHENTICATED", ""},
		{"verifier broken", "Bearer broken-keys", http.StatusInternalServerError, "INTERNAL", ""},
		{"valid token", "Bearer good", http.StatusOK, "", "uid-1 a@example.com"},
		{"lowercase scheme", "bearer good", http.StatusOK, "", "uid-1 a@example.com"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(RequireAuth(fakeVerifier{}), tt.header)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantCode != "" {
				if got := errorCode(t, rec); got != tt.wantCode {
					t.Errorf("code = %q, want %q", got, tt.wantCode)
				}
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}

func TestOptionalAuth(t *testing.T) {
	tests := []struct {
		name       string
		header     string
		wantStatus int
		wantBody   string
	}{
		// トークンがなければ未ログインのまま通す
		{"no header", "", http.StatusOK, "anonymous"},
		{"valid token", "Bearer good", http.StatusOK, "uid-1 a@example.com"},
		// トークンがあるのにおかしいときは、黙って未ログイン扱いにせず 401
		{"invalid token", "Bearer fake", http.StatusUnauthorized, ""},
		{"not bearer", "Basic abc", http.StatusUnauthorized, ""},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			rec := serve(OptionalAuth(fakeVerifier{}), tt.header)
			if rec.Code != tt.wantStatus {
				t.Fatalf("status = %d, want %d (body %q)", rec.Code, tt.wantStatus, rec.Body.String())
			}
			if tt.wantStatus == http.StatusUnauthorized && errorCode(t, rec) != "UNAUTHENTICATED" {
				t.Errorf("want UNAUTHENTICATED, got %q", rec.Body.String())
			}
			if tt.wantBody != "" && rec.Body.String() != tt.wantBody {
				t.Errorf("body = %q, want %q", rec.Body.String(), tt.wantBody)
			}
		})
	}
}
