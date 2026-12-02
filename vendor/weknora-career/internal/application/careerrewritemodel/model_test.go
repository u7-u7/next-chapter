package careerrewritemodel

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"fmt"
	"regexp"
	"strings"
	"sync/atomic"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func sha(s string) string { v := sha256.Sum256([]byte(s)); return hex.EncodeToString(v[:]) }
func prepared(t *testing.T, values ...string) *careerrewrite.Prepared {
	return preparedMode(t, false, false, values...)
}
func preparedMode(t *testing.T, includeReason, deterministic bool, values ...string) *careerrewrite.Prepared {
	t.Helper()
	value := "SYNTHETIC_PRIVATE 我参与3个 Go 服务，未独立负责；联系cv+jobs@example.com。😀é"
	if len(values) > 0 {
		value = values[0]
	}
	basis := types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerResume, SourceSHA256: sha(value), TextSHA256: sha(value), SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	resume := &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: basis, Claims: []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "organization", Value: "用户确认公司", Origin: "manual", Status: "confirmed"}, {ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "experience", Field: "description", Value: value, Origin: "manual", Status: "confirmed"}}}
	job := &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: types.CareerStructureBasis{DocumentKind: types.CareerJob, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Claims: []types.CareerStructureClaim{{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "jd_requirement", Field: "requirement", Value: "Go 服务", Origin: "manual", Status: "confirmed"}}}
	boundary := &types.CareerCompositionBoundaryReview{ResumeID: resume.ID, ResumeRevision: 2, ResumeBasis: resume.Basis, JobID: job.ID, JobRevision: 2, JobBasis: job.Basis, Blocks: []types.CareerCompositionBlock{{ID: uuid.NewString(), GroupIDs: []string{resume.Claims[0].GroupID, resume.Claims[1].GroupID}, Confirmed: true, Movable: false}}}
	source := &types.CareerStructureSource{Basis: basis, Text: value}
	targets := []string{resume.Claims[1].ID}
	if deterministic {
		v := struct {
			Resume, Job *types.CareerStructure
			Boundary    *types.CareerCompositionBoundaryReview
			Source      *types.CareerStructureSource
			Targets     []string
		}{resume, job, boundary, source, targets}
		raw, e := json.Marshal(v)
		require.NoError(t, e)
		ids := map[string]string{}
		normalized := regexp.MustCompile(`[0-9a-f]{8}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{4}-[0-9a-f]{12}`).ReplaceAllStringFunc(string(raw), func(old string) string {
			if ids[old] == "" {
				ids[old] = fmt.Sprintf("00000000-0000-4000-8000-%012d", len(ids)+1)
			}
			return ids[old]
		})
		require.NoError(t, json.Unmarshal([]byte(normalized), &v))
		resume, job, boundary, source, targets = v.Resume, v.Job, v.Boundary, v.Source, v.Targets
	}
	p, e := careerrewrite.Prepare(resume, job, boundary, source, targets, nil, includeReason)
	require.NoError(t, e)
	return p
}
func responseText(t *testing.T, p *careerrewrite.Prepared) string {
	t.Helper()
	in := p.ModelInput()
	target := in.Targets[0]
	var unit types.CareerRewriteSourceUnit
	for _, u := range in.Blocks[0].SourceUnits {
		if u.ClaimID == target.ClaimID && u.Kind == "user_confirmed_text" {
			unit = u
		}
	}
	raw, e := json.Marshal(map[string]any{"edits": []any{map[string]any{"block_id": target.BlockID, "claim_id": target.ClaimID, "proposed_text": target.BeforeText, "evidence_links": []any{map[string]any{"start": 0, "end": len([]rune(target.BeforeText)), "references": []types.CareerRewriteReference{{UnitID: unit.ID, Start: 0, End: len([]rune(unit.Text)), Quote: unit.Text}}}}}}})
	require.NoError(t, e)
	return string(raw)
}

type modelDouble struct {
	interfaces.ModelService
	model *types.Model
}

func (m *modelDouble) GetModelByID(ctx context.Context, _ string) (*types.Model, error) {
	if !api.IsPrivateModelCall(ctx) {
		panic("unmarked model lookup")
	}
	return m.model, nil
}

type baseChat = chat.Chat
type chatDouble struct {
	baseChat
	calls atomic.Int32
	fn    func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error)
}

