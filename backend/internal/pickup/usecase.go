package pickup

import (
	"context"
	"fmt"
	"slices"
	"sync"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/demand"
)

const (
	// maxRows はホームに出す行の数（テーマの行。個人の行は別に 1 つ足す）
	maxRows = 4
	// minItems は行を出す最低の商品数。これより少ない行は隠す（寂しい棚を見せない）
	minItems = 3
	// goodItems は条件をゆるめるのをやめる商品数。これ未満なら 1 段ゆるめて探し直す
	goodItems = 4
	// rowItems は 1 つの行に出す商品の最大数
	rowItems = 10
	// candidates は並べ替えの前に読む商品の数（新しい順）
	candidates = 30
	// themeCacheTTL はテーマ（需要の集計から作る見出しと条件）を覚えておく時間。需要のほかの API と同じ 60 秒
	themeCacheTTL = 60 * time.Second
	// personalMinScore は個人の行に出す「似ている点数」の下限（db/queries/pickup.sql の ListPersonalPicks）
	personalMinScore = 6
	// personalAfter は個人の行を、テーマの行の何番目のあとに入れるか
	personalAfter = 2

	// PromotionDays は掲載の日数、MaxActivePromotions は出品者ごとの掲載中の上限
	PromotionDays       = 30
	MaxActivePromotions = 3
	// promotedPool は PR 枠の候補として読む掲載中の商品の最大数
	promotedPool = 200
)

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
type Repository interface {
	ThemeItems(ctx context.Context, q ThemeQuery) ([]ItemRow, error)
	// ActivePromoted は掲載中（期限内・出品中）の商品。viewer の人の商品は除く
	ActivePromoted(ctx context.Context, viewer *uuid.UUID, limit int) ([]ItemRow, error)
	PersonalPicks(ctx context.Context, userID uuid.UUID, minScore, limit int) ([]ItemRow, error)

	PromotionTarget(ctx context.Context, itemID uuid.UUID) (PromotionTarget, bool, error)
	Promotion(ctx context.Context, itemID uuid.UUID) (Promotion, bool, error)
	CountActivePromotions(ctx context.Context, sellerID uuid.UUID) (int, error)
	// StartPromotion は掲載を始める。掲載中・上限のときは ok = false
	StartPromotion(ctx context.Context, itemID, sellerID uuid.UUID, days, maxActive int) (Promotion, bool, error)
	StopPromotion(ctx context.Context, itemID, sellerID uuid.UUID) error
}

// Rankings・Seekers は demand のうち、このモジュールが使う 2 つ（呼ぶ側が小さなインターフェースを持つ。architecture.md）。
// Rankings は demand の usecase、Seekers は demand の repository が満たす（main.go で渡す）。
type Rankings interface {
	Rankings(ctx context.Context, uid string, f demand.RankingFilter) (demand.Rankings, error)
}

// CountSeekersForItemsExcluding は、見ている人（viewer。未ログインなら uuid.Nil）の行動を外した人数。
// 商品詳細・検索・ホットと同じ数え方にして、ホームの行だけ 1 人多く見えないようにする。
type Seekers interface {
	CountSeekersForItemsExcluding(ctx context.Context, ids []uuid.UUID, viewer uuid.UUID) (map[uuid.UUID]int, error)
}

// viewerOrNil は未ログインのとき uuid.Nil（誰も外さない）。
func viewerOrNil(viewer *uuid.UUID) uuid.UUID {
	if viewer == nil {
		return uuid.Nil
	}
	return *viewer
}

// Users は uid → users.id（user の usecase が満たす）。
type Users interface {
	UserIDByFirebaseUID(ctx context.Context, uid string) (uuid.UUID, bool, error)
}

// Media は写真の保存場所から URL を作る。
type Media interface {
	PublicURL(key string) string
}

type themeCache struct {
	mu      sync.Mutex
	builtAt time.Time
	themes  []Theme
}

type Usecase struct {
	repo     Repository
	rankings Rankings
	seekers  Seekers
	users    Users
	media    Media
	now      func() time.Time
	memo     themeCache
}

func NewUsecase(repo Repository, rankings Rankings, seekers Seekers, users Users, media Media) *Usecase {
	return &Usecase{repo: repo, rankings: rankings, seekers: seekers, users: users, media: media, now: time.Now}
}

// themes は需要の集計からテーマの候補を作る（60 秒キャッシュ。作っている間は他のリクエストも待つ）。
func (u *Usecase) themes(ctx context.Context) ([]Theme, error) {
	u.memo.mu.Lock()
	defer u.memo.mu.Unlock()
	if !u.memo.builtAt.IsZero() && u.now().Sub(u.memo.builtAt) < themeCacheTTL {
		return u.memo.themes, nil
	}
	byPeople, err := u.rankings.Rankings(ctx, "", demand.RankingFilter{Limit: 50, Sort: demand.SortPeople})
	if err != nil {
		return nil, fmt.Errorf("pickup rankings: %w", err)
	}
	byGrowth, err := u.rankings.Rankings(ctx, "", demand.RankingFilter{Limit: 20, Sort: demand.SortGrowth})
	if err != nil {
		return nil, fmt.Errorf("pickup growth rankings: %w", err)
	}
	u.memo.themes = BuildThemes(byPeople.Items, byGrowth.Items)
	u.memo.builtAt = u.now()
	return u.memo.themes, nil
}

