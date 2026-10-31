package comment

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

// List は GET /api/items/{itemId}/comments?limit=&cursor=（ログインなしでも読める）。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context())
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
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
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.List(r.Context(), uid, r.PathValue("itemId"), cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Post は POST /api/items/{itemId}/comments（201。AI が答えたら aiAnswer に入る）。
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
	res, err := h.uc.Post(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, res)
}

// Delete は DELETE /api/comments/{commentId}（204）。
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	if err := h.uc.Delete(r.Context(), uid, r.PathValue("commentId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Report は POST /api/comments/{commentId}/report（204。ボディは省略可）。
func (h *Handler) Report(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ReportInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	if err := h.uc.Report(r.Context(), uid, r.PathValue("commentId"), body); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Like は PUT /api/comments/{commentId}/like、Unlike は DELETE（どちらも 200 { liked, likeCount }）。
func (h *Handler) Like(w http.ResponseWriter, r *http.Request)   { h.like(w, r, true) }
func (h *Handler) Unlike(w http.ResponseWriter, r *http.Request) { h.like(w, r, false) }

func (h *Handler) like(w http.ResponseWriter, r *http.Request, on bool) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	f := h.uc.Unlike
	if on {
		f = h.uc.Like
	}
	res, err := f(r.Context(), uid, r.PathValue("commentId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	var rej *RejectedError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.As(err, &rej):
		// 投稿の前のチェックで止めた。message はそのまま画面に出せるやさしい文。fields.body に理由
		httpx.WriteError(w, http.StatusUnprocessableEntity, "COMMENT_REJECTED", rej.Message, map[string]string{"body": rej.Reason})
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "このコメントは消せません", nil)
	case errors.Is(err, ErrCannotLikeOwn):
		httpx.WriteError(w, http.StatusConflict, "CANNOT_LIKE_OWN_COMMENT", "自分のコメントにはいいねできません", nil)
	case errors.Is(err, ErrCannotLikeAI):
		httpx.WriteError(w, http.StatusConflict, "CANNOT_LIKE_AI_ANSWER", "AIの回答にはいいねできません", nil)
	case errors.Is(err, ErrRateLimited):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED", "短い時間にたくさん書き込みました。少し時間をおいてからお試しください", nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりませんでした", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

// writeUnauthenticated は、RequireAuth を付け忘れたときの保険（ふつうはここに来ない）。
func writeUnauthenticated(w http.ResponseWriter) {
	httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
}
