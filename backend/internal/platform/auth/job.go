package auth

import (
	"context"
	"log/slog"
	"net/http"

	"google.golang.org/api/idtoken"

	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

// JobTokenValidator は Google が発行した ID トークン（OIDC）を確かめる。テストでは偽物に差し替える。
type JobTokenValidator func(ctx context.Context, token, audience string) (*idtoken.Payload, error)

// JobAuthConfig は内部ジョブ（POST /api/internal/jobs/...）を呼んでよい相手。
type JobAuthConfig struct {
	Audience     string // トークンの宛先。Cloud Scheduler のジョブに設定した audience（このサーバーの URL）
	InvokerEmail string // 呼んでよいサービスアカウントのメール（Cloud Scheduler に名乗らせるもの）
	OnCloudRun   bool   // Cloud Run の上で動いているか（K_SERVICE があるか）
}

// RequireJobCaller は内部ジョブを守る（api-design.md 4.12）。
// Cloud Scheduler は決めたサービスアカウントの名前で Google の ID トークンを付けて呼ぶので、
// 署名・宛先（audience）・期限・メール（確認済み）を確かめ、それ以外は 403 にする。
//
// 設定がないとき：手元の開発（Cloud Run の外）では誰でも呼べる。Cloud Run の上では、設定漏れで
// 開いたままにならないよう、全部 403 にする（閉じる側に倒す）。
func RequireJobCaller(cfg JobAuthConfig, validate JobTokenValidator) func(http.Handler) http.Handler {
	if validate == nil {
		validate = idtoken.Validate
	}
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if cfg.Audience == "" || cfg.InvokerEmail == "" {
				if cfg.OnCloudRun {
					slog.Error("internal job auth is not configured; refusing", "path", r.URL.Path)
					writeJobForbidden(w)
					return
				}
				next.ServeHTTP(w, r) // 手元の開発用
				return
			}

			token, ok := bearerToken(r)
			if !ok {
				writeJobForbidden(w)
				return
			}
			payload, err := validate(r.Context(), token, cfg.Audience)
			if err != nil {
				slog.Warn("internal job token rejected", "err", err)
				writeJobForbidden(w)
				return
			}
			email, _ := payload.Claims["email"].(string)
			verified, _ := payload.Claims["email_verified"].(bool)
			if email != cfg.InvokerEmail || !verified {
				slog.Warn("internal job caller not allowed", "email", email)
				writeJobForbidden(w)
				return
			}
			next.ServeHTTP(w, r)
		})
	}
}

func writeJobForbidden(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "この操作はできません", nil)
}
