package demand

import (
	"cmp"
	"context"
	"fmt"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/user"
)

const (
	// k-匿名性（k = 3）：3 人未満のジャンルは人数・予算・素材の内訳・伸び率を出さない。
	// 少ない人数だと「誰が探しているか」を推測されうるため（requirements.md 5 章）。
	minPeopleToShow = 3
	// 予算の中心は 500 円単位に丸めて出す（db-design.md 4.5）
	budgetUnit = 500
	// 集計回は 35 日分だけ残す（db-design.md 5 章）
	snapshotRetention = 35 * 24 * time.Hour
	// 1 回の集計のジャンルを最大いくつまで読むか。matchesMe・急上昇の並べ替えは Go で行うので、
	// 絞り込む前のジャンルをまとめて読む（ハッカソンの規模では数百行）
	maxGenresPerSnapshot = 2000
	// 自分に合う身長の幅（自分のまとまり ±5cm。170 の人なら 165・170・175）
	matchHeightRange = 5
	// 「持っていそうな物」：上位何位までのジャンルから、何件まで出すか
	likelyMaxRank  = 50
	likelyMaxItems = 5

	noMaterialCode  = "none"
	noMaterialLabel = "素材の指定なし"
)

var genderLabels = map[string]string{
	"mens":   "メンズ",
	"womens": "レディース",
	"unisex": "ユニセックス",
}

// growthBases は急上昇で「どれくらい前の回と比べるか」と、その前後どこまでの回なら使ってよいか。
var growthBases = map[string]struct{ ago, tolerance time.Duration }{
	GrowthBaseDay:  {ago: 24 * time.Hour, tolerance: 6 * time.Hour},
	GrowthBaseWeek: {ago: 7 * 24 * time.Hour, tolerance: 2 * 24 * time.Hour},
}

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
type Repository interface {
	// LatestSnapshotAt はいちばん新しい集計回の時刻。1 回も集計していなければ found = false。
	LatestSnapshotAt(ctx context.Context) (at time.Time, found bool, err error)
	SnapshotGenres(ctx context.Context, at time.Time, f RankingFilter) ([]Genre, error)
	// SnapshotNear は target にいちばん近い集計回（from〜to の中だけ）。なければ found = false。
	SnapshotNear(ctx context.Context, target, from, to time.Time) (at time.Time, found bool, err error)
	// LiveGenres はビューからその場で計算する（重い）。
	LiveGenres(ctx context.Context, f RankingFilter) ([]Genre, error)
	// MaterialNames は素材コード → 日本語名。
	MaterialNames(ctx context.Context) (map[string]string, error)
	SaveSnapshot(ctx context.Context, at time.Time) (rows int64, err error)
	DeleteSnapshotsBefore(ctx context.Context, before time.Time) (rows int64, err error)
	// StandbyItemsForGenre は sellerID の人のスタンバイ品のうち、カテゴリ・色が合うもの（色が nil なら色は問わない）。
	StandbyItemsForGenre(ctx context.Context, sellerID uuid.UUID, category string, color *string) ([]StandbyItem, error)
}

type Usecase struct {
	repo  Repository
	users Users            // nil ならログイン中の人の情報を使わない（matchesMe なし）
	now   func() time.Time // テストで時刻を固定できるように
	// seekers は「探している人」を数える部品（UseSeekers で渡す。nil なら使わない）
	seekers SeekerRepository
	// insight は出品フォームの価格のグラフ用（UseSeekers の repo が満たしていれば入る。nil なら空の答え）
	insight priceInsightReader
	// sellers は商品の出品者を引く（price-insight の itemId 用。UseSeekers の repo が満たしていれば入る）
	sellers itemSellerReader
	// maps は需要マップ用（UseSeekers の repo が満たしていれば入る。nil なら空のマップ）
	maps mapReader
	// sellNotifier は売りどきアラートを入れる（UseSellTiming で渡す。nil なら送らない）
	sellNotifier SellTimingNotifier
	// media は見張りのサムネイルの URL を作る（UseMedia で渡す。nil なら写真の URL なし）
	media MediaURLs
	// suggestSrc・suggestMemo は検索候補用（UseSuggest で渡す。suggest.go）
	suggestSrc  SuggestSource
	suggestMemo suggestCache
	// indexSrc・indexMemo は需要インデックス用（UseDemandIndex で渡す。demand_index.go）
	indexSrc  DemandIndexSource
	indexMemo demandIndexCache
}

