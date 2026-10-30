package ai

import (
	"context"
	"errors"

	"github.com/google/uuid"
	"github.com/jackc/pgx/v5"

	"github.com/uttc-hackathon/backend/internal/ai/aidb"
	"github.com/uttc-hackathon/backend/internal/item"
)

// キーワードの正規化のキャッシュ（search_keyword_normalizations）とマスタの読み書き。

func (r *PostgresRepository) CachedNormalization(ctx context.Context, key string) (item.Normalization, bool, error) {
	row, err := r.q.GetKeywordNormalization(ctx, key)
	if errors.Is(err, pgx.ErrNoRows) {
		return item.Normalization{}, false, nil
	}
	if err != nil {
		return item.Normalization{}, false, err
	}
	n := item.Normalization{
		CategoryCode:     row.CategoryCode,
		ColorCodes:       row.ColorCodes,
		MaterialCodes:    row.MaterialCodes,
		GenderTarget:     row.GenderTarget,
		RemainingKeyword: row.RemainingKeyword,
	}
	if n.ColorCodes == nil {
		n.ColorCodes = []string{}
	}
	if n.MaterialCodes == nil {
		n.MaterialCodes = []string{}
	}
	if row.HeightCm != nil {
		h := int(*row.HeightCm)
		n.HeightCm = &h
	}
	return n, true, nil
}

func (r *PostgresRepository) SaveNormalization(ctx context.Context, key string, n item.Normalization, jobID uuid.UUID) error {
	var height *int16
	if n.HeightCm != nil {
		h := int16(*n.HeightCm)
		height = &h
	}
	return r.q.SaveKeywordNormalization(ctx, aidb.SaveKeywordNormalizationParams{
		KeywordKey:       key,
		CategoryCode:     n.CategoryCode,
		ColorCodes:       n.ColorCodes,
		MaterialCodes:    n.MaterialCodes,
		GenderTarget:     n.GenderTarget,
		HeightCm:         height,
		RemainingKeyword: n.RemainingKeyword,
		AiJobID:          &jobID,
	})
}

func (r *PostgresRepository) NormalizeMasters(ctx context.Context) (NormalizeMasters, error) {
	var m NormalizeMasters
	cats, err := r.q.ListCategoryCodesForAI(ctx)
	if err != nil {
		return m, err
	}
	for _, c := range cats {
		m.Categories = append(m.Categories, item.CodeName{Code: c.Code, NameJa: c.NameJa})
	}
	cols, err := r.q.ListColorCodesForAI(ctx)
	if err != nil {
		return m, err
	}
	for _, c := range cols {
		m.Colors = append(m.Colors, item.CodeName{Code: c.Code, NameJa: c.NameJa})
	}
	mats, err := r.q.ListMaterialCodesForAI(ctx)
	if err != nil {
		return m, err
	}
	for _, c := range mats {
		m.Materials = append(m.Materials, item.CodeName{Code: c.Code, NameJa: c.NameJa})
	}
	return m, nil
}
