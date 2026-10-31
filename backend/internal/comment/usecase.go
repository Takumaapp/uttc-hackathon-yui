package comment

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/notification"
)

// Repository は usecase が DB に頼むこと（item_comments・item_comment_reports。商品は読むだけ）。テストでは偽物に差し替える。
type Repository interface {
	// InTx は fn を 1 つの DB トランザクションの中で動かす（fn に渡す context にトランザクションが入る）。
	InTx(ctx context.Context, fn func(ctx context.Context) error) error
	// Item はコメントの前に読む商品。なければ ErrNotFound。
	Item(ctx context.Context, id uuid.UUID) (ItemRecord, error)
	// CountRecentByAuthor はその人が since 以降に書いたコメントの数（消したものも数える）。
	CountRecentByAuthor(ctx context.Context, authorID uuid.UUID, since time.Time) (int, error)
	// Create はコメントを入れて、ID と時刻の入った Record を返す（AuthorName は入らない）。
	Create(ctx context.Context, r NewRecord) (Record, error)
	// Get はコメント 1 件（消したものも返す）。なければ ErrNotFound。
	Get(ctx context.Context, id uuid.UUID) (Record, error)
	// SoftDelete は消した印をつける。SoftDeleteAIReplies はその質問への AI の回答に消した印をつける。
	SoftDelete(ctx context.Context, id uuid.UUID) error
	SoftDeleteAIReplies(ctx context.Context, parentID uuid.UUID) error
	// ListTop は質問（いちばん上の段）を新しい順に最大 limit 件。消したものは、返信が残っているときだけ入る。
	// viewer（未ログインなら nil）は LikedByMe を決めるのに使う。
	ListTop(ctx context.Context, itemID uuid.UUID, viewer *uuid.UUID, cursor *Cursor, limit int) ([]Record, error)
	// ListReplies は質問への返信（消していないもの）を古い順に。
	ListReplies(ctx context.Context, parentIDs []uuid.UUID, viewer *uuid.UUID) ([]Record, error)
	// Count は人が書いた・消していないコメント（質問 ＋ 返信）の数。AI の回答は数えない。
	Count(ctx context.Context, itemID uuid.UUID) (int, error)
	// AddReport は通報を入れる（同じ人・同じコメントは 1 回だけ）。
	AddReport(ctx context.Context, commentID, reporterID uuid.UUID, reason *string) error
	// AddLike・RemoveLike はコメントへのいいね（何度呼んでも 1 回分）。CountLikes はその数。
	AddLike(ctx context.Context, commentID, userID uuid.UUID) error
	RemoveLike(ctx context.Context, commentID, userID uuid.UUID) error
	CountLikes(ctx context.Context, commentID uuid.UUID) (int, error)
}

// UserDirectory は「Firebase の uid → users.id」（user の usecase が満たす。ほかのモジュールと同じ）。
type UserDirectory interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (id uuid.UUID, found bool, err error)
}

// Notifier は通知を入れる・既読にするもの（notification.Writer）。
type Notifier interface {
	Notify(ctx context.Context, n notification.New) error
	MarkReadByLink(ctx context.Context, userID uuid.UUID, typ, linkPath string) error
}

// DemandRecorder は需要ログを書くもの（demand の Recorder。search_events の持ち主は demand）。
type DemandRecorder interface {
	RecordItemEvent(ctx context.Context, ev demand.ItemEvent) (bool, error)
}

// AI の判定の種類（AIReview.Violation）。
const (
	ViolationNone     = ""
	ViolationContact  = "contact"
	ViolationDiscount = "discount"
	ViolationAbusive  = "abusive"
)

// AIRequest は AI に確かめてもらうこと。
type AIRequest struct {
	UserID   uuid.UUID
	ItemID   uuid.UUID
	Item     ItemFacts
	Body     string
	IsSeller bool
	// WantAnswer は「買い手の質問（いちばん上の段）」。true ならチェックと回答を 1 回の呼び出しでまとめて行う
	WantAnswer bool
}