func NewUsecase(repo Repository, users Users) *Usecase {
	return &Usecase{repo: repo, users: users, now: time.Now}
}

// genreKey はジャンル（カテゴリ × 色 × 身長 × 対象）を比べるためのキー。null は "-"。
func genreKey(g Genre) string {
	s := func(p *string) string {
		if p == nil {
			return "-"
		}
		return *p
	}
	h := "-"
	if g.HeightBucket != nil {
		h = fmt.Sprint(*g.HeightBucket)
	}
	return g.CategoryCode + "|" + s(g.ColorCode) + "|" + h + "|" + s(g.GenderTarget)
}

// Rankings は「近日ホットなジャンル」を返す（GET /api/demand/rankings）。uid は未ログインなら ""。
//   - ログイン中なら各行に matchesMe（自分の身長 ±5cm・好みに合うか）をつける。forMe=true なら合う行だけ
//   - 比べる前の回（24 時間前か 7 日前に近い集計回）があれば、各行に growth（伸び率・新しく入った）をつける
//   - sort=growth なら、3 人以上のジャンルだけを伸び率の高い順に並べる（急上昇）
func (u *Usecase) Rankings(ctx context.Context, uid string, f RankingFilter) (Rankings, error) {
	f = withDefaults(f)
	viewer, err := u.viewer(ctx, uid)
	if err != nil {
		return Rankings{}, err
	}
	if f.ForMe && viewer == nil {
		return Rankings{}, ErrLoginRequired
	}

	at, fromSnapshot, genres, err := u.loadGenres(ctx, f)
	if err != nil {
		return Rankings{}, err
	}
	materialNames, err := u.repo.MaterialNames(ctx)
	if err != nil {
		return Rankings{}, fmt.Errorf("material names: %w", err)
	}

	// 急上昇：比べる前の回の人数（ジャンルごと）
	var before map[string]int
	var baseAt *time.Time
	if fromSnapshot {
		before, baseAt, err = u.baseline(ctx, at, f)
		if err != nil {
			return Rankings{}, err
		}
	}

	type row struct {
		pub   DemandGenre
		g     Genre
		ratio float64 // 伸び率（並べ替えにだけ使う。外には出さない）
	}
	rows := make([]row, 0, len(genres))
	for _, g := range genres {
		pub := toPublic(g, materialNames)
		if viewer != nil {
			m := viewer.matches(g)
			if f.ForMe && !m {
				continue
			}
			pub.MatchesMe = &m
		}
		var ratio float64
		if before != nil {
			pub.Growth, ratio = growthOf(g.PeopleCount, before[genreKey(g)])
			if pub.Growth != nil && pub.Growth.IsNew {
				pub.PreviousRank = nil // NEW（前は少数・なし）に順位の動き（▲▼）は付けない。伸びのバッジ（NEW）と矛盾するため
			}
		}
		if f.Sort == SortGrowth && pub.Growth == nil {
			continue // 急上昇には 3 人以上のジャンルだけを並べる（伸び率から少ない人数を推測されないように）
		}
		rows = append(rows, row{pub: pub, g: g, ratio: ratio})
	}

	if f.Sort == SortGrowth {
		slices.SortStableFunc(rows, func(a, b row) int {
			// 伸び率（% が出せる増えた行）→ NEW（前が少数・なし）→ 横ばい・減った行。
			// NEW は前が 0〜2 人なので伸び率が大きく出がちで、そのまま混ぜると上位を NEW だけが占めてしまう。
			// 本当の % のある行を先に並べ、NEW はその後ろ（人数の多い順）にまとめる
			if ga, gb := growthGroup(a.pub.Growth), growthGroup(b.pub.Growth); ga != gb {
				return cmp.Compare(ga, gb)
			}
			if growthGroup(a.pub.Growth) == 1 { // NEW どうしは今の人数の多い順（伸び率は前の人数が逆算できるので使わない）
				return cmp.Or(cmp.Compare(b.g.PeopleCount, a.g.PeopleCount), cmp.Compare(a.g.Rank, b.g.Rank))
			}
			return cmp.Or(cmp.Compare(b.ratio, a.ratio), cmp.Compare(a.g.Rank, b.g.Rank))
		})
		for i := range rows {
			r := i + 1
			rows[i].pub.GrowthRank = &r
		}
	}

	items := make([]DemandGenre, 0, min(len(rows), f.Limit))
	for _, r := range rows[:min(len(rows), f.Limit)] {
		items = append(items, r.pub)
	}
	return Rankings{SnapshotAt: at, Sort: f.Sort, GrowthBase: f.GrowthBase, BaseSnapshotAt: baseAt, Items: items}, nil
}

