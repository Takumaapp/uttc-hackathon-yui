package dm

import (
	"errors"
	"net/http"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

const (
	defaultThreadLimit  = 20
	maxThreadLimit      = 50
	defaultMessageLimit = 30
	maxMessageLimit     = 100
)

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type threadResponse struct {
	Thread Thread `json:"thread"`
}

type startResponse struct {
	Thread  Thread  `json:"thread"`
	Message Message `json:"message"` // 追加：いま送った最初のメッセージ
}

type messageResponse struct {
	Message Message `json:"message"`
}

// Start は POST /api/items/{itemId}/dm-threads（商品について DM を始める。作ったら 201、すでにあったら 200）。
func (h *Handler) Start(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body StartInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	t, m, created, err := h.uc.Start(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, startResponse{Thread: t, Message: m})
}

// ListMine は GET /api/users/me/dm-threads?itemId=&limit=&cursor=（DM 一覧）。
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	p := ListParams{Limit: defaultThreadLimit}
	if s := httpx.QueryString(q, "itemId", errs); s != nil {
		if id, err := uuid.Parse(*s); err != nil {
			errs["itemId"] = "invalid"
		} else {
			p.ItemID = &id
		}
	}
	if n := httpx.QueryInt(q, "limit", 1, maxThreadLimit, errs); n != nil {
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

// Get は GET /api/dm-threads/{threadId}（スレッド 1 件。追加）。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	t, err := h.uc.Get(r.Context(), uid, r.PathValue("threadId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, threadResponse{Thread: t})
}

// Messages は GET /api/dm-threads/{threadId}/messages?before=|after=<messageId>&limit=30。
func (h *Handler) Messages(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	mq := MessageQuery{Limit: defaultMessageLimit}
	for _, name := range []string{"before", "after"} {
		s := httpx.QueryString(q, name, errs)
		if s == nil {
			continue
		}
		id, err := uuid.Parse(*s)
		if err != nil {
			errs[name] = "invalid"
			continue
		}
		if name == "before" {
			mq.Before = &id
		} else {
			mq.After = &id
		}
	}
	if mq.Before != nil && mq.After != nil {
		errs["after"] = "conflicts_with_before"
	}
	if n := httpx.QueryInt(q, "limit", 1, maxMessageLimit, errs); n != nil {
		mq.Limit = *n
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	page, err := h.uc.Messages(r.Context(), uid, r.PathValue("threadId"), mq)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, page)
}

// Send は POST /api/dm-threads/{threadId}/messages。
func (h *Handler) Send(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body SendInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	m, err := h.uc.Send(r.Context(), uid, r.PathValue("threadId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, messageResponse{Message: m})
}

// MarkRead は POST /api/dm-threads/{threadId}/read（204）。
func (h *Handler) MarkRead(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	if err := h.uc.MarkRead(r.Context(), uid, r.PathValue("threadId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// Escalate は POST /api/dm-threads/{threadId}/messages/{messageId}/escalate（「出品者本人にも聞く」）。
func (h *Handler) Escalate(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	msg, err := h.uc.Escalate(r.Context(), uid, r.PathValue("threadId"), r.PathValue("messageId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, messageResponse{Message: msg})
}

// AutoAnswer は POST /api/dm-threads/{threadId}/messages/{messageId}/auto-answer（買い手の質問に AI が答える）。
// 答えたら 200 と AI のメッセージ、答えなかったら 204。
func (h *Handler) AutoAnswer(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	msg, answered, err := h.uc.AutoAnswer(r.Context(), uid, r.PathValue("threadId"), r.PathValue("messageId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	if !answered {
		w.WriteHeader(http.StatusNoContent)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, messageResponse{Message: msg})
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrSellerCannotStart):
		httpx.WriteError(w, http.StatusForbidden, "SELLER_CANNOT_START_DM", "自分の商品にはメッセージを始められません", nil)
	case errors.Is(err, ErrOnlyBuyerCanEscalate):
		httpx.WriteError(w, http.StatusForbidden, "ONLY_BUYER_CAN_ESCALATE", "購入希望者だけが押せます", nil)
	case errors.Is(err, ErrOnlyBuyerCanAsk):
		httpx.WriteError(w, http.StatusForbidden, "ONLY_BUYER_CAN_ASK", "購入希望者だけが使えます", nil)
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
