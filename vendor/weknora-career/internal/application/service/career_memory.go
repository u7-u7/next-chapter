package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"time"
)

type careerMemoryService struct {
	repo interfaces.CareerMemoryRepository
	now  func() time.Time
}

func NewCareerMemoryService(repo interfaces.CareerMemoryRepository) interfaces.CareerMemoryService {
	return &careerMemoryService{repo: repo, now: func() time.Time { return time.Now().UTC() }}
}
func memoryKey(key string) (string, error) {
	v, e := interviewPublicKey(key)
	if e != nil {
		return "", types.ErrCareerMemoryInvalid
	}
	return v, nil
}
func memoryPage(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerMemoryInvalid
	}
	return nil
}
func memoryCAS(ctx context.Context, id string, revision int64) error {
	if e := compositionIdentity(ctx, id); e != nil {
		return e
	}
	if revision < 1 {
		return types.ErrCareerMemoryInvalid
	}
	return nil
}
func (s *careerMemoryService) Get(ctx context.Context, id string, revision int64) (*types.CareerMemoryView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	if revision < 0 || revision > types.CareerMemoryMaxRevisions {
		return nil, types.ErrCareerMemoryInvalid
	}
	return s.repo.Get(ctx, id, revision)
}
func (s *careerMemoryService) List(ctx context.Context, limit, offset int) ([]types.CareerMemorySummary, int64, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, 0, e
	}
	if e := memoryPage(limit, offset); e != nil {
		return nil, 0, e
	}
	return s.repo.List(ctx, limit, offset)
}
func (s *careerMemoryService) Revisions(ctx context.Context, id string, limit, offset int) ([]types.CareerMemoryRevisionSummary, int64, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := memoryPage(limit, offset); e != nil {
		return nil, 0, e
	}
	return s.repo.Revisions(ctx, id, limit, offset)
}
func (s *careerMemoryService) Create(ctx context.Context, in types.CareerMemoryCreateWrite) (*types.CareerMemoryView, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, e
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, types.CareerMemoryCreate{CareerMemoryContent: in.CareerMemoryContent, SourceRefs: in.SourceRefs, RequestKey: key, Now: s.now()})
}
func (s *careerMemoryService) Edit(ctx context.Context, id string, in types.CareerMemoryEditWrite) (*types.CareerMemoryView, error) {
	if e := memoryCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Edit(ctx, id, types.CareerMemoryEdit{CareerMemoryContent: in.CareerMemoryContent, ExpectedRevision: in.ExpectedRevision, RequestKey: key, Now: s.now()})
}
func (s *careerMemoryService) Confirm(ctx context.Context, id string, in types.CareerMemoryConfirmWrite) (*types.CareerMemoryView, error) {
	if e := memoryCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	if !in.ExplicitConfirm {
		return nil, types.ErrCareerMemoryInvalid
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	var policy *types.CareerMemoryUsagePolicy
	if in.UsagePolicy != nil {
		value := *in.UsagePolicy
		value.Purposes = append([]string(nil), value.Purposes...)
		value.UseUntil = value.UseUntil.UTC().Truncate(time.Microsecond)
		if e := careermemory.ValidateUsagePolicy(&value); e != nil {
			return nil, e
		}
		policy = &value
	}
	return s.repo.Confirm(ctx, id, types.CareerMemoryConfirm{ExpectedRevision: in.ExpectedRevision, ExplicitConfirm: in.ExplicitConfirm, UsagePolicy: policy, RequestKey: key, Now: s.now()})
}
func (s *careerMemoryService) remove(ctx context.Context, id string, in types.CareerMemoryDeleteWrite, reject bool) (*types.CareerMemoryDeletionResult, error) {
	if e := memoryCAS(ctx, id, in.ExpectedRevision); e != nil {
		return nil, e
	}
	key, e := memoryKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	command := types.CareerMemoryDelete{ExpectedRevision: in.ExpectedRevision, RequestKey: key, Now: s.now()}
	if reject {
		return s.repo.Reject(ctx, id, command)
	}
	return s.repo.Delete(ctx, id, command)
}
func (s *careerMemoryService) Reject(ctx context.Context, id string, in types.CareerMemoryDeleteWrite) (*types.CareerMemoryDeletionResult, error) {
	return s.remove(ctx, id, in, true)
}
func (s *careerMemoryService) Delete(ctx context.Context, id string, in types.CareerMemoryDeleteWrite) (*types.CareerMemoryDeletionResult, error) {
	return s.remove(ctx, id, in, false)
}
