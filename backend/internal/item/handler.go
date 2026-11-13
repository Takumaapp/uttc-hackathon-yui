package item

import (
	"errors"
	"net/http"
	"net/url"
	"slices"
	"unicode/utf8"

	"github.com/uttc-hackathon/backend/internal/platform/auth"
	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

const (
	defaultLimit     = 20
	maxLimit         = 50
	maxKeywordLength = 100
	maxMaterials     = 13 // 素材をいくつまで同時に選べるか（重複をまとめたあとの数）
)

// materialCodes は素材の選択肢。materials マスタ（db/migrations/001_init.up.sql）と同じ中身にする。
// 検索のクエリは数が多く、毎回 DB に聞くほどではないので、gender と同じように Go に書いておく。
// マスタに素材を足したら、ここにも足す（出品の入力チェックは DB のマスタを読むので、そちらは直さなくてよい）。
var materialCodes = []string{
	"cotton", "wool", "cashmere", "linen", "denim", "leather", "suede",
	"nylon", "polyester", "fleece", "corduroy", "canvas", "other",
}

// colorCodes は色の選択肢。colors マスタ（001・002 のマイグレーション）と同じ中身にする（理由は materialCodes と同じ）。
// 色は複数選べる（?color=black,navy）。どれか 1 つに当てはまる商品が出る。
var colorCodes = []string{
	"black", "white", "gray", "navy", "blue", "green", "khaki", "beige", "brown",
	"red", "pink", "yellow", "purple", "orange", "silver", "gold", "multi",
}

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

type itemResponse struct {
	Item Detail `json:"item"`
}

// List は GET /api/items（検索・一覧）。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	params, errs := parseSearchParams(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}

	uid, _ := auth.UID(r.Context()) // 未ログインなら ""（需要ログは記録しない）
	result, err := h.uc.Search(r.Context(), uid, params)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// Get は GET /api/items/{itemId}（商品詳細）。OptionalAuth の後ろで動く（ログインしていれば「自分の商品か」がわかる）。
func (h *Handler) Get(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context()) // 未ログインなら ""
	d, err := h.uc.GetItem(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, itemResponse{Item: d})
}

// Create は POST /api/items（出品・スタンバイ登録）。
func (h *Handler) Create(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ItemInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	d, err := h.uc.CreateItem(r.Context(), uid, body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, itemResponse{Item: d})
}

// Update は PATCH /api/items/{itemId}（編集・出品・出品の取り下げ）。
func (h *Handler) Update(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body ItemInput
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	d, err := h.uc.UpdateItem(r.Context(), uid, r.PathValue("itemId"), body)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, itemResponse{Item: d})
}

