package notification

import (
	"errors"
	"net/http"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

const (
	defaultListLimit = 20
	maxListLimit     = 50
)

// Handler は通知の API（api-design.md 4.8）。
type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type countResponse struct {
	Count int `json:"count"`
}

type readResponse struct {
	UnreadCount int `json:"unreadCount"`
}

// List は GET /api/notifications?limit=&cursor=（自分の通知。新しい順）。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	p := ListParams{Limit: defaultListLimit}
	if n := httpx.QueryInt(q, "limit", 1, maxListLimit, errs); n != nil {
		p.Limit = *n
	}
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil {
			errs["cursor"] = "invalid"
		} else {
			p.Cursor = &c
		}
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.List(r.Context(), uid, p)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// UnreadCount は GET /api/notifications/unread-count（ベルの数字）。
func (h *Handler) UnreadCount(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	n, err := h.uc.UnreadCount(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, countResponse{Count: n})
}

// MarkRead は POST /api/notifications/read（{"ids":[...]} か {"all":true}）。レスポンスは残りの未読の数。
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ReadInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	n, err := h.uc.MarkRead(r.Context(), uid, body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, readResponse{UnreadCount: n})
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

// writeUnauthenticated は、RequireAuth を付け忘れたときの保険（ふつうはここに来ない）。
func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
}
