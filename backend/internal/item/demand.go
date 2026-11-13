package item

// 需要の PR で足したもの：キーワードの正規化を検索に使う・需要ログ（search_events）を書く・
// いいね・保存・閲覧（api-design.md 3 章・4.4・4.5）。

import (
	"context"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
	"github.com/uttc-hackathon/backend/internal/user"
)

// recordTimeout は需要ログを 1 回書くときの上限（応答の前に書くので、遅いときも画面を長く待たせない）。
const recordTimeout = 3 * time.Second

// DemandRecorder は需要ログを書くもの。search_events の持ち主は demand なので、item はこの小さなインターフェースで頼む
// （architecture.md「モジュール同士のきまり」1。main.go で demand の Recorder を渡す）。
type DemandRecorder interface {
	RecordSearch(ctx context.Context, ev demand.SearchEvent) (bool, error)
	RecordItemEvent(ctx context.Context, ev demand.ItemEvent) (bool, error)
}

// KeywordNormalizer はキーワードをカテゴリ・色などに直すもの（ai モジュールの Normalizer が満たす）。
// userID は未ログインなら nil（未ログインの人のために Gemini は呼ばない。辞書とキャッシュだけ）。
// Gemini の失敗・時間切れでもエラーにはせず、辞書で読み取れた分だけを返す決まり。
type KeywordNormalizer interface {
	Normalize(ctx context.Context, userID *uuid.UUID, keyword string) (Normalization, error)
}

// BodyProfiles は「おすすめ順」のための身長・性別を読むもの（user の usecase が満たす）。
type BodyProfiles interface {
	BodyProfile(ctx context.Context, id uuid.UUID) (heightCm *int, gender string, found bool, err error)
}

// DemandDeps は需要まわりの部品。どれも nil でよい（そのときはその機能を使わない）。
type DemandDeps struct {
	Recorder   DemandRecorder
	Normalizer KeywordNormalizer
	Profiles   BodyProfiles
	// Seekers は商品ごとの「探している人」の正確な人数を数える（demand の PostgresRepository が満たす。言葉にするのは demand.SeekerLabel）
	Seekers SeekerCounter
}

// SeekerCounter は商品ごとの「探している人」をまとめて数えるもの（一覧でも SQL は 1 回）。
type SeekerCounter interface {
	CountSeekersForItems(ctx context.Context, ids []uuid.UUID) (map[uuid.UUID]int, error)
}

// UseDemand は需要まわりの部品を渡す（main.go で、ほかの部品を作ったあとに呼ぶ）。
// NewUsecase の引数を増やさないのは、ai（Normalizer）が item を使うので、作る順番の都合で後から渡すため。
func (u *Usecase) UseDemand(d DemandDeps) {
	u.demand = d
}

// hasCondition は「何か条件（キーワードか絞り込み）がある」か。条件のない一覧（ただの新着）は需要ログにしない。
func (p SearchParams) hasCondition() bool {
	return p.Keyword != nil || p.Category != nil || len(p.Colors) > 0 || p.Size != nil || p.Height != nil ||
		p.Gender != nil || len(p.Materials) > 0 || p.ConditionMin != nil || p.PriceMin != nil || p.PriceMax != nil
}

// optionalUserID はログイン中の人のユーザー ID（未ログイン・未登録なら nil）。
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