// Pickups はホームの行を作る（GET /api/home/pickups）。uid は未ログインなら ""。
//   - テーマの行：条件に合う出品中の他人の商品を、探している人が多い順 → 新しい順に最大 10 件。3 件未満の行は出さない
//   - PR：カテゴリが合う掲載中の商品を、行ごとに 1 つだけ 1・2 番目に入れる（同じ商品は 1 回だけ）
//   - 個人の行：ログイン中で、いいね・保存・閲覧から似た商品が見つかったときだけ
func (u *Usecase) Pickups(ctx context.Context, uid string) (Pickups, error) {
	var viewer *uuid.UUID
	if uid != "" {
		id, found, err := u.users.UserIDByFirebaseUID(ctx, uid)
		if err != nil {
			return Pickups{}, fmt.Errorf("find viewer: %w", err)
		}
		if found {
			viewer = &id
		}
	}
	themes, err := u.themes(ctx)
	if err != nil {
		return Pickups{}, err
	}
	promoted, err := u.repo.ActivePromoted(ctx, viewer, promotedPool)
	if err != nil {
		return Pickups{}, fmt.Errorf("active promoted: %w", err)
	}

	bucket := int(u.now().Unix() / 60) // 1 分ごとに PR の順番が回る（掲載が多いときも公平になるように）
	usedPR := map[uuid.UUID]bool{}
	var rows []Row
	for _, t := range themes {
		if len(rows) >= maxRows {
			break
		}
		items, err := u.themeItems(ctx, viewer, t)
		if err != nil {
			return Pickups{}, err
		}
		if len(items) < minItems {
			continue // 広告だけの行にならないよう、PR を足す前の数で決める
		}
		items, prID := placePR(items, promoted, t.Category, usedPR, bucket)
		cards, err := u.cards(ctx, viewer, items, prID)
		if err != nil {
			return Pickups{}, err
		}
		more := t.MoreLink()
		rows = append(rows, Row{ID: t.Kind + ":" + t.Category, Kind: t.Kind, Eyebrow: t.Eyebrow, Title: t.Title, MoreLink: &more, Items: cards})
	}

	if viewer != nil {
		picks, err := u.repo.PersonalPicks(ctx, *viewer, personalMinScore, rowItems)
		if err != nil {
			return Pickups{}, fmt.Errorf("personal picks: %w", err)
		}
		if len(picks) >= minItems {
			photoFirst(picks) // 好みの行も、先頭が「写真なし」にならないよう、写真のある商品を先に（似ている順は保つ）
			cards, err := u.cards(ctx, viewer, picks, uuid.Nil)
			if err != nil {
				return Pickups{}, err
			}
			row := Row{ID: KindPersonal, Kind: KindPersonal, Eyebrow: "見逃していませんか？", Title: "あなたの好みに近いアイテム", Items: cards}
			at := min(personalAfter, len(rows))
			rows = slices.Insert(rows, at, row)
		}
	}
	if rows == nil {
		rows = []Row{}
	}
	return Pickups{Rows: rows, AsOf: u.now().UTC().Truncate(time.Second)}, nil
}

// themeItems はテーマの商品を探す。条件をいちばん細かくした形から読み、goodItems 件に届かなければ
// 1 段ゆるめて探し直す（最後はカテゴリだけ）。読んだ候補は、条件に近い順（細かい条件で見つかった商品が先）→
// 探している人が多い順 → 新しい順に並べ替えて、最大 10 件。
// 条件に近い順を先にするのは、「ブラックのジャケット」の行の先頭が紺のブルゾン、のように見出しと合わない商品が
// 人数の多さだけで前に来ないようにするため（2026-11-15）。
func (u *Usecase) themeItems(ctx context.Context, viewer *uuid.UUID, t Theme) ([]ItemRow, error) {
	var rows []ItemRow
	tier := map[uuid.UUID]int{} // 何段目の条件で最初に見つかったか（0 がいちばん細かい条件）
	for step, f := range t.relaxed() {
		got, err := u.repo.ThemeItems(ctx, ThemeQuery{
			ViewerID: viewer, Category: t.Category, Color: f.Color, Gender: f.Gender, Height: f.Height,
			PriceMin: f.PriceMin, PriceMax: f.PriceMax, Limit: candidates,
		})
		if err != nil {
			return nil, fmt.Errorf("theme items: %w", err)
		}
		for _, r := range got {
			if _, seen := tier[r.ID]; !seen {
				tier[r.ID] = step
				rows = append(rows, r) // 前の段の候補も残す（ゆるめた検索の新しい順 30 件から落ちても消えないように）
			}
		}
		if len(rows) >= goodItems {
			break
		}
	}
	ids := make([]uuid.UUID, len(rows))
	for i, r := range rows {
		ids[i] = r.ID
	}
	people, err := u.seekers.CountSeekersForItemsExcluding(ctx, ids, viewerOrNil(viewer))
	if err != nil {
		return nil, fmt.Errorf("count seekers: %w", err)
	}
	// 新しい順（SQL の順）を保ったまま、写真のある商品を先に、その中で条件に近い順 → 人数の多い順に並べ替える
	// （古い種データなど写真のない商品が行の先頭に並んで「写真なし」だらけに見えないように。写真なしは行の後ろに回す）
	slices.SortStableFunc(rows, func(a, b ItemRow) int {
		if ha, hb := a.ThumbnailPath != "", b.ThumbnailPath != ""; ha != hb {
			if ha {
				return -1
			}
			return 1
		}
		if tier[a.ID] != tier[b.ID] {
			return tier[a.ID] - tier[b.ID]
		}
		return people[b.ID] - people[a.ID]
	})
	return rows[:min(len(rows), rowItems)], nil
}

