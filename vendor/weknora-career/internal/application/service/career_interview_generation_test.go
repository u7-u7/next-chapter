package service

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"gorm.io/driver/sqlite"
	"gorm.io/gorm"
	"strings"
	"testing"
	"time"
)

type interviewGenRunsDouble struct {
	interfaces.CareerInterviewGenerationRepository
	intent    *types.CareerInterviewIntentView
	issued    types.CareerInterviewIntentIssue
	confirmed types.CareerInterviewIntentConfirm
	calls     int
}

func (r *interviewGenRunsDouble) IssueIntent(_ context.Context, in types.CareerInterviewIntentIssue) (*types.CareerInterviewIntentView, error) {
	r.calls++
	r.issued = in
	return r.intent, nil
}
func (r *interviewGenRunsDouble) GetIntent(context.Context, string) (*types.CareerInterviewIntentView, error) {
	r.calls++
	return r.intent, nil
}
func (r *interviewGenRunsDouble) ConfirmIntent(_ context.Context, in types.CareerInterviewIntentConfirm) (*types.CareerInterviewRunRecord, error) {
	r.calls++
	r.confirmed = in
	return &types.CareerInterviewRunRecord{ID: uuid.NewString(), Status: "queued"}, nil
}
func (r *interviewGenRunsDouble) GetRun(context.Context, string) (*types.CareerInterviewRunRecord, error) {
	r.calls++
	return &types.CareerInterviewRunRecord{Status: "unknown"}, nil
}
func (r *interviewGenRunsDouble) ListRuns(context.Context, string, int, int) ([]types.CareerInterviewRunRecord, int64, error) {
	r.calls++
	return []types.CareerInterviewRunRecord{}, 0, nil
}
func (r *interviewGenRunsDouble) Output(context.Context, string) (*types.CareerInterviewGenerationOutput, error) {
	r.calls++
	return &types.CareerInterviewGenerationOutput{}, nil
}
func (r *interviewGenRunsDouble) CancelRun(context.Context, string, time.Time) (*types.CareerInterviewRunRecord, error) {
	r.calls++
	return &types.CareerInterviewRunRecord{Status: "cancelled", DeliveryMayHaveOccurred: true}, nil
}

type interviewGenSessionsDouble struct {
	interfaces.CareerInterviewRepository
	view *types.CareerInterviewView
	err  error
}

func (r *interviewGenSessionsDouble) Get(context.Context, string) (*types.CareerInterviewView, error) {
	return r.view, r.err
}

type interviewGenMembersDouble struct {
	interfaces.CareerRepository
	calls int
	err   error
}

func (r *interviewGenMembersDouble) GetProfile(context.Context) (*types.CareerProfile, error) {
	r.calls++
	return nil, r.err
}

type interviewGenModelsDouble struct{ interfaces.ModelService }