// AIReview は AI の判定。Answer が空なら答えない。
type AIReview struct {
	Violation string     // ViolationNone など
	Answer    string     // AI の回答（WantAnswer のときだけ。答えられなければ ""）
	JobID     *uuid.UUID // ai_jobs の行（AI の回答に結び付ける）
}

// AIChecker は投稿の前のチェックと AI の回答をするもの（ai モジュールが満たす。依存の向きは ai → comment）。
// 失敗・時間切れ・回数の上限ではエラーを返す（comment はルールの結果だけで通す）。
type AIChecker interface {
	Review(ctx context.Context, req AIRequest) (AIReview, error)
}

const (
	aiTimeout     = 20 * time.Second // AI を待つ上限（超えたらルールの結果だけで通す）
	recordTimeout = 3 * time.Second  // 需要ログを書く上限（item と同じ）
)

var sources = map[string]bool{demand.SourceDetail: true, demand.SourceFeed: true}

type Usecase struct {
	repo   Repository
	users  UserDirectory
	notify Notifier
	demand DemandRecorder // nil なら需要ログを書かない
	ai     AIChecker      // nil ならルールだけでチェックし、AI は答えない
	now    func() time.Time
}

func NewUsecase(repo Repository, users UserDirectory, notify Notifier) *Usecase {
	return &Usecase{repo: repo, users: users, notify: notify, now: time.Now}
}

// UseAI は AI のチェックと回答を使う（main.go で渡す。ai モジュールが comment を使うので、後から渡す）。
func (u *Usecase) UseAI(a AIChecker) { u.ai = a }

// UseDemand は需要ログを書く部品を渡す。
func (u *Usecase) UseDemand(d DemandRecorder) { u.demand = d }

// List は GET /api/items/{itemId}/comments（ログインなしでも読める。商品詳細と同じ見え方）。uid は未ログインなら ""。
// 1 ページ目を開いたら、その商品の自分あての通知（出品者：新しい質問、質問した人：出品者の返信）を既読にする。
func (u *Usecase) List(ctx context.Context, uid, itemID string, cursor *Cursor, limit int) (ListResult, error) {
	viewer, err := u.optionalUserID(ctx, uid)
	if err != nil {
		return ListResult{}, err
	}
	item, err := u.visibleItem(ctx, itemID, viewer)
	if err != nil {
		return ListResult{}, err
	}
	tops, err := u.repo.ListTop(ctx, item.ID, viewer, cursor, limit+1)
	if err != nil {
		return ListResult{}, fmt.Errorf("list comments: %w", err)
	}
	res := ListResult{Items: make([]Comment, 0, len(tops))}
	if len(tops) > limit {
		tops = tops[:limit]
		last := tops[len(tops)-1]
		c := EncodeCursor(Cursor{CreatedAt: last.CreatedAt, ID: last.ID})
		res.NextCursor = &c
	}
	ids := make([]uuid.UUID, 0, len(tops))
	for _, t := range tops {
		ids = append(ids, t.ID)
	}
	byParent := map[uuid.UUID][]Comment{}
	if len(ids) > 0 {
		replies, err := u.repo.ListReplies(ctx, ids, viewer)
		if err != nil {
			return ListResult{}, fmt.Errorf("list replies: %w", err)
		}
		for _, r := range replies {
			byParent[*r.ParentID] = append(byParent[*r.ParentID], view(r, item, viewer))
		}
	}
	for _, t := range tops {
		c := view(t, item, viewer)
		c.Replies = byParent[t.ID]
		if c.Replies == nil {
			c.Replies = []Comment{}
		}
		res.Items = append(res.Items, c)
	}
	if res.Count, err = u.repo.Count(ctx, item.ID); err != nil {
		return ListResult{}, fmt.Errorf("count comments: %w", err)
	}
	if viewer != nil && cursor == nil {
		u.markNotificationsRead(ctx, *viewer, item)
	}
	return res, nil
}