// growthGroup は急上昇の並びの組：0 = 増えた（% あり）、1 = NEW、2 = 横ばい・減った。
func growthGroup(g *Growth) int {
	switch {
	case g == nil || g.IsNew:
		return 1
	case g.Trend != nil && *g.Trend == "up":
		return 0
	default:
		return 2
	}
}

func withDefaults(f RankingFilter) RankingFilter {
	if f.Sort == "" {
		f.Sort = SortPeople
	}
	if f.GrowthBase == "" {
		f.GrowthBase = GrowthBaseWeek
	}
	if f.Limit <= 0 {
		f.Limit = 20
	}
	return f
}

// loadGenres は最新の集計回のジャンルを読む。まだ 1 回も集計していなければ、ビューからその場で計算する。
func (u *Usecase) loadGenres(ctx context.Context, f RankingFilter) (time.Time, bool, []Genre, error) {
	at, found, err := u.repo.LatestSnapshotAt(ctx)
	if err != nil {
		return time.Time{}, false, nil, fmt.Errorf("latest snapshot: %w", err)
	}
	all := f
	all.Limit = maxGenresPerSnapshot

	var genres []Genre
	if found {
		genres, err = u.repo.SnapshotGenres(ctx, at, all)
	} else {
		// まだ 1 回も集計していない（立ち上げ直後など）。重いが、ビューから直接計算して空の画面を避ける
		at = u.now().UTC().Truncate(time.Second)
		genres, err = u.repo.LiveGenres(ctx, all)
	}
	if err != nil {
		return time.Time{}, false, nil, fmt.Errorf("load genres: %w", err)
	}
	rankByPeople(genres)
	return at, found, genres, nil
}

// rankByPeople は順位を「探している人の数が多い順」に付け直す（人数が同じなら、集計回の順位のまま）。
// 集計回の順位（score＝いいね・保存などの重みつき）のままだと、画面の「探している人が多い順です」と、見えている人数の並びが食い違い、
// 3 人未満の「少数」の行が人数の多い行より上に出ることもあった。3 人未満は人数が小さいので、自然にいちばん後ろに並ぶ。
// 前回の順位（PreviousRank）も、前の回の人数で同じ並べ方をして付け直す（今と同じ基準で比べないと ▲▼ がうそになる）。
// 前の回にあって今はない行は、前回の並びに入れない（今の画面に出ない行は動きを言えないため）。
func rankByPeople(genres []Genre) {
	slices.SortStableFunc(genres, func(a, b Genre) int {
		return cmp.Or(cmp.Compare(b.PeopleCount, a.PeopleCount), cmp.Compare(a.Rank, b.Rank))
	})
	prev := make([]int, 0, len(genres)) // 前の回に行があった genres の添え字
	for i := range genres {
		genres[i].Rank = i + 1
		if genres[i].PreviousPeople != nil {
			prev = append(prev, i)
		} else {
			genres[i].PreviousRank = nil
		}
	}
	slices.SortStableFunc(prev, func(a, b int) int {
		return cmp.Compare(*genres[b].PreviousPeople, *genres[a].PreviousPeople)
	})
	for n, i := range prev {
		p := n + 1
		genres[i].PreviousRank = &p
	}
}

