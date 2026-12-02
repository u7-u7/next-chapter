package service

import (
	"context"
	"encoding/json"
	"errors"
	model "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type rgServiceRepo struct {
	interfaces.CareerRoadmapGenerationRepository
	row                             *types.CareerRoadmapGenerationRecord
	authorized, confirms, completed int
	authErr                         error
	fresh                           bool
	completionCode                  string
	issued                          []types.CareerRoadmapGenerationIssue
}

func (r *rgServiceRepo) Authorize(context.Context) error { r.authorized++; return r.authErr }
func (r *rgServiceRepo) IssueIntent(_ context.Context, in types.CareerRoadmapGenerationIssue) (*types.CareerRoadmapGenerationRecord, error) {
	r.issued = append(r.issued, in)
	r.row.Input.AdjustmentTaskIDs = in.AdjustmentTaskIDs
	return r.row, nil
}
func (r *rgServiceRepo) Get(context.Context, string, time.Time) (*types.CareerRoadmapGenerationRecord, error) {
	return r.row, nil
}
func (r *rgServiceRepo) Confirm(_ context.Context, in types.CareerRoadmapGenerationConfirm) (*types.CareerRoadmapGenerationRecord, bool, error) {
	r.confirms++
	if r.row.ConsumedAt != nil {
		return r.row, false, nil
	}
	r.row.ConsumedAt = &in.Now
	deadline := in.Now.Add(in.Timeout)
	r.row.DeadlineAt = &deadline
	r.row.Status = "running"
	return r.row, r.fresh, nil
}
func (r *rgServiceRepo) Complete(_ context.Context, _ string, p *types.CareerRoadmapPlanContent, code string, _ time.Time) (*types.CareerRoadmapGenerationRecord, error) {
	r.completed++
	r.completionCode = code
	r.row.Status = "unknown"
	r.row.DeliveryUnknown = true
	return r.row, nil
}
func rgServiceFixture() (*careerRoadmapGenerationService, *rgServiceRepo, context.Context) {
	_, ctx, _ := compositionFixture()
	r := &rgServiceRepo{fresh: true, row: &types.CareerRoadmapGenerationRecord{ID: uuid.NewString(), RoadmapID: uuid.NewString(), BaseRevision: 1, ModelID: "synthetic", ModelDigest: "digest", Provider: "provider", ModelName: "name", Destination: "destination", Status: "awaiting_consent"}}
	s := NewCareerRoadmapGenerationService(r, nil, model.Config{Enabled: true, AllowedModelIDs: []string{"synthetic"}, Timeout: time.Second}).(*careerRoadmapGenerationService)
	s.selectModel = func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error) {
		return &model.Selection{ModelID: "synthetic", Digest: "digest", Provider: "provider", ModelName: "name", Destination: "destination"}, nil
	}
	return s, r, ctx
}
func TestCareerRoadmapGenerationServiceDisabledAndInvalidConfigAuthorize(t *testing.T) {
	for _, timeout := range []time.Duration{time.Millisecond, 31 * time.Second} {
		s, r, ctx := rgServiceFixture()
		s = NewCareerRoadmapGenerationService(r, nil, model.Config{Enabled: true, AllowedModelIDs: []string{"synthetic"}, Timeout: timeout}).(*careerRoadmapGenerationService)
		out, e := s.Capabilities(ctx)
		require.NoError(t, e)
		require.False(t, out.Available)
		require.Equal(t, "disabled", out.Reason)
		require.Equal(t, 1, r.authorized)
		r.authErr = types.ErrCareerForbidden
		_, e = s.Capabilities(ctx)
		require.ErrorIs(t, e, types.ErrCareerForbidden)
	}
}
func TestCareerRoadmapGenerationServiceConsumeBeforeSendAndNeverReplay(t *testing.T) {
	s, r, ctx := rgServiceFixture()
	s.generate = func(context.Context, string, types.CareerRoadmapGenerationInput, model.Permit) (*model.Result, error) {
		require.Equal(t, 1, r.confirms)
		require.NotNil(t, r.row.ConsumedAt)
		return nil, errors.New("secret provider response must never escape")
	}
	in := types.CareerRoadmapGenerationConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()}
	out, e := s.ConfirmIntent(ctx, r.row.ID, in)
	require.NoError(t, e)
	require.Equal(t, "unknown", out.Status)
	require.Equal(t, "model_failed", r.completionCode)
	require.Equal(t, 1, r.completed)
	s.generate = func(context.Context, string, types.CareerRoadmapGenerationInput, model.Permit) (*model.Result, error) {
		t.Fatal("replayed model send")
		return nil, nil
	}
	s.selectModel = func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error) {
		t.Fatal("replay must not need model lookup")
		return nil, nil
	}
	_, e = s.ConfirmIntent(ctx, r.row.ID, in)
	require.NoError(t, e)
	require.Equal(t, 2, r.confirms)
	require.Equal(t, 1, r.completed)
}
func TestCareerRoadmapGenerationServiceRejectsUnapprovedOrChangedDestination(t *testing.T) {
	s, r, ctx := rgServiceFixture()
	in := types.CareerRoadmapGenerationConfirmWrite{IdempotencyKey: uuid.NewString()}
	_, e := s.ConfirmIntent(ctx, r.row.ID, in)
	require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
	require.Zero(t, r.confirms)
	in.ApproveConfirmed = true
	s.selectModel = func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error) {
		return &model.Selection{Digest: "digest", Provider: "provider", ModelName: "name", Destination: "changed"}, nil
	}
	_, e = s.ConfirmIntent(ctx, r.row.ID, in)
	require.ErrorIs(t, e, types.ErrCareerConflict)
	require.Zero(t, r.confirms)
	_, e = s.ConfirmIntent(context.Background(), r.row.ID, in)
	require.Error(t, e)
}
func TestCareerRoadmapGenerationServiceBoundedBeforeConsume(t *testing.T) {
	s, r, ctx := rgServiceFixture()
	for i := 0; i < cap(roadmapGenerationSlots); i++ {
		roadmapGenerationSlots <- struct{}{}
	}
	defer func() {
		for i := 0; i < cap(roadmapGenerationSlots); i++ {
			<-roadmapGenerationSlots
		}
	}()
	_, e := s.ConfirmIntent(ctx, r.row.ID, types.CareerRoadmapGenerationConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, e, types.ErrCareerRoadmapLimit)
	require.Zero(t, r.confirms)
}