// photoFirst は、今の順番を保ったまま、写真のある商品を先に、写真のない商品を後ろに回す。
func photoFirst(rows []ItemRow) {
	slices.SortStableFunc(rows, func(a, b ItemRow) int {
		if ha, hb := a.ThumbnailPath != "", b.ThumbnailPath != ""; ha != hb {
			if ha {
				return -1
			}
			return 1
		}
		return 0
	})
}

// placePR は、カテゴリが合う掲載中の商品を 1 つ選んで、行の 1 番目か 2 番目に入れる（なければそのまま）。
// 選んだ商品は usedPR に入れ（ほかの行の PR には使わない）、その ID を返す（PR がなければ uuid.Nil）。行にすでに入っていた同じ商品は、元の場所から外す（元の場所より後ろには動かさない）。
// 選ぶ・場所を決めるのは bucket（時間で回す）。
func placePR(items, promoted []ItemRow, category string, usedPR map[uuid.UUID]bool, bucket int) ([]ItemRow, uuid.UUID) {
	var pool []ItemRow
	for _, p := range promoted {
		if usedPR[p.ID] {
			continue
		}
		if p.CategoryCode == category || (p.ParentCode != nil && *p.ParentCode == category) {
			pool = append(pool, p)
		}
	}
	if len(pool) == 0 {
		return items, uuid.Nil
	}
	// 写真のある PR があれば、そちらだけから選ぶ（先頭に「写真なし」の広告が来ないように）
	if withPhoto := slices.DeleteFunc(slices.Clone(pool), func(p ItemRow) bool { return p.ThumbnailPath == "" }); len(withPhoto) > 0 {
		pool = withPhoto
	}
	pick := pool[bucket%len(pool)]
	usedPR[pick.ID] = true

	at := bucket % 2
	out := make([]ItemRow, 0, len(items)+1)
	for i, it := range items {
		if it.ID != pick.ID {
			out = append(out, it)
		} else {
			// もともと行に入っていた商品は、元の場所より後ろには動かさない（2026-11-15。条件にぴったり合う唯一の商品が
			// PR だと、2 番目に回されて先頭が条件に合わない商品になっていた）
			at = min(at, i)
		}
	}
	return slices.Insert(out, min(at, len(out)), pick), pick.ID
}

// cards は商品を画面に出す形にする。探している人は 1 回の SQL でまとめて数え、3 人未満は出さない（k = 3）。
// prID の商品だけが「PR」（uuid.Nil なら PR なし）。
func (u *Usecase) cards(ctx context.Context, viewer *uuid.UUID, items []ItemRow, prID uuid.UUID) ([]Card, error) {
	ids := make([]uuid.UUID, len(items))
	for i, r := range items {
		ids[i] = r.ID
	}
	people, err := u.seekers.CountSeekersForItemsExcluding(ctx, ids, viewerOrNil(viewer))
	if err != nil {
		return nil, fmt.Errorf("count seekers: %w", err)
	}
	out := make([]Card, len(items))
	for i, r := range items {
		c := Card{ID: r.ID, Title: r.Title, Price: r.Price, Brand: r.Brand, CategoryName: r.CategoryName, Promoted: prID != uuid.Nil && r.ID == prID}
		if r.Brand != nil && *r.Brand == "" {
			c.Brand = nil
		}
		if r.ThumbnailPath != "" {
			url := u.media.PublicURL(r.ThumbnailPath)
			c.ThumbnailURL = &url
		}
		if n := people[r.ID]; n >= 3 { // 3 人未満は人数も「少数」も出さない
			l := demand.PeopleLabel(n)
			c.DemandPeopleLabel = &l
		}
		out[i] = c
	}
	return out, nil
}
