package careercompositionmodel

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"testing"
	"time"
)

type modelDouble struct {
	interfaces.ModelService
	model       *types.Model
	client      chat.Chat
	gets, chats int
	err         error
}

func (m *modelDouble) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	m.gets++
	return m.model, m.err
}
func (m *modelDouble) GetChatModel(ctx context.Context, id string) (chat.Chat, error) {
	m.chats++
	return m.client, m.err
}

type baseChat = chat.Chat
type chatDouble struct {
	baseChat
	calls int
	fn    func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
}

func (c *chatDouble) Chat(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls++
	return c.fn(ctx, m, o)
}
func fixture(t *testing.T) (context.Context, *careercompose.Prepared, *modelDouble, *chatDouble, Permit) {
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	mk := func(kind string) *types.CareerStructure {
		return &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: types.CareerStructureBasis{DocumentKind: kind, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}
	}
	r, j := mk(types.CareerResume), mk(types.CareerJob)
	r.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "statement", Value: "甲公司2024年，仅协助，未独立负责", Status: "confirmed", Origin: "manual"}}
	j.Claims = []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "jd_requirement", Field: "statement", Value: "Go经验", Status: "confirmed", Origin: "manual"}}
	_, err := careercompose.Prepare(r, j)
	require.ErrorIs(t, err, careercompose.ErrNoEligible)
	blockID := uuid.NewString()
	review := careercompose.BoundaryReview{ResumeID: r.ID, ResumeRevision: r.Revision, ResumeBasis: r.Basis, JobID: j.ID, JobRevision: j.Revision, JobBasis: j.Basis, Blocks: []careercompose.ConfirmedBlock{{ID: blockID, GroupIDs: []string{r.Claims[0].GroupID}, Confirmed: true, Movable: true}}}
	// Synthetic fixture explicitly models a reviewed complete block; production must persist a real human review.
	p, err := careercompose.PrepareWithBlocks(r, j, review)
	require.NoError(t, err)
	data, _ := json.Marshal(map[string]any{"group_order": []string{blockID}, "requirement_links": []any{}})
	c := &chatDouble{fn: func(ctx context.Context, m []chat.Message, o *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(ctx))
		require.Len(t, m, 2)
		require.Contains(t, m[1].Content, "未独立负责")
		require.Empty(t, o.Tools)
		require.Empty(t, m[1].Images)
		require.NotEmpty(t, o.Format)
		return &types.ChatResponse{Content: string(data), FinishReason: "stop"}, nil
	}}
	model := &types.Model{ID: "configured", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai"}}
	svc := &modelDouble{model: model, client: c}
	scope, err := types.CareerScopeFromContext(ctx)
	require.NoError(t, err)
	return ctx, p, svc, c, TrustedPermit(scope, model, p, true)
}
func configured(s interfaces.ModelService) *Generator {
	g := New(s, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	if d, ok := s.(*modelDouble); ok {
		g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) {
			return d.client, d.err
		}
	}
	return g
}
func TestGenerateValidatesAndCallsExactlyOnce(t *testing.T) {
	ctx, p, s, c, permit := fixture(t)
	proposal, err := configured(s).Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.Len(t, proposal.Suggestions, 1)
	require.Equal(t, 1, c.calls)
	require.Equal(t, 1, s.gets)
	require.Zero(t, s.chats)
}
func TestAuthorizationAndUnavailableNeverSend(t *testing.T) {
	for _, kind := range []string{"disabled", "permit", "scope", "inactive", "tenant", "type", "local", "unsupported", "missing", "changed"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, s, c, permit := fixture(t)
			g := configured(s)
			switch kind {
			case "disabled":
				g = New(s, Config{})
			case "permit":
				permit = Permit{}
			case "scope":
				ctx = context.Background()
			case "inactive":
				s.model.Status = types.ModelStatusDownloading
			case "tenant":
				s.model.TenantID = 12
			case "type":
				s.model.Type = types.ModelTypeEmbedding
			case "local":
				s.model.Source = types.ModelSourceLocal
			case "unsupported":
				s.model.Parameters.Spec = &types.ModelSpecOverride{API: "ollama"}
			case "missing":
				s.model = nil
			case "changed":
				s.model.Name = "changed"
			}
			proposal, err := g.Generate(ctx, "configured", p, permit)
			require.Error(t, err)
			require.Nil(t, proposal)
			require.Zero(t, c.calls)
		})
	}
}
func TestModelOutputAndErrorsAreSafe(t *testing.T) {
	for _, kind := range []string{"badjson", "duplicate", "truncated", "emptyfinish", "tool", "provider", "timeout", "cancel"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, s, c, permit := fixture(t)
			g := configured(s)
			g.timeout = 5 * time.Millisecond
			c.fn = func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
				switch kind {
				case "provider":
					return nil, errors.New("SECRET_PROVIDER_BODY")
				case "timeout":
					<-ctx.Done()
					return nil, ctx.Err()
				case "badjson":
					return &types.ChatResponse{Content: "SECRET_INVALID_JSON", FinishReason: "stop"}, nil
				case "duplicate":
					return &types.ChatResponse{Content: `{"group_order":[],"group_order":[],"requirement_links":[]}`, FinishReason: "stop"}, nil
				case "truncated":
					return &types.ChatResponse{Content: "{}", FinishReason: "length"}, nil
				case "tool":
					return &types.ChatResponse{Content: "{}", FinishReason: "stop", ToolCalls: []types.LLMToolCall{{}}}, nil
				}
				return &types.ChatResponse{Content: "{}"}, nil
			}
			if kind == "cancel" {
				var cancel context.CancelFunc
				ctx, cancel = context.WithCancel(ctx)
				cancel()
			}
			proposal, err := g.Generate(ctx, "configured", p, permit)
			require.Error(t, err)
			require.Nil(t, proposal)
			require.NotContains(t, err.Error(), "SECRET")
			if kind == "timeout" {
				require.ErrorIs(t, err, Timeout)
			}
			if kind == "cancel" {
				require.ErrorIs(t, err, Canceled)
				require.Zero(t, c.calls)
			}
		})
	}
}

