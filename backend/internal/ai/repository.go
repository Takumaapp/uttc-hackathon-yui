package ai

import (
	"context"
	"errors"
	"time"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/ai/aidb"
)

// PostgresRepository は sqlc が作ったコード（aidb）を包んで、Repository を満たす。
type PostgresRepository struct {
	q *aidb.Queries
}

func NewRepository(db aidb.DBTX) *PostgresRepository {
	return &PostgresRepository{q: aidb.New(db)}
}

func (r *PostgresRepository) CreateJob(ctx context.Context, j JobStart) (uuid.UUID, error) {
	return r.q.CreateJob(ctx, aidb.CreateJobParams{
		UserID:        &j.UserID,
		JobType:       j.JobType,
		Model:         j.Model,
		PromptVersion: j.PromptVersion,
		Input:         j.Input,
	})
}

func (r *PostgresRepository) FinishJob(ctx context.Context, j JobFinish) error {
	latency := int32(j.LatencyMs)
	return r.q.FinishJob(ctx, aidb.FinishJobParams{
		ID:           j.ID,
		Status:       j.Status,
		Output:       j.Output,
		ErrorMessage: j.ErrorMessage,
		InputTokens:  toInt32(j.InputTokens),
		OutputTokens: toInt32(j.OutputTokens),
		LatencyMs:    &latency,
	})
}

func (r *PostgresRepository) CountRecentJobs(ctx context.Context, userID uuid.UUID, jobType string, since time.Time) (int, error) {
	n, err := r.q.CountRecentJobs(ctx, aidb.CountRecentJobsParams{UserID: &userID, JobType: jobType, Since: since})
	return int(n), err
}

func (r *PostgresRepository) GetJob(ctx context.Context, id uuid.UUID) (Job, bool, error) {
	row, err := r.q.GetJob(ctx, id)
	if errors.Is(err, pgx.ErrNoRows) {
		return Job{}, false, nil
	}
	if err != nil {
		return Job{}, false, err
	}
	return Job{ID: row.ID, UserID: row.UserID, JobType: row.JobType, Status: row.Status, Output: row.Output, FinishedAt: row.FinishedAt}, true, nil
}

func toInt32(p *int) *int32 {
	if p == nil {
		return nil
	}
	v := int32(*p)
	return &v
}

func (r *PostgresRepository) CountJobsByTypeSince(ctx context.Context, jobType string, since time.Time) (int, error) {
	n, err := r.q.CountJobsByTypeSince(ctx, aidb.CountJobsByTypeSinceParams{JobType: jobType, Since: since})
	return int(n), err
}
