package offer

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type offerResponse struct {
	Offer Offer `json:"offer"`
}

type mineResponse struct {
	Offer *Offer `json:"offer"`
}

type listResponse struct {
	Items []Offer `json:"items"`
}

// Post は POST /api/items/{itemId}/offers（201）。
func (h *Handler) Post(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body PostInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	o, err := h.uc.Post(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, offerResponse{Offer: o})
}

// Mine は GET /api/items/{itemId}/offers/mine（買い手。なければ { "offer": null }）。
func (h *Handler) Mine(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	o, err := h.uc.Mine(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, mineResponse{Offer: o})
}

// ListForItem は GET /api/items/{itemId}/offers（出品者）。
func (h *Handler) ListForItem(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	items, err := h.uc.ListForItem(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, listResponse{Items: items})
}

// ListReceived は GET /api/users/me/offers/received（出品者の「届いた交渉」）。
func (h *Handler) ListReceived(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	items, err := h.uc.ListReceived(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, listResponse{Items: items})
}

// Get は GET /api/offers/{offerId}。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) { h.one(w, r, h.uc.Get) }

// Approve は POST /api/offers/{offerId}/approve、Decline は POST /api/offers/{offerId}/decline。
func (h *Handler) Approve(w http.ResponseWriter, r *http.Request) { h.one(w, r, h.uc.Approve) }
func (h *Handler) Decline(w http.ResponseWriter, r *http.Request) { h.one(w, r, h.uc.Decline) }

func (h *Handler) one(w http.ResponseWriter, r *http.Request, f func(ctx context.Context, uid, id string) (Offer, error)) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	o, err := f(r.Context(), uid, r.PathValue("offerId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, offerResponse{Offer: o})
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	var cerr *ConflictError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.As(err, &cerr):
		status := cerr.Status
		if status == 0 {
			status = http.StatusConflict
		}
		if status == http.StatusTooManyRequests {
			if t, perr := time.Parse(time.RFC3339, cerr.Fields["availableAt"]); perr == nil {
				w.Header().Set("Retry-After", strconv.Itoa(max(1, int(time.Until(t).Seconds()+1))))
			}
		}
		httpx.WriteError(w, status, cerr.Code, cerr.Message, cerr.Fields)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "この操作は出品者だけができます", nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりませんでした", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
}

// SeekerOffers は GET /api/items/{itemId}/seeker-offers（出品者。送る前の画面と履歴）。
func (h *Handler) SeekerOffers(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	st, err := h.uc.SeekerOffers(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, st)
}

// SendSeekerOffer は POST /api/items/{itemId}/seeker-offers（出品者。201）。
func (h *Handler) SendSeekerOffer(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body SeekerSendInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	st, err := h.uc.SendSeekerOffer(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, st)
}
