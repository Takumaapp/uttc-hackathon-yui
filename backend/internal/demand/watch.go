package demand

import (
	"context"
	"errors"
	"fmt"
	"log/slog"
	"sort"
	"strings"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"
	"github.com/jackc/pgx/v5/pgconn"

	"github.com/uttc-hackathon/backend/internal/demand/demanddb"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// 見張り（「売りどきが来たら知らせて」。2026-11-08。api-design.md 4.20、requirements.md「見張りと値下げ提案の決定事項」）。
// 需要チェック（/check）の結果から、条件（カテゴリ・色・対象・身長）と写真を保存し、15 分ごとのジョブで
// 売りどきアラートと同じきまり（sellTimingRise）で人数の増えを見て、1 回だけ知らせる。
//
// きまり：1 人 20 件まで／同じ見張りは 14 日に 1 回／1 人 1 日 1 件（売りどき・値下げ提案と合わせて。売りどきが先、次が見張り、最後が値下げ提案）／
// お知らせをオフにした人には送らない。写真は item_media の pending のまま使う（掃除のジョブはこの表が指すメディアを消さない）。

const (
	maxWatches      = 20  // 1 人の見張りの上限
	watchCandidates = 300 // 1 回のジョブで見る見張りの数
)

var (
	// ErrWatchLimit は見張りが 20 件に達している（409 WATCH_LIMIT_REACHED）。
	ErrWatchLimit = errors.New("watch limit reached")
	// ErrWatchInvalid は入力の問題（400 VALIDATION_ERROR。Fields に項目ごとの理由）。
)

// WatchValidationError は入力の問題。
type WatchValidationError struct{ Fields map[string]string }

func (e *WatchValidationError) Error() string { return "validation error" }

// WatchInput は POST /api/users/me/watches の入力。
type WatchInput struct {
	MediaID      string  `json:"mediaId"`
	Category     string  `json:"category"`
	Color        *string `json:"color"`
	Gender       string  `json:"gender"`
	HeightCenter *int    `json:"heightCenter"` // 「170cm前後」の 170。±5cm の幅にする
	Title        *string `json:"title"`
}

// Watch は見張り 1 件（本人にだけ見える）。人数は 3 人未満なら「少数」（正確な少人数は出さない）。
type Watch struct {
	ID             string    `json:"id"`
	Title          *string   `json:"title"`
	MediaID        *string   `json:"mediaId"`
	PhotoURL       *string   `json:"photoUrl"`
	Category       CodeName  `json:"category"`
	Color          *CodeName `json:"color"`
	GenderTarget   string    `json:"genderTarget"`
	HeightCenter   *int      `json:"heightCenter"`
	ConditionLabel string    `json:"conditionLabel"`
	// PeopleLabel はいま探している人（"14人" / "少数"。0 人なら null）
	PeopleLabel *string `json:"peopleLabel"`
	// PeopleAtSaveLabel は保存したときの人数の言葉
	PeopleAtSaveLabel *string `json:"peopleAtSaveLabel"`
	// Trend は 7 日前と比べた動き：up / flat / down。いまが 3 人未満など、言えないときは null
	Trend *string `json:"trend"`
	// JustStarted は見張りを始めて 1 日たっていない（比べる材料がまだない）。このあいだ Trend は null で、画面は「見張り始めたばかり」と出す
	JustStarted bool      `json:"justStarted"`
	CreatedAt   time.Time `json:"createdAt"`
}

// WatchRecord は DB から読んだ見張り。
type WatchRecord struct {
	ID           uuid.UUID
	Title        *string
	CategoryCode string
	CategoryName string
	ColorCode    *string
	ColorName    *string
	Gender       string
	FitMin       *int
	FitMax       *int
	MediaID      *uuid.UUID
	StoragePath  *string
	PeopleAtSave int
	CreatedAt    time.Time
}

// WatchCounts は見張りの探している人（いま・7 日前。正確な値）。
type WatchCounts struct{ Now, Before int }

// WatchCandidate はジョブが見る見張り。
type WatchCandidate struct {
	ID, UserID              uuid.UUID
	CategoryName, ColorName string
	PeopleNow, PeopleBefore int
}

type watchStore interface {
	OwnedPhoto(ctx context.Context, mediaID, owner uuid.UUID) (bool, error)
	SaveWatch(ctx context.Context, owner uuid.UUID, in WatchInput, media uuid.UUID, fitMin, fitMax *int, people int) (uuid.UUID, bool, error)
	ListWatches(ctx context.Context, owner uuid.UUID) ([]WatchRecord, error)
	GetWatch(ctx context.Context, id, owner uuid.UUID) (WatchRecord, bool, error)
	DeleteWatch(ctx context.Context, id, owner uuid.UUID) (bool, error)
	WatchCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]WatchCounts, error)
	WatchAlertCandidates(ctx context.Context, dayStart time.Time, limit int) ([]WatchCandidate, error)
	MarkWatchesAlerted(ctx context.Context, ids []uuid.UUID) error
}