// applyKeyword はキーワードを正規化し、読み取れた項目を「画面で選んでいない項目だけ」絞り込みに足す。
// 絞り込みにできなかった残りの言葉は、タイトル・ブランドの部分一致に使う（p.Keywords）。
// キーワードがなければ nil を返す。
func (u *Usecase) applyKeyword(ctx context.Context, viewerID *uuid.UUID, p *SearchParams) *Normalization {
	if p.Keyword == nil {
		return nil
	}
	n := Normalization{RemainingKeyword: *p.Keyword, From: "none", ColorCodes: []string{}, MaterialCodes: []string{}}
	if u.demand.Normalizer != nil {
		got, err := u.demand.Normalizer.Normalize(ctx, viewerID, *p.Keyword)
		if err != nil {
			// 正規化はおまけ。失敗してもキーワードの部分一致で検索を続ける
			slog.WarnContext(ctx, "keyword normalization failed", "err", err)
		} else {
			n = got
		}
	}

	n.Applied = []string{}
	if n.CategoryCode != nil && p.Category == nil {
		p.Category = n.CategoryCode
		n.Applied = append(n.Applied, "category")
	}
	if len(n.ColorCodes) > 0 && len(p.Colors) == 0 {
		p.Colors = n.ColorCodes
		n.Applied = append(n.Applied, "color")
	}
	if len(n.MaterialCodes) > 0 && len(p.Materials) == 0 {
		p.Materials = n.MaterialCodes
		n.Applied = append(n.Applied, "material")
	}
	if n.HeightCm != nil && p.Height == nil {
		p.Height = n.HeightCm
		n.Applied = append(n.Applied, "height")
	}
	if n.GenderTarget != nil && p.Gender == nil {
		p.Gender = n.GenderTarget
		n.Applied = append(n.Applied, "gender")
	}
	p.Keywords = strings.Fields(n.RemainingKeyword)
	return &n
}

// fillViewerBody は、おすすめ順のために見ている人の身長と好み（対象）を入れる。
func (u *Usecase) fillViewerBody(ctx context.Context, viewerID uuid.UUID, p *SearchParams) error {
	if u.demand.Profiles == nil {
		return nil
	}
	height, gender, found, err := u.demand.Profiles.BodyProfile(ctx, viewerID)
	if err != nil {
		return fmt.Errorf("viewer profile: %w", err)
	}
	if found {
		p.ViewerHeight = height
		p.ViewerTarget = user.TargetForGender(gender)
	}
	return nil
}

// searchEventOf は検索条件（キーワードから足した分も含む）を需要ログの中身にする。
func searchEventOf(userID uuid.UUID, p SearchParams, total int) demand.SearchEvent {
	return demand.SearchEvent{
		UserID:        userID,
		ResultCount:   total,
		CategoryCode:  p.Category,
		ColorCodes:    p.Colors,
		MaterialCodes: p.Materials,
		HeightCm:      p.Height,
		GenderTarget:  p.Gender,
		ConditionMin:  p.ConditionMin,
		PriceMin:      p.PriceMin,
		PriceMax:      p.PriceMax,
		RawKeyword:    p.Keyword,
	}
}

// record は需要ログ・閲覧数を、応答を返す前に書く。応答のあとに別の goroutine で書くと、Cloud Run は
// 応答のあと CPU をほぼ止めるので途中で切れることがある（DM の AI 回答で起きたのと同じ）。
// 速い DB の書き込みだけなので待たせても数ミリ秒。上限時間をつけ、失敗はログに出すだけ
// （需要ログは「あると良い」もの。探す・見る操作そのものは失敗させない）。
func (u *Usecase) record(ctx context.Context, what string, f func(ctx context.Context) error) {
	c, cancel := context.WithTimeout(context.WithoutCancel(ctx), recordTimeout)
	defer cancel()
	if err := f(c); err != nil {
		slog.WarnContext(c, "demand log failed", "what", what, "err", err)
	}
}

// recordSearch は検索を需要ログに書き、需要として数えたら true（意味を読み取れない検索・オプトアウト・失敗は false）。
func (u *Usecase) recordSearch(ctx context.Context, ev demand.SearchEvent) bool {
	if u.demand.Recorder == nil {
		return false
	}
	recorded := false
	u.record(ctx, "search", func(c context.Context) error {
		var err error
		recorded, err = u.demand.Recorder.RecordSearch(c, ev)
		return err
	})
	return recorded
}

// recordView は閲覧数を数え（同じ人は 1 回）、その日はじめて見たなら需要ログに view を書く。
func (u *Usecase) recordView(ctx context.Context, viewerID, itemID uuid.UUID) {
	u.record(ctx, "view", func(c context.Context) error {
		newToday, err := u.repo.TouchView(c, itemID, viewerID)
		if err != nil || !newToday || u.demand.Recorder == nil {
			return err
		}
		rec, err := u.repo.ReactionTarget(c, itemID)
		if err != nil {
			return err
		}
		_, err = u.demand.Recorder.RecordItemEvent(c, itemEventOf(viewerID, itemID, demand.EventView, demand.SourceDetail, rec))
		return err
	})
}

