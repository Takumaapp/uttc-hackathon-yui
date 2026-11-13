package item

import (
	"encoding/base64"
	"encoding/json"
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// Sort は一覧の並び順。
type Sort string

const (
	SortNew       Sort = "new"        // 新着順（既定）
	SortPriceAsc  Sort = "price_asc"  // 安い順
	SortPriceDesc Sort = "price_desc" // 高い順
	SortLikes     Sort = "likes"      // いいねの多い順
	SortViews     Sort = "views"      // 閲覧数の多い順（同じ人は 1 回）
	SortDemand    Sort = "demand"     // 探している人が多い順（最新の需要の集計回から）
	SortRec       Sort = "rec"        // おすすめ順（体に合うか・ジャンルの需要・新しさ）
)

// sorts は GET /api/items の sort で選べる並び順。
var sorts = []string{string(SortNew), string(SortPriceAsc), string(SortPriceDesc), string(SortLikes),
	string(SortViews), string(SortDemand), string(SortRec)}

// SearchParams は GET /api/items の検索条件（handler が入力を確かめたあとの形）。
// ポインタ・スライスの項目は nil なら「その条件で絞り込まない」。
type SearchParams struct {
	Keyword      *string
	Category     *string
	Colors       []string // 色の複数選択（どれか 1 つに当てはまれば出す）。重複はまとめ済み
	Size         *string
	Height       *int
	Gender       *string
	Materials    []string // 素材の複数選択（どれか 1 つに当てはまれば出す）。重複はまとめ済み
	ConditionMin *int
	PriceMin     *int
	PriceMax     *int
	IncludeSold  bool
	Sort         Sort
	Limit        int
	Cursor       *Cursor // 2 ページ目以降だけ

	// ここから下は usecase が埋める（画面からは送られない）
	Keywords     []string   // キーワードのうち、正規化で絞り込みにできなかった残りの言葉（タイトル・ブランドの部分一致）
	ViewerID     *uuid.UUID // 見ている人（likedByMe・savedByMe のため。未ログインなら nil）
	ViewerHeight *int       // おすすめ順：見ている人の身長
	ViewerTarget *string    // おすすめ順：見ている人の好み（mens / womens。nil なら「どちらも」）
	AsOf         time.Time  // おすすめ順・需要順の基準の時刻（1 ページ目の時刻。続きはカーソルから）
}

// Summary は一覧の 1 行（api-design.md の ItemSummary）。
type Summary struct {
	ID           uuid.UUID `json:"id"`
	Title        string    `json:"title"`
	Price        int       `json:"price"`
	Status       string    `json:"status"`
	ThumbnailURL *string   `json:"thumbnailUrl"`
	HasVideo     bool      `json:"hasVideo"`
	LikeCount    int       `json:"likeCount"`
	LikedByMe    bool      `json:"likedByMe"`
	SavedByMe    bool      `json:"savedByMe"`
	ListedAt     time.Time `json:"listedAt"`
	// 探している人（過去 30 日にこの商品の条件で探した・いいねした人など）。「8人」か「少数」。いなければ省く
	// （3 人未満の扱いは demand.SeekerLabel だけが決める。2026-11-01 からどの並び順でも入る）
	DemandPeopleLabel *string `json:"demandPeopleLabel,omitempty"`
	// 新品参考価格より安いときの「○%お得」の○（reference_price.go。安くなければ省く）
	ReferenceDiscountPercent *int `json:"referenceDiscountPercent,omitempty"`

	ThumbnailPath string `json:"-"` // 1 枚目の写真の保存場所（なければ ""）。usecase が ThumbnailURL にする
	// 並び替えの値（カーソルを作るためだけに使う。外には出さない）
	ViewCount    int       `json:"-"`
	DemandPeople int       `json:"-"` // 探している人数（正確な値なので出さない。3 人未満の扱いは demand usecase だけが決める）
	RecScore     string    `json:"-"` // おすすめ順の点数（小数の文字列のまま。丸めの誤差でカーソルがずれないように）
	ReactedAt    time.Time `json:"-"` // いいね・保存した時刻（いいね・保存の一覧のカーソル用）
	CoViewers    int       `json:"-"` // おすすめ：一緒に見た人の数（正確な値なので出さない。2 人未満の商品は出さない。recommend.go）
	SimilarScore int       `json:"-"` // おすすめ：似た商品の点数（並び順の確認用。外には出さない）
}

// SearchResult は GET /api/items のレスポンス。
type SearchResult struct {
	Items       []Summary `json:"items"`
	NextCursor  *string   `json:"nextCursor"` // 最後のページなら null
	TotalApprox int       `json:"totalApprox"`
	// Normalized はキーワード（q）をどう読み取ったか。キーワードがなければ null。
	// 画面は applied が空でなければ「AIが表記をそろえて検索しました」などを出し、チップで外せるようにする
	Normalized *Normalization `json:"normalized"`
	// DemandRecorded はこの検索を「探している需要」として記録したか（1 ページ目だけ true になりうる）。
	// 0 件の画面は、true のときだけ「売り手に届けました」と言う（でたらめな言葉・未ログインは記録しないので）
	DemandRecorded bool `json:"demandRecorded"`
}

// Normalization はキーワードの正規化の結果（GET /api/items の normalized、POST /api/ai/normalize-search）。
// コードはすべてマスタにあるもの。読み取れなかった項目は null・空の配列。
type Normalization struct {
	CategoryCode     *string  `json:"categoryCode"`
	ColorCodes       []string `json:"colorCodes"`
	MaterialCodes    []string `json:"materialCodes"`
	HeightCm         *int     `json:"heightCm"`
	GenderTarget     *string  `json:"genderTarget"`
	RemainingKeyword string   `json:"remainingKeyword"` // 絞り込みにできなかった残りの言葉（タイトル・ブランドで探す）
	// From はどこで読み取ったか：rule（辞書）/ cache（前に AI が読み取った結果）/ ai（いま Gemini が読み取った）
	From string `json:"from"`
	// Applied は、読み取った項目のうち実際に絞り込みに足したもの（画面で選んだ絞り込みがある項目は足さない）。
	// 例：["category", "color", "height"]
	Applied []string `json:"applied"`
}

// HasHints は、絞り込みにできる項目を 1 つでも読み取れたか。
func (n Normalization) HasHints() bool {
	return n.CategoryCode != nil || len(n.ColorCodes) > 0 || len(n.MaterialCodes) > 0 || n.HeightCm != nil || n.GenderTarget != nil
}

// Cursor は「前のページの最後の行」の並び替えの値。
// 画面には base64 の文字列として渡し、画面側は中身を気にせずそのまま送り返す。
// 並び順ごとに使う値が違う（新着順なら出品時刻、価格順なら価格）。
type Cursor struct {
	Sort     Sort       `json:"s"`
	ListedAt time.Time  `json:"t"`
	Price    int        `json:"p"`
	Likes    int        `json:"l"`
	Views    int        `json:"v,omitempty"`
	Demand   int        `json:"d,omitempty"`
	Score    string     `json:"r,omitempty"` // おすすめ順の点数（小数の文字列）
	AsOf     *time.Time `json:"a,omitempty"` // 1 ページ目を読んだ時刻（おすすめ順・需要順の点数をページの間で変えないため）
	ID       uuid.UUID  `json:"id"`
}

// cursorAfter は、その行の次から読むためのカーソルを作る。
func cursorAfter(sort Sort, last Summary, asOf time.Time) Cursor {
	return Cursor{Sort: sort, ListedAt: last.ListedAt, Price: last.Price, Likes: last.LikeCount,
		Views: last.ViewCount, Demand: last.DemandPeople, Score: last.RecScore, AsOf: &asOf, ID: last.ID}
}

// EncodeCursor はカーソルを URL にそのまま入れられる文字列にする。
func EncodeCursor(c Cursor) string {
	b, _ := json.Marshal(c) // 自分で作った構造体なので失敗しない
	return base64.RawURLEncoding.EncodeToString(b)
}

var errInvalidCursor = errors.New("invalid cursor")

// DecodeCursor は EncodeCursor の逆。壊れた文字列ならエラー。
func DecodeCursor(s string) (Cursor, error) {
	b, err := base64.RawURLEncoding.DecodeString(s)
	if err != nil {
		return Cursor{}, errInvalidCursor
	}
	var c Cursor
	if err := json.Unmarshal(b, &c); err != nil || c.ID == uuid.Nil {
		return Cursor{}, errInvalidCursor
	}
	return c, nil
}

// =========================================================
// 出品（POST/PATCH/DELETE /api/items、GET /api/items/{itemId}、GET /api/users/me/items）
// =========================================================

// 商品の状態（db-design.md 1.3）。
const (
	StatusStandby   = "standby"   // スタンバイ（持ち物として登録だけ）
	StatusListed    = "listed"    // 出品中
	StatusSold      = "sold"      // 売り切れ
	StatusSuspended = "suspended" // 運営が停止
)

// 値下げ交渉の設定（items.price_negotiation。008）。
const (
	NegotiationNone = "none" // 受け付けない（DM で値下げを頼まれたら AI が断る）
	NegotiationOK   = "ok"   // 受け付ける（下限があれば「〇円まで」）
)

// 選択肢（DB の CHECK 制約と同じ中身にする）。
var (
	genderTargets   = []string{"mens", "womens", "unisex"}
	shippingMethods = []string{"anonymous_small", "anonymous_large", "postal", "courier"}
	fitSources      = []string{"ai", "seller"}
	negotiations    = []string{NegotiationNone, NegotiationOK}
)

// 入力の上限・下限（DB の CHECK 制約と同じ値。db-design.md 1.3）。
const (
	maxTitleLength       = 40
	maxDescriptionLength = 1000
	maxBrandLength       = 50
	maxSizeLabelLength   = 20
	minPrice             = 300
	maxPrice             = 9_999_999
	minFitHeight         = 100
	maxFitHeight         = 230
	maxPhotosPerItem     = 10
	maxVideosPerItem     = 1
)

// CodeName はマスタの 1 件（カテゴリ・素材）。
type CodeName struct {
	Code   string `json:"code"`
	NameJa string `json:"nameJa"`
}

// ColorRef は色（色見本の hex つき）。
type ColorRef struct {
	Code   string `json:"code"`
	NameJa string `json:"nameJa"`
	Hex    string `json:"hex"`
}

// FitHeight は合う身長の幅。Source は ai（AI が推定）か seller（出品者が入力）。
type FitHeight struct {
	Min    int    `json:"min"`
	Max    int    `json:"max"`
	Source string `json:"source"`
}

// ReviewSummary は受けた評価の数。
type ReviewSummary struct {
	Good   int `json:"good"`
	Normal int `json:"normal"`
	Bad    int `json:"bad"`
}

// Seller は出品者の公開プロフィール（api-design.md の UserPublic。身長・性別は出さない）。
type Seller struct {
	ID            uuid.UUID     `json:"id"`
	DisplayName   string        `json:"displayName"`
	AvatarURL     *string       `json:"avatarUrl"`
	ReviewSummary ReviewSummary `json:"reviewSummary"`
}

// DetailMedia は商品詳細の写真・動画 1 つ。
type DetailMedia struct {
	ID           uuid.UUID `json:"id"`
	Type         string    `json:"type"` // photo / video
	URL          string    `json:"url"`
	ThumbnailURL *string   `json:"thumbnailUrl,omitempty"` // 動画のみ
	DurationSec  *int      `json:"durationSec,omitempty"`  // 動画のみ
	Position     int       `json:"position"`
}

// Detail は商品詳細（api-design.md の ItemDetail）。スタンバイ品は価格・配送方法・出品時刻が null のことがある。
type Detail struct {
	ID             uuid.UUID  `json:"id"`
	Title          string     `json:"title"`
	Description    string     `json:"description"`
	Status         string     `json:"status"`
	Price          *int       `json:"price"`
	Category       CodeName   `json:"category"`
	Color          *ColorRef  `json:"color"`
	Material       *CodeName  `json:"material"`
	Brand          *string    `json:"brand"`
	SizeLabel      *string    `json:"sizeLabel"`
	Condition      int        `json:"condition"`
	GenderTarget   string     `json:"genderTarget"`
	FitHeight      *FitHeight `json:"fitHeight"`
	ShippingMethod *string    `json:"shippingMethod"`
	// PriceNegotiation は値下げ交渉の設定（none = 受け付けない / ok = 受け付ける）。
	PriceNegotiation string `json:"priceNegotiation"`
	// PriceNegotiationMin は「〇円まで」の下限。出品者本人にだけ返す（ほかの人には null。下限を知られると皆がその値を頼むため）
	PriceNegotiationMin *int          `json:"priceNegotiationMin"`
	Media               []DetailMedia `json:"media"`
	Seller              Seller        `json:"seller"`
	LikeCount           int           `json:"likeCount"`
	LikedByMe           bool          `json:"likedByMe"`
	SavedByMe           bool          `json:"savedByMe"` // 保存（ブックマーク）は本人にしか見えないので数は出さない
	// DemandPeopleLabel は探している人（「8人」「少数」。いなければ null。2026-11-01）
	DemandPeopleLabel *string `json:"demandPeopleLabel"`
	// PriceDropAudienceLabel は、値下げしたら通知が届く人（いいね・保存した人。出品者は除く）の「8人」「少数」。
	// 出品者本人・出品中のときだけ入る（ほかは null。0 人も null）。2026-11-01
	PriceDropAudienceLabel *string `json:"priceDropAudienceLabel"`
	IsMine                 bool    `json:"isMine"`
	// 新品参考価格（AI が調べた目安。013）。なければ null。DiscountPercent は出品価格が安いときだけ入る（reference_price.go）
	ReferencePrice           *int    `json:"referencePrice"`
	ReferencePriceSource     *string `json:"referencePriceSource"`
	ReferencePriceURL        *string `json:"referencePriceUrl"`
	ReferenceDiscountPercent *int    `json:"referenceDiscountPercent"`
	// Inherited は「このアプリで受け継がれた服」（このアプリで買った人がワンタップ再出品した商品。012 の relisted_from_item_id）
	Inherited bool `json:"inherited"`
	// TransactionID は、見ている人がこの商品の取引の当事者（買い手か出品者）のときだけ入る（取引画面へのリンク用）
	TransactionID *uuid.UUID `json:"transactionId"`
	ListedAt      *time.Time `json:"listedAt"`
	CreatedAt     time.Time  `json:"createdAt"`
}

// StoredMedia は DB に入っている、商品に紐づいた写真・動画（URL にする前）。
type StoredMedia struct {
	ID            uuid.UUID
	Type          string
	StoragePath   string
	ThumbnailPath *string
	DurationSec   *int
	Position      int
}

// ItemRecord は repository が返す商品 1 件。usecase が「見せてよいか」を判断し、Detail にして返す。
type ItemRecord struct {
	Detail   Detail // Media・IsMine 以外は埋まっている
	SellerID uuid.UUID
	Hidden   bool // 非表示（005 の hidden_at）
	Media    []StoredMedia
}

// ItemInput は POST /api/items と PATCH /api/items/{itemId} の入力（JSON をそのまま読む形）。
// ポインタの項目は nil なら「送られていない」。
//   - POST：status・title・categoryCode・condition が必須。出品（listed）なら price・shippingMethod・写真 1 枚以上も必須
//   - PATCH：送った項目だけ変わる。brand・sizeLabel は "" を送ると消える
type ItemInput struct {
	Status         *string         `json:"status"`
	Title          *string         `json:"title"`
	Description    *string         `json:"description"`
	CategoryCode   *string         `json:"categoryCode"`
	ColorCode      *string         `json:"colorCode"`
	MaterialCode   *string         `json:"materialCode"`
	Brand          *string         `json:"brand"`
	SizeLabel      *string         `json:"sizeLabel"`
	Condition      *int            `json:"condition"`
	Price          *int            `json:"price"`
	ShippingMethod *string         `json:"shippingMethod"`
	GenderTarget   *string         `json:"genderTarget"`
	FitHeight      *FitHeightInput `json:"fitHeight"`
	// PriceNegotiation は値下げ交渉の設定（none / ok）。送るときは PriceNegotiationMin も一緒に送る（null なら下限なし）
	PriceNegotiation    *string `json:"priceNegotiation"`
	PriceNegotiationMin *int    `json:"priceNegotiationMin"`
	// MediaIDs は表示順に並べた写真・動画の ID。PATCH で送ると、商品の写真・動画をこの並びに入れかえる
	MediaIDs *[]string `json:"mediaIds"`
	// AIJobID は AI の下書きを使ったときの ai_jobs の ID（任意）
	AIJobID *string `json:"aiJobId"`
	// ReferencePriceJobID は「新品の参考価格を調べる」（POST /api/ai/reference-price）の jobId（任意。作るときだけ。013）
	ReferencePriceJobID *string `json:"referencePriceJobId"`
}

// FitHeightInput は合う身長の幅の入力。
type FitHeightInput struct {
	Min    *int    `json:"min"`
	Max    *int    `json:"max"`
	Source *string `json:"source"` // 省略したら seller（出品者が入力した）
}

// ItemFields は入力チェックを通ったあとの商品の中身（items の 1 行に書く値）。
type ItemFields struct {
	Status              string
	Title               string
	Description         string
	CategoryCode        string
	ColorCode           *string
	MaterialCode        *string
	Brand               *string
	SizeLabel           *string
	Condition           int
	Price               *int
	ShippingMethod      *string
	GenderTarget        string
	FitHeight           *FitHeight
	PriceNegotiation    string // none / ok
	PriceNegotiationMin *int   // ok のときだけ（「〇円まで」）
	// SourceAIJobID は AI の下書きから作ったときの ai_jobs の ID（作るときだけ使う。編集では変えない）
	SourceAIJobID *uuid.UUID
	// Reference は新品参考価格（作るときだけ。ai_jobs の記録から読んだもの）
	Reference *ReferencePrice
}

// ItemHistory は削除の前に見る「取引・DM があるか」。
type ItemHistory struct {
	HasTransaction       bool
	HasActiveTransaction bool // 取引が終わっていない
	HasDM                bool
}

// MySummary は GET /api/users/me/items の 1 行（ItemSummary にスタンバイ品の項目を足したもの）。
// スタンバイ品は価格・出品時刻が null のことがある。
type MySummary struct {
	ID                uuid.UUID  `json:"id"`
	Title             string     `json:"title"`
	Price             *int       `json:"price"`
	Status            string     `json:"status"`
	ThumbnailURL      *string    `json:"thumbnailUrl"`
	HasVideo          bool       `json:"hasVideo"`
	LikeCount         int        `json:"likeCount"`
	ListedAt          *time.Time `json:"listedAt"`
	CreatedAt         time.Time  `json:"createdAt"`
	DemandPeopleLabel *string    `json:"demandPeopleLabel"` // 探している人（「8人」「少数」。いなければ null）
	// 出品者本人にだけ見せる数（2026-11-01）：閲覧（見た人の数）・保存（保存した人の数）
	ViewCount int `json:"viewCount"`
	SaveCount int `json:"saveCount"`

	ThumbnailPath string `json:"-"`
}

// MyItemsResult は GET /api/users/me/items のレスポンス。
type MyItemsResult struct {
	Items      []MySummary `json:"items"`
	NextCursor *string     `json:"nextCursor"`
}

// sortMine は「自分の出品」一覧のカーソルに入れる印（作った順。Cursor.ListedAt に作った時刻を入れる）。
const sortMine Sort = "mine"

// =========================================================
// マスタ（GET /api/categories・/colors・/materials）
// =========================================================

// Category はカテゴリ。親カテゴリは Children に子カテゴリを持つ（子カテゴリの Children は空）。
type Category struct {
	Code       string     `json:"code"`
	NameJa     string     `json:"nameJa"`
	ParentCode *string    `json:"-"`
	Children   []Category `json:"children,omitempty"`
}

// Masters はマスタ一式（categories は親子をまとめず、DB の並び順のまま）。
type Masters struct {
	Categories []Category
	Colors     []ColorRef
	Materials  []CodeName
}

// =========================================================
// メディア（POST /api/media/upload-urls・/complete。api-design.md 4.3）
// =========================================================

// 写真・動画の種類・大きさの上限（api-design.md 4.3）。
const (
	MediaPhoto = "photo"
	MediaVideo = "video"

	maxPhotoBytes          = 10 << 20  // 10MB
	maxVideoBytes          = 100 << 20 // 100MB
	maxVideoSeconds        = 180
	maxPhotosPerUpload     = 10
	maxVideosPerUpload     = 1
	uploadURLTTL           = 15 * time.Minute
	uploadStatusPending    = "pending"
	uploadStatusUploaded   = "uploaded"
	uploadMethod           = "PUT"
	maxMediaIDsPerItemEdit = maxPhotosPerItem + maxVideosPerItem
)

// contentTypeExt は受け付けるファイルの種類と、保存するときの拡張子。
var contentTypeExt = map[string]map[string]string{
	MediaPhoto: {"image/jpeg": "jpg", "image/png": "png", "image/webp": "webp"},
	MediaVideo: {"video/mp4": "mp4", "video/quicktime": "mov", "video/webm": "webm"},
}

// UploadFile は POST /api/media/upload-urls の files の 1 つ。
type UploadFile struct {
	MediaType   string `json:"mediaType"`
	ContentType string `json:"contentType"`
	SizeBytes   int64  `json:"sizeBytes"`
	DurationSec *int   `json:"durationSec"` // 動画のみ（必須）
}

// Upload はブラウザがファイルを送る先（POST /api/media/upload-urls のレスポンスの uploads の 1 つ）。
type Upload struct {
	MediaID   uuid.UUID         `json:"mediaId"`
	Method    string            `json:"method"`
	UploadURL string            `json:"uploadUrl"`
	Headers   map[string]string `json:"headers"`
	ExpiresAt time.Time         `json:"expiresAt"`
}

// Media は item_media の 1 行。
type Media struct {
	ID           uuid.UUID
	OwnerID      uuid.UUID
	ItemID       *uuid.UUID
	Type         string
	StoragePath  string
	ContentType  string
	SizeBytes    int64
	UploadStatus string
	DurationSec  *int
}

// IsUploaded は「送り終わった」（complete 済み）かどうか。
func (m Media) IsUploaded() bool { return m.UploadStatus == uploadStatusUploaded }

// MediaView は POST /api/media/{mediaId}/complete のレスポンスの "media"。
type MediaView struct {
	ID           uuid.UUID `json:"id"`
	Type         string    `json:"type"`
	URL          string    `json:"url"`
	UploadStatus string    `json:"uploadStatus"`
}

// =========================================================
// エラー（handler が HTTP のステータスにする）
// =========================================================

var (
	// ErrNotRegistered は Firebase にはログインしたが、まだ POST /auth/register していないこと（→ 403）。
	ErrNotRegistered = errors.New("user not registered")
	// ErrNotFound は見つからない・見せてはいけないこと（→ 404。他人の非公開データも 404 にして存在を隠す）。
	ErrNotFound = errors.New("not found")
	// ErrForbidden は他人の商品・メディアを使おうとしたこと（→ 403）。
	ErrForbidden = errors.New("forbidden")
	// ErrMediaChanged は、紐づけの途中で写真が別の商品に使われたなど（repository → usecase が 409 にする）。
	ErrMediaChanged = errors.New("media changed while attaching")
)

// ValidationError は入力のどこがおかしいか（項目名 → 理由）。handler が 400 VALIDATION_ERROR にする。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return "invalid fields: " + strings.Join(slices.Sorted(maps.Keys(e.Fields)), ", ")
}

