package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type careerGenerationHistoryService struct {
	runs interfaces.CareerGenerationRepository
}

func NewCareerGenerationHistoryService(runs interfaces.CareerGenerationRepository) interfaces.CareerGenerationHistoryService {
	return &careerGenerationHistoryService{runs: runs}
}
func (s *careerGenerationHistoryService) List(ctx context.Context, compositionID string, limit, offset int, operations ...string) ([]*types.CareerGenerationRun, int64, error) {
	if err := compositionIdentity(ctx, compositionID); err != nil {
		return nil, 0, err
	}
	if err := compositionPaging(limit, offset); err != nil {
		return nil, 0, types.ErrCareerGenerationInvalid
	}
	if s == nil || s.runs == nil {
		return nil, 0, careercompositionmodel.Unavailable
	}
	// Repository owns current owner/member/source validation and public run views.
	// This service cannot enqueue, choose retry parents or grant sending consent.
	if len(operations) > 1 || len(operations) == 1 && operations[0] != "" && operations[0] != types.CareerGenerationRewrite {
		return nil, 0, types.ErrCareerGenerationInvalid
	}
	return s.runs.List(ctx, compositionID, limit, offset, operations...)
}
