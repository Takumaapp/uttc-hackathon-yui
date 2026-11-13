package demand

import (
	"errors"
	"net/http"
	"net/url"

	"github.com/google/uuid"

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

// Rankings は GET /api/demand/rankings（近日ホットなジャンル）。OptionalAuth の後ろで動く。
// ログイン中なら各行に matchesMe（自分の身長 ±5cm・好みに合うか）がつく。
func (h *Handler) Rankings(w http.ResponseWriter, r *http.Request) {
	f, errs := parseRankingFilter(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}

	uid, _ := auth.UID(r.Context()) // 未ログインなら ""
	result, err := h.uc.Rankings(r.Context(), uid, f)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// Index は GET /api/demand/index（ホームの「需要インデックス」）。OptionalAuth の後ろで動く（ゲストも見られる）。
// 全体の集計で、誰の行動かは出さない。
func (h *Handler) Index(w http.ResponseWriter, r *http.Request) {
	result, err := h.uc.DemandIndex(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// Suggest は GET /api/search/suggest?q=&limit=（さがすの検索候補）。OptionalAuth の後ろで動く（ゲストも使える）。
// 候補を出すだけで需要ログは書かない。q が空なら「いま探されている」。
func (h *Handler) Suggest(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	limit := suggestDefaultLimit
	if n := httpx.QueryInt(q, "limit", 1, suggestMaxLimit, errs); n != nil {
		limit = *n
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	result, err := h.uc.Suggest(r.Context(), q.Get("q"), limit)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// LikelyItems は GET /api/users/me/likely-items（あなたが持っていそうな物）。RequireAuth の後ろで動く。
func (h *Handler) LikelyItems(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeError(w, r, ErrLoginRequired)
		return
	}
	result, err := h.uc.LikelyItems(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// RefreshSnapshot は POST /api/internal/jobs/refresh-demand（需要の集計を保存する定期ジョブ）。
// 呼べるのは Cloud Scheduler だけ（main.go の auth.RequireJobCaller で守る）。
func (h *Handler) RefreshSnapshot(w http.ResponseWriter, r *http.Request) {
	result, err := h.uc.RefreshSnapshot(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var ve *WatchValidationError
	if errors.As(err, &ve) {
		httpx.WriteValidationError(w, ve.Fields)
		return
	}
	switch {
	case errors.Is(err, ErrLoginRequired):
		httpx.WriteError(w, http.StatusUnauthorized, "UNAUTHENTICATED", "ログインしてください", nil)
	case errors.Is(err, ErrNotRegistered):
		httpx.WriteError(w, http.StatusForbidden, "USER_NOT_REGISTERED", "ユーザー登録がまだ済んでいません", nil)
	case errors.Is(err, ErrNotFound):
		httpx.WriteError(w, http.StatusNotFound, "NOT_FOUND", "見つかりません", nil)
	case errors.Is(err, ErrWatchLimit):
		httpx.WriteError(w, http.StatusConflict, "WATCH_LIMIT_REACHED", "見張っている服は20件までです。使わないものは見張りをやめてから追加してください", nil)
	default:
		httpx.WriteInternalError(w, r, err)
	}
}

// parseRankingFilter は ?gender=&category=&limit=&sort=people|growth&growthBase=24h|7d&forMe=true を読む。
func parseRankingFilter(q url.Values) (RankingFilter, httpx.FieldErrors) {
	errs := httpx.FieldErrors{}
	f := RankingFilter{
		Gender:     httpx.QueryEnum(q, "gender", []string{"mens", "womens", "unisex"}, errs),
		Category:   httpx.QueryString(q, "category", errs),
		Limit:      defaultLimit,
		Sort:       SortPeople,
		GrowthBase: GrowthBaseWeek,
	}
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		f.Limit = *n
	}
	if s := httpx.QueryEnum(q, "sort", []string{SortPeople, SortGrowth}, errs); s != nil {
		f.Sort = *s
	}
	if s := httpx.QueryEnum(q, "growthBase", []string{GrowthBaseDay, GrowthBaseWeek}, errs); s != nil {
		f.GrowthBase = *s
	}
	switch q.Get("forMe") {
	case "", "false":
	case "true":
		f.ForMe = true
	default:
		errs["forMe"] = "invalid"
	}
	return f, errs
}

// parseSeekerCondition は出品フォームの条件（category は必須、color・gender・heightMin・heightMax は省略できる）。
func parseSeekerCondition(q url.Values) (SeekerCondition, httpx.FieldErrors) {
	errs := httpx.FieldErrors{}
	c := SeekerCondition{GenderTarget: "unisex"}
	if cat := httpx.QueryString(q, "category", errs); cat != nil {
		c.CategoryCode = *cat
	} else if _, bad := errs["category"]; !bad {
		errs["category"] = "required"
	}
	c.ColorCode = httpx.QueryString(q, "color", errs)
	if g := httpx.QueryEnum(q, "gender", []string{"mens", "womens", "unisex"}, errs); g != nil {
		c.GenderTarget = *g
	}
	c.FitHeightMin = httpx.QueryInt(q, "heightMin", 100, 230, errs)
	c.FitHeightMax = httpx.QueryInt(q, "heightMax", 100, 230, errs)
	if v := httpx.QueryEnum(q, "includeMe", []string{"true", "false"}, errs); v != nil {
		c.IncludeMe = *v == "true"
	}
	if c.FitHeightMin != nil && c.FitHeightMax != nil && *c.FitHeightMin > *c.FitHeightMax {
		errs["heightMax"] = "invalid"
	}
	return c, errs
}

// Seekers は GET /api/demand/seekers?category=&color=&gender=&heightMin=&heightMax=&includeMe=（出品フォームの
// 「この条件を探している人 ○人／予算の中心 ¥○」）。RequireAuth の後ろで動く。自分の行動は数えない。
// includeMe=true を付けると自分も数える（さがす画面の「探している人」。ホット・商品の札と同じ数え方）。
func (h *Handler) Seekers(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeError(w, r, ErrLoginRequired)
		return
	}
	c, errs := parseSeekerCondition(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	result, err := h.uc.Seekers(r.Context(), uid, c)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// Highlight は GET /api/users/me/demand-highlight（ホームの「あなた向けの需要（出品のお誘い）」）。RequireAuth の後ろで動く。
func (h *Handler) Highlight(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeError(w, r, ErrLoginRequired)
		return
	}
	result, err := h.uc.Highlight(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// PriceInsight は GET /api/demand/price-insight?category=&color=&gender=&heightMin=&heightMax=&price=
// （出品フォームの価格のグラフと 3 つの作戦。2026-11-01）。条件は Seekers と同じ。RequireAuth の後ろで動く。
// itemId（任意）を付けると、その商品の出品者だけを外して数える（商品の札の「探している人」と同じ人数。2026-11）。
// 自分の行動・自分の出品は数えない。price（300〜9,999,999）は入れた価格で、送れば「¥X なら ○人に届く」を返す。
func (h *Handler) PriceInsight(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeError(w, r, ErrLoginRequired)
		return
	}
	q := r.URL.Query()
	c, errs := parseSeekerCondition(q)
	price := httpx.QueryInt(q, "price", 300, 9999999, errs)
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	// itemId があれば、その商品の「探している人」と同じ数え方にする（商品詳細。PriceInsightForItem）
	var result PriceInsight
	var err error
	if raw := q.Get("itemId"); raw != "" {
		itemID, perr := uuid.Parse(raw)
		if perr != nil {
			httpx.WriteValidationError(w, httpx.FieldErrors{"itemId": "invalid"})
			return
		}
		result, err = h.uc.PriceInsightForItem(r.Context(), uid, itemID, c, price)
	} else {
		result, err = h.uc.PriceInsight(r.Context(), uid, c, price)
	}
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// DemandMap は GET /api/demand/map?dim=color|height&gender=mens|womens（出品者向けの需要マップ）。
// ランキングと同じく OptionalAuth の後ろで動く（ログインしていなくても見られる）。gender を省くと「すべて」。
func (h *Handler) DemandMap(w http.ResponseWriter, r *http.Request) {
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	f := MapFilter{Dim: MapDimColor, Gender: httpx.QueryEnum(q, "gender", []string{"mens", "womens"}, errs)}
	if d := httpx.QueryEnum(q, "dim", []string{MapDimColor, MapDimHeight}, errs); d != nil {
		f.Dim = *d
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	uid, _ := auth.UID(r.Context()) // 未ログインなら ""
	result, err := h.uc.DemandMap(r.Context(), uid, f)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// ---- 見張り・値下げ提案（2026-11-08。api-design.md 4.20 / 4.21）。すべて RequireAuth の後ろで動く ----

func (h *Handler) uid(w http.ResponseWriter, r *http.Request) (string, bool) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeError(w, r, ErrLoginRequired)
	}
	return uid, ok
}

// SaveWatch は POST /api/users/me/watches（201。同じ写真で保存し直すと条件を更新して 200）。
func (h *Handler) SaveWatch(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	var in WatchInput
	if errs := httpx.ReadJSON(w, r, &in); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.SaveWatch(r.Context(), uid, in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// ListWatches は GET /api/users/me/watches。
func (h *Handler) ListWatches(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	items, err := h.uc.ListWatches(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"items": items})
}

// GetWatch は GET /api/users/me/watches/{watchId}。
func (h *Handler) GetWatch(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	res, err := h.uc.GetWatch(r.Context(), uid, r.PathValue("watchId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// DeleteWatch は DELETE /api/users/me/watches/{watchId}（204）。
func (h *Handler) DeleteWatch(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	if err := h.uc.DeleteWatch(r.Context(), uid, r.PathValue("watchId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// PriceHint は GET /api/items/{itemId}/price-hint（出品者本人だけ。出せないときは {"hint": null}）。
func (h *Handler) PriceHint(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	hint, err := h.uc.PriceHint(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]any{"hint": hint})
}

// DismissPriceHint は POST /api/items/{itemId}/price-hint/dismiss（204。「このままにする」）。
func (h *Handler) DismissPriceHint(w http.ResponseWriter, r *http.Request) {
	uid, ok := h.uid(w, r)
	if !ok {
		return
	}
	if err := h.uc.DismissPriceHint(r.Context(), uid, r.PathValue("itemId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}