// Post は POST /api/items/{itemId}/comments（質問・コメント・返信を書く）。
// チェックの順番：登録済みか（403）→ 入力（400）→ 商品が見えて書けるか（404）→ 返信先（404）→ 回数（429）
// → 決まったルール（422）→ 必要なら AI（422。AI が失敗したら通す）→ 保存 ＋ AI の回答 ＋ 通知（1 つのトランザクション）→ 需要ログ。
func (u *Usecase) Post(ctx context.Context, uid, itemID string, in PostInput) (PostResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return PostResult{}, err
	}
	body, parentID, source, err := validatePost(in)
	if err != nil {
		return PostResult{}, err
	}
	item, err := u.visibleItem(ctx, itemID, &me)
	if err != nil {
		return PostResult{}, err
	}
	// 書けるのは出品中・売り切れの商品だけ（スタンバイ・停止中は出品者にしか見えないので、書く相手がいない）
	if item.Status != "listed" && item.Status != "sold" {
		return PostResult{}, ErrNotFound
	}
	var parent *Record
	if parentID != nil {
		p, err := u.repo.Get(ctx, *parentID)
		if err != nil {
			return PostResult{}, err
		}
		// 返信できるのは、同じ商品の・消していない・いちばん上の段（質問）だけ
		if p.ItemID != item.ID || p.ParentID != nil || p.DeletedAt != nil {
			return PostResult{}, ErrNotFound
		}
		parent = &p
	}
	n, err := u.repo.CountRecentByAuthor(ctx, me, u.now().Add(-time.Hour))
	if err != nil {
		return PostResult{}, fmt.Errorf("count recent comments: %w", err)
	}
	if n >= postsPerHour {
		return PostResult{}, ErrRateLimited
	}

	isSeller := me == item.SellerID
	review, err := u.review(ctx, me, item, body, isSeller, parent == nil)
	if err != nil {
		return PostResult{}, err
	}

	var created, aiAnswer *Record
	err = u.repo.InTx(ctx, func(ctx context.Context) error {
		c, err := u.repo.Create(ctx, NewRecord{ItemID: item.ID, ParentID: parentID, AuthorKind: authorUser, AuthorID: &me, Body: body})
		if err != nil {
			return fmt.Errorf("create comment: %w", err)
		}
		created = &c
		if review.Answer != "" {
			a, err := u.repo.Create(ctx, NewRecord{ItemID: item.ID, ParentID: &c.ID, AuthorKind: authorAI,
				Body: truncateRunes(review.Answer, maxBodyLength), AIJobID: review.JobID})
			if err != nil {
				return fmt.Errorf("create ai answer: %w", err)
			}
			aiAnswer = &a
		}
		return u.notifyPosted(ctx, item, c, parent, isSeller, body)
	})
	if err != nil {
		return PostResult{}, err
	}

	// 買い手の質問は「この商品が気になる」合図なので、需要ログに comment（重み 2）を書く（応答の前に。item と同じ）
	if !isSeller && parent == nil {
		u.recordDemand(ctx, me, item, source)
	}

	res := PostResult{Comment: view(*created, item, &me)}
	if parent == nil {
		res.Comment.Replies = []Comment{}
	}
	if aiAnswer != nil {
		a := view(*aiAnswer, item, &me)
		res.AIAnswer = &a
		res.Comment.Replies = append(res.Comment.Replies, a)
	}
	return res, nil
}

// review は投稿の前のチェック。ルール → 必要なら AI。
// AI を呼ぶのは、買い手の質問（チェックと回答を 1 回で）と、ルールでは止まらないがあやしい目印のある書き込みだけ。
// AI が失敗・時間切れ・回数の上限なら、ルールの結果（＝通す）で続ける。
func (u *Usecase) review(ctx context.Context, me uuid.UUID, item ItemRecord, body string, isSeller, topLevel bool) (AIReview, error) {
	neg := item.Facts.PriceNegotiation
	if rej := checkRules(body, isSeller, neg); rej != nil {
		return AIReview{}, rej
	}
	wantAnswer := !isSeller && topLevel
	if u.ai == nil || (!wantAnswer && !looksGray(body, isSeller)) {
		return AIReview{}, nil
	}
	c, cancel := context.WithTimeout(ctx, aiTimeout)
	defer cancel()
	got, err := u.ai.Review(c, AIRequest{UserID: me, ItemID: item.ID, Item: item.Facts, Body: body, IsSeller: isSeller, WantAnswer: wantAnswer})
	if err != nil {
		slog.WarnContext(ctx, "comment ai review failed; using rule result only", "err", err, "itemId", item.ID)
		return AIReview{}, nil
	}
	switch got.Violation {
	case ViolationContact:
		return AIReview{}, rejection(ReasonContact, neg, "ai")
	case ViolationAbusive:
		return AIReview{}, rejection(ReasonAbusive, neg, "ai")
	case ViolationDiscount:
		if !isSeller {
			return AIReview{}, rejection(ReasonDiscountNG, neg, "ai")
		}
	}
	if !wantAnswer {
		got.Answer = ""
	}
	return got, nil
}