func (c *chatDouble) Chat(ctx context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
	c.calls.Add(1)
	return c.fn(ctx, messages, opts)
}
func fixture(t *testing.T) (context.Context, *careerrewrite.Prepared, *modelDouble, *chatDouble, *Generator, Permit) {
	t.Helper()
	ctx := types.WithPrincipal(context.WithValue(context.Background(), types.TenantIDContextKey, uint64(11)), types.Principal{Type: types.PrincipalWebUser, ID: "alice"})
	p := prepared(t)
	m := &modelDouble{model: &types.Model{ID: "configured", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "http://127.0.0.1/v1"}}}
	c := &chatDouble{fn: func(call context.Context, messages []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
		require.True(t, api.IsPrivateModelCall(call))
		expected, e := Messages(p)
		require.NoError(t, e)
		for i, m := range expected {
			require.Equal(t, m.Content, messages[i].Content)
			require.Equal(t, m.Role, messages[i].Role)
		}
		require.Nil(t, opts.Format)
		require.Empty(t, opts.Tools)
		require.Equal(t, api.CacheRetentionNone, opts.CacheRetention)
		return &types.ChatResponse{Content: responseText(t, p), FinishReason: "stop"}, nil
	}}
	g := New(m, Config{Enabled: true, AllowedModelIDs: []string{"configured"}})
	g.factory = func(*careermodelsnapshot.Snapshot, types.CareerScope, string) (chat.Chat, error) { return c, nil }
	md, e := SnapshotDigest(m.model)
	require.NoError(t, e)
	pd, e := ProtocolDigest(p)
	require.NoError(t, e)
	scope, e := types.CareerScopeFromContext(ctx)
	require.NoError(t, e)
	permit := TrustedPermitForDigest(scope, m.model, p, true, md, pd)
	require.True(t, permit.valid)
	return ctx, p, m, c, g, permit
}
func TestRewriteNativeSingleSendAndExactMessages(t *testing.T) {
	ctx, p, _, c, g, permit := fixture(t)
	out, e := g.Generate(ctx, "configured", p, permit)
	require.NoError(t, e)
	require.Len(t, out.Suggestions(), 1)
	require.Equal(t, "not_verified", out.Suggestions()[0].SemanticSupport)
	_, e = g.Generate(ctx, "configured", p, permit)
	require.ErrorIs(t, e, Forbidden)
	require.EqualValues(t, 1, c.calls.Load())
	require.True(t, json.Valid(outputSchema))
	messages, e := Messages(p)
	require.NoError(t, e)
	require.Contains(t, messages[0].Content, "multiset of maximal contiguous ASCII digit runs ([0-9]+) and ASCII email literals")
	require.Contains(t, messages[0].Content, "not semantic verification")
	raw, e := json.Marshal(permit)
	require.NoError(t, e)
	require.JSONEq(t, "{}", string(raw))
	raw, e = json.Marshal(out)
	require.NoError(t, e)
	require.JSONEq(t, "{}", string(raw))
}
func TestRewriteNativeDenyBeforeTransport(t *testing.T) {
	for _, kind := range []string{"disabled", "zero", "scope", "expired", "model", "protocol", "timeout", "nil-prepared"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, m, c, g, permit := fixture(t)
			switch kind {
			case "disabled":
				g.config.Enabled = false
			case "zero":
				permit = Permit{}
			case "scope":
				ctx = types.WithPrincipal(ctx, types.Principal{Type: types.PrincipalWebUser, ID: "bob"})
			case "expired":
				permit.issuedAt = time.Now().Add(-6 * time.Minute)
			case "model":
				m.model.Parameters.APIKey = "changed"
			case "protocol":
				permit.protocolDigest = strings.Repeat("0", 64)
			case "timeout":
				g.config.Timeout = 0
				g.config.Enabled = false
			case "nil-prepared":
				p = nil
			}
			_, e := g.Generate(ctx, "configured", p, permit)
			require.Error(t, e)
			require.Zero(t, c.calls.Load())
		})
	}
}
func TestRewriteNativeFailuresAreSafeAndNeverRetried(t *testing.T) {
	for _, kind := range []string{"provider", "panic", "truncated", "tool", "invalid", "cancelled"} {
		t.Run(kind, func(t *testing.T) {
			ctx, p, _, c, g, permit := fixture(t)
			call, cancel := context.WithCancel(ctx)
			defer cancel()
			c.fn = func(ctx context.Context, _ []chat.Message, _ *chat.ChatOptions) (*types.ChatResponse, error) {
				switch kind {
				case "provider":
					return nil, errors.New("SYNTHETIC_PRIVATE provider key/body")
				case "panic":
					panic("SYNTHETIC_PRIVATE provider panic")
				case "truncated":
					return &types.ChatResponse{Content: responseText(t, p), FinishReason: "length"}, nil
				case "tool":
					return &types.ChatResponse{FinishReason: "stop", ToolCalls: []types.LLMToolCall{{ID: "bad"}}}, nil
				case "cancelled":
					cancel()
					return nil, ctx.Err()
				default:
					return &types.ChatResponse{Content: "{}", FinishReason: "stop"}, nil
				}
			}
			_, e := g.Generate(call, "configured", p, permit)
			require.Error(t, e)
			require.NotContains(t, e.Error(), "SYNTHETIC_PRIVATE")
			require.EqualValues(t, 1, c.calls.Load())
			_, e = g.Generate(ctx, "configured", p, permit)
			require.Error(t, e)
			require.EqualValues(t, 1, c.calls.Load())
		})
	}
}