// Delete は DELETE /api/items/{itemId}。成功したら 204（中身なし）。
func (h *Handler) Delete(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	if err := h.uc.DeleteItem(r.Context(), uid, r.PathValue("itemId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// ListMine は GET /api/users/me/items?status=listed|standby|sold（自分の出品）。
func (h *Handler) ListMine(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	status := httpx.QueryEnum(q, "status", []string{StatusListed, StatusStandby, StatusSold}, errs)
	limit := defaultLimit
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		limit = *n
	}
	var cursor *Cursor
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil || c.Sort != sortMine {
			errs["cursor"] = "invalid"
		} else {
			cursor = &c
		}
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}

	result, err := h.uc.ListMyItems(r.Context(), uid, status, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// RequestUploads は POST /api/media/upload-urls（写真・動画を送る URL を発行する）。
func (h *Handler) RequestUploads(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var body struct {
		Files []UploadFile `json:"files"`
	}
	if errs := httpx.ReadJSON(w, r, &body); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	uploads, err := h.uc.RequestUploads(r.Context(), uid, body.Files)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusCreated, map[string][]Upload{"uploads": uploads})
}

// CompleteUpload は POST /api/media/{mediaId}/complete（「送り終わった」）。
func (h *Handler) CompleteUpload(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	m, err := h.uc.CompleteUpload(r.Context(), uid, r.PathValue("mediaId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string]MediaView{"media": m})
}

// Categories は GET /api/categories（親カテゴリの下に子カテゴリ）。
func (h *Handler) Categories(w http.ResponseWriter, r *http.Request) {
	m, err := h.uc.Masters(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]Category{"categories": CategoryTree(m.Categories)})
}

// Colors は GET /api/colors。
func (h *Handler) Colors(w http.ResponseWriter, r *http.Request) {
	m, err := h.uc.Masters(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]ColorRef{"colors": m.Colors})
}

// Materials は GET /api/materials（api-design.md 4.2 に追加）。
func (h *Handler) Materials(w http.ResponseWriter, r *http.Request) {
	m, err := h.uc.Masters(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, map[string][]CodeName{"materials": m.Materials})
}

// writeError は usecase のエラーを HTTP のステータスと共通のエラー形式に置きかえる。
func writeError(w http.ResponseWriter, r *http.Request, err error) {
	var verr *ValidationError
	var cerr *ConflictError
	var perr *ProhibitedError
	switch {
	case errors.As(err, &verr):
		httpx.WriteValidationError(w, verr.Fields)
	case errors.As(err, &cerr):
		httpx.WriteError(w, http.StatusConflict, cerr.Code, cerr.Message, nil)
	case errors.As(err, &perr):
		httpx.WriteError(w, http.StatusUnprocessableEntity, "LISTING_BLOCKED", perr.Message(), nil)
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

// parseSearchParams はクエリ文字列を読み、形がおかしい項目を errs に集める。
// 1 つずつではなく、おかしい項目をまとめて返す（画面が全部の項目に一度にエラーを出せるように）。
func parseSearchParams(q url.Values) (SearchParams, httpx.FieldErrors) {
	errs := httpx.FieldErrors{}
	p := SearchParams{
		Keyword:      httpx.QueryString(q, "q", errs),
		Category:     httpx.QueryString(q, "category", errs),
		Colors:       httpx.QueryEnumList(q, "color", colorCodes, errs),
		Size:         httpx.QueryString(q, "size", errs),
		Height:       httpx.QueryInt(q, "height", 100, 230, errs),
		Gender:       httpx.QueryEnum(q, "gender", []string{"mens", "womens", "unisex"}, errs),
		Materials:    httpx.QueryEnumList(q, "material", materialCodes, errs),
		ConditionMin: httpx.QueryInt(q, "conditionMin", 1, 6, errs),
		PriceMin:     httpx.QueryInt(q, "priceMin", 0, 9_999_999, errs),
		PriceMax:     httpx.QueryInt(q, "priceMax", 0, 9_999_999, errs),
		Sort:         SortNew,
		Limit:        defaultLimit,
	}

	if p.Keyword != nil && utf8.RuneCountInString(*p.Keyword) > maxKeywordLength {
		errs["q"] = "too_long"
	}
	// いまは選択肢が 13 種なので、重複をまとめたあとは必ず 13 個以下になる。素材が増えたときの歯止め。
	if len(p.Materials) > maxMaterials {
		errs["material"] = "too_many"
		p.Materials = nil
	}
	if p.PriceMin != nil && p.PriceMax != nil && *p.PriceMin > *p.PriceMax {
		errs["priceMin"] = "greater_than_price_max"
	}

	switch q.Get("includeSold") {
	case "", "false":
	case "true":
		p.IncludeSold = true
	default:
		errs["includeSold"] = "invalid"
	}

	if s := httpx.QueryEnum(q, "sort", sorts, errs); s != nil {
		p.Sort = Sort(*s)
	}
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		p.Limit = *n
	}

	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		switch {
		case err != nil:
			errs["cursor"] = "invalid"
		case c.Sort != p.Sort:
			// 並び順を変えたら 1 ページ目から読み直す必要がある
			errs["cursor"] = "sort_mismatch"
		default:
			p.Cursor = &c
		}
	}

	return p, errs
}

// =========================================================
// いいね・保存（api-design.md 4.5）
// =========================================================

// Like は PUT /api/items/{itemId}/like。ボディは省略可（{"source": "search" | "feed" | "detail"}）。
func (h *Handler) Like(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, func(uid, itemID string, in ReactionInput) (any, error) {
		return h.uc.Like(r.Context(), uid, itemID, in)
	})
}

// Unlike は DELETE /api/items/{itemId}/like。
func (h *Handler) Unlike(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, func(uid, itemID string, _ ReactionInput) (any, error) { return h.uc.Unlike(r.Context(), uid, itemID) })
}

// Save は PUT /api/items/{itemId}/save（商品の保存＝ブックマーク。本人にしか見えない）。
func (h *Handler) Save(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, func(uid, itemID string, in ReactionInput) (any, error) {
		return h.uc.Save(r.Context(), uid, itemID, in)
	})
}

