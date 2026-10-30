package auth

import (
	"context"
	"errors"
	"net/http"
	"net/http/httptest"
	"testing"

	"google.golang.org/api/idtoken"
)

const (
	jobAudience = "https://backend.example.com"
	jobInvoker  = "scheduler@example.iam.gserviceaccount.com"
)

// fakeJobValidator は Google に問い合わせず、トークンの文字で結果を決める偽物。
func fakeJobValidator(_ context.Context, token, audience string) (*idtoken.Payload, error) {
	if audience != jobAudience {
		return nil, errors.New("wrong audience")
	}
	switch token {
	case "scheduler":
		return &idtoken.Payload{Claims: map[string]any{"email": jobInvoker, "email_verified": true}}, nil
	case "other-sa":
		return &idtoken.Payload{Claims: map[string]any{"email": "someone@example.com", "email_verified": true}}, nil
	case "unverified":
		return &idtoken.Payload{Claims: map[string]any{"email": jobInvoker, "email_verified": false}}, nil
	default:
		return nil, errors.New("invalid token")
	}
}

func TestRequireJobCaller(t *testing.T) {
	ok := http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) { w.WriteHeader(http.StatusOK) })
	configured := JobAuthConfig{Audience: jobAudience, InvokerEmail: jobInvoker, OnCloudRun: true}

	tests := []struct {
		name   string
		cfg    JobAuthConfig
		header string
		want   int
	}{
		{"決めたサービスアカウント", configured, "Bearer scheduler", http.StatusOK},
		{"トークンなし", configured, "", http.StatusForbidden},
		{"偽のトークン", configured, "Bearer garbage", http.StatusForbidden},
		{"別のサービスアカウント", configured, "Bearer other-sa", http.StatusForbidden},
		{"メール未確認", configured, "Bearer unverified", http.StatusForbidden},
		{"設定なし・手元の開発", JobAuthConfig{}, "", http.StatusOK},
		{"設定なし・Cloud Run の上（閉じる）", JobAuthConfig{OnCloudRun: true}, "Bearer scheduler", http.StatusForbidden},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			req := httptest.NewRequest(http.MethodPost, "/api/internal/jobs/refresh-demand", nil)
			if tt.header != "" {
				req.Header.Set("Authorization", tt.header)
			}
			rec := httptest.NewRecorder()
			RequireJobCaller(tt.cfg, fakeJobValidator)(ok).ServeHTTP(rec, req)
			if rec.Code != tt.want {
				t.Errorf("status = %d, want %d", rec.Code, tt.want)
			}
		})
	}
}
