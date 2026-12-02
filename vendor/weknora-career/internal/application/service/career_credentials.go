package service

import (
	"context"
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/application/careerinterviewmodel"
	"github.com/Tencent/WeKnora/internal/application/careermodelsnapshot"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/models/chat"
	"github.com/Tencent/WeKnora/internal/models/embedding"
	"github.com/Tencent/WeKnora/internal/models/providers"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"net/url"
)

// Only Career constructors receive this adapter. Ordinary native model behavior
// and tenant model rows remain unchanged; generators still freeze exact clients.
type CareerPrivateModels struct {
	interfaces.ModelService
	credentials interfaces.CareerCredentialRepository
}

func NewCareerPrivateModels(native interfaces.ModelService, credentials interfaces.CareerCredentialRepository) *CareerPrivateModels {
	return &CareerPrivateModels{native, credentials}
}
func (m *CareerPrivateModels) GetModelByID(ctx context.Context, id string) (*types.Model, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	if !api.IsPrivateModelCall(ctx) || m.credentials == nil || m.ModelService == nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	material, e := m.credentials.Resolve(ctx, id)
	if e != nil {
		return nil, e
	}
	original, e := m.ModelService.GetModelByID(ctx, id)
	if e != nil || original == nil || original.TenantID != scope.TenantID || original.ID != id {
		return nil, types.ErrCareerCredentialUnavailable
	}
	raw, e := json.Marshal(original)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	var model types.Model
	if json.Unmarshal(raw, &model) != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	if material.Mode == "personal" {
		if len(model.Parameters.CustomHeaders) > 0 || material.APIKey == "" {
			return nil, types.ErrCareerCredentialUnavailable
		}
		model.Parameters.APIKey = material.APIKey
		_, e := credentialModelTarget(scope, &model)
		if e != nil {
			return nil, types.ErrCareerCredentialUnavailable
		}
	}
	if material.Revision > 0 {
		model.CareerCredentialBinding = types.CareerCredentialBindingFor(scope, id, material.Revision, material.Mode)
	}
	return &model, nil
}

func credentialDestinationSafe(destination string) bool {
	u, e := url.Parse(destination)
	if e != nil {
		return false
	}
	return u.Scheme == "https" || (u.Scheme == "http" && (u.Hostname() == "localhost" || u.Hostname() == "127.0.0.1" || u.Hostname() == "::1"))
}

// Mutable factory rereads are never a credential-aware substitute for Freeze.
func (*CareerPrivateModels) GetChatModel(context.Context, string) (chat.Chat, error) {
	return nil, types.ErrCareerCredentialUnavailable
}
func (*CareerPrivateModels) GetEmbeddingModel(context.Context, string) (embedding.Embedder, error) {
	return nil, types.ErrCareerCredentialUnavailable
}
func (*CareerPrivateModels) GetEmbeddingModelForTenant(context.Context, string, uint64) (embedding.Embedder, error) {
	return nil, types.ErrCareerCredentialUnavailable
}

type careerCredentialService struct {
	repo                          interfaces.CareerCredentialRepository
	native                        interfaces.ModelService
	allowed                       []string
	chatAllowed, embeddingAllowed map[string]bool
}

