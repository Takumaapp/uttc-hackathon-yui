// Package ai は Gemini を使う機能（docs/api-design.md 4.11）と、その記録（ai_jobs）を持つ。
// 出品の下書き（写真・動画）、キーワードの正規化、価格提案の説明、DM の自動回答、公式の情報の検索がある。
package ai

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// ジョブの種類と状態（db-design.md 1.15。DB の CHECK 制約と同じ中身）。
const (
	JobListingDraftPhoto = "listing_draft_photo"
	JobListingDraftVideo = "listing_draft_video"

	StatusRunning   = "running"
	StatusSucceeded = "succeeded"
	StatusFailed    = "failed"
)

// 写真から下書きの決まり。
const (
	maxDraftMediaIDs   = 10       // 受け取る写真の ID の数（出品と同じ 10 枚まで）
	maxDraftPhotosUsed = 4        // そのうち Gemini に渡す枚数（先頭から。料金と待ち時間をおさえるため）
	maxPhotoBytes      = 10 << 20 // 1 枚の大きさの上限（アップロードの上限と同じ 10MB）
	rateLimitPerHour   = 30       // 1 人 1 時間あたりの下書きの回数（api-design.md 4.11）
)

// 下書きの項目の上限（出品の入力チェック・DB の CHECK 制約と同じ値）。
const (
	maxTitleLength       = 40
	maxDescriptionLength = 1000
	maxBrandLength       = 50
	maxSizeLabelLength   = 20
	minFitHeight         = 100
	maxFitHeight         = 230
	minPrice             = 300
	maxPrice             = 9_999_999
)

// FitHeight は合う身長の幅（AI の推定なので Source は必ず "ai"）。
type FitHeight struct {
	Min    int    `json:"min"`
	Max    int    `json:"max"`
	Source string `json:"source"`
}

// Draft は写真から作った出品の下書き（POST /api/ai/listing-drafts/photos の "draft"）。
// わからなかった項目は null。コードはすべてマスタにあるものだけ（サーバーで確かめてから返す）。
type Draft struct {
	Title               string     `json:"title"`
	Description         string     `json:"description"`
	CategoryCode        *string    `json:"categoryCode"`
	ColorCode           *string    `json:"colorCode"`
	ContainedColorCodes []string   `json:"containedColorCodes"` // colorCode が multi のときだけ、含まれている色（それ以外は []）
	MaterialCode        *string    `json:"materialCode"`
	Brand               *string    `json:"brand"`
	SizeLabel           *string    `json:"sizeLabel"`
	Condition           *int       `json:"condition"`
	ConditionReason     string     `json:"conditionReason"`
	GenderTarget        string     `json:"genderTarget"`
	FitHeight           *FitHeight `json:"fitHeight"`
	SuggestedPrice      *int       `json:"suggestedPrice"`
	// Confidence は項目ごとの自信（high / medium / low）。キーは上の JSON の項目名
	Confidence map[string]string `json:"confidence"`
	// CheckFields は「出品者に確かめてほしい」項目（自信が low・空になった・マスタにないコードを捨てた）。画面で目立たせる
	CheckFields []string `json:"checkFields"`
	// Safety は出品してよい物かの AI の確認（ok / caution / block）。block のとき、出品は 422 で止まる（item の CreateItem）
	Safety Safety `json:"safety"`
}

// DraftResult は POST /api/ai/listing-drafts/photos のレスポンス。
type DraftResult struct {
	JobID        uuid.UUID   `json:"jobId"`
	Draft        Draft       `json:"draft"`
	UsedMediaIDs []uuid.UUID `json:"usedMediaIds"` // 実際に Gemini に見せた写真（先頭から 4 枚まで）
}

// Job は ai_jobs の 1 行（確認に使う分だけ）。
type Job struct {
	ID         uuid.UUID
	UserID     *uuid.UUID
	JobType    string
	Status     string
	Output     []byte // 終わったジョブの答え（JSON）
	FinishedAt *time.Time
}

// JobStart は Gemini を呼ぶ前に記録すること。
type JobStart struct {
	UserID        uuid.UUID
	JobType       string
	Model         string
	PromptVersion string
	Input         []byte // JSON（メディア ID・保存場所など。画像そのものは入れない）
}

// JobFinish は終わったあとに記録すること。
type JobFinish struct {
	ID           uuid.UUID
	Status       string // StatusSucceeded か StatusFailed
	Output       []byte // JSON（Gemini の生の答えと、確かめたあとの下書き）。失敗なら nil のことがある
	ErrorMessage *string
	InputTokens  *int
	OutputTokens *int
	LatencyMs    int
}

// =========================================================
// エラー（handler が HTTP のステータスにする）
// =========================================================

var (
	// ErrNotRegistered は Firebase にはログインしたが、まだ POST /auth/register していないこと（→ 403）。
	ErrNotRegistered = errors.New("user not registered")
	// ErrForbidden は他人の写真・ない写真を使おうとしたこと（→ 403）。
	ErrForbidden = errors.New("forbidden")
	// ErrRateLimited は 1 時間の回数の上限を超えたこと（→ 429）。
	ErrRateLimited = errors.New("rate limited")
	// ErrVideoRateLimited は動画の下書きの 1 時間の回数の上限（10 回）を超えたこと（→ 429）。
	ErrVideoRateLimited = errors.New("video draft rate limited")
	// ErrUnavailable は Gemini が失敗・時間切れ・おかしな答えを返したこと（→ 502 AI_UNAVAILABLE）。
	ErrUnavailable = errors.New("ai unavailable")
)

// ValidationError は入力のどこがおかしいか（項目名 → 理由）。handler が 400 VALIDATION_ERROR にする。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return "invalid fields: " + strings.Join(slices.Sorted(maps.Keys(e.Fields)), ", ")
}