// Unsave は DELETE /api/items/{itemId}/save。
func (h *Handler) Unsave(w http.ResponseWriter, r *http.Request) {
	h.react(w, r, func(uid, itemID string, _ ReactionInput) (any, error) { return h.uc.Unsave(r.Context(), uid, itemID) })
}

// FeedView は POST /api/items/{itemId}/views（動画フィードで 2 秒見た。閲覧数だけを数える）。成功は 204。
func (h *Handler) FeedView(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	if err := h.uc.RecordFeedView(r.Context(), uid, r.PathValue("itemId")); err != nil {
		writeError(w, r, err)
		return
	}
	w.WriteHeader(http.StatusNoContent)
}

// react はいいね・保存の 4 つの API に共通の手順（ログインの確認・ボディの読み取り・エラーの変換）。
func (h *Handler) react(w http.ResponseWriter, r *http.Request, do func(uid, itemID string, in ReactionInput) (any, error)) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	var in ReactionInput
	if errs := httpx.ReadJSON(w, r, &in); errs != nil {
		httpx.WriteValidationError(w, errs)
		return
	}
	if in.Source != nil && !slices.Contains(reactionSources, *in.Source) {
		httpx.WriteValidationError(w, httpx.FieldErrors{"source": "invalid"})
		return
	}
	result, err := do(uid, r.PathValue("itemId"), in)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// ListLikes は GET /api/users/me/likes（いいねした商品）。
func (h *Handler) ListLikes(w http.ResponseWriter, r *http.Request) {
	h.listReacted(w, r, reactionLike)
}

// ListSaved は GET /api/users/me/saved-items（保存した商品。本人だけ）。
func (h *Handler) ListSaved(w http.ResponseWriter, r *http.Request) {
	h.listReacted(w, r, reactionSave)
}

func (h *Handler) listReacted(w http.ResponseWriter, r *http.Request, kind string) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	limit := defaultLimit
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		limit = *n
	}
	var cursor *Cursor
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil || c.Sort != sortReacted {
			errs["cursor"] = "invalid"
		} else {
			cursor = &c
		}
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	result, err := h.uc.ListReacted(r.Context(), uid, kind, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// FromMySearches は GET /api/feed/from-my-searches（あなたの検索から生まれた新着。本人だけ）。
func (h *Handler) FromMySearches(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	result, err := h.uc.FromMySearches(r.Context(), uid)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// ListPurchased は GET /api/users/me/purchased-items?limit=&cursor=（自分が買って取引が完了した服。マイページの「買った服」）。
func (h *Handler) ListPurchased(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	q := r.URL.Query()
	errs := httpx.FieldErrors{}
	limit := defaultLimit
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		limit = *n
	}
	var cursor *Cursor
	if s := httpx.QueryString(q, "cursor", errs); s != nil {
		c, err := DecodeCursor(*s)
		if err != nil || c.Sort != sortPurchased {
			errs["cursor"] = "invalid"
		} else {
			cursor = &c
		}
	}
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	res, err := h.uc.ListPurchased(r.Context(), uid, cursor, limit)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// Relist は POST /api/items/{itemId}/relist（買った服からワンタップで下書きを作る。新しく作ったら 201、前の下書きなら 200）。
func (h *Handler) Relist(w http.ResponseWriter, r *http.Request) {
	uid, ok := auth.UID(r.Context())
	if !ok {
		writeUnauthenticated(w)
		return
	}
	res, err := h.uc.Relist(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	status := http.StatusOK
	if res.Created {
		status = http.StatusCreated
	}
	httpx.WriteJSON(w, status, res)
}

// Recommendations は GET /api/items/{itemId}/recommendations（商品詳細の下の「一緒に見られている商品」「似た商品」）。
// 商品詳細と同じく OptionalAuth の後ろで動く（ログインしていれば本人の商品・本人の行動を除く）。
func (h *Handler) Recommendations(w http.ResponseWriter, r *http.Request) {
	uid, _ := auth.UID(r.Context())
	res, err := h.uc.Recommendations(r.Context(), uid, r.PathValue("itemId"))
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}

// SimilarSearch は GET /api/items/similar-search（検索が 0 件のときの「条件を少しゆるめた似た商品」）。
// クエリは GET /api/items と同じ（sort・limit・cursor・includeSold は読むが使わない）。
func (h *Handler) SimilarSearch(w http.ResponseWriter, r *http.Request) {
	params, errs := parseSearchParams(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}
	uid, _ := auth.UID(r.Context())
	res, err := h.uc.SimilarSearch(r.Context(), uid, params)
	if err != nil {
		writeError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, res)
}