// ConflictError は状態が合わないこと（→ 409）。Code は MEDIA_ALREADY_ATTACHED などの具体的な名前。
type ConflictError struct {
	Code    string
	Message string
}

func (e *ConflictError) Error() string { return e.Code }

// ProhibitedError は AI の安全チェックで出品禁止物と判断された写真での出品（→ 422 LISTING_BLOCKED）。Note は AI の説明（なければ空）。
type ProhibitedError struct{ Note string }

func (e *ProhibitedError) Error() string { return "listing blocked by ai safety" }

// Message は利用者に見せる文。
func (e *ProhibitedError) Message() string {
	msg := "AI の確認で、出品できない商品の可能性が高いと判断されました。"
	if e.Note != "" {
		msg += e.Note
	}
	return msg + "写真を変えて、もう一度お試しください。"
}

// =========================================================
// いいね・保存（PUT/DELETE /api/items/{itemId}/like・/save。api-design.md 4.5）
// =========================================================

// いいね・保存の一覧の種類（ListReacted の kind）。
const (
	reactionLike = "like"
	reactionSave = "save"
)

// sortReacted は「いいね・保存した商品」一覧のカーソルに入れる印（押した順。Cursor.ListedAt に押した時刻を入れる）。
const sortReacted Sort = "reacted"

