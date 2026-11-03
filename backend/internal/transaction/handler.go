package transaction

import (
	"context"
	"errors"
	"net/http"
	"strconv"
	"time"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

const (
	defaultLimit = 20
	maxLimit     = 50
)

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type transactionResponse struct {
	Transaction Transaction `json:"transaction"`
}

type detailResponse struct {
	Transaction Transaction `json:"transaction"`
	Reviews     []Review    `json:"reviews"`
}

type reviewResponse struct {
	Transaction Transaction `json:"transaction"`
	Review      Review      `json:"review"`
}

// Purchase は POST /api/items/{itemId}/purchase（購入。疑似決済）。
func (h *Handler) Purchase(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body PurchaseInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	t, err := h.uc.Purchase(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, transactionResponse{Transaction: t})
}

// ListMine は GET /api/users/me/transactions?role=buyer|seller&status=active|completed。
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	p := ListParams{Limit: defaultLimit}
	if role := httpx.QueryEnum(q, "role", []string{RoleBuyer, RoleSeller}, errs); role != nil {
		p.Role = *role
	} else if _, bad := errs["role"]; !bad {
		errs["role"] = "required"
	}
	if s := httpx.QueryEnum(q, "status", []string{"active", "completed"}, errs); s != nil {
		completed := *s == "completed"
		p.Completed = &completed
	}
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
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

// Get は GET /api/transactions/{txId}（取引画面）。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	t, reviews, err := h.uc.Get(r.Context(), uid, r.PathValue("txId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, detailResponse{Transaction: t, Reviews: reviews})
}

// Ship は POST /api/transactions/{txId}/ship（発送しました。出品者）。
func (h *Handler) Ship(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ShipInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	t, err := h.uc.Ship(r.Context(), uid, r.PathValue("txId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, transactionResponse{Transaction: t})
}

// SetTracking は PUT /api/transactions/{txId}/tracking（運送会社と追跡番号を入れる・直す。出品者）。
func (h *Handler) SetTracking(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body TrackingInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	t, err := h.uc.SetTracking(r.Context(), uid, r.PathValue("txId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, transactionResponse{Transaction: t})
}

// Receive は POST /api/transactions/{txId}/receive（受け取りました ＋ 出品者の評価。買い手）。
func (h *Handler) Receive(w http.ResponseWriter, r *http.Request) {
	h.review(w, r, h.uc.Receive)
}

// SellerReview は POST /api/transactions/{txId}/seller-review（買い手を評価して取引完了。出品者）。
func (h *Handler) SellerReview(w http.ResponseWriter, r *http.Request) {
	h.review(w, r, h.uc.SellerReview)
}

type reviewFunc func(ctx context.Context, uid, txID string, in ReviewInput) (Transaction, Review, error)

func (h *Handler) review(w http.ResponseWriter, r *http.Request, fn reviewFunc) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ReviewInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	t, rv, err := fn(r.Context(), uid, r.PathValue("txId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, reviewResponse{Transaction: t, Review: rv})
}

// RemindReceive は POST /api/transactions/{txId}/remind-receive（受け取り評価のお願い。出品者）。
func (h *Handler) RemindReceive(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	t, err := h.uc.RemindReceive(r.Context(), uid, r.PathValue("txId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, transactionResponse{Transaction: t})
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
			if at := cerr.Fields["availableAt"]; at != "" {
				if t, err := time.Parse(time.RFC3339, at); err == nil {
					w.Header().Set("Retry-After", strconv.Itoa(max(1, int(time.Until(t).Seconds()+1))))
				}
			}
		}
		httpx.WriteError(w, status, cerr.Code, cerr.Message, cerr.Fields)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "この操作はできません", nil)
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

// Balance は GET /api/users/me/balance（売上金と出入りの履歴）。
func (h *Handler) Balance(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	res, err := h.uc.Balance(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
