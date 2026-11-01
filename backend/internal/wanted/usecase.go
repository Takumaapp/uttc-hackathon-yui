package wanted

import (
	"context"
	"fmt"
	"log/slog"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/comment"
	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/item"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// Repository は usecase が DB に頼むこと。テストでは偽物（fake_test.go）に差し替える。
type Repository interface {
	// InTx は fn を 1 つの DB トランザクションの中で動かす。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	Masters(ctx context.Context) (Masters, error)
	// LockAuthor は同じ人の投稿を 1 つずつ順に通す（トランザクションの中で呼ぶ）。
	LockAuthor(ctx context.Context, authorID uuid.UUID) error
	CountOpen(ctx context.Context, authorID uuid.UUID) (int, error)
	CountCreatedSince(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error)
	Create(ctx context.Context, r NewRecord) (uuid.UUID, error)
	// Get は投稿 1 件。なければ ErrNotFound。
	Get(ctx context.Context, id uuid.UUID) (Record, error)
	ListOpen(ctx context.Context, category *string, cursor *Cursor, limit int) ([]Record, error)
	ListByAuthor(ctx context.Context, authorID uuid.UUID, cursor *Cursor, limit int) ([]Record, error)
	// Close は書いた人が受付中の投稿を閉じる。閉じたら true（ほかの人の投稿・もう閉じたものは false）。
	Close(ctx context.Context, id, authorID uuid.UUID) (bool, error)
	LikelyOwners(ctx context.Context, q OwnerQuery) ([]Owner, error)
	MatchingPosts(ctx context.Context, q MatchQuery) ([]Match, error)
}

// UserDirectory は「Firebase の uid → users.id」（user の usecase が満たす）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Notifier は人ごとに中身の違う通知をまとめて入れるもの（notification.Writer）。
type Notifier interface {
	NotifyEach(ctx context.Context, typ string, ns []notification.New) (int, error)
}

// DemandRecorder は需要ログを書くもの（demand の Recorder。search_events の持ち主は demand）。
type DemandRecorder interface {
	RecordWantedPost(ctx context.Context, ev demand.WantedEvent) (bool, error)
}

const recordTimeout = 3 * time.Second // 需要ログを書く上限（item・comment と同じ）

// jst は日本時間（「1 日」の区切りに使う）。
var jst = time.FixedZone("JST", 9*60*60)

type Usecase struct {
	repo   Repository
	users  UserDirectory
	notify Notifier       // nil なら知らせない
	demand DemandRecorder // nil なら需要ログを書かない
	now    func() time.Time
}

func NewUsecase(repo Repository, users UserDirectory, notify Notifier, rec DemandRecorder) *Usecase {
	return &Usecase{repo: repo, users: users, notify: notify, demand: rec, now: time.Now}
}

// =========================================================
// 投稿する（POST /api/wanted-posts）
// =========================================================

// Create は探してますを投稿する。入力の確かめ → 回数の確かめと保存（1 つのトランザクション）→ 需要ログ →
// 似た服を買った人へのお知らせ、の順に、このリクエストの中で終える。需要ログ・お知らせの失敗はログだけ（投稿は成功させる）。
func (u *Usecase) Create(ctx context.Context, uid string, in CreateInput) (CreateResult, error) {
	authorID, err := u.userID(ctx, uid)
	if err != nil {
		return CreateResult{}, err
	}
	m, err := u.repo.Masters(ctx)
	if err != nil {
		return CreateResult{}, fmt.Errorf("masters: %w", err)
	}
	rec, err := validate(in, m)
	if err != nil {
		return CreateResult{}, err
	}
	now := u.now()
	rec.AuthorID = authorID
	rec.ExpiresAt = now.Add(postLifetime)

	var id uuid.UUID
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.repo.LockAuthor(ctx, authorID); err != nil {
			return fmt.Errorf("lock author: %w", err)
		}
		open, err := u.repo.CountOpen(ctx, authorID)
		if err != nil {
			return fmt.Errorf("count open: %w", err)
		}
		if open >= maxOpenPerUser {
			return ErrTooManyOpen
		}
		today, err := u.repo.CountCreatedSince(ctx, authorID, dayStart(now))
		if err != nil {
			return fmt.Errorf("count today: %w", err)
		}
		if today >= maxNewPerDay {
			return ErrDailyLimit
		}
		id, err = u.repo.Create(ctx, rec)
		return err
	})
	if err != nil {
		return CreateResult{}, err
	}

	u.recordDemand(ctx, rec)
	saved, err := u.repo.Get(ctx, id)
	if err != nil {
		return CreateResult{}, fmt.Errorf("get created post: %w", err)
	}
	notified := u.notifyOwners(ctx, saved, now)
	return CreateResult{Post: toPost(saved, &authorID, now), NotifiedLabel: demand.SeekerLabel(notified)}, nil
}