// recordItemEvent は需要ログを書き、需要として数えたら true（オプトアウト・フィードの偶然のいいね・失敗は false）。
func (u *Usecase) recordItemEvent(ctx context.Context, ev demand.ItemEvent) bool {
	if u.demand.Recorder == nil {
		return false
	}
	var counted bool
	u.record(ctx, ev.Type, func(c context.Context) error {
		ok, err := u.demand.Recorder.RecordItemEvent(c, ev)
		counted = ok && err == nil
		return err
	})
	return counted
}

// RecordFeedView は動画フィードで 2 秒見たことを数える（POST /api/items/{itemId}/views）。
// 閲覧数だけを数え、需要ログは書かない（フィードは流れてくる物を見ているだけで、探した記録ではないため）。
// 自分の商品は数えない（何もせずに成功）。見られない商品は 404。
func (u *Usecase) RecordFeedView(ctx context.Context, uid, itemID string) error {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return err
	}
	id, t, err := u.reactionTarget(ctx, userID, itemID, false, nil)
	if err != nil {
		return err
	}
	if t.SellerID == userID {
		return nil
	}
	if err := u.repo.AddFeedView(ctx, id, userID); err != nil {
		return fmt.Errorf("add feed view: %w", err)
	}
	return nil
}

func itemEventOf(userID, itemID uuid.UUID, eventType, source string, t ReactionTarget) demand.ItemEvent {
	return demand.ItemEvent{
		UserID:       userID,
		Type:         eventType,
		Source:       source,
		ItemID:       itemID,
		CategoryCode: t.CategoryCode,
		ColorCode:    t.ColorCode,
		MaterialCode: t.MaterialCode,
		GenderTarget: t.GenderTarget,
		FitHeightMin: t.FitHeightMin,
		FitHeightMax: t.FitHeightMax,
	}
}

// =========================================================
// いいね・保存（api-design.md 4.5、requirements.md「保存（商品のブックマーク）」）
// =========================================================

var (
	errCannotLikeOwn = &ConflictError{Code: "CANNOT_LIKE_OWN_ITEM", Message: "自分の商品にはいいねできません"}
	errCannotSaveOwn = &ConflictError{Code: "CANNOT_SAVE_OWN_ITEM", Message: "自分の商品は保存できません"}
)

// reactionTarget は、いいね・保存できる商品か（見えるか・自分の商品でないか）を確かめる。
// 見えない商品（非表示・他人のスタンバイ品など）は 404。forAdd が false（外すとき）は自分の商品でもよい。
func (u *Usecase) reactionTarget(ctx context.Context, userID uuid.UUID, itemID string, forAdd bool, ownErr error) (uuid.UUID, ReactionTarget, error) {
	id, err := uuid.Parse(itemID)
	if err != nil {
		return uuid.Nil, ReactionTarget{}, ErrNotFound
	}
	t, err := u.repo.ReactionTarget(ctx, id)
	if err != nil {
		return uuid.Nil, ReactionTarget{}, err
	}
	isMine := t.SellerID == userID
	if t.Hidden || !(t.Status == StatusListed || t.Status == StatusSold || isMine) {
		return uuid.Nil, ReactionTarget{}, ErrNotFound
	}
	if forAdd && isMine {
		return uuid.Nil, ReactionTarget{}, ownErr
	}
	return id, t, nil
}

// Like はいいねする（PUT /api/items/{itemId}/like）。何度呼んでも 1 回分。
// 新しくいいねしたときだけ需要ログに like（重み 2）を書く（フィードからは条件つき。demand の Recorder）。
func (u *Usecase) Like(ctx context.Context, uid, itemID string, in ReactionInput) (LikeResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return LikeResult{}, err
	}
	id, t, err := u.reactionTarget(ctx, userID, itemID, true, errCannotLikeOwn)
	if err != nil {
		return LikeResult{}, err
	}
	added, err := u.repo.AddLike(ctx, userID, id)
	if err != nil {
		return LikeResult{}, fmt.Errorf("add like: %w", err)
	}
	counted := false
	if added {
		counted = u.recordItemEvent(ctx, itemEventOf(userID, id, demand.EventLike, deref(in.Source), t))
	}
	n, err := u.repo.CountLikes(ctx, id)
	if err != nil {
		return LikeResult{}, fmt.Errorf("count likes: %w", err)
	}
	return LikeResult{Liked: true, LikeCount: n, CountedAsDemand: counted}, nil
}

