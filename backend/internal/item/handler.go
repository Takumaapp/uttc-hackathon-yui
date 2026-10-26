package item

import (
	"net/http"
	"net/url"
	"unicode/utf8"

	"github.com/uttc-hackathon/backend/internal/platform/httpx"
)

const (
	defaultLimit     = 20
	maxLimit         = 50
	maxKeywordLength = 100
	maxMaterials     = 13 // 素材をいくつまで同時に選べるか（重複をまとめたあとの数）
)

// materialCodes は素材の選択肢。materials マスタ（db/migrations/001_init.up.sql）と同じ中身にする。
// マスタはマイグレーションでしか変わらないので、毎回 DB に聞かず、gender と同じように Go に書いておく。
// マスタに素材を足したら、ここにも足す。
var materialCodes = []string{
	"cotton", "wool", "cashmere", "linen", "denim", "leather", "suede",
	"nylon", "polyester", "fleece", "corduroy", "canvas", "other",
}

type Handler struct {
	uc *Usecase
}

func NewHandler(uc *Usecase) *Handler {
	return &Handler{uc: uc}
}

// List は GET /api/items（検索・一覧）。
func (h *Handler) List(w http.ResponseWriter, r *http.Request) {
	params, errs := parseSearchParams(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}

	result, err := h.uc.Search(r.Context(), params)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// parseSearchParams はクエリ文字列を読み、形がおかしい項目を errs に集める。
// 1 つずつではなく、おかしい項目をまとめて返す（画面が全部の項目に一度にエラーを出せるように）。
func parseSearchParams(q url.Values) (SearchParams, httpx.FieldErrors) {
	errs := httpx.FieldErrors{}
	p := SearchParams{
		Keyword:      httpx.QueryString(q, "q", errs),
		Category:     httpx.QueryString(q, "category", errs),
		Color:        httpx.QueryString(q, "color", errs),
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

	if s := httpx.QueryEnum(q, "sort", []string{"new", "price_asc", "price_desc", "likes"}, errs); s != nil {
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