// MediaURLs は写真の保存先から公開の URL を作る（storage）。
type MediaURLs interface{ PublicURL(key string) string }

// UseMedia は見張りのサムネイルの URL を作る部品を渡す（main.go）。
func (u *Usecase) UseMedia(m MediaURLs) { u.media = m }

// watchTrend は 7 日前と比べた動き（きまりは trend.go の WeekTrend。見張りを作った直後など、比べる前がまだない間は画面側で「見張り始めたばかり」と出す）。
func watchTrend(now, before int) *string { return WeekTrend(now, before) }

// watchBaselineAge は、見張りを始めてからこの時間たつまで増減を言わない（始めた直後に「増えています」と出ないように）。
const watchBaselineAge = 24 * time.Hour

func (u *Usecase) toWatch(r WatchRecord, c WatchCounts) Watch {
	w := Watch{
		ID: r.ID.String(), Title: r.Title, GenderTarget: r.Gender, CreatedAt: r.CreatedAt,
		Category:          CodeName{Code: r.CategoryCode, NameJa: r.CategoryName},
		PeopleLabel:       SeekerLabel(c.Now),
		PeopleAtSaveLabel: SeekerLabel(r.PeopleAtSave),
		Trend:             watchTrend(c.Now, c.Before),
	}
	if u.now().Sub(r.CreatedAt) < watchBaselineAge {
		w.Trend, w.JustStarted = nil, true
	}
	colorName := ""
	if r.ColorCode != nil && r.ColorName != nil {
		w.Color = &CodeName{Code: *r.ColorCode, NameJa: *r.ColorName}
		colorName = *r.ColorName
	}
	if r.FitMin != nil && r.FitMax != nil {
		h := (*r.FitMin + *r.FitMax) / 2
		w.HeightCenter = &h
	}
	if r.MediaID != nil {
		s := r.MediaID.String()
		w.MediaID = &s
	}
	if r.StoragePath != nil && u.media != nil {
		url := u.media.PublicURL(*r.StoragePath)
		w.PhotoURL = &url
	}
	parts := []string{}
	if colorName != "" {
		parts = append(parts, colorName)
	}
	parts = append(parts, r.CategoryName)
	if w.HeightCenter != nil {
		parts = append(parts, fmt.Sprintf("%dcm前後", *w.HeightCenter))
	}
	parts = append(parts, genderLabels[r.Gender])
	w.ConditionLabel = strings.Join(parts, "／")
	return w
}

func (u *Usecase) watchStore(ctx context.Context, uid string) (watchStore, uuid.UUID, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return nil, uuid.Nil, err
	}
	if v == nil {
		return nil, uuid.Nil, ErrNotRegistered
	}
	s, ok := u.repo.(watchStore)
	if !ok {
		return nil, uuid.Nil, errors.New("watch store is not available")
	}
	return s, v.UserID, nil
}