func TestRewriteDisclosureRejectsNativeTokenTransformation(t *testing.T) {
	for _, token := range []string{"[INST]", "[/INST]"} {
		p := prepared(t, "SYNTHETIC_PRIVATE 原样 "+token+" 不能静默改写")
		_, e := Messages(p)
		require.ErrorIs(t, e, InvalidInput)
		_, e = ProtocolDigest(p)
		require.ErrorIs(t, e, InvalidInput)
	}
}
func TestRewriteCopiedPermitConcurrentCallsAdmitOneSend(t *testing.T) {
	ctx, p, _, c, g, permit := fixture(t)
	output := responseText(t, p)
	c.fn = func(context.Context, []chat.Message, *chat.ChatOptions) (*types.ChatResponse, error) {
		return &types.ChatResponse{Content: output, FinishReason: "stop"}, nil
	}
	results := make(chan error, 2)
	for i := 0; i < 2; i++ {
		go func() { _, e := g.Generate(ctx, "configured", p, permit); results <- e }()
	}
	passed, denied := 0, 0
	for i := 0; i < 2; i++ {
		e := <-results
		if e == nil {
			passed++
		} else if errors.Is(e, Forbidden) {
			denied++
		} else {
			t.Errorf("unexpected concurrent error: %v", e)
		}
	}
	require.Equal(t, 1, passed)
	require.Equal(t, 1, denied)
	require.EqualValues(t, 1, c.calls.Load())
}

func TestRewriteLegacyMessagesProtocolGolden(t *testing.T) {
	p := preparedMode(t, false, true)
	messages, e := Messages(p)
	require.NoError(t, e)
	raw, e := json.Marshal(messages)
	require.NoError(t, e)
	protocol, e := ProtocolDigest(p)
	require.NoError(t, e)
	t.Logf("legacy messages=%s protocol=%s", sha(string(raw)), protocol)
	require.Equal(t, "1e9a1515fed9c47ed7fcfaf491b29722175c8290fd217600faa01b31a830a07b", sha(string(raw)))
	require.Equal(t, "fb8aa4257e4a2f44666e94bb342be6ba5888edc118f5e500cb63eb17d1c2455a", protocol)
}

func TestRewriteReasonMessagesAndSinglePermitRemainIndependent(t *testing.T) {
	legacy := preparedMode(t, false, true)
	p := preparedMode(t, true, true)
	oldPayload, e := PayloadDigest(legacy)
	require.NoError(t, e)
	payload, e := PayloadDigest(p)
	require.NoError(t, e)
	require.NotEqual(t, oldPayload, payload)
	oldProtocol, e := ProtocolDigest(legacy)
	require.NoError(t, e)
	protocol, e := ProtocolDigest(p)
	require.NoError(t, e)
	require.NotEqual(t, oldProtocol, protocol)
	messages, e := Messages(p)
	require.NoError(t, e)
	require.Contains(t, messages[0].Content, "user-facing explanation")
	require.Contains(t, messages[1].Content, `"include_rewrite_reason":true`)
	require.Contains(t, messages[1].Content, `"reason"`)
	ctx, _, m, c, g, _ := fixture(t)
	var response map[string]any
	require.NoError(t, json.Unmarshal([]byte(responseText(t, p)), &response))
	response["edits"].([]any)[0].(map[string]any)["reason"] = "SYNTHETIC clarify the visible wording; not verification."
	raw, e := json.Marshal(response)
	require.NoError(t, e)
	c.fn = func(call context.Context, wire []chat.Message, opts *chat.ChatOptions) (*types.ChatResponse, error) {
		require.Equal(t, messages[0].Content, wire[0].Content)
		require.Equal(t, messages[1].Content, wire[1].Content)
		require.True(t, api.IsPrivateModelCall(call))
		require.Empty(t, opts.Tools)
		return &types.ChatResponse{Content: string(raw), FinishReason: "stop"}, nil
	}
	md, e := SnapshotDigest(m.model)
	require.NoError(t, e)
	scope, e := types.CareerScopeFromContext(ctx)
	require.NoError(t, e)
	permit := TrustedPermitForDigest(scope, m.model, p, true, md, protocol)
	proposal, e := g.Generate(ctx, m.model.ID, p, permit)
	require.NoError(t, e)
	require.Equal(t, "SYNTHETIC clarify the visible wording; not verification.", proposal.Suggestions()[0].Reason)
	_, e = g.Generate(ctx, m.model.ID, p, permit)
	require.ErrorIs(t, e, Forbidden)
	require.EqualValues(t, 1, c.calls.Load())
	wrong := TrustedPermitForDigest(scope, m.model, p, true, md, oldProtocol)
	require.False(t, wrong.valid)
}