// baseline は急上昇で比べる前の回を探し、ジャンルごとの人数を返す。なければ nil。
func (u *Usecase) baseline(ctx context.Context, at time.Time, f RankingFilter) (map[string]int, *time.Time, error) {
	b := growthBases[f.GrowthBase]
	target := at.Add(-b.ago)
	baseAt, found, err := u.repo.SnapshotNear(ctx, target, target.Add(-b.tolerance), target.Add(b.tolerance))
	if err != nil {
		return nil, nil, fmt.Errorf("baseline snapshot: %w", err)
	}
	if !found {
		return nil, nil, nil
	}
	all := f
	all.Limit = maxGenresPerSnapshot
	genres, err := u.repo.SnapshotGenres(ctx, baseAt, all)
	if err != nil {
		return nil, nil, fmt.Errorf("baseline genres: %w", err)
	}
	before := make(map[string]int, len(genres))
	for _, g := range genres {
		before[genreKey(g)] = g.PeopleCount
	}
	return before, &baseAt, nil
}

// growthOf は伸び率を出す。k-匿名性のため（このファイルの 1 か所で判断する）：
//   - 今 3 人未満 → 出さない（nil）
//   - 前の回が 3 人未満・なかった → 「新しく入ってきた」（isNew）だけ。% は出さない（前の人数が逆算できるため）
//   - どちらも 3 人以上 → 伸び（%）
//
// 2 つ目の返り値は並べ替え用の伸び率（外には出さない）。
func growthOf(now, before int) (*Growth, float64) {
	if now < minPeopleToShow {
		return nil, 0
	}
	ratio := float64(now-before) / float64(max(before, 1))
	if before < minPeopleToShow {
		return &Growth{IsNew: true}, ratio
	}
	p := (now - before) * 100 / before
	return &Growth{Percent: &p, Trend: WeekTrend(now, before)}, ratio
}

// viewer はログイン中の人の身長のまとまりと好み（対象）を返す。未ログイン・未登録なら nil。
func (u *Usecase) viewer(ctx context.Context, uid string) (*Viewer, error) {
	if uid == "" || u.users == nil {
		return nil, nil
	}
	me, found, err := u.users.UserByFirebaseUID(ctx, uid)
	if err != nil {
		return nil, fmt.Errorf("find viewer: %w", err)
	}
	if !found {
		return nil, nil
	}
	v := &Viewer{UserID: me.ID, Target: user.TargetForGender(me.Gender)}
	if me.HeightCm != nil {
		v.HeightBucket = heightBucket(*me.HeightCm)
	}
	return v, nil
}

// matches はジャンルがこの人の体（身長のまとまり ±5cm）と好みに合うか。
//   - 身長：ジャンルに身長がない・本人の身長が未登録なら、身長では外さない
//   - 対象：本人が「どちらも」（nil）ならすべて。メンズの人には メンズ・男女兼用・指定なし
func (v Viewer) matches(g Genre) bool {
	if v.HeightBucket != nil && g.HeightBucket != nil {
		d := *g.HeightBucket - *v.HeightBucket
		if d < -matchHeightRange || d > matchHeightRange {
			return false
		}
	}
	if v.Target != nil && g.GenderTarget != nil && *g.GenderTarget != "unisex" && *g.GenderTarget != *v.Target {
		return false
	}
	return true
}

