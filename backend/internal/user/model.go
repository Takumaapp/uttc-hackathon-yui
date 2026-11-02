package user

import (
	"errors"
	"maps"
	"slices"
	"strings"
	"time"

	"github.com/google/uuid"
)

// 性別（db-design.md「用語の対応」）。画面の「回答しない」は unspecified。
const (
	GenderMale        = "male"
	GenderFemale      = "female"
	GenderOther       = "other"
	GenderUnspecified = "unspecified" // 既定値
)

var genders = []string{GenderMale, GenderFemale, GenderOther, GenderUnspecified}

// 「あなたが持っていそうな物」通知の頻度（api-design.md 4.1）。
var notificationFrequencies = []string{"off", "weekly", "daily", "on_rank_in"}

// 入力の上限・下限（DB の CHECK 制約と同じ値。db-design.md 1.1）。
const (
	maxDisplayNameLength = 30
	maxBioLength         = 500
	minHeightCm          = 100
	maxHeightCm          = 230
)

// User はこの部屋で扱うユーザー（users の 1 行）。
type User struct {
	ID                    uuid.UUID
	DisplayName           string
	AvatarURL             *string
	Bio                   string
	HeightCm              *int // 未設定のあいだは nil
	Gender                string
	Prefecture            *string // 任意。到着日数の目安にだけ使う（住所は持たない）
	NotificationFrequency string
	DemandOptOut          bool       // true なら自分の行動を需要に含めない
	OnboardedAt           *time.Time // 初期設定（身長・性別）を終えた時刻。nil なら初期設定画面へ
	CreatedAt             time.Time
}

// Me は「自分のプロフィール」（GET /api/users/me などのレスポンスの "user"）。
// 身長・性別は本人にだけ見せる（他人には UserPublic を返し、身長・性別は出さない）。
type Me struct {
	ID                    uuid.UUID `json:"id"`
	DisplayName           string    `json:"displayName"`
	AvatarURL             *string   `json:"avatarUrl"`
	Bio                   string    `json:"bio"`
	HeightCm              *int      `json:"heightCm"`
	Gender                string    `json:"gender"`
	Prefecture            *string   `json:"prefecture"`
	NotificationFrequency string    `json:"notificationFrequency"`
	DemandOptOut          bool      `json:"demandOptOut"`
	Onboarded             bool      `json:"onboarded"`
	CreatedAt             time.Time `json:"createdAt"`
}

func toMe(u User) Me {
	return Me{
		ID:                    u.ID,
		DisplayName:           u.DisplayName,
		AvatarURL:             u.AvatarURL,
		Bio:                   u.Bio,
		HeightCm:              u.HeightCm,
		Gender:                u.Gender,
		Prefecture:            u.Prefecture,
		NotificationFrequency: u.NotificationFrequency,
		DemandOptOut:          u.DemandOptOut,
		Onboarded:             u.OnboardedAt != nil,
		CreatedAt:             u.CreatedAt.UTC(), // API の決まり（UTC）にそろえる
	}
}

// Settings は PATCH /api/users/me/settings のレスポンスの "settings"。
type Settings struct {
	NotificationFrequency string `json:"notificationFrequency"`
	DemandOptOut          bool   `json:"demandOptOut"`
}

// ProfileUpdate は PATCH /api/users/me の入力。nil の項目は「送られていない＝変えない」。
type ProfileUpdate struct {
	DisplayName *string `json:"displayName"`
	Bio         *string `json:"bio"`
	HeightCm    *int    `json:"heightCm"`
	Gender      *string `json:"gender"`
	// Prefecture は都道府県の名前。空文字 "" で未設定に戻す。
	Prefecture *string `json:"prefecture"`
}

// SettingsUpdate は PATCH /api/users/me/settings の入力。nil の項目は変えない。
type SettingsUpdate struct {
	NotificationFrequency *string `json:"notificationFrequency"`
	DemandOptOut          *bool   `json:"demandOptOut"`
}

// ErrNotRegistered は「Firebase にはログインしたが、まだ POST /auth/register していない」こと（→ 403）。
var ErrNotRegistered = errors.New("user not registered")

// ValidationError は入力のどこがおかしいか（項目名 → 理由）。handler が 400 VALIDATION_ERROR にする。
type ValidationError struct {
	Fields map[string]string
}

func (e *ValidationError) Error() string {
	return "invalid fields: " + strings.Join(slices.Sorted(maps.Keys(e.Fields)), ", ")
}