// validate は入力を確かめて、入れる形にする。
func validate(in CreateInput, m Masters) (NewRecord, error) {
	errs := map[string]string{}
	var r NewRecord

	switch {
	case in.CategoryCode == nil || strings.TrimSpace(*in.CategoryCode) == "":
		errs["categoryCode"] = "required"
	default:
		if _, ok := m.Categories[*in.CategoryCode]; !ok {
			errs["categoryCode"] = "invalid"
		}
		r.CategoryCode = *in.CategoryCode
	}

	r.ColorCodes = []string{}
	switch {
	case len(in.ColorCodes) > maxColors:
		errs["colorCodes"] = "too_many"
	default:
		for _, c := range in.ColorCodes {
			if _, ok := m.Colors[c]; !ok {
				errs["colorCodes"] = "invalid"
				break
			}
			if slices.Contains(r.ColorCodes, c) {
				errs["colorCodes"] = "duplicate"
				break
			}
			r.ColorCodes = append(r.ColorCodes, c)
		}
	}

	if in.GenderTarget != nil && *in.GenderTarget != "" {
		if _, ok := genderTargets[*in.GenderTarget]; !ok {
			errs["genderTarget"] = "invalid"
		}
		g := *in.GenderTarget
		r.GenderTarget = &g
	}
	if in.HeightCm != nil {
		if *in.HeightCm < minHeight || *in.HeightCm > maxHeight {
			errs["heightCm"] = "out_of_range"
		}
		h := *in.HeightCm
		r.HeightCm = &h
	}
	if in.SizeLabel != nil && strings.TrimSpace(*in.SizeLabel) != "" {
		s := strings.TrimSpace(*in.SizeLabel)
		if !utf8.ValidString(s) || utf8.RuneCountInString(s) > maxSizeLength {
			errs["sizeLabel"] = "too_long"
		}
		r.SizeLabel = &s
	}
	if in.BudgetMax != nil {
		if *in.BudgetMax < minBudget || *in.BudgetMax > maxBudget {
			errs["budgetMax"] = "out_of_range"
		}
		b := *in.BudgetMax
		r.BudgetMax = &b
	}
	if in.Note != nil {
		r.Note = strings.TrimSpace(*in.Note)
		switch {
		case !utf8.ValidString(r.Note):
			errs["note"] = "invalid_encoding"
		case utf8.RuneCountInString(r.Note) > maxNoteLength:
			errs["note"] = "too_long"
		}
	}
	if len(errs) > 0 {
		return NewRecord{}, &ValidationError{Fields: errs}
	}

	// 連絡先・URL・アプリの外での取引の誘いは、コメントと同じ決まったルールで止める（AI は使わない）
	if comment.ContainsContact(r.Note) {
		return NewRecord{}, &RejectedError{Field: "note", Message: comment.ContactMessage}
	}
	if r.SizeLabel != nil && comment.ContainsContact(*r.SizeLabel) {
		return NewRecord{}, &RejectedError{Field: "sizeLabel", Message: comment.ContactMessage}
	}
	return r, nil
}

