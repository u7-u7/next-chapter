package repository

import (
	"context"
	"encoding/json"
	"reflect"
	"strings"

	model "github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func generationOperation(op string) bool { return op == "" || op == types.CareerGenerationRewrite }
func generationExpectedOperation(values []string, all bool) (string, error) {
	if len(values) > 1 {
		return "", types.ErrCareerGenerationInvalid
	}
	op := ""
	if len(values) == 1 {
		op = values[0]
	}
	if !generationOperation(op) && !(all && op == "all") {
		return "", types.ErrCareerGenerationInvalid
	}
	return op, nil
}
func generationRewriteOptions(op string, targets []string, base *string, protocol string, required, includeReason bool) bool {
	if op == "" {
		return len(targets) == 0 && base == nil && protocol == "" && !includeReason
	}
	if op != types.CareerGenerationRewrite || len(targets) < 1 || len(targets) > 20 || base != nil && !structureID(*base) || required && !validExtractionDigest(protocol) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range targets {
		if !structureID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}

type generationMaterial struct {
	sources  *types.CareerMatchSources
	boundary *types.CareerCompositionBoundaryReview
	ordering *careercompose.Prepared
	rewrite  *careerrewrite.Prepared
	raw      *types.CareerStructureSource
	base     *types.CareerApprovedPreview
}

func (m *generationMaterial) payload() string {
	if m.rewrite != nil {
		v, _ := m.rewrite.PayloadDigest()
		return v
	}
	return generationPayload(m.ordering)
}
func (m *generationMaterial) parse(raw []byte) ([]byte, error) {
	if m.rewrite != nil {
		p, e := m.rewrite.Parse(raw)
		if e != nil {
			return nil, types.ErrCareerGenerationInvalid
		}
		return p.ValidatedJSON(), nil
	}
	p, e := m.ordering.Parse(raw)
	if e != nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	return p.ValidatedJSON(), nil
}
func generationMaterialSource(tx *gorm.DB, run *types.CareerGenerationRun, current bool, stack map[string]bool) (*generationMaterial, error) {
	if !generationRewriteOptions(run.Operation, run.RewriteTargetIDs, run.BaseApprovedID, run.ProtocolDigest, run.Operation == types.CareerGenerationRewrite, run.IncludeRewriteReason) {
		return nil, types.ErrCareerGenerationInvalid
	}
	s := generationScope(run)
	row, e := compositionFind(tx, s, run.CompositionID)
	if e != nil {
		return nil, e
	}
	if current && row.CurrentRevision != run.BoundaryRevision {
		return nil, types.ErrCareerConflict
	}
	c, e := compositionRead(tx, s, row, run.BoundaryRevision)
	if e != nil {
		return nil, e
	}
	if c.Stage != "boundary_reviewed" || c.BoundaryReview == nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	sources, _, e := compositionLive(tx, s, row)
	if e != nil {
		return nil, e
	}
	out := &generationMaterial{sources: sources, boundary: c.BoundaryReview}
	if run.Operation == "" {
		out.ordering, e = generationPrepared(sources, c.BoundaryReview)
	} else {
		if current {
			if sources.ResumeCurrentRevision != sources.Resume.Revision || sources.JobCurrentRevision != sources.Job.Revision {
				return nil, types.ErrCareerConflict
			}
			for _, pin := range []types.CareerMatchPin{row.Basis.Resume, row.Basis.Job} {
				d, err := documentFind(tx, s, pin.Source.DocumentKind, pin.Source.DocumentID, false)
				if err != nil {
					return nil, err
				}
				if d.CurrentVersionID != pin.Source.VersionID {
					return nil, types.ErrCareerConflict
				}
			}
		}
		set, err := structureFind(tx, s, row.ResumeStructureID)
		if err != nil {
			return nil, err
		}
		out.raw, e = structureLive(tx, s, set)
		if e != nil {
			return nil, e
		}
		if run.BaseApprovedID != nil {
			out.base, e = approvedPreviewInternal(tx, s, *run.BaseApprovedID, stack)
			if e != nil {
				return nil, e
			}
			v := out.base.Version
			if v.CompositionID != run.CompositionID || v.BoundaryRevision != run.BoundaryRevision || !reflect.DeepEqual(v.Basis, row.Basis) {
				return nil, types.ErrCareerConflict
			}
		}
		out.rewrite, e = careerrewrite.Prepare(sources.Resume, sources.Job, c.BoundaryReview, out.raw, run.RewriteTargetIDs, out.base, run.IncludeRewriteReason)
		if e == nil {
			protocol, err := model.ProtocolDigest(out.rewrite)
			if err != nil || (current && protocol != run.ProtocolDigest) {
				return nil, types.ErrCareerConflict
			}
		}
	}
	if e != nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	if out.payload() != run.PayloadDigest {
		return nil, types.ErrCareerConflict
	}
	return out, nil
}
func generationNewRewriteMaterial(tx *gorm.DB, s types.CareerScope, composition string, revision int, targets []string, baseID *string, includeReason bool) (*generationMaterial, string, error) {
	// Rebuild from owner pins before hashes exist; then run the exact same
	// source/protocol fence used by every worker transition.
	row, e := compositionFind(tx, s, composition)
	if e != nil {
		return nil, "", e
	}
	if row.CurrentRevision != revision {
		return nil, "", types.ErrCareerConflict
	}
	c, e := compositionRead(tx, s, row, revision)
	if e != nil {
		return nil, "", e
	}
	if c.BoundaryReview == nil || c.Stage != "boundary_reviewed" {
		return nil, "", types.ErrCareerGenerationInvalid
	}
	sources, _, e := compositionLive(tx, s, row)
	if e != nil {
		return nil, "", e
	}
	if sources.ResumeCurrentRevision != sources.Resume.Revision || sources.JobCurrentRevision != sources.Job.Revision {
		return nil, "", types.ErrCareerConflict
	}
	for _, pin := range []types.CareerMatchPin{row.Basis.Resume, row.Basis.Job} {
		d, err := documentFind(tx, s, pin.Source.DocumentKind, pin.Source.DocumentID, false)
		if err != nil {
			return nil, "", err
		}
		if d.CurrentVersionID != pin.Source.VersionID {
			return nil, "", types.ErrCareerConflict
		}
	}
	set, e := structureFind(tx, s, row.ResumeStructureID)
	if e != nil {
		return nil, "", e
	}
	raw, e := structureLive(tx, s, set)
	if e != nil {
		return nil, "", e
	}
	var base *types.CareerApprovedPreview
	if baseID != nil {
		base, e = approvedPreviewInternal(tx, s, *baseID, map[string]bool{})
		if e != nil {
			return nil, "", e
		}
		if base.Version.CompositionID != composition || base.Version.BoundaryRevision != revision || !reflect.DeepEqual(base.Version.Basis, row.Basis) {
			return nil, "", types.ErrCareerConflict
		}
	}
	prepared, e := careerrewrite.Prepare(sources.Resume, sources.Job, c.BoundaryReview, raw, targets, base, includeReason)
	if e != nil {
		return nil, "", types.ErrCareerGenerationInvalid
	}
	protocol, e := model.ProtocolDigest(prepared)
	if e != nil {
		return nil, "", types.ErrCareerGenerationInvalid
	}
	return &generationMaterial{sources: sources, boundary: c.BoundaryReview, rewrite: prepared, raw: raw, base: base}, protocol, nil
}
func generationPrivateTextCapacity(tx *gorm.DB, s types.CareerScope, additional int64) error {
	var proposals, approved int64
	if e := documentScope(tx, s).Model(&types.CareerGenerationProposal{}).Select("COALESCE(SUM(byte_size),0)").Scan(&proposals).Error; e != nil {
		return e
	}
	if e := documentScope(tx, s).Model(&types.CareerApprovedComposition{}).Select("COALESCE(SUM(rewrite_byte_size),0)").Scan(&approved).Error; e != nil {
		return e
	}
	if proposals+approved+additional > types.CareerGenerationMaxOwnerBytes {
		return types.ErrCareerGenerationLimit
	}
	return nil
}
func generationRewriteView(row *types.CareerGenerationIntent, m *generationMaterial) (*types.CareerGenerationIntentView, error) {
	payload, e := json.Marshal(m.rewrite.ModelInput())
	if e != nil {
		return nil, e
	}
	messages, e := model.Messages(m.rewrite)
	if e != nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	return &types.CareerGenerationIntentView{Operation: row.Operation, RewriteTargetIDs: append([]string(nil), row.RewriteTargetIDs...), BaseApprovedID: row.BaseApprovedID, Messages: messages, ID: row.ID, CompositionID: row.CompositionID, BoundaryRevision: row.BoundaryRevision, ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, ExactPayload: payload, CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(), Consumed: row.ConsumedAt != nil, ParentRunID: row.ParentRunID, PriorDeliveryMayHaveOccurred: row.PriorDeliveryMayHaveOccurred, IncludeRewriteReason: row.IncludeRewriteReason}, nil
}

func generationSourceOwnerContext(ctx context.Context, run *types.CareerGenerationRun) context.Context {
	return types.WithPrincipal(context.WithValue(ctx, types.TenantIDContextKey, run.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: strings.TrimPrefix(run.SubjectID, "web_user:"), ActingVia: "career-generation:" + run.ID})
}
