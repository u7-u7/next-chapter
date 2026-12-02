package router

import (
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/repository"
	"github.com/Tencent/WeKnora/internal/application/service"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/hibiken/asynq"
	"github.com/stretchr/testify/require"
	"gorm.io/gorm"
	"io"
	"net/http"
	"testing"
	"time"
)

type generationIntegrationModels struct {
	interfaces.ModelService
	model *types.Model
}

func (m generationIntegrationModels) GetModelByID(context.Context, string) (*types.Model, error) {
	return m.model, nil
}

type generationIntegrationTransport func(*http.Request) (*http.Response, error)

func (f generationIntegrationTransport) RoundTrip(r *http.Request) (*http.Response, error) {
	return f(r)
}

// Real PG and real native protocol adapter, with synthetic trusted consent and an
// in-memory provider transport. This does not exercise a public consent endpoint,
// real Redis, a live vendor, model quality, or a browser session.
func exerciseCompositionGeneration(t *testing.T, db *gorm.DB, alice, bob context.Context, resume, job types.CareerStructure) string {
	t.Helper()
	composition := service.NewCareerCompositionService(repository.NewCareerCompositionRepository(db))
	base, e := composition.Create(alice, types.CareerCompositionCreateWrite{ResumeStructureID: resume.ID, ResumeRevision: resume.Revision, JobStructureID: job.ID, JobRevision: job.Revision, IdempotencyKey: uuid.NewString()})
	require.NoError(t, e)
	ids := []string{}
	for _, g := range base.Groups {
		ids = append(ids, g.ID)
	}
	block := types.CareerCompositionBlock{ID: uuid.NewString(), GroupIDs: ids, Confirmed: true, Movable: true}
	reviewed, e := composition.Review(alice, base.ID, types.CareerCompositionReviewWrite{ExpectedRevision: 1, Blocks: []types.CareerCompositionBlock{block}})
	require.NoError(t, e)
	b := reviewed.BoundaryReview
	p, e := careercompose.PrepareWithBlocks(&resume, &job, careercompose.BoundaryReview{ResumeID: b.ResumeID, ResumeRevision: b.ResumeRevision, ResumeBasis: b.ResumeBasis, JobID: b.JobID, JobRevision: b.JobRevision, JobBasis: b.JobBasis, Blocks: []careercompose.ConfirmedBlock{{ID: block.ID, GroupIDs: ids, Confirmed: true, Movable: true}}})
	require.NoError(t, e)
	digest := func(v any) string {
		raw, e := json.Marshal(v)
		require.NoError(t, e)
		sum := sha256.Sum256(raw)
		return hex.EncodeToString(sum[:])
	}
	model := &types.Model{ID: "synthetic-integration-model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1"}}
	repo := repository.NewCareerGenerationRepository(db)
	modelDigest, e := careercompositionmodel.SnapshotDigest(model)
	require.NoError(t, e)
	run, e := repo.Create(alice, types.CareerGenerationCreate{CompositionID: base.ID, BoundaryRevision: reviewed.Revision, ModelID: model.ID, ModelDigest: modelDigest, PayloadDigest: digest(p.ModelInput()), ConsentDigest: digest("synthetic-fixture-consent-" + uuid.NewString()), RequestKey: digest(uuid.NewString()), Now: time.Now().UTC()})
	require.NoError(t, e)
	proposal, e := json.Marshal(map[string]any{"group_order": []string{block.ID}, "requirement_links": []any{}})
	require.NoError(t, e)
	old := api.HTTPClient
	defer func() { api.HTTPClient = old }()
	t.Setenv("SSRF_WHITELIST", "127.0.0.1")
	calls := 0
	api.HTTPClient = &http.Client{Transport: generationIntegrationTransport(func(request *http.Request) (*http.Response, error) {
		calls++
		require.True(t, api.IsPrivateModelCall(request.Context()))
		raw, e := io.ReadAll(request.Body)
		require.NoError(t, e)
		require.Contains(t, string(raw), block.ID)
		out, e := json.Marshal(map[string]any{"choices": []any{map[string]any{"message": map[string]any{"role": "assistant", "content": string(proposal)}, "finish_reason": "stop"}}})
		require.NoError(t, e)
		return &http.Response{StatusCode: 200, Header: http.Header{}, Body: io.NopCloser(bytes.NewReader(out)), Request: request}, nil
	})}
	worker := service.NewCareerGenerationWorker(repo, generationIntegrationModels{model: model}, nil, careercompositionmodel.Config{Enabled: true, AllowedModelIDs: []string{model.ID}})
	payload, _ := json.Marshal(map[string]string{"run_id": run.ID})
	task := asynq.NewTask(types.TypeCareerGeneration, payload)
	require.NoError(t, worker.Handle(context.Background(), task))
	saved, e := repo.Get(alice, run.ID)
	require.NoError(t, e)
	require.Equal(t, types.CareerGenerationSucceeded, saved.Status)
	require.True(t, saved.DeliveryMayHaveOccurred)
	require.True(t, saved.HasProposal)
	stored, e := repo.Proposal(alice, run.ID)
	require.NoError(t, e)
	_, e = p.Parse(stored.CanonicalJSON)
	require.NoError(t, e)
	_, e = repo.Proposal(bob, run.ID)
	require.ErrorIs(t, e, types.ErrCareerNotFound)
	require.NoError(t, worker.Handle(context.Background(), task))
	require.Equal(t, 1, calls)
	t.Log("real private PG run -> one consumed send -> native controlled protocol -> strict persisted proposal; duplicate queue did not resend")
	return run.ID
}

// Existing three-layer integration uses an owner key rather than a tenant key.
func integrationPrivateCredentials(t *testing.T, db *gorm.DB, ctx context.Context, model *types.Model) *service.CareerPrivateModels {
	t.Helper()
	t.Setenv("SYSTEM_AES_KEY", "0123456789abcdef0123456789abcdef")
	repo := repository.NewCareerCredentialRepository(db)
	current, e := repo.Resolve(ctx, model.ID)
	require.NoError(t, e)
	if current.Revision == 0 {
		_, e = repo.Put(ctx, model.ID, types.CareerCredentialWrite{Mode: "personal", APIKey: "SYNTHETIC-PRIVATE-INTEGRATION-KEY"})
		require.NoError(t, e)
	} else {
		// One parser fixture exercises several independent sources with this
		// synthetic model. Reuse its key without rotating earlier consent runs.
		require.Equal(t, "personal", current.Mode)
		require.Equal(t, "SYNTHETIC-PRIVATE-INTEGRATION-KEY", current.APIKey)
	}
	return service.NewCareerPrivateModels(generationIntegrationModels{model: model}, repo)
}
