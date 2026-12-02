// Package careermodelsnapshot freezes native text model configuration. It does
// not grant source ownership, allowlist permission, consent or sending authority.
package careermodelsnapshot

import (
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
	"net/url"
	"strings"
	"unicode"
	"unicode/utf8"
)

var ErrUnavailable = errors.New("private model snapshot unavailable")

// Snapshot has no exported fields or mutable configuration accessors. A zero
// value cannot yield a fingerprint/disclosure/client. Freeze never sends data.
type Snapshot struct {
	model    types.Model
	resolved *modelruntime.Resolved
	digest   string
	valid    bool
}

func (Snapshot) String() string   { return "private model snapshot [redacted]" }
func (Snapshot) GoString() string { return "private model snapshot [redacted]" }

type Disclosure struct{ ModelID, Digest, Provider, ModelName, Destination string }

// Freeze intentionally preserves the legacy fingerprint's acceptance boundary:
// hashing a resolved row is NOT approval to send. ValidFor/NewChat validate the
// active remote text model; Disclosure adds public recipient restrictions.
func Freeze(model *types.Model) (*Snapshot, error) {
	if model == nil {
		return nil, ErrUnavailable
	}
	raw, err := json.Marshal(model)
	if err != nil {
		return nil, ErrUnavailable
	}
	var copy types.Model
	if json.Unmarshal(raw, &copy) != nil {
		return nil, ErrUnavailable
	}
	copy.CareerCredentialBinding = model.CareerCredentialBinding
	resolved, err := chat.Resolve(chat.ConfigFromModel(&copy, "", ""))
	if err != nil || resolved == nil || resolved.Vendor == nil {
		return nil, ErrUnavailable
	}
	// Resolve owns Vendor/Spec/compat maps, but its merged ThinkingLevels map
	// copies *string values from a private registry generation. Detach those
	// scalar pointers too; this changes no encoded fingerprint bytes.
	for key, value := range resolved.ThinkingLevels {
		if value != nil {
			owned := *value
			resolved.ThinkingLevels[key] = &owned
		}
	}
	digest, err := legacyDigest(copy, resolved)
	if err != nil {
		return nil, ErrUnavailable
	}
	if copy.CareerCredentialBinding != "" {
		binding, e := hex.DecodeString(copy.CareerCredentialBinding)
		if e != nil || len(binding) != sha256.Size {
			return nil, ErrUnavailable
		}
		// Preserve existing consent fingerprints for native deployment credentials.
		// A personal revision binds even A→B→A rotations to a fresh disclosure.
		bound := sha256.Sum256([]byte(digest + "\ncareer-credential/v1:" + copy.CareerCredentialBinding))
		digest = hex.EncodeToString(bound[:])
	}
	return &Snapshot{model: copy, resolved: resolved, digest: digest, valid: true}, nil
}
func Fingerprint(model *types.Model) (string, error) {
	s, e := Freeze(model)
	if e != nil {
		return "", e
	}
	return s.Digest()
}
func (s *Snapshot) Digest() (string, error) {
	if s == nil || !s.valid {
		return "", ErrUnavailable
	}
	return s.digest, nil
}
func (s *Snapshot) ValidFor(scope types.CareerScope, id string) bool {
	return validScope(scope) && s != nil && s.valid && validResolvedModel(&s.model, scope, id, s.resolved)
}

// Match native Principal normalization/storage identity, not an invented UUID
// restriction. A caller-supplied scope is still not authentication/consent.
func validScope(scope types.CareerScope) bool {
	kind, id, ok := strings.Cut(scope.SubjectID, ":")
	principal := types.Principal{Type: kind, ID: id}
	return scope.TenantID != 0 && ok && kind == types.PrincipalWebUser && principal.Valid() && principal.StorageID() == scope.SubjectID
}