// notifyPosted は通知を入れる（InTx の中で呼ぶ）。
//   - 出品者以外が書いた → 出品者に item_comment（「商品に質問が届きました」）。AI の回答では通知しない
//   - 出品者が質問に返信した → 質問した人に comment_reply
//
// dedupe_key はコメントの ID（同じコメントで 2 回送らない）。連投は 1 人 1 時間 20 件までに抑えている。
func (u *Usecase) notifyPosted(ctx context.Context, item ItemRecord, c Record, parent *Record, isSeller bool, body string) error {
	link := LinkPath(item.ID)
	payload := map[string]any{"itemId": item.ID.String(), "commentId": c.ID.String()}
	title := truncate(item.Facts.Title, notifyTitleLength)
	if !isSeller {
		return u.notify.Notify(ctx, notification.New{
			UserID:    item.SellerID,
			Type:      notification.TypeItemComment,
			Title:     "商品に質問・コメントが届きました",
			Body:      fmt.Sprintf("「%s」に：%s", title, truncate(body, notifyBodyLength)),
			LinkPath:  link,
			Payload:   payload,
			DedupeKey: "item_comment:" + c.ID.String(),
		})
	}
	if parent == nil || parent.AuthorKind != authorUser || parent.AuthorID == nil || *parent.AuthorID == item.SellerID {
		return nil
	}
	return u.notify.Notify(ctx, notification.New{
		UserID:    *parent.AuthorID,
		Type:      notification.TypeCommentReply,
		Title:     "出品者が質問に答えました",
		Body:      fmt.Sprintf("「%s」：%s", title, truncate(body, notifyBodyLength)),
		LinkPath:  link,
		Payload:   payload,
		DedupeKey: "comment_reply:" + c.ID.String(),
	})
}

// markNotificationsRead は、コメントを開いた人のこの商品の通知を既読にする（失敗してもコメントは読める）。
func (u *Usecase) markNotificationsRead(ctx context.Context, viewer uuid.UUID, item ItemRecord) {
	typ := notification.TypeCommentReply
	if viewer == item.SellerID {
		typ = notification.TypeItemComment
	}
	if err := u.notify.MarkReadByLink(ctx, viewer, typ, LinkPath(item.ID)); err != nil {
		slog.WarnContext(ctx, "mark comment notifications read", "err", err)
	}
}

// recordDemand は需要ログに comment を書く。失敗はログだけ（コメントは成功させる）。
func (u *Usecase) recordDemand(ctx context.Context, me uuid.UUID, item ItemRecord, source string) {
	if u.demand == nil {
		return
	}
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	_, err := u.demand.RecordItemEvent(c, demand.ItemEvent{
		UserID: me, Type: demand.EventComment, Source: source, ItemID: item.ID,
		CategoryCode: item.CategoryCode, ColorCode: item.ColorCode, MaterialCode: item.MaterialCode,
		GenderTarget: item.Facts.GenderTarget, FitHeightMin: item.Facts.FitHeightMin, FitHeightMax: item.Facts.FitHeightMax,
	})
	if err != nil {
		slog.WarnContext(c, "demand log failed", "what", "comment", "err", err)
	}
}

