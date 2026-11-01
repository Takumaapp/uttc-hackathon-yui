package wanted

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

// List は GET /api/wanted-posts?category=&limit=&cursor=（ログインなしでも読める）。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context())
	errs := httpx.FieldErrors{}
	q := r.URL.Query()
	category := httpx.QueryString(q, "category", errs)
	limit, cursor := pageParams(r, errs)
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.List(r.Context(), uid, category, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// ListMine は GET /api/users/me/wanted-posts?limit=&cursor=（自分の投稿。閉じた・期限切れも入る）。
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	errs := httpx.FieldErrors{}
	limit, cursor := pageParams(r, errs)
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.ListMine(r.Context(), uid, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Create は POST /api/wanted-posts（201）。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body CreateInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.Create(r.Context(), uid, body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

// Close は POST /api/wanted-posts/{postId}/close（書いた人だけ。200 で閉じた投稿を返す）。
func (h *Handler) Close(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	p, err := h.uc.Close(r.Context(), uid, r.PathValue("postId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]Post{"post": p})
}

func pageParams(r *http.Request, errs httpx.FieldErrors) (int, *Cursor) {
	q := r.URL.Query()
	limit := defaultLimit
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		limit = *n
	}
	var cursor *Cursor
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil {
			errs["cursor"] = "invalid"
		} else {
			cursor = &c
		}
	}
	return limit, cursor
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	var rej *RejectedError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.As(err, &rej):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "WANTED_POST_REJECTED", rej.Message, map[string]string{rej.Field: "contact_info"})
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrTooManyOpen):
		httpx.WriteError(w, http.StatusConflict, "TOO_MANY_OPEN_POSTS",
			"受付中の「探してます」は5件までです。見つかった・もういらない投稿を閉じてから書いてください", nil)
	case errors.Is(err, ErrDailyLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "「探してます」は1日10件までです。明日また書いてください", nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりませんでした", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
}