func TestCareerRoadmapGenerationServiceRejectsInvalidSelectionBeforeModelLookup(t *testing.T) {
	id := uuid.NewString()
	for _, ids := range [][]string{{}, {id, id}, {uuid.Nil.String()}, {"urn:uuid:" + id}, {"invalid"}, make([]string, types.CareerRoadmapMaxTasks+1)} {
		s, r, ctx := rgServiceFixture()
		s.selectModel = func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error) {
			t.Fatal("invalid scope must not query models")
			return nil, nil
		}
		_, e := s.IssueIntent(ctx, r.row.RoadmapID, types.CareerRoadmapGenerationIntentWrite{ExpectedRevision: 1, ModelID: "synthetic", AdjustmentTaskIDs: ids})
		require.ErrorIs(t, e, types.ErrCareerRoadmapInvalid)
		require.Equal(t, 1, r.authorized)
		require.Empty(t, r.issued)
		r.authErr = types.ErrCareerForbidden
		_, e = s.IssueIntent(ctx, r.row.RoadmapID, types.CareerRoadmapGenerationIntentWrite{ExpectedRevision: 1, ModelID: "synthetic", AdjustmentTaskIDs: ids})
		require.ErrorIs(t, e, types.ErrCareerForbidden, "authorization still precedes selection validation")
	}
}

func TestCareerRoadmapGenerationServicePreservesScopeInViewsAndReplay(t *testing.T) {
	for _, ids := range [][]string{nil, {uuid.NewString(), uuid.NewString()}} {
		s, r, ctx := rgServiceFixture()
		requested := append([]string(nil), ids...)
		selectModel := s.selectModel
		s.selectModel = func(ctx context.Context, models interfaces.ModelService, cfg model.Config, id string) (*model.Selection, error) {
			if requested != nil {
				requested[0] = uuid.NewString()
			}
			return selectModel(ctx, models, cfg, id)
		}
		intent, e := s.IssueIntent(ctx, r.row.RoadmapID, types.CareerRoadmapGenerationIntentWrite{ExpectedRevision: 1, ModelID: "synthetic", AdjustmentTaskIDs: requested})
		require.NoError(t, e)
		require.Len(t, r.issued, 1)
		require.Equal(t, ids, r.issued[0].AdjustmentTaskIDs)
		require.Equal(t, ids, intent.AdjustmentTaskIDs)
		if ids != nil {
			requested[0], intent.AdjustmentTaskIDs[0] = uuid.NewString(), uuid.NewString()
			require.Equal(t, ids, r.row.Input.AdjustmentTaskIDs, "request and view slices cannot change frozen scope")
		}
		now := time.Now()
		r.row.ConsumedAt, r.row.Status, r.row.Proposal = &now, "succeeded", &types.CareerRoadmapPlanContent{}
		s.selectModel = func(context.Context, interfaces.ModelService, model.Config, string) (*model.Selection, error) {
			t.Fatal("old confirmation recovery must not query models")
			return nil, nil
		}
		s.generate = func(context.Context, string, types.CareerRoadmapGenerationInput, model.Permit) (*model.Result, error) {
			t.Fatal("scope recovery must not resend")
			return nil, nil
		}
		recovered, e := s.GetIntent(ctx, r.row.ID)
		require.NoError(t, e)
		run, e := s.GetRun(ctx, r.row.ID)
		require.NoError(t, e)
		output, e := s.Output(ctx, r.row.ID)
		require.NoError(t, e)
		replay, e := s.ConfirmIntent(ctx, r.row.ID, types.CareerRoadmapGenerationConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()})
		require.NoError(t, e)
		for _, viewIDs := range [][]string{recovered.AdjustmentTaskIDs, run.AdjustmentTaskIDs, output.AdjustmentTaskIDs, replay.AdjustmentTaskIDs} {
			require.Equal(t, ids, viewIDs)
			if ids != nil {
				viewIDs[0] = uuid.NewString()
				require.Equal(t, ids, r.row.Input.AdjustmentTaskIDs)
			}
		}
		if ids == nil {
			for _, value := range []any{intent, recovered, run, output, replay} {
				raw, e := json.Marshal(value)
				require.NoError(t, e)
				require.NotContains(t, string(raw), "adjustment_task_ids")
			}
		}
		require.Equal(t, 1, r.confirms)
		require.Zero(t, r.completed)
	}
}