// Delete は DELETE /api/comments/{commentId}。書いた人と、その商品の出品者だけが消せる（ほかの人は 403）。
// AI の回答は出品者だけが消せる。質問を消すと、その質問への AI の回答も消える。
// 返信が残っている質問は「削除されたコメント」として残り、残っていなければ一覧から消える。
func (u *Usecase) Delete(ctx context.Context, uid, commentID string) error {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return err
	}
	c, item, err := u.loadComment(ctx, commentID, me)
	if err != nil {
		return err
	}
	mine := c.AuthorID != nil && *c.AuthorID == me
	if !mine && me != item.SellerID {
		return ErrForbidden
	}
	return u.repo.InTx(ctx, func(ctx context.Context) error {
		if err := u.repo.SoftDelete(ctx, c.ID); err != nil {
			return fmt.Errorf("delete comment: %w", err)
		}
		if c.ParentID == nil {
			if err := u.repo.SoftDeleteAIReplies(ctx, c.ID); err != nil {
				return fmt.Errorf("delete ai replies: %w", err)
			}
		}
		return nil
	})
}

// Report は POST /api/comments/{commentId}/report（通報。誰でも・何度押しても 1 回分）。運営の画面はまだない。
func (u *Usecase) Report(ctx context.Context, uid, commentID string, in ReportInput) error {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return err
	}
	var reason *string
	if in.Reason != nil {
		r := strings.TrimSpace(*in.Reason)
		if utf8.RuneCountInString(r) > maxReasonLength {
			return &ValidationError{Fields: map[string]string{"reason": "too_long"}}
		}
		if r != "" {
			reason = &r
		}
	}
	c, _, err := u.loadComment(ctx, commentID, me)
	if err != nil {
		return err
	}
	if err := u.repo.AddReport(ctx, c.ID, me, reason); err != nil {
		return fmt.Errorf("add report: %w", err)
	}
	return nil
}

// loadComment はコメントと商品を読む。ない・消した・見えない商品のコメントは ErrNotFound。
func (u *Usecase) loadComment(ctx context.Context, commentID string, me uuid.UUID) (Record, ItemRecord, error) {
	id, err := uuid.Parse(commentID)
	if err != nil {
		return Record{}, ItemRecord{}, ErrNotFound
	}
	c, err := u.repo.Get(ctx, id)
	if err != nil {
		return Record{}, ItemRecord{}, err
	}
	if c.DeletedAt != nil {
		return Record{}, ItemRecord{}, ErrNotFound
	}
	item, err := u.visibleItem(ctx, c.ItemID.String(), &me)
	if err != nil {
		return Record{}, ItemRecord{}, err
	}
	return c, item, nil
}

// visibleItem は商品を読み、見せてよいかを確かめる（商品詳細と同じ：出品中・売り切れは誰でも、
// スタンバイ・停止中は出品者だけ、非表示は誰にも見えない）。見えなければ ErrNotFound。
func (u *Usecase) visibleItem(ctx context.Context, itemID string, viewer *uuid.UUID) (ItemRecord, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return ItemRecord{}, ErrNotFound
	}
	item, err := u.repo.Item(ctx, id)
	if err != nil {
		return ItemRecord{}, err
	}
	isMine := viewer != nil && *viewer == item.SellerID
	if item.Hidden || !(item.Status == "listed" || item.Status == "sold" || isMine) {
		return ItemRecord{}, ErrNotFound
	}
	return item, nil
}

// view はコメントを「見ている人から見た形」にする（表示名だけを出す。消したものは中身を出さない）。
func view(r Record, item ItemRecord, viewer *uuid.UUID) Comment {
	c := Comment{ID: r.ID, CreatedAt: r.CreatedAt.UTC()}
	switch {
	case r.AuthorKind == authorAI:
		c.AuthorKind = KindAI
	case r.AuthorID != nil && *r.AuthorID == item.SellerID:
		c.AuthorKind = KindSeller
	default:
		c.AuthorKind = KindBuyer
	}
	if r.DeletedAt != nil {
		c.Deleted = true
		return c
	}
	body := r.Body
	c.Body = &body
	if r.AuthorKind == authorUser {
		c.Author = &Author{DisplayName: r.AuthorName}
	}
	if r.AuthorKind == authorUser {
		c.LikeCount, c.LikedByMe = r.LikeCount, r.LikedByMe
	}
	if viewer != nil {
		c.Mine = r.AuthorID != nil && *r.AuthorID == *viewer
		c.CanDelete = c.Mine || *viewer == item.SellerID
	}
	return c
}

