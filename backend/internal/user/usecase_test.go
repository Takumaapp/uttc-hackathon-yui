package user

import (
	"context"
	"errors"
	"reflect"
	"strings"
	"testing"
	"time"

	"github.com/google/uuid"
)

// fakeRepository は DB の代わりに、メモリ上の map にユーザーを持つ偽物。
type fakeRepository struct {
	users map[string]User // Firebase の uid → ユーザー

	createCalls       int
	lastMarkOnboarded bool
}

func newFakeRepository() *fakeRepository {
	return &fakeRepository{users: map[string]User{}}
}

func (f *fakeRepository) FindByFirebaseUID(_ context.Context, uid string) (User, error) {
	u, ok := f.users[uid]
	if !ok {
		return User{}, ErrNotRegistered
	}
	return u, nil
}

func (f *fakeRepository) Create(_ context.Context, uid, displayName string) (User, bool, error) {
	f.createCalls++
	if _, ok := f.users[uid]; ok {
		return User{}, false, nil
	}
	u := User{
		ID: uuid.New(), DisplayName: displayName, Gender: GenderUnspecified,
		NotificationFrequency: "weekly", CreatedAt: time.Now(),
	}
	f.users[uid] = u
	return u, true, nil
}

func (f *fakeRepository) UpdateProfile(_ context.Context, uid string, p ProfileUpdate, markOnboarded bool) (User, error) {
	u, ok := f.users[uid]
	if !ok {
		return User{}, ErrNotRegistered
	}
	f.lastMarkOnboarded = markOnboarded
	if p.DisplayName != nil {
		u.DisplayName = *p.DisplayName
	}
	if p.Bio != nil {
		u.Bio = *p.Bio
	}
	if p.HeightCm != nil {
		u.HeightCm = p.HeightCm
	}
	if p.Gender != nil {
		u.Gender = *p.Gender
	}
	if p.Prefecture != nil {
		if *p.Prefecture == "" {
			u.Prefecture = nil
		} else {
			u.Prefecture = p.Prefecture
		}
	}
	if markOnboarded && u.OnboardedAt == nil {
		now := time.Now()
		u.OnboardedAt = &now
	}
	f.users[uid] = u
	return u, nil
}

func (f *fakeRepository) UpdateSettings(_ context.Context, uid string, s SettingsUpdate) (User, error) {
	u, ok := f.users[uid]
	if !ok {
		return User{}, ErrNotRegistered
	}
	if s.NotificationFrequency != nil {
		u.NotificationFrequency = *s.NotificationFrequency
	}
	if s.DemandOptOut != nil {
		u.DemandOptOut = *s.DemandOptOut
	}
	f.users[uid] = u
	return u, nil
}

func ptr[T any](v T) *T { return &v }

// validationFields は err が ValidationError ならその中身を返す（違えばテスト失敗）。
func validationFields(t *testing.T, err error) map[string]string {
	t.Helper()
	var verr *ValidationError
	if !errors.As(err, &verr) {
		t.Fatalf("want ValidationError, got %v", err)
	}
	return verr.Fields
}

func TestRegisterCreatesThenReturnsExisting(t *testing.T) {
	repo := newFakeRepository()
	uc := NewUsecase(repo)
	ctx := context.Background()

	first, created, err := uc.Register(ctx, "uid-1", "  たくま  ")
	if err != nil || !created {
		t.Fatalf("first register: created=%v err=%v", created, err)
	}
	if first.DisplayName != "たくま" {
		t.Errorf("display name should be trimmed: %q", first.DisplayName)
	}
	if first.Onboarded || first.Gender != GenderUnspecified || first.HeightCm != nil {
		t.Errorf("new user should not be onboarded yet: %+v", first)
	}

	// 2 回目は作らずに同じ人を返す（名前も変えない）
	second, created, err := uc.Register(ctx, "uid-1", "別の名前")
	if err != nil || created {
		t.Fatalf("second register: created=%v err=%v", created, err)
	}
	if second.ID != first.ID || second.DisplayName != "たくま" {
		t.Errorf("second register should return the same user: %+v", second)
	}
}

