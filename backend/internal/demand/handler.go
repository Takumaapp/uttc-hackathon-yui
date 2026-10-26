package demand

import (
	"net/http"
	"net/url"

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

// Rankings は GET /api/demand/rankings（近日ホットなジャンル）。
//
// TODO(matchesMe): ログイン中（auth.UID(r.Context()) が取れる）なら、各行に「自分の身長・性別に合うか」
// （matchesMe）をつける（api-design.md 4.7）。いまは OptionalAuth で uid が取れるようにしただけ。
func (h *Handler) Rankings(w http.ResponseWriter, r *http.Request) {
	f, errs := parseRankingFilter(r.URL.Query())
	if len(errs) > 0 {
		httpx.WriteValidationError(w, errs)
		return
	}

	result, err := h.uc.Rankings(r.Context(), f)
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

// RefreshSnapshot は POST /api/internal/jobs/refresh-demand（需要の集計を保存する定期ジョブ）。
//
// TODO(認証): いまは誰でも呼べる。デプロイ前に必ず、Cloud Scheduler が付ける OIDC トークンを
// 確かめるミドルウェアで守り、決めたサービスアカウント以外は 403 にする（api-design.md 4.12）。
func (h *Handler) RefreshSnapshot(w http.ResponseWriter, r *http.Request) {
	result, err := h.uc.RefreshSnapshot(r.Context())
	if err != nil {
		httpx.WriteInternalError(w, r, err)
		return
	}
	httpx.WriteJSON(w, http.StatusOK, result)
}

func parseRankingFilter(q url.Values) (RankingFilter, httpx.FieldErrors) {
	errs := httpx.FieldErrors{}
	f := RankingFilter{
		Gender:   httpx.QueryEnum(q, "gender", []string{"mens", "womens", "unisex"}, errs),
		Category: httpx.QueryString(q, "category", errs),
		Limit:    defaultLimit,
	}
	if n := httpx.QueryInt(q, "limit", 1, maxLimit, errs); n != nil {
		f.Limit = *n
	}
	return f, errs
}
