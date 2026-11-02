package user

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/user/userdb"
)

// PostgresRepository は sqlc が作ったコード（userdb）を包んで、Repository を満たす。
type PostgresRepository struct {
	q *userdb.Queries
}

func NewRepository(db userdb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: userdb.New(db)}
}

func (r *PostgresRepository) FindByFirebaseUID(ctx context.Context, uid string) (User, error) {
	row, err := r.q.GetUserByFirebaseUID(ctx, uid)
	if err != nil {
		return User{}, notRegisteredIfNoRows(err)
	}
	return fromRow(row), nil
}

func (r *PostgresRepository) Create(ctx context.Context, uid, displayName string) (User, bool, error) {
	row, err := r.q.CreateUser(ctx, userdb.CreateUserParams{FirebaseUid: uid, DisplayName: displayName})
	if errors.Is(err, pgx.ErrNoRows) {
		return User{}, false, nil // ON CONFLICT DO NOTHING：すでにいた
	}
	if err != nil {
		return User{}, false, err
	}
	return fromRow(row), true, nil
}

func (r *PostgresRepository) UpdateProfile(ctx context.Context, uid string, p ProfileUpdate, markOnboarded bool) (User, error) {
	arg := userdb.UpdateUserProfileParams{
		FirebaseUid:   uid,
		DisplayName:   p.DisplayName,
		Bio:           p.Bio,
		Gender:        p.Gender,
		Prefecture:    p.Prefecture,
		MarkOnboarded: markOnboarded,
	}
	if p.HeightCm != nil {
		h := int16(*p.HeightCm) // usecase で 100〜230 を確かめ済み
		arg.HeightCm = &h
	}
	row, err := r.q.UpdateUserProfile(ctx, arg)
	if err != nil {
		return User{}, notRegisteredIfNoRows(err)
	}
	return fromRow(row), nil
}

func (r *PostgresRepository) UpdateSettings(ctx context.Context, uid string, s SettingsUpdate) (User, error) {
	row, err := r.q.UpdateUserSettings(ctx, userdb.UpdateUserSettingsParams{
		FirebaseUid:           uid,
		NotificationFrequency: s.NotificationFrequency,
		DemandOptOut:          s.DemandOptOut,
	})
	if err != nil {
		return User{}, notRegisteredIfNoRows(err)
	}
	return fromRow(row), nil
}

// notRegisteredIfNoRows は「その uid の行がない」を ErrNotRegistered に置きかえる。
func notRegisteredIfNoRows(err error) error {
	if errors.Is(err, pgx.ErrNoRows) {
		return ErrNotRegistered
	}
	return err
}

func fromRow(row userdb.User) User {
	u := User{
		ID:                    row.ID,
		DisplayName:           row.DisplayName,
		AvatarURL:             row.AvatarUrl,
		Bio:                   row.Bio,
		Gender:                row.Gender,
		Prefecture:            row.Prefecture,
		NotificationFrequency: row.NotificationFrequency,
		DemandOptOut:          row.DemandOptOut,
		OnboardedAt:           row.OnboardedAt,
		CreatedAt:             row.CreatedAt,
	}
	if row.HeightCm != nil {
		h := int(*row.HeightCm)
		u.HeightCm = &h
	}
	return u
}

func (r *PostgresRepository) FindByID(ctx context.Context, id uuid.UUID) (User, error) {
	row, err := r.q.GetUserByID(ctx, id)
	if err != nil {
		return User{}, notRegisteredIfNoRows(err)
	}
	return fromRow(row), nil
}