func TestRegisterValidatesDisplayName(t *testing.T) {
	tests := []struct {
		name string
		in   string
		want string
	}{
		{"empty", "", "required"},
		{"only spaces", "　 ", "required"}, // 全角スペースも空白として取る
		{"31 characters", strings.Repeat("あ", 31), "too_long"},
		{"newline", "たく\nま", "invalid"},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			_, _, err := NewUsecase(repo).Register(context.Background(), "uid-1", tt.in)
			if got := validationFields(t, err)["displayName"]; got != tt.want {
				t.Errorf("displayName = %q, want %q", got, tt.want)
			}
			if repo.createCalls != 0 {
				t.Error("should not touch the DB when the input is invalid")
			}
		})
	}

	// ちょうど 30 文字は通る
	if _, _, err := NewUsecase(newFakeRepository()).Register(context.Background(), "uid-1", strings.Repeat("あ", 30)); err != nil {
		t.Errorf("30 characters should be accepted: %v", err)
	}
}

func TestGetMeNotRegistered(t *testing.T) {
	_, err := NewUsecase(newFakeRepository()).GetMe(context.Background(), "nobody")
	if !errors.Is(err, ErrNotRegistered) {
		t.Errorf("want ErrNotRegistered, got %v", err)
	}
}

func TestUpdateProfileValidation(t *testing.T) {
	tests := []struct {
		name string
		in   ProfileUpdate
		want map[string]string
	}{
		{"height too small", ProfileUpdate{HeightCm: ptr(99)}, map[string]string{"heightCm": "out_of_range"}},
		{"height too large", ProfileUpdate{HeightCm: ptr(231)}, map[string]string{"heightCm": "out_of_range"}},
		{"unknown gender", ProfileUpdate{Gender: ptr("mens")}, map[string]string{"gender": "invalid"}},
		{"empty name", ProfileUpdate{DisplayName: ptr(" ")}, map[string]string{"displayName": "required"}},
		{"bio too long", ProfileUpdate{Bio: ptr(strings.Repeat("a", 501))}, map[string]string{"bio": "too_long"}},
		{"unknown prefecture", ProfileUpdate{Prefecture: ptr("東京")}, map[string]string{"prefecture": "invalid"}},
		// おかしい項目はまとめて返す
		{"several", ProfileUpdate{HeightCm: ptr(0), Gender: ptr("x")},
			map[string]string{"heightCm": "out_of_range", "gender": "invalid"}},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			repo.users["uid-1"] = User{Gender: GenderUnspecified}
			_, err := NewUsecase(repo).UpdateProfile(context.Background(), "uid-1", tt.in)
			if got := validationFields(t, err); !reflect.DeepEqual(got, tt.want) {
				t.Errorf("fields = %v, want %v", got, tt.want)
			}
		})
	}
}

func TestUpdateProfileOnboarding(t *testing.T) {
	onboardedAt := time.Date(2026, 10, 1, 0, 0, 0, 0, time.UTC)

	tests := []struct {
		name    string
		current User
		in      ProfileUpdate
		want    bool
	}{
		{"height and gender together", User{Gender: GenderUnspecified},
			ProfileUpdate{HeightCm: ptr(171), Gender: ptr(GenderMale)}, true},
		// 「回答しない」を選んだのも、性別を選んだことになる
		{"gender unspecified chosen explicitly", User{Gender: GenderUnspecified},
			ProfileUpdate{HeightCm: ptr(160), Gender: ptr(GenderUnspecified)}, true},
		{"only height, gender never chosen", User{Gender: GenderUnspecified},
			ProfileUpdate{HeightCm: ptr(171)}, false},
		{"only gender, no height yet", User{Gender: GenderUnspecified},
			ProfileUpdate{Gender: ptr(GenderFemale)}, false},
		{"height later, gender chosen before", User{Gender: GenderFemale},
			ProfileUpdate{HeightCm: ptr(158)}, true},
		{"already onboarded", User{Gender: GenderMale, HeightCm: ptr(170), OnboardedAt: &onboardedAt},
			ProfileUpdate{Bio: ptr("古着が好き")}, false},
	}
	for _, tt := range tests {
		t.Run(tt.name, func(t *testing.T) {
			repo := newFakeRepository()
			repo.users["uid-1"] = tt.current
			if _, err := NewUsecase(repo).UpdateProfile(context.Background(), "uid-1", tt.in); err != nil {
				t.Fatal(err)
			}
			if repo.lastMarkOnboarded != tt.want {
				t.Errorf("markOnboarded = %v, want %v", repo.lastMarkOnboarded, tt.want)
			}
		})
	}
}

