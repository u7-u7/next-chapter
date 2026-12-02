package embedding

import (
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/json"
	"errors"
	"math"
	"net/url"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/providers"
	modelruntime "github.com/Tencent/WeKnora/internal/models/runtime"
	"github.com/Tencent/WeKnora/internal/types"
)

var (
	ErrPrivateEmbeddingUnavailable = errors.New("private text embedding unavailable")
	ErrPrivateEmbeddingInput       = errors.New("invalid private text embedding input")
	ErrPrivateEmbeddingFailed      = errors.New("private text embedding request failed")
	ErrPrivateEmbeddingOutput      = errors.New("invalid private text embedding output")
)

// Snapshot and client are transport capabilities, not source access or sending
// consent. Career must admit each send in its owner/source/budget transaction.
// Neither type exports mutable configuration, credentials, text or vector caches.
type PrivateTextSnapshot struct {
	model    types.Model
	resolved *modelruntime.Resolved
	endpoint api.Endpoint
	digest   string
}

func (PrivateTextSnapshot) String() string   { return "private embedding snapshot [redacted]" }
func (PrivateTextSnapshot) GoString() string { return "private embedding snapshot [redacted]" }

// Admission compares this opaque binding with the current owner credential row
// in the same transaction as the send marker. It is not public model metadata.
func (s *PrivateTextSnapshot) CredentialBinding() (string, error) {
	if s == nil || s.digest == "" {
		return "", ErrPrivateEmbeddingUnavailable
	}
	return s.model.CareerCredentialBinding, nil
}

type PrivateTextDisclosure struct {
	ModelID, Digest, Provider, ModelName, Destination string
	Dimensions, MaxBatchSize, MaxInputRunes           int
}