// recordDemand は投稿を需要ログ（wanted_post）に書く。応答の前に、3 秒まで（失敗はログだけ）。
func (u *Usecase) recordDemand(ctx context.Context, r NewRecord) {
	if u.demand == nil {
		return
	}
	ctx, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	ev := demand.WantedEvent{
		UserID: r.AuthorID, CategoryCode: r.CategoryCode, ColorCodes: r.ColorCodes,
		HeightCm: r.HeightCm, GenderTarget: r.GenderTarget, BudgetMax: r.BudgetMax,
	}
	if _, err := u.demand.RecordWantedPost(ctx, ev); err != nil {
		slog.WarnContext(ctx, "record wanted post demand failed", "err", err)
	}
}

// notifyOwners は「このアプリで似た服を買った人」に知らせ、実際に入った件数を返す。
//
//	だれに：投稿の条件（カテゴリ（子カテゴリも）・色・対象）に合う服を買って取引が完了した人。本人・お知らせオフの人は除く
//	上限　：1 回の投稿で 50 人まで。1 人 1 日（日本時間）1 件まで（dedupe_key = day:日付）。同じ投稿では 1 人 1 回まで
//	開く先：PR B のワンタップ再出品ができるまでは、買った服の条件を入れた出品フォーム（/sell?...）
func (u *Usecase) notifyOwners(ctx context.Context, p Record, now time.Time) int {
	if u.notify == nil {
		return 0
	}
	owners, err := u.repo.LikelyOwners(ctx, OwnerQuery{
		PostID: p.ID, AuthorID: p.AuthorID, CategoryCode: p.CategoryCode, ColorCodes: p.ColorCodes,
		GenderTarget: p.GenderTarget, DayStart: dayStart(now), Limit: maxOwnerNotices,
	})
	if err != nil {
		slog.WarnContext(ctx, "wanted likely owners failed", "err", err, "postId", p.ID)
		return 0
	}
	budget := ""
	if p.BudgetMax != nil {
		budget = fmt.Sprintf("（予算 ¥%s）", yen(*p.BudgetMax))
	}
	body := "探している条件：" + label(p)
	if p.Note != "" {
		body += "「" + p.Note + "」"
	}
	day := now.In(jst).Format("2006-01-02")
	ns := make([]notification.New, 0, len(owners))
	for _, o := range owners {
		if o.UserID == p.AuthorID { // SQL でも除いているが、念のため
			continue
		}
		ns = append(ns, notification.New{
			UserID:    o.UserID,
			Title:     fmt.Sprintf("あなたが前に買った『%s』に似た服を探している人がいます%s", truncate(o.Title, noticeTitleLength), budget),
			Body:      body,
			LinkPath:  ownerSellPath(o),
			Payload:   map[string]any{"postId": p.ID.String(), "itemId": o.ItemID.String(), "budgetMax": p.BudgetMax},
			DedupeKey: "day:" + day,
		})
	}
	n, err := u.notify.NotifyEach(ctx, notification.TypeWantedOwner, ns)
	if err != nil {
		slog.WarnContext(ctx, "wanted owner notify failed", "err", err, "postId", p.ID)
		return 0
	}
	return n
}

// ownerSellPath は、買った服の条件（カテゴリ・色・対象・合う身長のまん中）を入れた出品フォームの行き先
// （画面の sellPathFor と同じ形：/sell?category=…&from=…）。
func ownerSellPath(o Owner) string {
	q := url.Values{}
	q.Set("category", o.CategoryCode)
	if o.ColorCode != nil {
		q.Set("color", *o.ColorCode)
	}
	q.Set("gender", o.GenderTarget)
	if o.FitHeightMin != nil && o.FitHeightMax != nil {
		q.Set("height", strconv.Itoa((*o.FitHeightMin+*o.FitHeightMax)/2))
	}
	q.Set("from", o.Title)
	return "/sell?" + q.Encode()
}

// =========================================================
// 新しく出品された商品に合う投稿の書き手に知らせる（item.WantedMatcher）
// =========================================================

