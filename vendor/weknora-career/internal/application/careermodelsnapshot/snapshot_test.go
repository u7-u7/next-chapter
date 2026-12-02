package careermodelsnapshot

import (
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

// Frozen independent oracle copied from the pre-refactor selection.go envelope.
// Do not refactor this test to call the new production encoder: these field
// names/order/zero/nil semantics are already persisted consent compatibility.
func preRefactorEncoding(snapshot types.Model, resolved *modelruntime.Resolved) ([]byte, error) {
	// Vendor definitions may contain callbacks; bind relevant wire identity and
	// the serializable resolved settings, not the runtime registry object.
	envelope := struct {
		Model                                                                     types.Model
		VendorID                                                                  string
		DefaultAPIKey                                                             string
		VendorHeaders                                                             map[string]string
		RequiresAuth                                                              bool
		AuthStyle                                                                 any
		API                                                                       any
		BaseURL, RemoteModel                                                      string
		Spec                                                                      any
		ThinkingLevels                                                            any
		OpenAICompletions, OpenAIResponses, AnthropicMessages, GoogleGenerativeAI any
	}{
		DefaultAPIKey: resolved.Vendor.DefaultAPIKey, VendorHeaders: resolved.Vendor.Headers, RequiresAuth: resolved.Vendor.RequiresAuth, Model: snapshot, VendorID: resolved.Vendor.ID, AuthStyle: resolved.Vendor.AuthStyleFor(resolved.API), API: resolved.API, BaseURL: resolved.BaseURL, RemoteModel: resolved.RemoteModel, Spec: resolved.Spec, ThinkingLevels: resolved.ThinkingLevels, OpenAICompletions: resolved.OpenAICompletions, OpenAIResponses: resolved.OpenAIResponses, AnthropicMessages: resolved.AnthropicMessages, GoogleGenerativeAI: resolved.GoogleGenerativeAI,
	}
	return json.Marshal(envelope)
}

func snapshotFixture() *types.Model {
	return &types.Model{ID: "model", TenantID: 11, Name: "gpt-4o", Type: types.ModelTypeKnowledgeQA, Source: types.ModelSourceRemote, Status: types.ModelStatusActive, Parameters: types.ModelParameters{Provider: "openai", BaseURL: "https://api.openai.com/v1", APIKey: "synthetic-row-key", ExtraConfig: map[string]string{"routing": "approved"}, CustomHeaders: map[string]string{"X-Synthetic": "original"}}}
}
func TestLegacyFingerprintEncodingByteForByte(t *testing.T) {
	model := snapshotFixture()
	resolved, err := chat.Resolve(chat.ConfigFromModel(model, "", ""))
	require.NoError(t, err)
	frozen, err := Freeze(model)
	require.NoError(t, err)
	baseline, err := preRefactorEncoding(*model, resolved)
	require.NoError(t, err)
	baselineSum := sha256.Sum256(baseline)
	persisted, err := frozen.Digest()
	require.NoError(t, err)
	require.Equal(t, hex.EncodeToString(baselineSum[:]), persisted, "actual Freeze matches old persisted consent digest")
	fingerprint, err := Fingerprint(model)
	require.NoError(t, err)
	require.Equal(t, persisted, fingerprint)
	for _, nilMaps := range []bool{false, true} {
		if nilMaps {
			model.Parameters.ExtraConfig = nil
			model.Parameters.CustomHeaders = nil
			resolved.Vendor.Headers = nil
			resolved.ThinkingLevels = nil
		}
		want, err := preRefactorEncoding(*model, resolved)
		require.NoError(t, err)
		got, err := legacyEncoding(*model, resolved)
		require.NoError(t, err)
		require.Equal(t, want, got, "legacy JSON bytes, including field order and nil vs empty")
		sum := sha256.Sum256(want)
		digest, err := legacyDigest(*model, resolved)
		require.NoError(t, err)
		require.Equal(t, hex.EncodeToString(sum[:]), digest)
		// Explicit top-level order anchor, independent of a map encoder.
		last := -1
		for _, key := range []string{"Model", "VendorID", "DefaultAPIKey", "VendorHeaders", "RequiresAuth", "AuthStyle", "API", "BaseURL", "RemoteModel", "Spec", "ThinkingLevels", "OpenAICompletions", "OpenAIResponses", "AnthropicMessages", "GoogleGenerativeAI"} {
			at := bytes.Index(got, []byte(`"`+key+`":`))
			require.Greater(t, at, last, key)
			last = at
		}
	}
}
func TestFreezeOwnsConfigAndPreservesCredentialBoundary(t *testing.T) {
	model := snapshotFixture()
	frozen, err := Freeze(model)
	require.NoError(t, err)
	digest, err := frozen.Digest()
	require.NoError(t, err)
	model.Parameters.ExtraConfig["routing"] = "other"
	model.Parameters.CustomHeaders["X-Synthetic"] = "other"
	model.Parameters.APIKey = "rotated"
	model.Name = "other-model"
	cfg := chat.ConfigFromModel(&frozen.model, "", "")
	require.Equal(t, "approved", cfg.ExtraConfig["routing"])
	require.Equal(t, "original", cfg.CustomHeaders["X-Synthetic"])
	require.Equal(t, "synthetic-row-key", cfg.APIKey)
	require.Equal(t, "gpt-4o", cfg.ModelName)
	require.Empty(t, cfg.AppID)
	require.Empty(t, cfg.AppSecret)
	after, err := frozen.Digest()
	require.NoError(t, err)
	require.Equal(t, digest, after)
	scope := types.CareerScope{TenantID: 11, SubjectID: "web_user:alice"}
	require.True(t, frozen.ValidFor(scope, "model"))
	require.False(t, frozen.ValidFor(types.CareerScope{TenantID: 12}, "model"))
	require.False(t, frozen.ValidFor(scope, "other"))
	raw, err := json.Marshal(frozen)
	require.NoError(t, err)
	require.JSONEq(t, `{}`, string(raw))
	require.Equal(t, "private model snapshot [redacted]", fmt.Sprintf("%+v", frozen))
	require.Equal(t, "private model snapshot [redacted]", fmt.Sprintf("%#v", frozen))
	require.Equal(t, "private model snapshot [redacted]", fmt.Sprintf("%+v", *frozen))
}
func TestFrozenFingerprintSurvivesRegistryMutation(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	definition := func(protocol api.API, key string) *providers.Definition {
		return &providers.Definition{ID: "snapshot-test", Name: "Synthetic", API: protocol, Auth: providers.AuthBearer, DefaultAPIKey: key, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	}
	modelruntime.Register(definition(api.APIOpenAICompletions, "key-A"))
	model := snapshotFixture()
	model.Parameters.Provider = "snapshot-test"
	frozen, err := Freeze(model)
	require.NoError(t, err)
	original, err := frozen.Digest()
	require.NoError(t, err)
	modelruntime.Register(definition(api.APIAnthropicMessages, "key-B"))
	current, err := Fingerprint(model)
	require.NoError(t, err)
	require.NotEqual(t, original, current)
	pinned, err := frozen.Digest()
	require.NoError(t, err)
	require.Equal(t, original, pinned)
	require.Equal(t, api.APIOpenAICompletions, frozen.resolved.API)
	require.Equal(t, "key-A", frozen.resolved.Vendor.DefaultAPIKey)
}

func TestFreezeOwnsRegistryHeadersSettingsAndThinkingPointers(t *testing.T) {
	before := modelruntime.SnapshotCurrent()
	t.Cleanup(func() { modelruntime.RestoreSnapshot(before) })
	level := "original-level"
	d := &providers.Definition{ID: "snapshot-owned", Name: "Synthetic", API: api.APIOpenAICompletions, Auth: providers.AuthBearer, Headers: map[string]string{"X-Snapshot": "original-header"}, ThinkingLevels: api.ThinkingLevelMap{api.ReasoningEffort("low"): &level}, ModelTypes: []types.ModelType{types.ModelTypeKnowledgeQA}}
	d.Compat.OpenAICompletions.ExtraBody = map[string]any{"nested": map[string]any{"route": "original-body"}}
	modelruntime.Register(d)
	model := snapshotFixture()
	model.Parameters.Provider = d.ID
	first, err := Freeze(model)
	require.NoError(t, err)
	expected, err := first.Digest()
	require.NoError(t, err)
	// Mutate both original registration input and an independently returned
	// resolution. Neither may change this pinned snapshot or a new lookup.
	d.Headers["X-Snapshot"] = "mutated-registration"
	level = "mutated-registration"
	d.Compat.OpenAICompletions.ExtraBody["nested"].(map[string]any)["route"] = "mutated-registration"
	second, err := Freeze(model)
	require.NoError(t, err)
	second.resolved.Vendor.Headers["X-Snapshot"] = "mutated-copy"
	second.resolved.OpenAICompletions.ExtraBody["nested"].(map[string]any)["route"] = "mutated-copy"
	*second.resolved.ThinkingLevels[api.ReasoningEffort("low")] = "mutated-copy"
	require.Equal(t, "original-header", first.resolved.Vendor.Headers["X-Snapshot"])
	require.Equal(t, "original-body", first.resolved.OpenAICompletions.ExtraBody["nested"].(map[string]any)["route"])
	require.Equal(t, "original-level", *first.resolved.ThinkingLevels[api.ReasoningEffort("low")])
	third, err := Freeze(model)
	require.NoError(t, err)
	actual, err := third.Digest()
	require.NoError(t, err)
	require.Equal(t, expected, actual)
	// Re-encode live private fields, not just a cached digest, to detect aliasing.
	live, err := legacyDigest(first.model, first.resolved)
	require.NoError(t, err)
	require.Equal(t, expected, live)
}