// FreezePrivateText is network-free and owns a detached row and catalog result.
// A later registry reload or row mutation cannot change a disclosed recipient.
func FreezePrivateText(model *types.Model) (*PrivateTextSnapshot, error) {
	if model == nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	raw, e := json.Marshal(model)
	if e != nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	var owned types.Model
	if json.Unmarshal(raw, &owned) != nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	owned.CareerCredentialBinding = model.CareerCredentialBinding
	resolved, e := Resolve(ConfigFromModel(&owned, "", ""))
	if e != nil || !privateTextModel(&owned, resolved) {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	endpoint, e := privateTextEndpoint(owned, resolved)
	if e != nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	digest, e := privateTextDigest(owned, resolved, endpoint.URL)
	if e != nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	return &PrivateTextSnapshot{model: owned, resolved: resolved, endpoint: endpoint, digest: digest}, nil
}

func privateTextModel(m *types.Model, r *modelruntime.Resolved) bool {
	if m.ID == "" || m.TenantID == 0 || m.Status != types.ModelStatusActive || m.Type != types.ModelTypeEmbedding || m.Source != types.ModelSourceRemote || strings.TrimSpace(m.Parameters.BaseURL) == "" {
		return false
	}
	if r == nil || r.Vendor == nil || r.EmbeddingAPI != api.EmbeddingOpenAI || r.Embeddings.TextAsMessages {
		return false
	}
	// Signed routing, custom auth and silent text truncation cannot be covered
	// by a fixed text-only recipient and per-request budget.
	p := m.Parameters
	if p.AppID != "" || p.AppSecret != "" || len(p.CustomHeaders) > 0 || p.EmbeddingParameters.TruncatePromptTokens != 0 || r.Embeddings.TruncatePromptTokens != 0 || (r.Embeddings.TruncateField != "" && r.Embeddings.TruncateValue != "false" && r.Embeddings.TruncateValue != "NONE") {
		return false
	}
	switch r.Vendor.AuthStyleFor(r.Vendor.API) {
	case providers.AuthBearer, providers.AuthAPIKeyHeader, providers.AuthXAPIKey, providers.AuthGoogleAPIKey:
	default:
		return false
	}
	if strings.TrimSpace(p.APIKey) == "" || strings.TrimSpace(p.APIKey) != p.APIKey || len(p.APIKey) > 8192 || !utf8.ValidString(p.APIKey) || strings.IndexFunc(p.APIKey, unicode.IsControl) >= 0 {
		return false
	}
	dim := p.EmbeddingParameters.Dimension
	if dim < 1 || dim > 4096 || r.Embeddings.MaxBatchSize < 0 || r.Embeddings.MaxInputChars < 0 || r.Embeddings.RequestTimeout < 0 || r.Embeddings.RequestTimeout > 90 || !privateTextLabel(r.RemoteModel) || !privateTextLabel(r.Vendor.ID) || strings.Contains(r.RemoteModel, p.APIKey) {
		return false
	}
	_, ok := privateTextDestination(r.BaseURL)
	return ok && !strings.Contains(r.BaseURL, p.APIKey)
}

func privateTextLabel(s string) bool {
	return len(s) > 0 && len(s) <= 256 && utf8.ValidString(s) && strings.IndexFunc(s, unicode.IsControl) < 0
}

func privateTextDestination(raw string) (string, bool) {
	u, e := url.Parse(raw)
	if e != nil || u.User != nil || u.Opaque != "" || u.RawQuery != "" || u.ForceQuery || u.Fragment != "" || u.Hostname() == "" || strings.ContainsAny(u.Host, "\\\r\n\t") {
		return "", false
	}
	if u.Scheme != "https" && !(u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1")) {
		return "", false
	}
	return (&url.URL{Scheme: u.Scheme, Host: u.Host}).String(), true
}

// Evaluate native routing exactly once, without network. Pin its complete URL
// and forbid a hook from changing the disclosed origin or adding query secrets.
func privateTextEndpoint(m types.Model, r *modelruntime.Resolved) (api.Endpoint, error) {
	ep, e := r.Endpoint(types.ModelTypeEmbedding, modelruntime.Connection{ModelID: m.ID, Credentials: api.Credentials{APIKey: m.Parameters.APIKey}, Extra: m.Parameters.ExtraConfig})
	if e != nil || len(ep.Query) != 0 {
		return api.Endpoint{}, ErrPrivateEmbeddingUnavailable
	}
	path := r.Embeddings.Path
	if path == "" {
		path = "/embeddings"
	}
	if strings.HasSuffix(strings.TrimRight(ep.BaseURL, "/"), path) {
		path = ""
	}
	ep.URL = ep.Resolve(path)
	base, ok := privateTextDestination(r.BaseURL)
	destination, valid := privateTextDestination(ep.URL)
	if !ok || !valid || base != destination || strings.Contains(ep.URL, m.Parameters.APIKey) {
		return api.Endpoint{}, ErrPrivateEmbeddingUnavailable
	}
	return ep, nil
}

func privateTextDigest(m types.Model, r *modelruntime.Resolved, endpointURL string) (string, error) {
	if m.CareerCredentialBinding != "" {
		v, e := hex.DecodeString(m.CareerCredentialBinding)
		if e != nil || len(v) != sha256.Size {
			return "", ErrPrivateEmbeddingUnavailable
		}
	}
	envelope := struct {
		Version, CredentialBinding, VendorID, DefaultAPIKey string
		Model                                               types.Model
		Headers                                             map[string]string
		Auth                                                providers.AuthStyle
		API                                                 api.EmbeddingAPI
		BaseURL, RemoteModel, EndpointURL                   string
		Settings                                            api.EmbeddingsSettings
	}{"career-private-text-embedding/v1", m.CareerCredentialBinding, r.Vendor.ID, r.Vendor.DefaultAPIKey, m, r.Vendor.Headers, r.Vendor.AuthStyleFor(r.Vendor.API), r.EmbeddingAPI, r.BaseURL, r.RemoteModel, endpointURL, r.Embeddings}
	raw, e := json.Marshal(envelope)
	if e != nil {
		return "", e
	}
	sum := sha256.Sum256(raw)
	return hex.EncodeToString(sum[:]), nil
}

func (s *PrivateTextSnapshot) validFor(scope types.CareerScope, id string) bool {
	kind, principalID, ok := strings.Cut(scope.SubjectID, ":")
	p := types.Principal{Type: kind, ID: principalID}
	return s != nil && s.digest != "" && s.resolved != nil && scope.TenantID != 0 && s.model.TenantID == scope.TenantID && s.model.ID == id && ok && kind == types.PrincipalWebUser && p.Valid() && p.StorageID() == scope.SubjectID
}

func (s *PrivateTextSnapshot) Disclosure(scope types.CareerScope, id string) (*PrivateTextDisclosure, error) {
	if !s.validFor(scope, id) {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	r := s.resolved
	destination, _ := privateTextDestination(r.BaseURL)
	batch, runes := 20, 8192
	if r.Embeddings.MaxBatchSize > 0 {
		batch = min(batch, r.Embeddings.MaxBatchSize)
	}
	if r.Embeddings.MaxInputChars > 0 {
		runes = min(runes, r.Embeddings.MaxInputChars)
	}
	return &PrivateTextDisclosure{ModelID: id, Digest: s.digest, Provider: r.Vendor.ID, ModelName: r.RemoteModel, Destination: destination, Dimensions: s.model.Parameters.EmbeddingParameters.Dimension, MaxBatchSize: batch, MaxInputRunes: runes}, nil
}

type PrivateTextClient struct {
	inner api.Embedder
	scope types.CareerScope
	view  PrivateTextDisclosure
}

func (PrivateTextClient) String() string   { return "private embedding client [redacted]" }
func (PrivateTextClient) GoString() string { return "private embedding client [redacted]" }

// NewClient uses the same native protocol and SSRF transport as ingestion, but
// no pool, observability decorator, registry reread or automatic network retry.
func (s *PrivateTextSnapshot) NewClient(scope types.CareerScope, id string) (*PrivateTextClient, error) {
	v, e := s.Disclosure(scope, id)
	if e != nil {
		return nil, e
	}
	endpoint := s.endpoint
	endpoint.Client = newEmbeddingHTTPClient(time.Duration(s.resolved.Embeddings.RequestTimeout) * time.Second)
	client, e := newProtocolClientAt(ConfigFromModel(&s.model, "", ""), s.resolved, endpoint, api.RetryPolicy{})
	if e != nil {
		return nil, ErrPrivateEmbeddingUnavailable
	}
	return &PrivateTextClient{inner: client, scope: scope, view: *v}, nil
}

// Embed sends exactly one bounded request. A larger publication must explicitly
// admit each batch; a failed/unknown request is never retried behind that gate.
func (c *PrivateTextClient) Embed(ctx context.Context, texts []string, kind api.EmbedInputType) ([][]float32, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil || c == nil || c.inner == nil || c.scope != scope || !api.IsPrivateModelCall(ctx) {
		return nil, api.ErrPrivateModelUnsupported
	}
	if !c.validInput(texts, kind) {
		return nil, ErrPrivateEmbeddingInput
	}
	ctx, cancel := context.WithTimeout(ctx, 90*time.Second)
	defer cancel()
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	// Detach caller-owned slices before the provider can observe their contents.
	vectors, e := c.inner.Embed(ctx, append([]string(nil), texts...), kind)
	if ctx.Err() != nil {
		return nil, ctx.Err()
	}
	if e != nil {
		return nil, ErrPrivateEmbeddingFailed
	}
	if !privateTextVectors(vectors, len(texts), c.view.Dimensions) {
		return nil, ErrPrivateEmbeddingOutput
	}
	return vectors, nil
}

func (c *PrivateTextClient) validInput(texts []string, kind api.EmbedInputType) bool {
	if (kind != api.EmbedDocument && kind != api.EmbedQuery) || len(texts) < 1 || len(texts) > c.view.MaxBatchSize || (kind == api.EmbedQuery && len(texts) != 1) {
		return false
	}
	total := 0
	for _, text := range texts {
		total += len(text)
		if total > 128*1024 || strings.TrimSpace(text) == "" || !utf8.ValidString(text) || strings.ContainsRune(text, 0) || utf8.RuneCountInString(text) > c.view.MaxInputRunes {
			return false
		}
	}
	return true
}

func privateTextVectors(vectors [][]float32, count, dimension int) bool {
	if len(vectors) != count {
		return false
	}
	for _, v := range vectors {
		if len(v) != dimension {
			return false
		}
		norm := float64(0)
		for _, x := range v {
			value := float64(x)
			if math.IsNaN(value) || math.IsInf(value, 0) {
				return false
			}
			norm += value * value
		}
		if norm == 0 {
			return false
		}
	}
	return true
}