// Unlike はいいねを外す（DELETE /api/items/{itemId}/like）。いいねしていなくても成功（何度呼んでも同じ）。
// 需要ログは消さない（「そのとき探していた」記録なので）。
func (u *Usecase) Unlike(ctx context.Context, uid, itemID string) (LikeResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return LikeResult{}, err
	}
	id, _, err := u.reactionTarget(ctx, userID, itemID, false, nil)
	if err != nil {
		return LikeResult{}, err
	}
	if err := u.repo.RemoveLike(ctx, userID, id); err != nil {
		return LikeResult{}, fmt.Errorf("remove like: %w", err)
	}
	n, err := u.repo.CountLikes(ctx, id)
	if err != nil {
		return LikeResult{}, fmt.Errorf("count likes: %w", err)
	}
	return LikeResult{Liked: false, LikeCount: n}, nil
}

// Save は商品を保存する（PUT /api/items/{itemId}/save）。本人にしか見えない。何度呼んでも 1 回分。
// 新しく保存したときだけ需要ログに item_save（重み 3）を書く。
func (u *Usecase) Save(ctx context.Context, uid, itemID string, in ReactionInput) (SaveResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return SaveResult{}, err
	}
	id, t, err := u.reactionTarget(ctx, userID, itemID, true, errCannotSaveOwn)
	if err != nil {
		return SaveResult{}, err
	}
	added, err := u.repo.AddSave(ctx, userID, id)
	if err != nil {
		return SaveResult{}, fmt.Errorf("add save: %w", err)
	}
	if added {
		u.recordItemEvent(ctx, itemEventOf(userID, id, demand.EventItemSave, deref(in.Source), t))
	}
	return SaveResult{Saved: true}, nil
}

// Unsave は保存を外す（DELETE /api/items/{itemId}/save）。
func (u *Usecase) Unsave(ctx context.Context, uid, itemID string) (SaveResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return SaveResult{}, err
	}
	id, _, err := u.reactionTarget(ctx, userID, itemID, false, nil)
	if err != nil {
		return SaveResult{}, err
	}
	if err := u.repo.RemoveSave(ctx, userID, id); err != nil {
		return SaveResult{}, fmt.Errorf("remove save: %w", err)
	}
	return SaveResult{Saved: false}, nil
}

// ListReacted は、いいね（kind = like。GET /api/users/me/likes）・保存（kind = save。GET /api/users/me/saved-items）
// した商品を押した順（新しい順）に返す。出品中と売り切れだけ（スタンバイに戻った・非表示の商品は出ない）。
func (u *Usecase) ListReacted(ctx context.Context, uid, kind string, cursor *Cursor, limit int) (ReactedItemsResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return ReactedItemsResult{}, err
	}
	items, err := u.repo.ListReacted(ctx, kind, userID, cursor, limit+1)
	if err != nil {
		return ReactedItemsResult{}, fmt.Errorf("list %s items: %w", kind, err)
	}
	var next *string
	if len(items) > limit {
		items = items[:limit]
		last := items[len(items)-1]
		c := EncodeCursor(Cursor{Sort: sortReacted, ListedAt: last.ReactedAt, ID: last.ID})
		next = &c
	}
	u.addSeekerLabels(ctx, items)
	for i := range items {
		items[i].ThumbnailURL = u.publicURL(items[i].ThumbnailPath)
	}
	if items == nil {
		items = []Summary{}
	}
	return ReactedItemsResult{Items: items, NextCursor: next}, nil
}

func deref(s *string) string {
	if s == nil {
		return ""
	}
	return *s
}

// =========================================================
// 探している人（需要の見える化。2026-11-01）
// =========================================================

