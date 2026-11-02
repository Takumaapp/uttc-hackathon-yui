package user

import (
	"context"
	"errors"
	"fmt"
	"slices"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/google/uuid"

	"github.com/uttc-hackathon/backend/internal/shipping"
)

// Repository は usecase が DB に頼むこと。テストでは偽物（fake）に差し替える。
// uid はどれも Firebase の uid（users.firebase_uid）。
type Repository interface {
	// FindByFirebaseUID は本人を探す。いなければ ErrNotRegistered。
	FindByFirebaseUID(ctx context.Context, uid string) (User, error)
	// FindByID はユーザー ID で探す。いなければ ErrNotRegistered。
	FindByID(ctx context.Context, id uuid.UUID) (User, error)
	// Create は行を作る。同じ uid の行がすでにあれば何もせず created = false を返す。
	Create(ctx context.Context, uid, displayName string) (u User, created bool, err error)
	// UpdateProfile は nil でない項目だけ変える。markOnboarded なら onboarded_at を入れる（入っていなければ）。
	// いなければ ErrNotRegistered。
	UpdateProfile(ctx context.Context, uid string, p ProfileUpdate, markOnboarded bool) (User, error)
	// UpdateSettings は nil でない項目だけ変える。いなければ ErrNotRegistered。
	UpdateSettings(ctx context.Context, uid string, s SettingsUpdate) (User, error)
}

type Usecase struct {
	repo Repository
}

func NewUsecase(repo Repository) *Usecase {
	return &Usecase{repo: repo}
}

// Register はアプリのユーザーを作る（POST /api/auth/register）。
// 何度呼んでも安全：すでにいれば、何も変えずにその人を返す（created = false → 200）。
func (u *Usecase) Register(ctx context.Context, uid, displayName string) (Me, bool, error) {
	errs := map[string]string{}
	name := checkDisplayName(displayName, errs)
	if len(errs) > 0 {
		return Me{}, false, &ValidationError{Fields: errs}
	}

	created, ok, err := u.repo.Create(ctx, uid, name)
	if err != nil {
		return Me{}, false, fmt.Errorf("create user: %w", err)
	}
	if ok {
		return toMe(created), true, nil
	}

	existing, err := u.repo.FindByFirebaseUID(ctx, uid)
	if err != nil {
		return Me{}, false, fmt.Errorf("find existing user: %w", err)
	}
	return toMe(existing), false, nil
}

// GetMe は自分のプロフィールを返す（GET /api/users/me）。まだ登録していなければ ErrNotRegistered。
func (u *Usecase) GetMe(ctx context.Context, uid string) (Me, error) {
	found, err := u.repo.FindByFirebaseUID(ctx, uid)
	if err != nil {
		return Me{}, err
	}
	return toMe(found), nil
}

// UpdateProfile はプロフィールを直す（PATCH /api/users/me）。初期設定（身長・性別）もこれで行う。
func (u *Usecase) UpdateProfile(ctx context.Context, uid string, p ProfileUpdate) (Me, error) {
	errs := map[string]string{}
	if p.DisplayName != nil {
		name := checkDisplayName(*p.DisplayName, errs)
		p.DisplayName = &name
	}
	if p.Bio != nil {
		bio := strings.TrimSpace(*p.Bio)
		switch {
		case !utf8.ValidString(bio):
			errs["bio"] = "invalid_encoding"
		case utf8.RuneCountInString(bio) > maxBioLength:
			errs["bio"] = "too_long"
		}
		p.Bio = &bio
	}
	if p.HeightCm != nil && (*p.HeightCm < minHeightCm || *p.HeightCm > maxHeightCm) {
		errs["heightCm"] = "out_of_range"
	}
	if p.Gender != nil && !slices.Contains(genders, *p.Gender) {
		errs["gender"] = "invalid"
	}
	if p.Prefecture != nil {
		// 空文字は「未設定に戻す」。それ以外は 47 都道府県の名前だけ
		pref := strings.TrimSpace(*p.Prefecture)
		if pref != "" && !shipping.ValidPrefecture(pref) {
			errs["prefecture"] = "invalid"
		}
		p.Prefecture = &pref
	}
	if len(errs) > 0 {
		return Me{}, &ValidationError{Fields: errs}
	}

	current, err := u.repo.FindByFirebaseUID(ctx, uid)
	if err != nil {
		return Me{}, err
	}

	updated, err := u.repo.UpdateProfile(ctx, uid, p, shouldMarkOnboarded(current, p))
	if err != nil {
		return Me{}, err
	}
	return toMe(updated), nil
}