// NewChat uses the exact resolution that was fingerprinted. No catalog reread,
// GetChatModel fallback, mutable configuration export or dynamic route support.
// The caller must apply WithPrivateModelCall before lookup and every Chat call.
func (s *Snapshot) NewChat(scope types.CareerScope, id string) (chat.Chat, error) {
	if !s.ValidFor(scope, id) {
		return nil, ErrUnavailable
	}
	client, e := chat.NewRemoteChatResolved(chat.ConfigFromModel(&s.model, "", ""), s.resolved)
	if e != nil || client == nil {
		return nil, ErrUnavailable
	}
	return client, nil
}
func validResolvedModel(m *types.Model, scope types.CareerScope, id string, resolved *modelruntime.Resolved) bool {
	if m == nil || m.ID != id || m.TenantID != scope.TenantID || m.Status != types.ModelStatusActive || m.Type != types.ModelTypeKnowledgeQA || m.Source != types.ModelSourceRemote {
		return false
	}
	// Dynamic endpoint hooks cannot be faithfully disclosed by a base-origin
	// preview. Signed/custom auth is also outside this text-only consent contract.
	if resolved == nil || resolved.Vendor == nil || resolved.Vendor.Endpoint != nil || resolved.Vendor.AuthStyleFor(resolved.API) == providers.AuthSigned || m.Parameters.AppID != "" || m.Parameters.AppSecret != "" {
		return false
	}
	switch resolved.API {
	case api.APIOpenAICompletions, api.APIOpenAIResponses, api.APIAnthropicMessages, api.APIGoogleGenerativeAI:
		return true
	}
	return false
}

func publicModelLabel(s string) bool {
	if len(s) == 0 || len(s) > 256 || !utf8.ValidString(s) {
		return false
	}
	for _, c := range s {
		if unicode.IsControl(c) {
			return false
		}
	}
	return true
}

func (s *Snapshot) Disclosure(scope types.CareerScope, id string) (*Disclosure, error) {
	if !s.ValidFor(scope, id) || strings.TrimSpace(s.model.Parameters.BaseURL) == "" {
		return nil, ErrUnavailable
	}
	snapshot, resolved := s.model, s.resolved
	u, err := url.Parse(resolved.BaseURL)
	if err != nil || u.User != nil || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Opaque != "" || u.Hostname() == "" || (u.Scheme != "https" && u.Scheme != "http") {
		return nil, ErrUnavailable
	}
	if strings.ContainsAny(u.Host, "\\\r\n\t") || !publicModelLabel(resolved.RemoteModel) || !publicModelLabel(resolved.Vendor.ID) {
		return nil, ErrUnavailable
	}
	// Reject accidental credential substitution into public model names as well.
	for _, secret := range []string{snapshot.Parameters.APIKey, snapshot.Parameters.AppSecret} {
		if secret != "" && (strings.Contains(resolved.RemoteModel, secret) || strings.Contains(u.Host, secret)) {
			return nil, ErrUnavailable
		}
	}
	return &Disclosure{ModelID: id, Digest: s.digest, Provider: resolved.Vendor.ID, ModelName: resolved.RemoteModel, Destination: (&url.URL{Scheme: u.Scheme, Host: u.Host}).String()}, nil
}

// legacyDigest is byte-for-byte the pre-refactor consent fingerprint envelope.
// Field names, declaration order, nil values and encoding are compatibility data.
func legacyEncoding(snapshot types.Model, resolved *modelruntime.Resolved) ([]byte, error) {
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
	encoded, err := json.Marshal(envelope)
	if err != nil {
		return nil, ErrUnavailable
	}
	return encoded, nil
}
func legacyDigest(snapshot types.Model, resolved *modelruntime.Resolved) (string, error) {
	encoded, err := legacyEncoding(snapshot, resolved)
	if err != nil {
		return "", err
	}
	digest := sha256.Sum256(encoded)
	return hex.EncodeToString(digest[:]), nil
}

// TextLimits reads the same frozen resolved capabilities used by the private
// client. Unknown limits cannot establish a whole-document diagnosis plan.
func (s *Snapshot) TextLimits() (contextWindow, maxOutputTokens int, err error) {
	if s == nil || !s.valid || s.resolved == nil {
		return 0, 0, ErrUnavailable
	}
	// Legacy row limits are not forwarded by ConfigFromModel. They remain part
	// of this frozen model's digest; use the smaller explicitly known bound.
	bound := func(resolved, declared int) int {
		if declared > 0 && (resolved == 0 || declared < resolved) {
			return declared
		}
		return resolved
	}
	contextWindow = bound(s.resolved.Spec.ContextWindow, s.model.Parameters.ContextWindow)
	maxOutputTokens = bound(s.resolved.Spec.MaxOutputTokens, s.model.Parameters.MaxOutputTokens)
	if contextWindow <= 0 || maxOutputTokens <= 0 {
		return 0, 0, ErrUnavailable
	}
	return contextWindow, maxOutputTokens, nil
}
