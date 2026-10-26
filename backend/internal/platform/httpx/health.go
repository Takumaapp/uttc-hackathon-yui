package httpx

import (
	"context"
	"net/http"
	"time"
)

// Pinger は DB に「生きてる？」と聞けるもの（*pgxpool.Pool がこれを満たす）。
type Pinger interface {
	Ping(ctx context.Context) error
}

// Health は GET /api/health。サーバーだけでなく DB にもつながるかを確かめる。
// DB に届かないときは 503 を返し、Cloud Run やデプロイ後の確認で異常に気づけるようにする。
func Health(db Pinger) http.HandlerFunc {
	return func(w http.ResponseWriter, r *http.Request) {
		ctx, cancel := context.WithTimeout(r.Context(), 2*time.Second)
		defer cancel()

		if err := db.Ping(ctx); err != nil {
			WriteJSON(w, http.StatusServiceUnavailable, map[string]string{"status": "unavailable", "db": "error"})
			return
		}
		WriteJSON(w, http.StatusOK, map[string]string{"status": "ok", "db": "ok"})
	}
}
