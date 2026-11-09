package pickup

import (
	"context"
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

// Pickups は GET /api/home/pickups（ホームのピックアップの行）。OptionalAuth の後ろで動く（ゲストも見られる）。
// ログイン中は「あなたの好みに近いアイテム」の行が入り、自分の商品は外れる。人ごとに中身が違うので、
// 共有のキャッシュ（CDN など）には載せず、本人のブラウザだけが 60 秒覚える（private）。
func (h *Handler) Pickups(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context()) // 未ログインなら ""
	result, err := h.uc.Pickups(r.Context(), uid)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "private, max-age=60")
	w.Header().Set("Vary", "Authorization")
	httpx.WriteJSON(w, http.StatusOK, result)
}

// GetPromotion は GET /api/items/{itemId}/promotion（出品者本人だけ。掲載の状態）。RequireAuth の後ろで動く。
func (h *Handler) GetPromotion(w http.ResponseWriter, r *http.Request) {
	h.promotion(w, r, h.uc.Promotion)
}

// StartPromotion は PUT /api/items/{itemId}/promotion（「ピックアップに載せる」。30 日・無料）。
func (h *Handler) StartPromotion(w http.ResponseWriter, r *http.Request) {
	h.promotion(w, r, h.uc.StartPromotion)
}

// StopPromotion は DELETE /api/items/{itemId}/promotion（「掲載をやめる」）。
func (h *Handler) StopPromotion(w http.ResponseWriter, r *http.Request) {
	h.promotion(w, r, h.uc.StopPromotion)
}

func (h *Handler) promotion(w http.ResponseWriter, r *http.Request, f func(ctx context.Context, uid, itemID string) (PromotionStatus, error)) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	st, err := f(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	w.Header().Set("Cache-Control", "no-store")
	httpx.WriteJSON(w, http.StatusOK, st)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	switch {
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりません", nil)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrNotListed):
		httpx.WriteError(w, http.StatusConflict, "ITEM_NOT_LISTED", "出品中の商品だけ、ピックアップに載せられます", nil)
	case errors.Is(err, ErrLimitReached):
		httpx.WriteError(w, http.StatusConflict, "PROMOTION_LIMIT_REACHED", "ピックアップに載せられるのは3件までです。どれかをやめてから載せてください", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}
