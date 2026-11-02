package insight

import (
	"errors"
	"net/http"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

type Handler struct{ uc *Usecase }

func NewHandler(uc *Usecase) *Handler { return &Handler{uc: uc} }

// Overview は GET /api/users/me/insights。RequireAuth の後ろで動く。
func (h *Handler) Overview(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	res, err := h.uc.Overview(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Item は GET /api/items/{itemId}/insights。自分の商品だけ（それ以外は 404）。
func (h *Handler) Item(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	res, err := h.uc.Item(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりませんでした", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
}