// shouldMarkOnboarded は「身長と性別がそろった」かどうか（api-design.md 4.1）。
// 性別は既定値が unspecified（回答しない）なので、値だけでは「選んだか」がわからない。
// そこで「今回 gender を送ってきた」か「前に unspecified 以外を選んでいた」ときを「選んだ」とみなす。
func shouldMarkOnboarded(current User, p ProfileUpdate) bool {
	if current.OnboardedAt != nil {
		return false // 一度終えた初期設定は取り消さない
	}
	hasHeight := p.HeightCm != nil || current.HeightCm != nil
	choseGender := p.Gender != nil || current.Gender != GenderUnspecified
	return hasHeight && choseGender
}

// UpdateSettings は通知の頻度・需要に含めない設定を変える（PATCH /api/users/me/settings）。
func (u *Usecase) UpdateSettings(ctx context.Context, uid string, s SettingsUpdate) (Settings, error) {
	if s.NotificationFrequency != nil && !slices.Contains(notificationFrequencies, *s.NotificationFrequency) {
		return Settings{}, &ValidationError{Fields: map[string]string{"notificationFrequency": "invalid"}}
	}

	updated, err := u.repo.UpdateSettings(ctx, uid, s)
	if err != nil {
		return Settings{}, err
	}
	return Settings{NotificationFrequency: updated.NotificationFrequency, DemandOptOut: updated.DemandOptOut}, nil
}

// checkDisplayName は前後の空白を取り、1〜30 文字かを確かめる。問題があれば errs に書く。
func checkDisplayName(s string, errs map[string]string) string {
	name := strings.TrimSpace(s)
	switch {
	case !utf8.ValidString(name):
		errs["displayName"] = "invalid_encoding"
	case name == "":
		errs["displayName"] = "required"
	case utf8.RuneCountInString(name) > maxDisplayNameLength:
		errs["displayName"] = "too_long"
	case strings.ContainsFunc(name, unicode.IsControl):
		// 改行やタブなどの見えない文字は、画面の表示を崩すので入れさせない
		errs["displayName"] = "invalid"
	}
	return name
}

// UserIDByFirebaseUID は Firebase の uid からアプリのユーザー ID（users.id）を探す。
// ほかのモジュール（item など）が「ログイン中の人は誰か」を知るために使う（architecture.md「ログインの確認」）。
// まだ登録していなければ found = false（エラーにはしない。どう扱うかは呼んだ側が決める）。
func (u *Usecase) UserIDByFirebaseUID(ctx context.Context, uid string) (uuid.UUID, bool, error) {
	found, err := u.repo.FindByFirebaseUID(ctx, uid)
	if errors.Is(err, ErrNotRegistered) {
		return uuid.Nil, false, nil
	}
	if err != nil {
		return uuid.Nil, false, err
	}
	return found.ID, true, nil
}

// UserByFirebaseUID は uid の人のプロフィール（身長・性別・需要に含めない設定など）を返す。
// demand モジュールが「自分に合うジャンルか」（matchesMe）や「持っていそうな物」を出すために使う。
// まだ登録していなければ found = false。
func (u *Usecase) UserByFirebaseUID(ctx context.Context, uid string) (User, bool, error) {
	found, err := u.repo.FindByFirebaseUID(ctx, uid)
	if errors.Is(err, ErrNotRegistered) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return found, true, nil
}

// UserByID はユーザー ID でプロフィールを返す。demand が需要ログを書くとき（身長を補う・オプトアウトを確かめる）に使う。
// いなければ found = false。
func (u *Usecase) UserByID(ctx context.Context, id uuid.UUID) (User, bool, error) {
	found, err := u.repo.FindByID(ctx, id)
	if errors.Is(err, ErrNotRegistered) {
		return User{}, false, nil
	}
	if err != nil {
		return User{}, false, err
	}
	return found, true, nil
}

// BodyProfile は「おすすめ順」のための身長と性別（item モジュールが使う）。いなければ found = false。
func (u *Usecase) BodyProfile(ctx context.Context, id uuid.UUID) (heightCm *int, gender string, found bool, err error) {
	usr, ok, err := u.UserByID(ctx, id)
	if err != nil || !ok {
		return nil, "", ok, err
	}
	return usr.HeightCm, usr.Gender, true, nil
}

// TargetForGender は性別を「対象」（商品・需要の mens / womens）にする（db-design.md「用語の対応」）。
// その他・回答しないは nil（＝メンズ・レディース・男女兼用のどれも対象。requirements.md「どちらも」の決定）。
func TargetForGender(gender string) *string {
	var t string
	switch gender {
	case GenderMale:
		t = "mens"
	case GenderFemale:
		t = "womens"
	default:
		return nil
	}
	return &t
}