// SaveWatch は見張りを保存する（POST /api/users/me/watches）。同じ写真でもう一度保存すると、条件が新しくなる。
func (u *Usecase) SaveWatch(ctx context.Context, uid string, in WatchInput) (Watch, error) {
	s, me, err := u.watchStore(ctx, uid)
	if err != nil {
		return Watch{}, err
	}
	errs := map[string]string{}
	media, perr := uuid.Parse(in.MediaID)
	if perr != nil {
		errs["mediaId"] = "invalid"
	}
	if in.Category == "" {
		errs["category"] = "required"
	}
	if in.Gender != "mens" && in.Gender != "womens" && in.Gender != "unisex" {
		errs["gender"] = "invalid"
	}
	var fitMin, fitMax *int
	if in.HeightCenter != nil {
		if *in.HeightCenter < 105 || *in.HeightCenter > 225 {
			errs["heightCenter"] = "out_of_range"
		} else {
			a, b := *in.HeightCenter-5, *in.HeightCenter+5
			fitMin, fitMax = &a, &b
		}
	}
	if in.Title != nil {
		t := []rune(strings.TrimSpace(*in.Title))
		if len(t) > 100 {
			t = t[:100]
		}
		ts := string(t)
		if ts == "" {
			in.Title = nil
		} else {
			in.Title = &ts
		}
	}
	if len(errs) > 0 {
		return Watch{}, &WatchValidationError{Fields: errs}
	}
	if own, err := s.OwnedPhoto(ctx, media, me); err != nil {
		return Watch{}, fmt.Errorf("owned photo: %w", err)
	} else if !own {
		return Watch{}, &WatchValidationError{Fields: map[string]string{"mediaId": "invalid"}}
	}
	people := 0
	if u.seekers != nil {
		n, err := u.seekers.CountSeekersForCondition(ctx, SeekerCondition{
			CategoryCode: in.Category, ColorCode: in.Color, GenderTarget: in.Gender, FitHeightMin: fitMin, FitHeightMax: fitMax,
		}, me)
		if err != nil {
			return Watch{}, fmt.Errorf("count seekers: %w", err)
		}
		people = n.People
	}
	id, ok, err := s.SaveWatch(ctx, me, in, media, fitMin, fitMax, people)
	if err != nil {
		return Watch{}, err
	}
	if !ok {
		return Watch{}, ErrWatchLimit
	}
	return u.oneWatch(ctx, s, id, me)
}

func (u *Usecase) oneWatch(ctx context.Context, s watchStore, id, me uuid.UUID) (Watch, error) {
	rec, found, err := s.GetWatch(ctx, id, me)
	if err != nil {
		return Watch{}, fmt.Errorf("get watch: %w", err)
	}
	if !found {
		return Watch{}, ErrNotFound
	}
	counts, err := s.WatchCounts(ctx, []uuid.UUID{id})
	if err != nil {
		return Watch{}, fmt.Errorf("watch counts: %w", err)
	}
	return u.toWatch(rec, counts[id]), nil
}

// ListWatches は自分の見張り（GET /api/users/me/watches。新しい順、20 件まで）。
func (u *Usecase) ListWatches(ctx context.Context, uid string) ([]Watch, error) {
	s, me, err := u.watchStore(ctx, uid)
	if err != nil {
		return nil, err
	}
	recs, err := s.ListWatches(ctx, me)
	if err != nil {
		return nil, fmt.Errorf("list watches: %w", err)
	}
	ids := make([]uuid.UUID, len(recs))
	for i, r := range recs {
		ids[i] = r.ID
	}
	counts, err := s.WatchCounts(ctx, ids)
	if err != nil {
		return nil, fmt.Errorf("watch counts: %w", err)
	}
	out := make([]Watch, 0, len(recs))
	for _, r := range recs {
		out = append(out, u.toWatch(r, counts[r.ID]))
	}
	return out, nil
}

// GetWatch は見張り 1 件（GET /api/users/me/watches/{id}。通知から開く画面用）。
func (u *Usecase) GetWatch(ctx context.Context, uid, watchID string) (Watch, error) {
	s, me, err := u.watchStore(ctx, uid)
	if err != nil {
		return Watch{}, err
	}
	id, perr := uuid.Parse(watchID)
	if perr != nil {
		return Watch{}, ErrNotFound
	}
	return u.oneWatch(ctx, s, id, me)
}

// DeleteWatch は見張りをやめる（DELETE /api/users/me/watches/{id}）。
func (u *Usecase) DeleteWatch(ctx context.Context, uid, watchID string) error {
	s, me, err := u.watchStore(ctx, uid)
	if err != nil {
		return err
	}
	id, perr := uuid.Parse(watchID)
	if perr != nil {
		return ErrNotFound
	}
	done, err := s.DeleteWatch(ctx, id, me)
	if err != nil {
		return fmt.Errorf("delete watch: %w", err)
	}
	if !done {
		return ErrNotFound
	}
	return nil
}

// ---- ジョブ ----

