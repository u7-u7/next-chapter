package service

import (
	"context"
	"encoding/hex"
	"strings"
	"sync/atomic"
	"time"

	"github.com/Tencent/WeKnora/internal/config"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

type CareerRetentionService struct {
	repo    interfaces.CareerRetentionRepository
	enabled bool
}

func NewCareerRetentionService(repo interfaces.CareerRetentionRepository, cfg *config.CareerRetentionConfig) *CareerRetentionService {
	return &CareerRetentionService{repo: repo, enabled: cfg != nil && cfg.Enabled}
}

func retentionSettingsValid(in types.CareerRetentionSettingsWrite) bool {
	return in.ExpectedRevision >= 0 && in.ResumeDays >= 0 && in.ResumeDays <= types.CareerRetentionMaxDays && in.JobDays >= 0 && in.JobDays <= types.CareerRetentionMaxDays
}

func (s *CareerRetentionService) ready(ctx context.Context, ids ...string) error {
	if e := compositionIdentity(ctx, ids...); e != nil {
		return e
	}
	if s == nil || s.repo == nil {
		return types.ErrCareerRetentionUnavailable
	}
	return nil
}

func (s *CareerRetentionService) decorate(page *types.CareerRetentionPage) {
	if page != nil {
		page.MaintenanceAvailable = s.enabled
	}
}

func (s *CareerRetentionService) Get(ctx context.Context) (*types.CareerRetentionPage, error) {
	if e := s.ready(ctx); e != nil {
		return nil, e
	}
	page, e := s.repo.Get(ctx)
	s.decorate(page)
	return page, e
}

func (s *CareerRetentionService) SetDisabled(ctx context.Context, in types.CareerRetentionSettingsWrite) (*types.CareerRetentionPage, error) {
	if e := s.ready(ctx); e != nil {
		return nil, e
	}
	if !retentionSettingsValid(in) {
		return nil, types.ErrCareerRetentionInvalid
	}
	page, e := s.repo.SetDisabled(ctx, in)
	s.decorate(page)
	return page, e
}

func (s *CareerRetentionService) Preview(ctx context.Context, in types.CareerRetentionSettingsWrite) (*types.CareerRetentionPreview, error) {
	if e := s.ready(ctx); e != nil {
		return nil, e
	}
	if !retentionSettingsValid(in) || in.ResumeDays == 0 && in.JobDays == 0 {
		return nil, types.ErrCareerRetentionInvalid
	}
	return s.repo.Preview(ctx, in)
}

func (s *CareerRetentionService) GetPreview(ctx context.Context, id string) (*types.CareerRetentionPreview, error) {
	if e := s.ready(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.GetPreview(ctx, id)
}

func (s *CareerRetentionService) Confirm(ctx context.Context, id string, in types.CareerRetentionConfirmWrite) (*types.CareerRetentionConfirmation, error) {
	if e := s.ready(ctx, id); e != nil {
		return nil, e
	}
	digest, e := hex.DecodeString(in.ExpectedDigest)
	if !in.ExplicitAutomaticCascadeConsent || e != nil || len(digest) != 32 || strings.ToLower(in.ExpectedDigest) != in.ExpectedDigest {
		return nil, types.ErrCareerRetentionInvalid
	}
	key, e := interviewPublicKey(in.IdempotencyKey)
	if e != nil {
		return nil, types.ErrCareerRetentionInvalid
	}
	// The repository can restore an already-consumed receipt while deployment
	// scheduling is off, but must not create a new active policy in that state.
	result, e := s.repo.Confirm(ctx, id, types.CareerRetentionConfirm{ExpectedDigest: in.ExpectedDigest, RequestKey: key, ExplicitAutomaticCascadeConsent: true, ActivationAllowed: s.enabled})
	if result != nil {
		s.decorate(&result.Page)
	}
	return result, e
}

type CareerRetentionMaintenance struct {
	repo    interfaces.CareerRetentionRepository
	enabled bool
	running atomic.Bool
}

func NewCareerRetentionMaintenance(repo interfaces.CareerRetentionRepository, cfg *config.CareerRetentionConfig) *CareerRetentionMaintenance {
	return &CareerRetentionMaintenance{repo: repo, enabled: cfg != nil && cfg.Enabled}
}
func (w *CareerRetentionMaintenance) Configured() bool { return w != nil && w.repo != nil }

func (w *CareerRetentionMaintenance) pass(ctx context.Context) (worked bool, err error) {
	defer func() {
		if recover() != nil {
			worked = false
			err = types.ErrCareerRetentionUnavailable
		}
	}()
	if err = w.repo.PurgeExpiredPreviews(ctx); err != nil {
		return false, err
	}
	if w.enabled && ctx.Err() == nil {
		return w.repo.Sweep(ctx)
	}
	return false, nil
}

func (w *CareerRetentionMaintenance) Run(ctx context.Context) error {
	if !generationWorkerContext(ctx) {
		return types.ErrCareerForbidden
	}
	if !w.Configured() {
		return types.ErrCareerRetentionUnavailable
	}
	if !w.running.CompareAndSwap(false, true) {
		return types.ErrCareerConflict
	}
	defer w.running.Store(false)
	for {
		wait := 10 * time.Second
		worked, e := w.pass(ctx)
		if e != nil {
			wait = 20 * time.Second
		} else if worked {
			wait = time.Second
		}
		timer := time.NewTimer(wait)
		select {
		case <-ctx.Done():
			timer.Stop()
			return ctx.Err()
		case <-timer.C:
		}
	}
}
