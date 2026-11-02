package shipping

import "time"

// 地方（到着日数の表のための分け方）。
type region int

const (
	regionHokkaido region = iota
	regionTohoku
	regionKanto
	regionChubu // 甲信越・北陸・東海
	regionKinki
	regionChugoku
	regionShikoku
	regionKyushu
	regionOkinawa
)

// prefectureList は 47 都道府県（JIS の順）と地方。名前は DB の CHECK 制約と同じ（014 のマイグレーション）。
var prefectureList = []struct {
	Name   string
	Region region
}{
	{"北海道", regionHokkaido},
	{"青森県", regionTohoku}, {"岩手県", regionTohoku}, {"宮城県", regionTohoku}, {"秋田県", regionTohoku},
	{"山形県", regionTohoku}, {"福島県", regionTohoku},
	{"茨城県", regionKanto}, {"栃木県", regionKanto}, {"群馬県", regionKanto}, {"埼玉県", regionKanto},
	{"千葉県", regionKanto}, {"東京都", regionKanto}, {"神奈川県", regionKanto},
	{"新潟県", regionChubu}, {"富山県", regionChubu}, {"石川県", regionChubu}, {"福井県", regionChubu},
	{"山梨県", regionChubu}, {"長野県", regionChubu}, {"岐阜県", regionChubu}, {"静岡県", regionChubu},
	{"愛知県", regionChubu},
	{"三重県", regionKinki}, {"滋賀県", regionKinki}, {"京都府", regionKinki}, {"大阪府", regionKinki},
	{"兵庫県", regionKinki}, {"奈良県", regionKinki}, {"和歌山県", regionKinki},
	{"鳥取県", regionChugoku}, {"島根県", regionChugoku}, {"岡山県", regionChugoku}, {"広島県", regionChugoku},
	{"山口県", regionChugoku},
	{"徳島県", regionShikoku}, {"香川県", regionShikoku}, {"愛媛県", regionShikoku}, {"高知県", regionShikoku},
	{"福岡県", regionKyushu}, {"佐賀県", regionKyushu}, {"長崎県", regionKyushu}, {"熊本県", regionKyushu},
	{"大分県", regionKyushu}, {"宮崎県", regionKyushu}, {"鹿児島県", regionKyushu},
	{"沖縄県", regionOkinawa},
}

// Prefectures は 47 都道府県の名前（画面の選択肢の順）。
func Prefectures() []string {
	out := make([]string, len(prefectureList))
	for i, p := range prefectureList {
		out[i] = p.Name
	}
	return out
}

func regionOf(name string) (region, bool) {
	for _, p := range prefectureList {
		if p.Name == name {
			return p.Region, true
		}
	}
	return 0, false
}

// ValidPrefecture は 47 都道府県の名前のどれかか。
func ValidPrefecture(name string) bool { _, ok := regionOf(name); return ok }

// 隣り合う地方の組（陸続き・本州と近い島の関係で「近い」とみなす）。
var adjacent = map[[2]region]bool{
	{regionHokkaido, regionTohoku}: true,
	{regionTohoku, regionKanto}:    true,
	{regionTohoku, regionChubu}:    true, // 新潟
	{regionKanto, regionChubu}:     true,
	{regionChubu, regionKinki}:     true,
	{regionKinki, regionChugoku}:   true,
	{regionKinki, regionShikoku}:   true,
	{regionChugoku, regionShikoku}: true,
	{regionChugoku, regionKyushu}:  true,
	{regionShikoku, regionKyushu}:  true,
}

func near(a, b region) bool { return adjacent[[2]region{a, b}] || adjacent[[2]region{b, a}] }

// ETA は到着までの日数の目安（発送の日から数える）。
type ETA struct {
	MinDays int
	MaxDays int
	// Known が false なら、都道府県がどちらか足りず、一般的な目安（2〜4 日）を返している。
	Known bool
}

// EstimateDays は発送元（出品者）と届け先（買い手）の都道府県から日数の目安を返す。表（requirements.md の決定事項）：
//
//	同じ都道府県        1〜1 日
//	同じ地方・隣の地方  1〜2 日
//	遠い地方            2〜3 日
//	沖縄（どちらかが）  3〜4 日
//
// 都道府県の名前から分かるのはここまで。離島の細かい事情は表せない（沖縄のほかは通常の扱い）。
func EstimateDays(from, to *string) ETA {
	generic := ETA{MinDays: 2, MaxDays: 4}
	if from == nil || to == nil {
		return generic
	}
	rf, ok1 := regionOf(*from)
	rt, ok2 := regionOf(*to)
	if !ok1 || !ok2 {
		return generic
	}
	switch {
	case *from == *to:
		return ETA{1, 1, true}
	case rf == regionOkinawa || rt == regionOkinawa:
		return ETA{3, 4, true}
	case rf == rt || near(rf, rt):
		return ETA{1, 2, true}
	default:
		return ETA{2, 3, true}
	}
}

// Window は発送時刻から見た到着の範囲。
func (e ETA) Window(shippedAt time.Time) (earliest, latest time.Time) {
	return shippedAt.AddDate(0, 0, e.MinDays), shippedAt.AddDate(0, 0, e.MaxDays)
}