// buildWatchNotices は、増えた見張りを選び、1 人 1 件（いまの人数がいちばん多い見張り）にして通知の中身を作る。
// 返す ids は、通知を作った見張りの ID（入れたあとに「知らせた時刻」を進める）。
func buildWatchNotices(cands []WatchCandidate, dayStart time.Time) ([]notification.New, []uuid.UUID) {
	best := map[uuid.UUID]WatchCandidate{}
	for _, c := range cands {
		if !sellTimingRise(c.PeopleNow, c.PeopleBefore) {
			continue
		}
		if b, ok := best[c.UserID]; !ok || c.PeopleNow > b.PeopleNow {
			best[c.UserID] = c
		}
	}
	day := dayStart.Format("2006-01-02")
	out := make([]notification.New, 0, len(best))
	ids := make([]uuid.UUID, 0, len(best))
	for _, c := range best {
		phrase := c.CategoryName
		if c.ColorName != "" {
			phrase = c.ColorName + "の" + c.CategoryName
		}
		how := fmt.Sprintf("少数から%d人に増えました", c.PeopleNow)
		if c.PeopleBefore >= sellTimingMinPeople {
			how = fmt.Sprintf("先週の%s倍（%d人）", ratioText(c.PeopleNow, c.PeopleBefore), c.PeopleNow)
		}
		out = append(out, notification.New{
			UserID:    c.UserID,
			Title:     fmt.Sprintf("撮っておいた%s、探す人が%s。いまが売りどきです", phrase, how),
			Body:      "見張っている服の知らせです。タップすると、撮った写真と条件のまま出品できます",
			LinkPath:  "/check/watch/" + c.ID.String(),
			Payload:   map[string]any{"watchId": c.ID.String(), "people": c.PeopleNow},
			DedupeKey: "day:" + day,
		})
		ids = append(ids, c.ID)
	}
	sort.Slice(out, func(i, j int) bool { return out[i].UserID.String() < out[j].UserID.String() })
	return out, ids
}

// ratioText は 14 / 9 → "1.6"、3 / 2 → "1.5"、2 倍ちょうどは "2"。
func ratioText(now, before int) string {
	tenths := (now*100/before + 5) / 10 // 小数 1 けたに四捨五入
	if tenths%10 == 0 {
		return fmt.Sprint(tenths / 10)
	}
	return fmt.Sprintf("%d.%d", tenths/10, tenths%10)
}

// sendWatchAlerts は見張りの売りどきを入れ、入った件数を返す。失敗はログだけ（ジョブの集計は成功させる）。
func (u *Usecase) sendWatchAlerts(ctx context.Context, at time.Time) int {
	s, ok := u.repo.(watchStore)
	if u.sellNotifier == nil || !ok {
		return 0
	}
	y, m, d := at.In(jst).Date()
	dayStart := time.Date(y, m, d, 0, 0, 0, 0, jst)
	cands, err := s.WatchAlertCandidates(ctx, dayStart, watchCandidates)
	if err != nil {
		slog.WarnContext(ctx, "watch candidates failed", "err", err)
		return 0
	}
	ns, ids := buildWatchNotices(cands, dayStart)
	if len(ns) == 0 {
		return 0
	}
	n, err := u.sellNotifier.NotifyEach(ctx, notification.TypeClosetWatch, ns)
	if err != nil {
		slog.WarnContext(ctx, "watch notify failed", "err", err)
		return 0
	}
	if err := s.MarkWatchesAlerted(ctx, ids); err != nil {
		slog.WarnContext(ctx, "watch mark alerted failed", "err", err)
	}
	return n
}

// ---- DB ----

func recordFromRow(id uuid.UUID, title *string, cat, catName string, color, colorName *string, gender string,
	fitMin, fitMax *int16, media *uuid.UUID, path *string, people int32, at time.Time) WatchRecord {
	return WatchRecord{
		ID: id, Title: title, CategoryCode: cat, CategoryName: catName, ColorCode: color, ColorName: colorName, Gender: gender,
		FitMin: intPtr(fitMin), FitMax: intPtr(fitMax), MediaID: media, StoragePath: path, PeopleAtSave: int(people), CreatedAt: at,
	}
}

