package demand

import (
	"context"
	"fmt"
	"log/slog"
	"sort"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// 売りどきアラート（2026-11-01。api-design.md 4.15、requirements.md「売りどきアラート・ワンタップ再出品の決定事項」）。
// 需要の集計の定期ジョブ（POST /api/internal/jobs/refresh-demand。15 分ごと）の中で、同期的に行う
// （Cloud Run は応答のあと CPU を絞るので goroutine は使わない）。
//
// きまり（sellTimingRise）：このアプリで買って取引が完了した服の「探している人」（持ち主は数えない）が
//   - いま 3 人以上 で、
//   - 7 日前（の時点の 30 日間）が 3 人以上なら、そこから 1.5 倍以上（+50% 以上）
//   - 7 日前が 3 人未満なら、いま 5 人以上（「少数」から、はっきり増えた）
// 上限：同じ服は 14 日に 1 回、1 人 1 日（日本時間）1 件（いちばん人数の多い服）。お知らせをオフにした人には送らない。
// 「需要に含めない」（003 の demand_opt_out）は「自分の検索を数えない」設定で、ほかの人の需要を知らせるこのお知らせとは別なので、
// 見ない（オフにしたい人は「持っていそうな物」のお知らせの設定をオフにする）。

const (
	sellTimingMinPeople     = 3   // いまの人数の下限（k = 3 と同じ。少数のうちは知らせない）
	sellTimingFromFewPeople = 5   // 7 日前が少数だったとき、いま何人なら「はっきり増えた」か
	sellTimingCandidates    = 500 // 1 回のジョブで見る買った服の数（新しく受け取った服から）
)

// SellTimingCandidate は売りどきかを決める材料（買った服 1 着）。
type SellTimingCandidate struct {
	OwnerID      uuid.UUID
	ItemID       uuid.UUID
	Title        string
	PeopleNow    int
	PeopleBefore int
}

// sellTimingReader は候補を読むもの（PostgresRepository が満たす）。
type sellTimingReader interface {
	SellTimingCandidates(ctx context.Context, dayStart time.Time, limit int) ([]SellTimingCandidate, error)
}

// SellTimingNotifier は人ごとに中身の違う通知をまとめて入れるもの（notification.Writer）。
type SellTimingNotifier interface {
	NotifyEach(ctx context.Context, typ string, ns []notification.New) (int, error)
}

// UseSellTiming は売りどきアラートを送る部品を渡す（main.go。nil なら送らない）。
func (u *Usecase) UseSellTiming(n SellTimingNotifier) { u.sellNotifier = n }

// sellTimingRise は「はっきり増えた」か（上のきまり）。
func sellTimingRise(now, before int) bool {
	if now < sellTimingMinPeople {
		return false
	}
	if before >= sellTimingMinPeople {
		return now*2 >= before*3 // +50% 以上
	}
	return now >= sellTimingFromFewPeople
}

// sendSellTimingAlerts は売りどきアラートを入れ、入った件数を返す。失敗はログだけ（ジョブの集計は成功させる）。
func (u *Usecase) sendSellTimingAlerts(ctx context.Context, at time.Time) int {
	reader, ok := u.repo.(sellTimingReader)
	if u.sellNotifier == nil || !ok {
		return 0
	}
	y, m, d := at.In(jst).Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, jst)
	cands, err := reader.SellTimingCandidates(ctx, dayStart, sellTimingCandidates)
	if err != nil {
		slog.WarnContext(ctx, "sell timing candidates failed", "err", err)
		return 0
	}
	ns := buildSellTimingNotices(cands, dayStart)
	n, err := u.sellNotifier.NotifyEach(ctx, notification.TypeSellTiming, ns)
	if err != nil {
		slog.WarnContext(ctx, "sell timing notify failed", "err", err)
		return 0
	}
	return n
}

// buildSellTimingNotices は、きまりに合う服を選び、1 人 1 件（いちばん人数の多い服）にする。
func buildSellTimingNotices(cands []SellTimingCandidate, dayStart time.Time) []notification.New {
	best := map[uuid.UUID]SellTimingCandidate{}
	for _, c := range cands {
		if !sellTimingRise(c.PeopleNow, c.PeopleBefore) {
			continue
		}
		if b, ok := best[c.OwnerID]; !ok || c.PeopleNow > b.PeopleNow {
			best[c.OwnerID] = c
		}
	}
	day := dayStart.Format("2006-01-02")
	out := make([]notification.New, 0, len(best))
	for _, c := range best {
		// 1 週間前の人数も k = 3（1〜2 人は「少数」）
		var before string
		switch {
		case c.PeopleBefore == 0:
			before = "いませんでした"
		case c.PeopleBefore < sellTimingMinPeople:
			before = "少数でした"
		default:
			before = fmt.Sprintf("%d人でした", c.PeopleBefore)
		}
		out = append(out, notification.New{
			UserID:    c.OwnerID,
			Title:     fmt.Sprintf("前に買った『%s』、いま %d人が探しています。売りどきかも", truncateTitle(c.Title, 24), c.PeopleNow),
			Body:      fmt.Sprintf("1週間前は%s。ワンタップで、写真や説明をそのまま使って出品できます", before),
			LinkPath:  "/relist/" + c.ItemID.String(),
			Payload:   map[string]any{"itemId": c.ItemID.String(), "people": c.PeopleNow},
			DedupeKey: "day:" + day,
		})
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID.String() < out[j].UserID.String() })
	return out
}

func truncateTitle(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}

// ---- DB ----

func (r *PostgresRepository) SellTimingCandidates(ctx context.Context, dayStart time.Time, limit int) ([]SellTimingCandidate, error) {
	rows, err := r.q.ListSellTimingCandidates(ctx, demanddb.ListSellTimingCandidatesParams{
		DayStart: dayStart, RowLimit: int32(limit), //nolint:gosec // 500 まで
	})
	if err != nil {
		return nil, err
	}
	out := make([]SellTimingCandidate, 0, len(rows))
	for _, row := range rows {
		out = append(out, SellTimingCandidate{
			OwnerID: row.BuyerID, ItemID: row.ItemID, Title: row.Title,
			PeopleNow: int(row.PeopleNow), PeopleBefore: int(row.PeopleBefore),
		})
	}
	return out, nil
}