func NewCareerCredentialService(repo interfaces.CareerCredentialRepository, native interfaces.ModelService, c careercompositionmodel.Config, i careerinterviewmodel.Config, r careerroadmapmodel.Config, embedding CareerEmbeddingConfig, answer careeranswermodel.Config, rewrite careerrewritemodel.Config, diagnosis careerdiagnosismodel.Config, research careeragentmodel.Config) interfaces.CareerCredentialService {
	seen := map[string]bool{}
	ids := []string{}
	add := func(enabled bool, values []string) {
		if enabled {
			for _, id := range values {
				if id != "" && !seen[id] {
					seen[id] = true
					ids = append(ids, id)
				}
			}
		}
	}
	add(c.Enabled, c.AllowedModelIDs)
	add(rewrite.Enabled, rewrite.AllowedModelIDs)
	add(i.Enabled, i.AllowedModelIDs)
	add(r.Enabled, r.AllowedModelIDs)
	add(answer.Enabled, answer.AllowedModelIDs)
	add(diagnosis.Enabled, diagnosis.AllowedModelIDs)
	add(research.Enabled, research.AllowedModelIDs)
	chats := map[string]bool{}
	for _, id := range ids {
		chats[id] = true
	}
	add(embedding.Enabled, embedding.AllowedModelIDs)
	embeddings := map[string]bool{}
	if embedding.Enabled {
		for _, id := range embedding.AllowedModelIDs {
			embeddings[id] = true
		}
	}
	return &careerCredentialService{repo: repo, native: native, allowed: ids, chatAllowed: chats, embeddingAllowed: embeddings}
}
func (s *careerCredentialService) target(ctx context.Context, id string) (*types.CareerCredentialTarget, error) {
	scope, e := types.CareerScopeFromContext(ctx)
	if e != nil {
		return nil, e
	}
	allowed := false
	for _, v := range s.allowed {
		if id == v {
			allowed = true
			break
		}
	}
	if !allowed || s.native == nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	original, e := s.native.GetModelByID(api.WithPrivateModelCall(ctx), id)
	if e != nil || original == nil || original.ID != id || original.TenantID != scope.TenantID || len(original.Parameters.CustomHeaders) > 0 {
		return nil, types.ErrCareerCredentialUnavailable
	}
	if (original.Type == types.ModelTypeEmbedding && !s.embeddingAllowed[id]) || (original.Type == types.ModelTypeKnowledgeQA && !s.chatAllowed[id]) {
		return nil, types.ErrCareerCredentialUnavailable
	}
	raw, e := json.Marshal(original)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	var model types.Model
	if json.Unmarshal(raw, &model) != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	// Configuration discovery must work before a key exists. This marker is used
	// only for metadata resolution, never handed to a generator or network client.
	if model.Parameters.APIKey == "" {
		model.Parameters.APIKey = "CAREER-METADATA-ONLY-NOT-A-CREDENTIAL"
	}
	return credentialModelTarget(scope, &model)
}

func credentialModelTarget(scope types.CareerScope, model *types.Model) (*types.CareerCredentialTarget, error) {
	id := model.ID
	if model.Type == types.ModelTypeEmbedding {
		frozen, e := embedding.FreezePrivateText(model)
		if e != nil {
			return nil, types.ErrCareerCredentialUnavailable
		}
		d, e := frozen.Disclosure(scope, id)
		if e != nil {
			return nil, types.ErrCareerCredentialUnavailable
		}
		return &types.CareerCredentialTarget{CareerCredentialState: types.CareerCredentialState{ModelID: id, Mode: "deployment"}, ModelType: model.Type, Provider: d.Provider, ModelName: d.ModelName, Destination: d.Destination}, nil
	}
	resolved, e := chat.Resolve(chat.ConfigFromModel(model, "", ""))
	if e != nil || resolved == nil || resolved.Vendor == nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	switch resolved.Vendor.AuthStyleFor(resolved.API) {
	case providers.AuthBearer, providers.AuthAPIKeyHeader, providers.AuthXAPIKey, providers.AuthGoogleAPIKey:
	default:
		return nil, types.ErrCareerCredentialUnavailable
	}
	frozen, e := careermodelsnapshot.Freeze(model)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	disclosure, e := frozen.Disclosure(scope, id)
	if e != nil {
		return nil, types.ErrCareerCredentialUnavailable
	}
	if !credentialDestinationSafe(disclosure.Destination) {
		return nil, types.ErrCareerCredentialUnavailable
	}
	return &types.CareerCredentialTarget{CareerCredentialState: types.CareerCredentialState{ModelID: id, Mode: "deployment"}, ModelType: model.Type, Provider: disclosure.Provider, ModelName: disclosure.ModelName, Destination: disclosure.Destination}, nil
}
func (s *careerCredentialService) Get(ctx context.Context) (*types.CareerCredentialPage, error) {
	rows, e := s.repo.List(ctx)
	if e != nil {
		return nil, e
	}
	page := &types.CareerCredentialPage{EncryptionAvailable: s.repo.EncryptionAvailable(), Targets: []types.CareerCredentialTarget{}, Stored: rows}
	byID := map[string]types.CareerCredentialState{}
	for _, row := range rows {
		byID[row.ModelID] = row
	}
	for _, id := range s.allowed {
		target, e := s.target(ctx, id)
		if e != nil {
			continue
		}
		if row, ok := byID[id]; ok {
			target.CareerCredentialState = row
		}
		page.Targets = append(page.Targets, *target)
	}
	return page, nil
}
func (s *careerCredentialService) Put(ctx context.Context, id string, in types.CareerCredentialWrite) (*types.CareerCredentialState, error) {
	rows, e := s.repo.List(ctx)
	if e != nil {
		return nil, e
	}
	if in.Mode == "blocked" {
		exists := false
		for _, row := range rows {
			if row.ModelID == id {
				exists = true
				break
			}
		}
		if !exists {
			if _, e = s.target(ctx, id); e != nil {
				return nil, types.ErrCareerNotFound
			}
		}
	} else if _, e = s.target(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Put(ctx, id, in)
}