func (r *PostgresRepository) OwnedPhoto(ctx context.Context, mediaID, owner uuid.UUID) (bool, error) {
	_, err := r.q.GetOwnedUploadedPhoto(ctx, demanddb.GetOwnedUploadedPhotoParams{ID: mediaID, OwnerID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return false, nil
	}
	return err == nil, err
}

func (r *PostgresRepository) SaveWatch(ctx context.Context, owner uuid.UUID, in WatchInput, media uuid.UUID, fitMin, fitMax *int, people int) (uuid.UUID, bool, error) {
	id, err := r.q.UpsertClosetWatch(ctx, demanddb.UpsertClosetWatchParams{
		UserID: owner, CategoryCode: in.Category, ColorCode: in.Color, GenderTarget: in.Gender,
		FitHeightMin: toInt16(fitMin), FitHeightMax: toInt16(fitMax), MediaID: &media, Title: in.Title,
		PeopleAtSave: int32(people), MaxWatches: maxWatches, //nolint:gosec // 人数は int32 に収まる
	})
	if errors.Is(err, pgx.ErrNoRows) {
		return uuid.Nil, false, nil // 20 件に達している
	}
	var pg *pgconn.PgError
	if errors.As(err, &pg) && pg.Code == "23503" { // カテゴリ・色がない
		f := map[string]string{"category": "invalid"}
		if strings.Contains(pg.ConstraintName, "color") {
			f = map[string]string{"color": "invalid"}
		}
		return uuid.Nil, false, &WatchValidationError{Fields: f}
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return id, true, nil
}

func (r *PostgresRepository) ListWatches(ctx context.Context, owner uuid.UUID) ([]WatchRecord, error) {
	rows, err := r.q.ListClosetWatches(ctx, demanddb.ListClosetWatchesParams{UserID: owner, RowLimit: maxWatches})
	if err != nil {
		return nil, err
	}
	out := make([]WatchRecord, 0, len(rows))
	for _, w := range rows {
		out = append(out, recordFromRow(w.ID, w.Title, w.CategoryCode, w.CategoryName, w.ColorCode, w.ColorName, w.GenderTarget,
			w.FitHeightMin, w.FitHeightMax, w.MediaID, w.StoragePath, w.PeopleAtSave, w.CreatedAt))
	}
	return out, nil
}

func (r *PostgresRepository) GetWatch(ctx context.Context, id, owner uuid.UUID) (WatchRecord, bool, error) {
	w, err := r.q.GetClosetWatch(ctx, demanddb.GetClosetWatchParams{ID: id, UserID: owner})
	if errors.Is(err, pgx.ErrNoRows) {
		return WatchRecord{}, false, nil
	}
	if err != nil {
		return WatchRecord{}, false, err
	}
	return recordFromRow(w.ID, w.Title, w.CategoryCode, w.CategoryName, w.ColorCode, w.ColorName, w.GenderTarget,
		w.FitHeightMin, w.FitHeightMax, w.MediaID, w.StoragePath, w.PeopleAtSave, w.CreatedAt), true, nil
}

func (r *PostgresRepository) DeleteWatch(ctx context.Context, id, owner uuid.UUID) (bool, error) {
	n, err := r.q.DeleteClosetWatch(ctx, demanddb.DeleteClosetWatchParams{ID: id, UserID: owner})
	return n > 0, err
}

func (r *PostgresRepository) WatchCounts(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]WatchCounts, error) {
	out := make(map[uuid.UUID]WatchCounts, len(ids))
	if len(ids) == 0 {
		return out, nil
	}
	rows, err := r.q.ListWatchSeekerCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	for _, row := range rows {
		out[row.WatchID] = WatchCounts{Now: int(row.PeopleNow), Before: int(row.PeopleBefore)}
	}
	return out, nil
}

func (r *PostgresRepository) WatchAlertCandidates(ctx context.Context, dayStart time.Time, limit int) ([]WatchCandidate, error) {
	rows, err := r.q.ListWatchAlertCandidates(ctx, demanddb.ListWatchAlertCandidatesParams{DayStart: dayStart, RowLimit: int32(limit)}) //nolint:gosec // 300
	if err != nil {
		return nil, err
	}
	ids := make([]uuid.UUID, len(rows))
	for i, row := range rows {
		ids[i] = row.ID
	}
	counts, err := r.WatchCounts(ctx, ids)
	if err != nil {
		return nil, err
	}
	out := make([]WatchCandidate, 0, len(rows))
	for _, row := range rows {
		c := counts[row.ID]
		w := WatchCandidate{ID: row.ID, UserID: row.UserID, CategoryName: row.CategoryName, PeopleNow: c.Now, PeopleBefore: c.Before}
		if row.ColorName != nil {
			w.ColorName = *row.ColorName
		}
		out = append(out, w)
	}
	return out, nil
}

func (r *PostgresRepository) MarkWatchesAlerted(ctx context.Context, ids []uuid.UUID) error {
	return r.q.MarkWatchesAlerted(ctx, ids)
}