// NotifyWantedMatches は item の出品のリクエストの中から呼ばれる。条件の合う受付中の投稿の書き手（出品者本人は除く）に
// 「探していた条件の服が出品されました」を、1 回の SQL でまとめて入れる。
//
//	上限：1 回の出品で 50 人まで（新しい投稿の人から）。書いた人ごとに 1 件（合う投稿が複数あっても 1 件）
//	重複：同じ人・同じ商品は 1 回だけ（dedupe_key = item:商品ID。投稿＋商品ごとより強い）
func (u *Usecase) NotifyWantedMatches(ctx context.Context, it item.ListedItem) (int, error) {
	if u.notify == nil {
		return 0, nil
	}
	matches, err := u.repo.MatchingPosts(ctx, MatchQuery{
		SellerID: it.SellerID, CategoryCode: it.CategoryCode, ColorCode: it.ColorCode, GenderTarget: it.GenderTarget,
		FitHeightMin: it.FitHeightMin, FitHeightMax: it.FitHeightMax, Price: it.Price, Limit: maxMatchNotices,
	})
	if err != nil {
		return 0, fmt.Errorf("matching wanted posts: %w", err)
	}
	ns := make([]notification.New, 0, len(matches))
	for _, m := range matches {
		if m.AuthorID == it.SellerID {
			continue
		}
		ns = append(ns, notification.New{
			UserID:    m.AuthorID,
			Title:     "探していた条件の服が出品されました",
			Body:      fmt.Sprintf("『%s』 ¥%s", truncate(it.Title, noticeTitleLength), yen(it.Price)),
			LinkPath:  "/items/" + it.ID.String(),
			Payload:   map[string]any{"postId": m.PostID.String(), "itemId": it.ID.String(), "price": it.Price},
			DedupeKey: "item:" + it.ID.String(),
		})
	}
	return u.notify.NotifyEach(ctx, notification.TypeWantedMatch, ns)
}

// =========================================================
// 読む・閉じる
// =========================================================

// List は受付中の投稿を新しい順に（GET /api/wanted-posts。ログインなしでも読める）。
func (u *Usecase) List(ctx context.Context, uid string, category *string, cursor *Cursor, limit int) (ListResult, error) {
	viewer, err := u.optionalUserID(ctx, uid)
	if err != nil {
		return ListResult{}, err
	}
	recs, err := u.repo.ListOpen(ctx, category, cursor, limit+1)
	if err != nil {
		return ListResult{}, fmt.Errorf("list wanted posts: %w", err)
	}
	return u.page(recs, viewer, limit), nil
}

// ListMine は自分の投稿（受付中・閉じた・期限切れ）を新しい順に（GET /api/users/me/wanted-posts）。
func (u *Usecase) ListMine(ctx context.Context, uid string, cursor *Cursor, limit int) (ListResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return ListResult{}, err
	}
	recs, err := u.repo.ListByAuthor(ctx, me, cursor, limit+1)
	if err != nil {
		return ListResult{}, fmt.Errorf("list my wanted posts: %w", err)
	}
	return u.page(recs, &me, limit), nil
}

// Close は自分の投稿を閉じる（POST /api/wanted-posts/{postId}/close）。ほかの人の投稿・ない投稿は 404。
// もう閉じた・期限切れの投稿は、そのまま返す（何度押しても同じ）。
func (u *Usecase) Close(ctx context.Context, uid, postID string) (Post, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return Post{}, err
	}
	id, err := uuid.Parse(postID)
	if err != nil {
		return Post{}, ErrNotFound
	}
	rec, err := u.repo.Get(ctx, id)
	if err != nil {
		return Post{}, err
	}
	if rec.AuthorID != me {
		return Post{}, ErrNotFound // ほかの人の投稿があるかどうかも教えない
	}
	if rec.Status == StatusOpen {
		if _, err := u.repo.Close(ctx, id, me); err != nil {
			return Post{}, fmt.Errorf("close wanted post: %w", err)
		}
		if rec, err = u.repo.Get(ctx, id); err != nil {
			return Post{}, err
		}
	}
	return toPost(rec, &me, u.now()), nil
}

