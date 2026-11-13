package ai

import (
	"errors"
	"io"
	"net/http"
	"strings"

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
		MediaIDs []string   `json:"mediaIds"`
		Hint     *DraftHint `json:"hint"` // 任意。出品者が確認した対象・合う身長（文章をこれに合わせる）
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.DraftFromPhotos(r.Context(), uid, body.MediaIDs, body.Hint)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// DraftFromVideo は POST /api/ai/listing-drafts/video（しゃべるだけ出品。動画の解析は数十秒かかることがある）。
// 解析が終わるまでこのリクエストの中で待ち、下書きをそのまま返す（Cloud Run は応答のあと CPU を止めるため、裏では動かさない）。
func (h *Handler) DraftFromVideo(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	var body struct {
		MediaID string     `json:"mediaId"`
		Hint    *DraftHint `json:"hint"` // 任意。プロフィール由来のゆるいヒント（写真と同じ）
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.DraftFromVideo(r.Context(), uid, body.MediaID, body.Hint)
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, ErrForbidden):
		httpx.WriteError(w, http.StatusForbidden, "FORBIDDEN", "この動画は使えません", nil)
	case errors.Is(err, ErrVideoRateLimited):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED",
			"動画からのAIの下書きは1時間に10回までです。しばらくしてからお試しください", nil)
	default:
		writeError(w, r, err)
	}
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

// NormalizeHandler は POST /api/ai/normalize-search（キーワードの正規化の確認・デモ用。api-design.md 4.11）。
// 検索（GET /api/items）の中でも同じ Normalizer を使う。
type NormalizeHandler struct {
	n     *Normalizer
	users UserDirectory
}

func NewNormalizeHandler(n *Normalizer, users UserDirectory) *NormalizeHandler {
	return &NormalizeHandler{n: n, users: users}
}

func (h *NormalizeHandler) Normalize(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	var body struct {
		Keyword string `json:"keyword"`
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	userID, found, err := h.users.UserIDByFirebaseUID(r.Context(), uid)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	if !found {
		writeError(w, r, ErrNotRegistered)
		return
	}
	res, err := h.n.NormalizeForUser(r.Context(), userID, body.Keyword)
	if errors.Is(err, ErrInvalidKeyword) {
		httpx.WriteValidationError(w, httpx.FieldErrors{"keyword": "invalid"})
		return
	}
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// PriceHandler は GET /api/items/{itemId}/price-suggestion（自分の出品中の商品への価格提案）。
type PriceHandler struct {
	a *PriceAdvisor
}

func NewPriceHandler(a *PriceAdvisor) *PriceHandler {
	return &PriceHandler{a: a}
}

func (h *PriceHandler) Suggest(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	res, err := h.a.Suggest(r.Context(), uid, r.PathValue("itemId"))
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, ErrPriceNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "商品が見つかりません", nil)
	case errors.Is(err, ErrPriceNotListed):
		httpx.WriteError(w, http.StatusConflict, "ITEM_NOT_LISTED", "価格提案は出品中の商品だけです", nil)
	default:
		writeError(w, r, err)
	}
}

// OfficialInfoHandler は POST /api/ai/official-info（出品のときに、公式の情報を Google 検索つきの Gemini で調べる）。
type OfficialInfoHandler struct {
	f *OfficialInfoFinder
}

func NewOfficialInfoHandler(f *OfficialInfoFinder) *OfficialInfoHandler {
	return &OfficialInfoHandler{f: f}
}

func (h *OfficialInfoHandler) Find(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	var body OfficialInfoInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.f.Find(r.Context(), uid, body)
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, ErrOfficialInfoUserLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED",
			"公式の情報を調べるのは1時間に10回までです。しばらくしてからお試しください", nil)
	case errors.Is(err, ErrOfficialInfoDailyLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "DAILY_LIMIT_REACHED",
			"今日はアプリ全体で、公式の情報を調べられる回数の上限に達しました。明日またお試しください", nil)
	case errors.Is(err, ErrUnavailable):
		httpx.WriteError(w, http.StatusBadGateway, "AI_UNAVAILABLE",
			"公式の情報を調べられませんでした。もう一度試すか、説明はそのまま手で書いてください", nil)
	default:
		writeError(w, r, err)
	}
}