// reactionSources は、いいね・保存をどの画面から押したか（需要ログの search_events.source）。
var reactionSources = []string{"search", "feed", "detail"}

// ReactionInput は PUT /api/items/{itemId}/like・/save の入力（ボディは省略してよい）。
type ReactionInput struct {
	// Source はどの画面から押したか：search（検索結果）/ feed（動画フィード）/ detail（商品詳細）。省略可。
	// feed のいいねは、同じジャンルへの繰り返しがあるときだけ需要に数える（demand の Recorder）
	Source *string `json:"source"`
}

// ReactionTarget は、いいね・保存の前に読む商品の情報（見せてよいか・需要ログのジャンル）。
type ReactionTarget struct {
	SellerID     uuid.UUID
	Status       string
	Hidden       bool
	CategoryCode string
	ColorCode    *string
	MaterialCode *string
	GenderTarget string
	FitHeightMin *int
	FitHeightMax *int
}

// LikeResult は PUT/DELETE /api/items/{itemId}/like のレスポンス。
type LikeResult struct {
	Liked     bool `json:"liked"`
	LikeCount int  `json:"likeCount"`
	// CountedAsDemand は、このいいねを需要（探している人）として数えたか（新しいいいねで、需要ログを書けたとき）。
	// 画面はこれが true のときだけ「需要として数えます」と出す（2026-11-01）
	CountedAsDemand bool `json:"countedAsDemand"`
}

// SaveResult は PUT/DELETE /api/items/{itemId}/save のレスポンス（保存の数は本人にしか関係ないので出さない）。
type SaveResult struct {
	Saved bool `json:"saved"`
}

// ReactedItemsResult は GET /api/users/me/likes・/saved-items のレスポンス。
type ReactedItemsResult struct {
	Items      []Summary `json:"items"`
	NextCursor *string   `json:"nextCursor"`
}
