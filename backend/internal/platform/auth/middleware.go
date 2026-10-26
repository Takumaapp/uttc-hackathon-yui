package auth

import (
	"context"
	"errors"
	"log/slog"
	"net/http"
	"strings"

	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

// ctxKey は context に入れるときの鍵。他のパッケージの値とぶつからないように専用の型にする。
type ctxKey struct{}

// WithIdentity は id を入れた context を返す（ミドルウェアと、ハンドラーのテストで使う）。
func WithIdentity(ctx context.Context, id Identity) context.Context {
	return context.WithValue(ctx, ctxKey{}, id)
}

// FromContext はミドルウェアが確かめた「誰か」を取り出す。未ログインなら ok = false。
func FromContext(ctx context.Context) (id Identity, ok bool) {
	id, ok = ctx.Value(ctxKey{}).(Identity)
	return id, ok
}

// UID は Firebase の uid を取り出す。未ログインなら ok = false。
func UID(ctx context.Context) (uid string, ok bool) {
	id, ok := FromContext(ctx)
	return id.UID, ok
}

// RequireAuth はログイン必須の API を守る（api-design.md の認証「○」）。
// トークンがない・おかしいときは 401 UNAUTHENTICATED を返し、ハンドラーは呼ばない。
func RequireAuth(v Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			token, ok := bearerToken(r)
			if !ok {
				writeUnauthenticated(w, "ログインしてください")
				return
			}
			id, err := v.Verify(r.Context(), token)
			if err != nil {
				handleVerifyError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
		})
	}
}

// OptionalAuth はログインしていなくても使える API 用（api-design.md の認証「△」）。
// トークンがあれば確かめて uid を context に入れ、なければ未ログインのまま進む。
// トークンが「ある」のにおかしいときは 401 にする（期限切れに画面が気づいて取り直せるように）。
func OptionalAuth(v Verifier) func(http.Handler) http.Handler {
	return func(next http.Handler) http.Handler {
		return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
			if r.Header.Get("Authorization") == "" {
				next.ServeHTTP(w, r)
				return
			}
			token, ok := bearerToken(r)
			if !ok {
				writeUnauthenticated(w, "ログイン情報の形が正しくありません")
				return
			}
			id, err := v.Verify(r.Context(), token)
			if err != nil {
				handleVerifyError(w, r, err)
				return
			}
			next.ServeHTTP(w, r.WithContext(WithIdentity(r.Context(), id)))
		})
	}
}

// bearerToken は "Authorization: Bearer <トークン>" からトークンを取り出す。
// "Bearer" の大文字・小文字は区別しない（HTTP の決まり）。
func bearerToken(r *http.Request) (string, bool) {
	scheme, token, found := strings.Cut(r.Header.Get("Authorization"), " ")
	if !found || !strings.EqualFold(scheme, "Bearer") {
		return "", false
	}
	token = strings.TrimSpace(token)
	return token, token != ""
}

func handleVerifyError(w http.ResponseWriter, r *http.Request, err error) {
	if errors.Is(err, ErrInvalidToken) {
		// 理由（期限切れ・別プロジェクトのトークンなど）はログにだけ出す。トークンそのものは出さない
		slog.Info("invalid id token", "path", r.URL.Path, "err", err)
		writeUnauthenticated(w, "ログインの有効期限が切れたか、ログイン情報が正しくありません")
		return
	}
	httpx.WriteInternalError(w, r, err)
}

func writeUnauthenticated(w http.ResponseWriter, message string) {
	w.Header().Set("WWW-Authenticate", "Bearer") // 401 のときに「Bearer トークンが要る」と伝える HTTP の決まり
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", message, nil)
}