// ReferencePriceHandler は POST /api/ai/reference-price（新品参考価格。Google 検索つきの Gemini で調べる）。
type ReferencePriceHandler struct {
	f *ReferencePriceFinder
}

func NewReferencePriceHandler(f *ReferencePriceFinder) *ReferencePriceHandler {
	return &ReferencePriceHandler{f: f}
}

func (h *ReferencePriceHandler) Find(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	var body ReferencePriceInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.f.Find(r.Context(), uid, body)
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, ErrOfficialInfoUserLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED",
			"新品の参考価格を調べるのは1時間に20回までです。しばらくしてからお試しください", nil)
	case errors.Is(err, ErrOfficialInfoDailyLimit):
		httpx.WriteError(w, http.StatusTooManyRequests, "DAILY_LIMIT_REACHED",
			"今日はアプリ全体で、新品の参考価格を調べられる回数の上限に達しました。明日またお試しください", nil)
	case errors.Is(err, ErrUnavailable):
		httpx.WriteError(w, http.StatusBadGateway, "AI_UNAVAILABLE",
			"新品の参考価格を調べられませんでした。参考価格なしでも出品できます", nil)
	default:
		writeError(w, r, err)
	}
}

// VoiceHandler は POST /api/ai/voice-search（声で探す。短い音声を文字にして、絞り込み条件に直す）。
// 音声は multipart の "audio"、または Content-Type が audio/* の本文そのまま。保存はしない。
type VoiceHandler struct {
	v *VoiceSearcher
}

func NewVoiceHandler(v *VoiceSearcher) *VoiceHandler {
	return &VoiceHandler{v: v}
}

func (h *VoiceHandler) Search(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
		return
	}
	// multipart の枠の分だけ上限を少し大きくする（音声そのものは VoiceMaxAudioBytes まで）
	r.Body = http.MaxBytesReader(w, r.Body, VoiceMaxAudioBytes+64<<10)
	mime, audio, err := readVoiceBody(r)
	var tooLarge *http.MaxBytesError
	switch {
	case errors.As(err, &tooLarge) || len(audio) > VoiceMaxAudioBytes:
		httpx.WriteError(w, http.StatusRequestEntityTooLarge, "AUDIO_TOO_LARGE",
			"音声が長すぎます。15秒以内で、もう一度話してください", nil)
		return
	case err != nil:
		httpx.WriteError(w, http.StatusBadRequest, "INVALID_AUDIO", "音声を読み取れませんでした。もう一度お試しください", nil)
		return
	}

	res, err := h.v.Search(r.Context(), uid, mime, audio)
	switch {
	case err == nil:
		httpx.WriteJSON(w, http.StatusOK, res)
	case errors.Is(err, ErrVoiceAudio):
		httpx.WriteError(w, http.StatusBadRequest, "INVALID_AUDIO", "この形式の音声は使えません。キーワードで探してください", nil)
	case errors.Is(err, ErrVoiceNotUnderstood):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "VOICE_NOT_UNDERSTOOD",
			"うまく聞き取れませんでした。もう一度、ゆっくり話してみてください", nil)
	case errors.Is(err, ErrVoiceRateLimited):
		httpx.WriteError(w, http.StatusTooManyRequests, "RATE_LIMITED",
			"声での検索は1分に10回までです。少し待ってからお試しください", nil)
	case errors.Is(err, ErrUnavailable):
		httpx.WriteError(w, http.StatusBadGateway, "AI_UNAVAILABLE",
			"声の聞き取りに失敗しました。もう一度試すか、キーワードで探してください", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

// readVoiceBody は音声の形式（MIME）と中身を取り出す。
func readVoiceBody(r *http.Request) (string, []byte, error) {
	ct := r.Header.Get("Content-Type")
	if strings.HasPrefix(strings.ToLower(ct), "multipart/form-data") {
		if err := r.ParseMultipartForm(1 << 20); err != nil {
			return "", nil, err
		}
		f, hdr, err := r.FormFile("audio")
		if err != nil {
			return "", nil, err
		}
		defer f.Close()
		b, err := io.ReadAll(io.LimitReader(f, VoiceMaxAudioBytes+1))
		return hdr.Header.Get("Content-Type"), b, err
	}
	b, err := io.ReadAll(r.Body)
	return ct, b, err
}
