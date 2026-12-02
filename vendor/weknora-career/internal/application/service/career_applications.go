package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerApplicationService struct {
	repo interfaces.CareerApplicationRepository
}

func NewCareerApplicationService(r interfaces.CareerApplicationRepository) interfaces.CareerApplicationService {
	return &careerApplicationService{r}
}
func applicationKey(key string) (string, error) {
	u, e := uuid.Parse(key)
	if e != nil || u == uuid.Nil || u.String() != key {
		return "", types.ErrCareerApplicationInvalid
	}
	return careerRequestKey(key)
}
func applicationScope(ctx context.Context, ids ...string) error {
	return compositionIdentity(ctx, ids...)
}
func applicationPaging(limit, offset int) error {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 {
		return types.ErrCareerApplicationInvalid
	}
	return nil
}
func (s *careerApplicationService) List(ctx context.Context, stage string, l, o int) ([]*types.CareerApplication, int64, error) {
	if e := applicationScope(ctx); e != nil {
		return nil, 0, e
	}
	if e := applicationPaging(l, o); e != nil {
		return nil, 0, e
	}
	if stage != "" && !types.ApplicationStageValid(stage) {
		return nil, 0, types.ErrCareerApplicationInvalid
	}
	return s.repo.List(ctx, stage, l, o)
}
func (s *careerApplicationService) Get(ctx context.Context, id string) (*types.CareerApplication, error) {
	if e := applicationScope(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Get(ctx, id)
}
func (s *careerApplicationService) Create(ctx context.Context, f types.CareerApplicationFields, key string) (*types.CareerApplication, error) {
	if e := applicationScope(ctx); e != nil {
		return nil, e
	}
	f, e := types.NormalizeApplicationFields(f)
	if e != nil {
		return nil, e
	}
	hash, e := applicationKey(key)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, f, hash)
}
func (s *careerApplicationService) Update(ctx context.Context, id string, r int64, f types.CareerApplicationFields) (*types.CareerApplication, error) {
	if e := applicationScope(ctx, id); e != nil {
		return nil, e
	}
	if r < 1 {
		return nil, types.ErrCareerApplicationInvalid
	}
	f, e := types.NormalizeApplicationFields(f)
	if e != nil {
		return nil, e
	}
	return s.repo.Update(ctx, id, r, f)
}
func (s *careerApplicationService) Delete(ctx context.Context, id string, r int64) error {
	if e := applicationScope(ctx, id); e != nil {
		return e
	}
	if r < 1 {
		return types.ErrCareerApplicationInvalid
	}
	return s.repo.Delete(ctx, id, r)
}
func (s *careerApplicationService) ListItems(ctx context.Context, id string, l, o int) ([]*types.CareerApplicationItem, int64, error) {
	if e := applicationScope(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := applicationPaging(l, o); e != nil {
		return nil, 0, e
	}
	return s.repo.ListItems(ctx, id, l, o)
}
func (s *careerApplicationService) GetItem(ctx context.Context, id, item string) (*types.CareerApplicationItem, error) {
	if e := applicationScope(ctx, id, item); e != nil {
		return nil, e
	}
	return s.repo.GetItem(ctx, id, item)
}
func (s *careerApplicationService) CreateItem(ctx context.Context, id string, f types.CareerApplicationItemFields, key string) (*types.CareerApplicationItem, error) {
	if e := applicationScope(ctx, id); e != nil {
		return nil, e
	}
	f, e := types.NormalizeApplicationItemFields(f)
	if e != nil {
		return nil, e
	}
	hash, e := applicationKey(key)
	if e != nil {
		return nil, e
	}
	return s.repo.CreateItem(ctx, id, f, hash)
}
func (s *careerApplicationService) UpdateItem(ctx context.Context, id, item string, r int64, f types.CareerApplicationItemFields) (*types.CareerApplicationItem, error) {
	if e := applicationScope(ctx, id, item); e != nil {
		return nil, e
	}
	if r < 1 {
		return nil, types.ErrCareerApplicationInvalid
	}
	f, e := types.NormalizeApplicationItemFields(f)
	if e != nil {
		return nil, e
	}
	return s.repo.UpdateItem(ctx, id, item, r, f)
}
func (s *careerApplicationService) DeleteItem(ctx context.Context, id, item string, r int64) error {
	if e := applicationScope(ctx, id, item); e != nil {
		return e
	}
	if r < 1 {
		return types.ErrCareerApplicationInvalid
	}
	return s.repo.DeleteItem(ctx, id, item, r)
}
func (s *careerApplicationService) History(ctx context.Context, id string, l, o int) ([]*types.CareerApplicationEvent, int64, error) {
	if e := applicationScope(ctx, id); e != nil {
		return nil, 0, e
	}
	if e := applicationPaging(l, o); e != nil {
		return nil, 0, e
	}
	return s.repo.History(ctx, id, l, o)
}