// LikelyItems は「あなたが持っていそうな物」を返す（GET /api/users/me/likely-items）。
// ホットなジャンル（上位 50 位まで）のうち、身長のまとまりが本人と ±5cm・好みに合うものを、順位の高い順に 5 件。
// 本人の過去の検索から生まれたジャンルも外さない（requirements.md「自分の過去の検索」の決定）。
func (u *Usecase) LikelyItems(ctx context.Context, uid string) (LikelyItems, error) {
	v, err := u.viewer(ctx, uid)
	if err != nil {
		return LikelyItems{}, err
	}
	if v == nil {
		return LikelyItems{}, ErrNotRegistered
	}
	out := LikelyItems{HeightBucket: v.HeightBucket, GenderTarget: v.Target, Items: []LikelyItem{}}
	if v.HeightBucket == nil {
		reason := "HEIGHT_NOT_SET"
		out.Reason = &reason
		return out, nil
	}

	f := withDefaults(RankingFilter{})
	at, fromSnapshot, genres, err := u.loadGenres(ctx, f)
	if err != nil {
		return LikelyItems{}, err
	}
	// ホットのランキングと同じ「7 日前との比べ方」で伸びをつける（「くわしく」の伸びがランキングの行と食い違わないように）
	var before map[string]int
	if fromSnapshot {
		before, _, err = u.baseline(ctx, at, f)
		if err != nil {
			return LikelyItems{}, err
		}
	}
	materialNames, err := u.repo.MaterialNames(ctx)
	if err != nil {
		return LikelyItems{}, fmt.Errorf("material names: %w", err)
	}

	for _, g := range genres {
		if len(out.Items) >= likelyMaxItems || g.Rank > likelyMaxRank {
			break // genres は順位順
		}
		if g.HeightBucket == nil || !v.matches(g) {
			continue // 「あなたと同じ○cm前後」と言えるジャンルだけ
		}
		standby, err := u.repo.StandbyItemsForGenre(ctx, v.UserID, g.CategoryCode, g.ColorCode)
		if err != nil {
			return LikelyItems{}, fmt.Errorf("standby items: %w", err)
		}
		pub := toPublic(g, materialNames)
		if before != nil {
			pub.Growth, _ = growthOf(g.PeopleCount, before[genreKey(g)])
			if pub.Growth != nil && pub.Growth.IsNew {
				pub.PreviousRank = nil
			}
		}
		m := true
		pub.MatchesMe = &m
		out.Items = append(out.Items, LikelyItem{Genre: pub, Message: likelyMessage(g), MyStandbyItems: nonNilItems(standby)})
	}
	return out, nil
}

// likelyMessage は「あなたと同じ170cm前後・メンズ向けの ブラック／ジャケット が人気1位です」のような文を作る。
func likelyMessage(g Genre) string {
	var who string
	if g.GenderTarget != nil && *g.GenderTarget != "unisex" {
		who = "・" + genderLabels[*g.GenderTarget] + "向け"
	}
	what := g.CategoryName
	if g.ColorName != nil {
		what = *g.ColorName + "／" + what
	}
	return fmt.Sprintf("あなたと同じ%dcm前後%sの「%s」が人気%d位です", *g.HeightBucket, who, what, g.Rank)
}

func nonNilItems(s []StandbyItem) []StandbyItem {
	if s == nil {
		return []StandbyItem{}
	}
	return s
}

// RefreshSnapshot は今の需要に順位をつけて保存する（POST /api/internal/jobs/refresh-demand）。
// Cloud Scheduler が 15 分ごとに呼ぶ想定。
func (u *Usecase) RefreshSnapshot(ctx context.Context) (RefreshResult, error) {
	at := u.now().UTC().Truncate(time.Second)

	rows, err := u.repo.SaveSnapshot(ctx, at)
	if err != nil {
		return RefreshResult{}, fmt.Errorf("save snapshot: %w", err)
	}
	deleted, err := u.repo.DeleteSnapshotsBefore(ctx, at.Add(-snapshotRetention))
	if err != nil {
		return RefreshResult{}, fmt.Errorf("delete old snapshots: %w", err)
	}

	// 売りどきアラート：このアプリで買った服を探している人がはっきり増えたら、持ち主に知らせる（sell_timing.go）
	alerts := u.sendSellTimingAlerts(ctx, at)
	// 見張り・値下げ提案（1 人 1 日 1 件を売りどきと分け合うので、この順に送る）
	watchAlerts := u.sendWatchAlerts(ctx, at)
	priceHints := u.sendPriceHints(ctx, at)

	// TODO(通知): ランクインした人（on_rank_in）への通知、スタンバイ品への通知をここに足す（api-design.md 4.12）
	return RefreshResult{OK: true, SnapshotAt: at, Rows: rows, DeletedRows: deleted, SellTimingAlerts: alerts, ClosetWatchAlerts: watchAlerts, PriceHints: priceHints}, nil
}