func interviewGenServiceFixture() (*careerInterviewGenerationService, *interviewGenRunsDouble, *interviewGenSessionsDouble, *interviewGenMembersDouble, context.Context) {
	_, ctx, _ := compositionFixture()
	sessionID := uuid.NewString()
	runs := &interviewGenRunsDouble{intent: &types.CareerInterviewIntentView{ID: uuid.NewString(), SessionID: sessionID, ModelID: "allowed-model", ModelInput: types.CareerInterviewInput{Mode: "tech", Operation: "question"}}}
	sessions := &interviewGenSessionsDouble{view: &types.CareerInterviewView{Session: types.CareerInterviewSession{ID: sessionID, Mode: "tech", Revision: 1}}}
	members := &interviewGenMembersDouble{}
	s := NewCareerInterviewGenerationServiceWithReadiness(runs, sessions, members, &interviewGenModelsDouble{}, careerinterviewmodel.Config{Enabled: true, AllowedModelIDs: []string{"allowed-model"}}, func() bool { return true }).(*careerInterviewGenerationService)
	s.selectModel = func(_ context.Context, _ interfaces.ModelService, _ careerinterviewmodel.Config, id string) (*careerinterviewmodel.Selection, error) {
		return &careerinterviewmodel.Selection{ModelID: id, Digest: strings.Repeat("a", 64), Provider: "synthetic", ModelName: "fixture", Destination: "https://example.invalid"}, nil
	}
	return s, runs, sessions, members, ctx
}
func TestCareerInterviewGenerationServiceTrustedDisclosureAndExplicitConfirm(t *testing.T) {
	s, runs, sessions, _, ctx := interviewGenServiceFixture()
	id := sessions.view.Session.ID
	_, err := s.Issue(ctx, id, types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: "allowed-model"})
	require.NoError(t, err)
	require.Equal(t, strings.Repeat("a", 64), runs.issued.ModelDigest)
	digest, err := careerinterviewmodel.PromptDigest("tech", "question")
	require.NoError(t, err)
	require.Equal(t, digest, runs.issued.ProtocolDigest)
	require.Equal(t, "https://example.invalid", runs.issued.Destination)
	key := uuid.NewString()
	_, err = s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: key})
	require.NoError(t, err)
	require.Len(t, runs.confirmed.RequestKey, 64)
	require.NotEqual(t, key, runs.confirmed.RequestKey)
	require.Equal(t, digest, runs.confirmed.CurrentProtocolDigest)
	require.True(t, runs.confirmed.Approved)
	// No Generate/Permit/AppendQuestion/Claim method is injected into the HTTP
	// orchestration. Embedded worker/write methods would panic if called.
}
func TestCareerInterviewGenerationServiceIdentityStrictKeyAndDefaultDisabled(t *testing.T) {
	s, runs, sessions, _, ctx := interviewGenServiceFixture()
	in := types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: "allowed-model"}
	for _, c := range []context.Context{context.Background(), types.WithTenantAPIKeyScope(ctx, types.TenantAPIKeyScope{FullAccess: true})} {
		_, err := s.Issue(c, sessions.view.Session.ID, in)
		require.Error(t, err)
	}
	for _, id := range []string{"bad", uuid.Nil.String(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"} {
		_, err := s.GetRun(ctx, id)
		require.Error(t, err)
	}
	for _, key := range []string{"bad", uuid.Nil.String(), "AAAAAAAA-AAAA-4AAA-8AAA-AAAAAAAAAAAA"} {
		_, err := s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: key})
		require.Error(t, err)
	}
	_, err := s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, err, types.ErrCareerInterviewInvalid)
	require.Zero(t, runs.calls)
	s.config.Enabled = false
	s.selectModel = func(context.Context, interfaces.ModelService, careerinterviewmodel.Config, string) (*careerinterviewmodel.Selection, error) {
		t.Fatal("disabled must not select model")
		return nil, nil
	}
	_, err = s.Issue(ctx, sessions.view.Session.ID, in)
	require.ErrorIs(t, err, careerinterviewmodel.Unavailable)
	_, err = s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, err, careerinterviewmodel.Unavailable)
}
func TestCareerInterviewGenerationConsumedRecoveryAndReadsRemainAvailableWhenDisabled(t *testing.T) {
	s, runs, sessions, _, ctx := interviewGenServiceFixture()
	s.config.Enabled = false
	runs.intent.Consumed = true
	s.selectModel = func(context.Context, interfaces.ModelService, careerinterviewmodel.Config, string) (*careerinterviewmodel.Selection, error) {
		t.Fatal("recovery/read must not select or send")
		return nil, nil
	}
	key := uuid.NewString()
	_, err := s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: key})
	require.NoError(t, err)
	require.Empty(t, runs.confirmed.CurrentModelDigest)
	require.Empty(t, runs.confirmed.CurrentProtocolDigest)
	_, err = s.GetIntent(ctx, runs.intent.ID)
	require.NoError(t, err)
	_, err = s.GetRun(ctx, uuid.NewString())
	require.NoError(t, err)
	_, _, err = s.ListRuns(ctx, sessions.view.Session.ID, 20, 0)
	require.NoError(t, err)
	_, err = s.Output(ctx, uuid.NewString())
	require.NoError(t, err)
	run, err := s.Cancel(ctx, uuid.NewString())
	require.NoError(t, err)
	require.True(t, run.DeliveryMayHaveOccurred)
}
func TestCareerInterviewGenerationCapabilitiesPrivateMembershipAndSafeAllowlist(t *testing.T) {
	s, _, _, members, ctx := interviewGenServiceFixture()
	s.config.AllowedModelIDs = []string{"allowed-model", "denied-model", "allowed-model"}
	s.selectModel = func(_ context.Context, _ interfaces.ModelService, _ careerinterviewmodel.Config, id string) (*careerinterviewmodel.Selection, error) {
		if id == "denied-model" {
			return nil, careerinterviewmodel.Unavailable
		}
		return &careerinterviewmodel.Selection{ModelID: id, Digest: "never-public", Provider: "synthetic", ModelName: "fixture", Destination: "https://example.invalid"}, nil
	}
	caps, err := s.Capabilities(ctx)
	require.NoError(t, err)
	require.True(t, caps.Available)
	require.Len(t, caps.Models, 1)
	raw, err := json.Marshal(caps)
	require.NoError(t, err)
	require.NotContains(t, string(raw), "never-public")
	require.Equal(t, 1, members.calls)
	s.config.Enabled = false
	caps, err = s.Capabilities(ctx)
	require.NoError(t, err)
	require.False(t, caps.Available)
	require.Equal(t, "disabled", caps.Reason)
	require.Empty(t, caps.Models)
	require.Equal(t, 2, members.calls)
	members.err = types.ErrCareerForbidden
	_, err = s.Capabilities(ctx)
	require.ErrorIs(t, err, types.ErrCareerForbidden)
}

