package ai

import (
	"errors"
	"net/http"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

// DraftFromPhotos は POST /api/ai/listing-drafts/photos（写真から出品の下書き。数秒〜十数秒かかる）。
func (h *Handler) DraftFromPhotos(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	var body struct {
		MediaIDs []string `json:"mediaIds"`
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.DraftFromPhotos(r.Context(), uid, body.MediaIDs)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "この写真は使えません", nil)
	case errors.Is(err, ErrRateLimited):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED",
			"AIの下書きは1時間に30回までです。しばらくしてからお試しください", nil)
	case errors.Is(err, ErrUnavailable):
		// 中身（Gemini のエラー）はログにだけ出す（usecase で記録済み）
		httpx.WriteError(w, http.StatusBadGateway, "AI_UNAVAILABLE",
			"AIの下書きを作れませんでした。もう一度試すか、そのまま入力してください", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}
