package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

func (r *careerProjectionRepository) Get(ctx context.Context, id string) (*types.CareerMemoryProjection, error) {
	var out *types.CareerMemoryProjection
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := preferenceRow(tx, s); e != nil {
			return e
		}
		row, e := projectionFind(tx, s, id)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if _, e = projectionCanonical(tx, row, row.RecipientDigest, now); e != nil {
			return e
		}
		out = row
		return nil
	})
	return out, e
}
func (r *careerProjectionRepository) List(ctx context.Context, memoryID string, limit, offset int) ([]types.CareerMemoryProjection, int64, error) {
	if (memoryID != "" && !structureID(memoryID)) || limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerProjectionInvalid
	}
	out := []types.CareerMemoryProjection{}
	var total int64
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := preferenceRow(tx, s); e != nil {
			return e
		}
		q := documentScope(tx, s).Model(&types.CareerMemoryProjection{})
		if memoryID != "" {
			q = q.Where("memory_id=?", memoryID)
		}
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		if e := q.Clauses(clause.Locking{Strength: "UPDATE"}).Order("created_at DESC,id").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for i := range out {
			now, e := projectionNow(tx)
			if e != nil {
				return e
			}
			if _, e = projectionCanonical(tx, &out[i], out[i].RecipientDigest, now); e != nil {
				return e
			}
		}
		return nil
	})
	return out, total, e
}