// seekerLabels は商品ごとの「探している人」の言葉（「8人」「少数」。いなければ入らない）を、1 回の SQL でまとめて作る。
// 数え方は db/queries/demand.sql の「探している人」。3 人未満を「少数」にするのは demand.SeekerLabel の 1 か所だけ。
// 数えられなくても一覧・詳細は出したいので、失敗はログに出して空にする（タグが出ないだけ）。
func (u *Usecase) seekerLabels(ctx context.Context, ids []uuid.UUID) map[uuid.UUID]*string {
	return u.seekerLabelsFor(ctx, ids, nil)
}

// viewerSeekerCounter は「見ている人の行動を外した」人数も数えられるもの（demand の PostgresRepository が満たす）。
type viewerSeekerCounter interface {
	CountSeekersForItemsExcluding(ctx context.Context, ids []uuid.UUID, viewer uuid.UUID) (map[uuid.UUID]int, error)
}

// seekerLabelsFor は seekerLabels から、見ている人（viewerID。未ログインは nil）の行動も外したもの。
// 商品詳細・検索の札に使う（ホット・需要チェック・「着なくなったら」と同じ人数にそろえる）。
// 外せない部品のとき（テストの偽物など）は、見ている人を含めた人数のまま。
func (u *Usecase) seekerLabelsFor(ctx context.Context, ids []uuid.UUID, viewerID *uuid.UUID) map[uuid.UUID]*string {
	out := map[uuid.UUID]*string{}
	if u.demand.Seekers == nil || len(ids) == 0 {
		return out
	}
	var counts map[uuid.UUID]int
	var err error
	if vc, ok := u.demand.Seekers.(viewerSeekerCounter); ok && viewerID != nil {
		counts, err = vc.CountSeekersForItemsExcluding(ctx, ids, *viewerID)
	} else {
		counts, err = u.demand.Seekers.CountSeekersForItems(ctx, ids)
	}
	if err != nil {
		slog.WarnContext(ctx, "count seekers failed", "err", err)
		return out
	}
	for id, n := range counts {
		if l := demand.SeekerLabel(n); l != nil {
			out[id] = l
		}
	}
	return out
}

// addSeekerLabels は一覧（ItemSummary）に「探している人」を付ける。
func (u *Usecase) addSeekerLabels(ctx context.Context, items []Summary) {
	u.addSeekerLabelsFor(ctx, items, nil)
}

// addSeekerLabelsFor は addSeekerLabels から、見ている人の行動も外したもの（検索の一覧）。
func (u *Usecase) addSeekerLabelsFor(ctx context.Context, items []Summary, viewerID *uuid.UUID) {
	ids := make([]uuid.UUID, len(items))
	for i := range items {
		ids[i] = items[i].ID
	}
	labels := u.seekerLabelsFor(ctx, ids, viewerID)
	for i := range items {
		items[i].DemandPeopleLabel = labels[items[i].ID]
	}
}

// fromMySearchesLimit は「あなたの検索から生まれた新着」に出す最大の件数。
const fromMySearchesLimit = 20

// FromMySearches は「あなたの検索から生まれた新着」（GET /api/feed/from-my-searches）。
// 本人の過去 30 日の検索・0 件・検索条件の保存に合い、その検索のあとに出品された商品（新しい順・最大 20 件）。
// 「需要に含めない」の人は需要ログがないので、何も出ない（requirements.md 5 章のとおり）。
func (u *Usecase) FromMySearches(ctx context.Context, uid string) (ReactedItemsResult, error) {
	userID, err := u.userID(ctx, uid)
	if err != nil {
		return ReactedItemsResult{}, err
	}
	items, err := u.repo.ListFromMySearches(ctx, userID, fromMySearchesLimit)
	if err != nil {
		return ReactedItemsResult{}, fmt.Errorf("list from my searches: %w", err)
	}
	for i := range items {
		items[i].ThumbnailURL = u.publicURL(items[i].ThumbnailPath)
	}
	u.addSeekerLabels(ctx, items)
	if items == nil {
		items = []Summary{}
	}
	return ReactedItemsResult{Items: items}, nil
}