func (u *Usecase) page(recs []Record, viewer *uuid.UUID, limit int) ListResult {
	now := u.now()
	out := ListResult{Items: make([]Post, 0, min(len(recs), limit))}
	for i, r := range recs {
		if i == limit {
			c := EncodeCursor(Cursor{CreatedAt: recs[i-1].CreatedAt, ID: recs[i-1].ID})
			out.NextCursor = &c
			break
		}
		out.Items = append(out.Items, toPost(r, viewer, now))
	}
	return out
}

// toPost は DB の投稿を外に出す形にする。書いた人の ID・名前は入れない。人数は k = 3（3 人未満は「少数」）。
func toPost(r Record, viewer *uuid.UUID, now time.Time) Post {
	p := Post{
		ID:           r.ID,
		Label:        label(r),
		Category:     CodeName{Code: r.CategoryCode, NameJa: r.CategoryName},
		Colors:       make([]CodeName, 0, len(r.ColorCodes)),
		GenderTarget: r.GenderTarget,
		HeightCm:     r.HeightCm,
		SizeLabel:    r.SizeLabel,
		BudgetMax:    r.BudgetMax,
		Note:         r.Note,
		Status:       r.Status,
		CreatedAt:    r.CreatedAt.UTC(),
		ExpiresAt:    r.ExpiresAt.UTC(),
		SeekersLabel: demand.SeekerLabel(r.Seekers),
		Mine:         viewer != nil && *viewer == r.AuthorID,
	}
	for i, c := range r.ColorCodes {
		name := c
		if i < len(r.ColorNames) {
			name = r.ColorNames[i]
		}
		p.Colors = append(p.Colors, CodeName{Code: c, NameJa: name})
	}
	if r.Status == StatusOpen && !r.ExpiresAt.After(now) {
		p.Status = StatusExpired
	}
	if r.Seekers >= minPeopleToShow {
		n := r.Seekers
		p.SeekersCount = &n
	}
	return p
}

// label は「ブラック・ネイビー／ジャケット／170cm前後／メンズ／サイズ M」（ランキングの見出しと同じ「／」区切り）。
func label(r Record) string {
	var parts []string
	if len(r.ColorNames) > 0 {
		parts = append(parts, strings.Join(r.ColorNames, "・"))
	}
	parts = append(parts, r.CategoryName)
	if r.HeightCm != nil {
		parts = append(parts, fmt.Sprintf("%dcm前後", (*r.HeightCm+2)/5*5))
	}
	if r.GenderTarget != nil {
		parts = append(parts, genderTargets[*r.GenderTarget])
	}
	if r.SizeLabel != nil {
		parts = append(parts, "サイズ "+*r.SizeLabel)
	}
	return strings.Join(parts, "／")
}

func (u *Usecase) userID(ctx context.Context, uid string) (uuid.UUID, error) {
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return uuid.Nil, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return uuid.Nil, ErrNotRegistered
	}
	return id, nil
}

// optionalUserID は見ている人（未ログイン・未登録なら nil）。
func (u *Usecase) optionalUserID(ctx context.Context, uid string) (*uuid.UUID, error) {
	if uid == "" {
		return nil, nil
	}
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("find user: %w", err)
	}
	if !found {
		return nil, nil
	}
	return &id, nil
}

// dayStart は t の日本時間の 0 時。
func dayStart(t time.Time) time.Time {
	y, m, d := t.In(jst).Date()
	return time.Date(y, m, d, 0, 0, 0, 0, jst)
}

// yen は 9800 → "9,800"。
func yen(n int) string {
	s := strconv.Itoa(n)
	var b strings.Builder
	for i, c := range s {
		if i > 0 && (len(s)-i)%3 == 0 {
			b.WriteByte(',')
		}
		b.WriteRune(c)
	}
	return b.String()
}

func truncate(s string, n int) string {
	r := []rune(s)
	if len(r) <= n {
		return s
	}
	return string(r[:n]) + "…"
}
