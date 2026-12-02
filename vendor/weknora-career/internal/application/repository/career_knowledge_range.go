package repository

import (
	"context"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type careerKnowledgeRangeRepository struct{ db *gorm.DB }

func NewCareerKnowledgeRangeRepository(db *gorm.DB) interfaces.CareerKnowledgeRangeRepository {
	return &careerKnowledgeRangeRepository{db}
}
func (r *careerKnowledgeRangeRepository) Read(ctx context.Context, policy string, generation int64, start, end int) (*types.CareerNativeIndexHit, error) {
	if !structureID(policy) || generation != 1 || start < 0 || end <= start || end-start > 512 {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerNativeIndexHit
	e := (&careerEmbeddingRepository{r.db}).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: policy, Generation: generation})
		if e != nil {
			return e
		}
		evidence, e := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: start, End: end}})
		if e != nil || len(evidence) != 1 {
			return types.ErrCareerNativeInvalid
		}
		out = &types.CareerNativeIndexHit{PolicyID: policy, Generation: generation, Source: v.Source.Basis, Evidence: evidence[0]}
		return nil
	})
	return out, e
}