func TestUpdateProfileReturnsOnboardedMe(t *testing.T) {
	repo := newFakeRepository()
	uc := NewUsecase(repo)
	ctx := context.Background()
	if _, _, err := uc.Register(ctx, "uid-1", "たくま"); err != nil {
		t.Fatal(err)
	}

	me, err := uc.UpdateProfile(ctx, "uid-1", ProfileUpdate{HeightCm: ptr(171), Gender: ptr(GenderMale)})
	if err != nil {
		t.Fatal(err)
	}
	if !me.Onboarded || *me.HeightCm != 171 || me.Gender != GenderMale || me.DisplayName != "たくま" {
		t.Errorf("got %+v", me)
	}
}

func TestUpdateProfileNotRegistered(t *testing.T) {
	_, err := NewUsecase(newFakeRepository()).UpdateProfile(context.Background(), "nobody", ProfileUpdate{HeightCm: ptr(170)})
	if !errors.Is(err, ErrNotRegistered) {
		t.Errorf("want ErrNotRegistered, got %v", err)
	}
}

func TestUpdateSettings(t *testing.T) {
	repo := newFakeRepository()
	repo.users["uid-1"] = User{NotificationFrequency: "weekly"}
	uc := NewUsecase(repo)
	ctx := context.Background()

	for _, freq := range []string{"off", "weekly", "daily", "on_rank_in"} {
		got, err := uc.UpdateSettings(ctx, "uid-1", SettingsUpdate{NotificationFrequency: ptr(freq)})
		if err != nil || got.NotificationFrequency != freq {
			t.Errorf("%s: got %+v, err %v", freq, got, err)
		}
	}

	// 片方だけ送ったら、もう片方は変わらない
	got, err := uc.UpdateSettings(ctx, "uid-1", SettingsUpdate{DemandOptOut: ptr(true)})
	if err != nil || !got.DemandOptOut || got.NotificationFrequency != "on_rank_in" {
		t.Errorf("opt-out: got %+v, err %v", got, err)
	}

	_, err = uc.UpdateSettings(ctx, "uid-1", SettingsUpdate{NotificationFrequency: ptr("hourly")})
	if f := validationFields(t, err); f["notificationFrequency"] != "invalid" {
		t.Errorf("fields = %v", f)
	}
}

func TestUserIDByFirebaseUID(t *testing.T) {
	repo := newFakeRepository()
	uc := NewUsecase(repo)
	if _, found, err := uc.UserIDByFirebaseUID(context.Background(), "uid-x"); found || err != nil {
		t.Errorf("before register: found=%v err=%v", found, err)
	}
	me, _, err := uc.Register(context.Background(), "uid-x", "たくま")
	if err != nil {
		t.Fatal(err)
	}
	id, found, err := uc.UserIDByFirebaseUID(context.Background(), "uid-x")
	if !found || err != nil || id != me.ID {
		t.Errorf("after register: id=%v found=%v err=%v", id, found, err)
	}
}

func (f *fakeRepository) FindByID(_ context.Context, id uuid.UUID) (User, error) {
	for _, u := range f.users {
		if u.ID == id {
			return u, nil
		}
	}
	return User{}, ErrNotRegistered
}

// 都道府県は 47 の名前だけ受け付け、空文字で未設定に戻せる。住所のようなものは受け付けない。
func TestUpdateProfilePrefecture(t *testing.T) {
	repo := newFakeRepository()
	repo.users["uid-1"] = User{Gender: GenderUnspecified}
	uc := NewUsecase(repo)
	ctx := context.Background()

	me, err := uc.UpdateProfile(ctx, "uid-1", ProfileUpdate{Prefecture: ptr(" 東京都 ")})
	if err != nil || me.Prefecture == nil || *me.Prefecture != "東京都" {
		t.Fatalf("set: %+v %v", me, err)
	}
	// 送らなければ変わらない
	me, err = uc.UpdateProfile(ctx, "uid-1", ProfileUpdate{Bio: ptr("x")})
	if err != nil || me.Prefecture == nil || *me.Prefecture != "東京都" {
		t.Fatalf("keep: %+v %v", me, err)
	}
	if _, err = uc.UpdateProfile(ctx, "uid-1", ProfileUpdate{Prefecture: ptr("東京都渋谷区1-2-3")}); err == nil {
		t.Fatal("address must be rejected")
	}
	me, err = uc.UpdateProfile(ctx, "uid-1", ProfileUpdate{Prefecture: ptr("")})
	if err != nil || me.Prefecture != nil {
		t.Fatalf("clear: %+v %v", me, err)
	}
}