func TestPermitCannotBeJSONForgedOrReusedForDifferentPrepared(t *testing.T) {
	ctx, p, s, c, permit := fixture(t)
	var forged Permit
	require.NoError(t, json.Unmarshal([]byte(`{"allowed":true,"scope":{"TenantID":11,"SubjectID":"alice"}}`), &forged))
	_, err := configured(s).Generate(ctx, "configured", p, forged)
	require.ErrorIs(t, err, Forbidden)
	_, other, _, _, _ := fixture(t)
	_, err = configured(s).Generate(ctx, "configured", other, permit)
	require.ErrorIs(t, err, Forbidden)
	require.Zero(t, c.calls)
	require.Zero(t, s.gets)
}

func TestPermitIsSingleSendAndExpires(t *testing.T) {
	ctx, p, s, c, permit := fixture(t)
	_, err := configured(s).Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	_, err = configured(s).Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, err, Forbidden)
	require.Equal(t, 1, c.calls)
	ctx, p, s, c, permit = fixture(t)
	permit.issuedAt = time.Now().Add(-6 * time.Minute)
	_, err = configured(s).Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, err, Forbidden)
	require.Zero(t, c.calls)
	require.Zero(t, s.gets)
}

func TestSnapshotFactoryCannotRereadOrInheritCloudCredentials(t *testing.T) {
	ctx, p, s, c, _ := fixture(t)
	s.model.Parameters.ExtraConfig = map[string]string{"routing": "approved"}
	scope, _ := types.CareerScopeFromContext(ctx)
	permit := TrustedPermit(scope, s.model, p, true)
	g := configured(s)
	g.factory = func(frozen *careermodelsnapshot.Snapshot, gotScope types.CareerScope, gotID string) (chat.Chat, error) {
		// Simulate the repository row being changed during client construction.
		s.model.Parameters.ExtraConfig["routing"] = "other"
		s.model.Name = "other-model"
		digest, err := frozen.Digest()
		require.NoError(t, err)
		require.Equal(t, permit.modelDigest, digest)
		require.True(t, frozen.ValidFor(gotScope, gotID))
		return c, nil
	}
	_, err := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, err)
	require.Equal(t, 1, s.gets)
	require.Zero(t, s.chats)
	ctx, p, s, c, _ = fixture(t)
	s.model.Parameters.Provider = "weknoracloud"
	permit = TrustedPermit(scope, s.model, p, true)
	_, err = configured(s).Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, err, Unavailable)
	require.Zero(t, c.calls)
	require.Zero(t, s.chats)
}

func TestPersistedConsentDigestCannotBeReplacedByPermitConstruction(t *testing.T) {
	ctx, p, svc, client, original := fixture(t)
	scope, _ := types.CareerScopeFromContext(ctx)
	// Simulate a row/catalog configuration change after worker compared the
	// stored digest, but before it constructs the permit. Never adopt the change.
	svc.model.Parameters.CustomHeaders = map[string]string{"X-Route": "changed"}
	permit := TrustedPermitForDigest(scope, svc.model, p, true, original.modelDigest)
	require.Equal(t, original.modelDigest, permit.modelDigest)
	_, err := configured(svc).Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, err, Unavailable)
	require.Zero(t, client.calls)
	require.False(t, TrustedPermitForDigest(scope, svc.model, p, true, "not-a-digest").allowed)
	require.False(t, TrustedPermitForDigest(scope, svc.model, p, false, original.modelDigest).allowed)
}