func TestCareerInterviewGenerationReadinessFailsClosedButKeepsConsumedRecovery(t *testing.T) {
	s, runs, sessions, members, ctx := interviewGenServiceFixture()
	s = NewCareerInterviewGenerationService(runs, sessions, members, &interviewGenModelsDouble{}, s.config).(*careerInterviewGenerationService)
	s.selectModel = func(context.Context, interfaces.ModelService, careerinterviewmodel.Config, string) (*careerinterviewmodel.Selection, error) {
		t.Fatal("unready must not select models")
		return nil, nil
	}
	caps, e := s.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, caps.Available)
	require.Equal(t, "dispatcher_unavailable", caps.Reason)
	require.Empty(t, caps.Models)
	_, e = s.Issue(ctx, sessions.view.Session.ID, types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: "allowed-model"})
	require.ErrorIs(t, e, careerinterviewmodel.Unavailable)
	_, e = s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()})
	require.ErrorIs(t, e, careerinterviewmodel.Unavailable)
	runs.intent.Consumed = true
	_, e = s.Confirm(ctx, runs.intent.ID, types.CareerInterviewIntentConfirmWrite{ApproveConfirmed: true, IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	require.Empty(t, runs.confirmed.CurrentModelDigest)
	_, e = s.GetRun(ctx, uuid.NewString())
	require.NoError(t, e)
	s.config.Enabled = false
	caps, e = s.Capabilities(ctx)
	require.NoError(t, e)
	require.Equal(t, "disabled", caps.Reason)
}

func TestCareerInterviewMemoryContextNonPostgresUnavailable(t *testing.T) {
	db, e := gorm.Open(sqlite.Open(":memory:"), &gorm.Config{})
	require.NoError(t, e)
	sqlDB, e := db.DB()
	require.NoError(t, e)
	t.Cleanup(func() { _ = sqlDB.Close() })
	s, _, sessions, _, ctx := interviewGenServiceFixture()
	real := repository.NewCareerInterviewGenerationRepository(db)
	s.runs = real
	s.selectModel = func(context.Context, interfaces.ModelService, careerinterviewmodel.Config, string) (*careerinterviewmodel.Selection, error) {
		t.Fatal("unavailable dialect must not lookup model")
		return nil, nil
	}
	caps, e := s.Capabilities(ctx)
	require.NoError(t, e)
	require.False(t, caps.Available)
	require.Equal(t, "memory_context_unavailable", caps.Reason)
	_, e = s.Issue(ctx, sessions.view.Session.ID, types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: "allowed-model"})
	require.ErrorIs(t, e, types.ErrCareerMemoryContextUnavailable)
	_, e = real.IssueIntent(ctx, types.CareerInterviewIntentIssue{})
	require.ErrorIs(t, e, types.ErrCareerMemoryContextUnavailable)
}

func TestCareerInterviewGenerationServiceRecallReferencesValidatedBeforeRepository(t *testing.T) {
	s, runs, sessions, _, ctx := interviewGenServiceFixture()
	valid := types.CareerInterviewMemorySelection{MemoryID: uuid.NewString(), ExpectedRevision: 2, Recall: &types.CareerInterviewRecallSelection{QueryID: uuid.NewString(), ProjectionID: uuid.NewString()}}
	input := types.CareerInterviewIntentWrite{ExpectedRevision: 1, Operation: "question", ModelID: "allowed-model", SelectedMemories: []types.CareerInterviewMemorySelection{valid}}
	for _, edit := range []func(*types.CareerInterviewRecallSelection){func(v *types.CareerInterviewRecallSelection) { v.QueryID = "bad" }, func(v *types.CareerInterviewRecallSelection) { v.ProjectionID = "" }} {
		proof := *valid.Recall
		edit(&proof)
		input.SelectedMemories[0].Recall = &proof
		_, e := s.Issue(ctx, sessions.view.Session.ID, input)
		require.ErrorIs(t, e, types.ErrCareerInterviewInvalid)
		require.Zero(t, runs.calls)
	}
	input.SelectedMemories[0].Recall = valid.Recall
	_, e := s.Issue(ctx, sessions.view.Session.ID, input)
	require.NoError(t, e)
	require.Equal(t, valid.Recall, runs.issued.SelectedMemories[0].Recall)
}