// PeopleLabel は探している人数を画面に出す言葉にする（3 人未満は「少数」。正確な人数は出さない）。
// ランキング（toPublic）と、商品一覧の「探している人が多い順」（item）の両方がこれを使う。
func PeopleLabel(people int) string {
	if people < minPeopleToShow {
		return "少数"
	}
	return fmt.Sprintf("%d人", people)
}

// toPublic は DB の正確な値を、外に出してよい形に変える。
// 3 人未満を「少数」に置きかえるのは、アプリ全体でここ 1 か所だけ（ほかの経路から正確な人数が漏れないように）。
func toPublic(g Genre, materialNames map[string]string) DemandGenre {
	out := DemandGenre{
		Rank:         g.Rank,
		PreviousRank: g.PreviousRank,
		Label:        buildLabel(g),
		Category:     CodeName{Code: g.CategoryCode, NameJa: g.CategoryName},
		HeightBucket: g.HeightBucket,
		GenderTarget: g.GenderTarget,
		ConditionMin: g.ConditionMinMode,
	}
	if g.ColorCode != nil && g.ColorName != nil {
		out.Color = &CodeName{Code: *g.ColorCode, NameJa: *g.ColorName}
	}

	out.PeopleLabel = PeopleLabel(g.PeopleCount)
	if g.PeopleCount < minPeopleToShow {
		out.MaterialBreakdown = []MaterialCount{}
		return out
	}

	people := g.PeopleCount
	out.PeopleCount = &people
	out.BudgetCenter = roundBudget(g.BudgetMedian)
	out.MaterialBreakdown = buildMaterialBreakdown(g.MaterialCounts, materialNames)
	return out
}

// buildLabel は「ブラック／ジャケット／170cm前後／メンズ」のような見出しを作る。
// 区切りが「・」だと「ニット・セーター」のようなカテゴリ名とまぎれるので「／」にする。
// 指定のない項目（色・身長・対象が null）は飛ばす。
func buildLabel(g Genre) string {
	var parts []string
	if g.ColorName != nil {
		parts = append(parts, *g.ColorName)
	}
	parts = append(parts, g.CategoryName)
	if g.HeightBucket != nil {
		parts = append(parts, fmt.Sprintf("%dcm前後", *g.HeightBucket))
	}
	if g.GenderTarget != nil {
		parts = append(parts, genderLabels[*g.GenderTarget])
	}
	return strings.Join(parts, "／")
}

// roundBudget は予算をいちばん近い 500 円単位にする（例：4,800 → 5,000）。
func roundBudget(budget *int) *int {
	if budget == nil {
		return nil
	}
	v := (*budget + budgetUnit/2) / budgetUnit * budgetUnit
	return &v
}

// buildMaterialBreakdown は素材の内訳を人数の多い順に並べ、日本語名をつける。
func buildMaterialBreakdown(counts map[string]int, names map[string]string) []MaterialCount {
	out := make([]MaterialCount, 0, len(counts))
	for code, n := range counts {
		name := names[code]
		if code == noMaterialCode {
			name = noMaterialLabel
		}
		if name == "" {
			name = code // マスタにない素材（ふつうは起きない）はコードのまま出す
		}
		out = append(out, MaterialCount{Code: code, NameJa: name, PeopleCount: n})
	}
	slices.SortFunc(out, func(a, b MaterialCount) int {
		return cmp.Or(
			cmp.Compare(b.PeopleCount, a.PeopleCount), // 人数の多い順
			cmp.Compare(noneLast(a), noneLast(b)),     // 同じ人数なら「素材の指定なし」を最後に
			cmp.Compare(a.Code, b.Code),               // それでも同じならコード順（毎回同じ順にするため）
		)
	})
	return out
}

func noneLast(m MaterialCount) int {
	if m.Code == noMaterialCode {
		return 1
	}
	return 0
}
