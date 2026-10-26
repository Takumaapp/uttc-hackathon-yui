package user

import (
	"errors"
	"net/http"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

// どのハンドラーも auth.RequireAuth の後ろで動く（main.go）。uid は context から取り出す。
type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type userResponse struct {
	User Me `json:"user"`
}

type settingsResponse struct {
	Settings Settings `json:"settings"`
}

// Register は POST /api/auth/register。作ったら 201、すでにいたら 200。
func (h *Handler) Register(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body struct {
		DisplayName string `json:"displayName"`
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}

	me, created, err := h.uc.Register(r.Context(), uid, body.DisplayName)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, userResponse{User: me})
}

// GetMe は GET /api/users/me。
func (h *Handler) GetMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	me, err := h.uc.GetMe(r.Context(), uid)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, userResponse{User: me})
}

// UpdateMe は PATCH /api/users/me（プロフィール・初期設定）。
func (h *Handler) UpdateMe(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ProfileUpdate
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}

	me, err := h.uc.UpdateProfile(r.Context(), uid, body)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, userResponse{User: me})
}

// UpdateSettings は PATCH /api/users/me/settings（通知の頻度・需要に含めない設定）。
func (h *Handler) UpdateSettings(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body SettingsUpdate
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}

	s, err := h.uc.UpdateSettings(r.Context(), uid, body)
	if err != nil {
		h.writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, settingsResponse{Settings: s})
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func (h *Handler) writeError(w http.ResponseWriter, r *http.Request, err error) {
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