// validatePost は入力を確かめる。本文は前後の空白を取り、空・300 文字超は 400。
func validatePost(in PostInput) (body string, parentID *uuid.UUID, source string, err error) {
	fields := map[string]string{}
	if in.Body == nil || strings.TrimSpace(*in.Body) == "" {
		fields["body"] = "required"
	} else {
		body = strings.TrimSpace(*in.Body)
		if utf8.RuneCountInString(body) > maxBodyLength {
			fields["body"] = "too_long"
		}
	}
	if in.ParentID != nil {
		id, perr := uuid.Parse(*in.ParentID)
		if perr != nil {
			fields["parentId"] = "invalid"
		} else {
			parentID = &id
		}
	}
	if in.Source != nil {
		if !sources[*in.Source] {
			fields["source"] = "invalid"
		} else {
			source = *in.Source
		}
	}
	if len(fields) > 0 {
		return "", nil, "", &ValidationError{Fields: fields}
	}
	return body, parentID, source, nil
}

// LinkPath は通知を押したときに開く画面（商品詳細）。
func LinkPath(itemID uuid.UUID) string { return "/items/" + itemID.String() }

// truncate は s を n 文字までにする（長ければ最後に「…」）。改行は空白にする。
func truncate(s string, n int) string {
	s = strings.Join(strings.Fields(s), " ")
	if utf8.RuneCountInString(s) <= n {
		return s
	}
	return string([]rune(s)[:n]) + "…"
}

func truncateRunes(s string, n int) string {
	r := []rune(s)
	if len(r) > n {
		return string(r[:n])
	}
	return s
}

// userID はログイン中の人のユーザー ID。まだ登録していなければ ErrNotRegistered。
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

// optionalUserID は見ている人のユーザー ID（未ログイン・未登録なら nil。商品詳細と同じ扱い）。
func (u *Usecase) optionalUserID(ctx context.Context, uid string) (*uuid.UUID, error) {
	if uid == "" {
		return nil, nil
	}
	id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("find viewer: %w", err)
	}
	if !found {
		return nil, nil
	}
	return &id, nil
}

// Like は PUT /api/comments/{commentId}/like（コメントにいいね。何度押しても 1 回分）。
// 自分のコメント・AI の回答には付けられない（409）。消したコメント・見えない商品のコメントは 404。
// コメントへのいいねは需要ログに書かない（コメントへの共感で、商品を探した合図ではないため）。
func (u *Usecase) Like(ctx context.Context, uid, commentID string) (LikeResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return LikeResult{}, err
	}
	c, _, err := u.loadComment(ctx, commentID, me)
	if err != nil {
		return LikeResult{}, err
	}
	switch {
	case c.AuthorKind == authorAI:
		return LikeResult{}, ErrCannotLikeAI
	case c.AuthorID != nil && *c.AuthorID == me:
		return LikeResult{}, ErrCannotLikeOwn
	}
	if err := u.repo.AddLike(ctx, c.ID, me); err != nil {
		return LikeResult{}, fmt.Errorf("add comment like: %w", err)
	}
	return u.likeResult(ctx, c.ID, true)
}

// Unlike は DELETE /api/comments/{commentId}/like（いいねを外す。いいねしていなくても成功）。
func (u *Usecase) Unlike(ctx context.Context, uid, commentID string) (LikeResult, error) {
	me, err := u.userID(ctx, uid)
	if err != nil {
		return LikeResult{}, err
	}
	c, _, err := u.loadComment(ctx, commentID, me)
	if err != nil {
		return LikeResult{}, err
	}
	if err := u.repo.RemoveLike(ctx, c.ID, me); err != nil {
		return LikeResult{}, fmt.Errorf("remove comment like: %w", err)
	}
	return u.likeResult(ctx, c.ID, false)
}

func (u *Usecase) likeResult(ctx context.Context, id uuid.UUID, liked bool) (LikeResult, error) {
	n, err := u.repo.CountLikes(ctx, id)
	if err != nil {
		return LikeResult{}, fmt.Errorf("count comment likes: %w", err)
	}
	return LikeResult{Liked: liked, LikeCount: n}, nil
}
