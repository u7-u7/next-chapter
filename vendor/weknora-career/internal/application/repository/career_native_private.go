package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerNativePrivateRepository struct{ db *gorm.DB }

func NewCareerNativePrivateRepository(db *gorm.DB) interfaces.CareerNativePrivateRepository {
	return &careerNativePrivateRepository{db}
}
func (r *careerNativePrivateRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func nativePolicyFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerNativePolicy, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var p types.CareerNativePolicy
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&p).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &p, nil
}
func nativePolicySource(tx *gorm.DB, s types.CareerScope, p *types.CareerNativePolicy) (*types.CareerNativeAuthorizedSource, error) {
	if p.Scope != types.CareerNativePrivateScope || p.Status != "active" || p.Generation != 1 {
		return nil, types.ErrCareerNotFound
	}
	m, e := extractionMember(tx, s)
	if e != nil {
		return nil, e
	}
	if m.MembershipID != p.MembershipID || !m.MembershipUpdatedAt.Equal(p.MembershipUpdatedAt) || !m.UserUpdatedAt.Equal(p.UserUpdatedAt) {
		return nil, types.ErrCareerForbidden
	}
	var b types.CareerNativeSourceBinding
	if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "SHARE"}).Where("policy_id=? AND generation=?", p.ID, p.Generation).Take(&b).Error; e != nil {
		return nil, structureNotFound(e)
	}
	source, e := structureSource(tx, s, b.DocumentKind, b.DocumentID, b.VersionID, b.ExtractionRunID)
	if e != nil {
		return nil, e
	}
	if source.Basis.SourceSHA256 != b.SourceSHA256 || source.Basis.TextSHA256 != b.TextSHA256 || source.Basis.SourceProvenance != b.SourceProvenance || !reflect.DeepEqual(source.Basis.ParserVersion, b.ParserVersion) {
		return nil, types.ErrCareerConflict
	}
	return &types.CareerNativeAuthorizedSource{Policy: *p, Binding: b, Source: *source}, nil
}
func nativePolicyFingerprint(in types.CareerNativePolicyCreate) string {
	raw, _ := json.Marshal(struct {
		Kind, Document, Version string
		Extraction              *string
	}{in.DocumentKind, in.DocumentID, in.VersionID, in.ExtractionRunID})
	return structureDigest(string(raw))
}
func (r *careerNativePrivateRepository) CreatePolicy(ctx context.Context, in types.CareerNativePolicyCreate) (out *types.CareerNativePolicy, err error) {
	if !in.ExplicitConfirm || !structureID(in.DocumentID) || !structureID(in.VersionID) || !validExtractionDigest(in.RequestKey) || (in.DocumentKind != "resume" && in.DocumentKind != "job") {
		return nil, types.ErrCareerNativeInvalid
	}
	if (in.DocumentKind == "resume" && (in.ExtractionRunID == nil || !structureID(*in.ExtractionRunID))) || (in.ExtractionRunID != nil && !structureID(*in.ExtractionRunID)) {
		return nil, types.ErrCareerNativeInvalid
	}
	fingerprint := nativePolicyFingerprint(in)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var receipt types.CareerNativePolicyReceipt
		e := documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&receipt).Error
		if e == nil {
			if receipt.PolicyID == nil || receipt.Fingerprint == "" {
				return types.ErrCareerNotFound
			}
			if receipt.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			p, e := nativePolicyFind(tx, s, *receipt.PolicyID)
			if e != nil {
				return e
			}
			if _, e = nativePolicySource(tx, s, p); e != nil {
				return e
			}
			out = p
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerNativePolicyReceipt{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerNativePrivateMaxPolicies {
			return types.ErrCareerNativeLimit
		}
		source, e := structureSource(tx, s, in.DocumentKind, in.DocumentID, in.VersionID, in.ExtractionRunID)
		if e != nil {
			return e
		}
		var binding types.CareerNativeSourceBinding
		e = documentScope(tx, s).Where("document_id=? AND version_id=? AND extraction_run_id IS NOT DISTINCT FROM ?::uuid", in.DocumentID, in.VersionID, in.ExtractionRunID).Take(&binding).Error
		if e == nil {
			p, e := nativePolicyFind(tx, s, binding.PolicyID)
			if e != nil {
				return e
			}
			if _, e = nativePolicySource(tx, s, p); e != nil {
				return e
			}
			out = p
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		} else {
			if e = documentScope(tx, s).Model(&types.CareerNativePolicy{}).Count(&count).Error; e != nil {
				return e
			}
			if count >= types.CareerNativePrivateMaxPolicies {
				return types.ErrCareerNativeLimit
			}
			if e = documentScope(tx, s).Model(&types.CareerNativePolicy{}).Where("status='active'").Count(&count).Error; e != nil {
				return e
			}
			if count >= types.CareerNativePrivateMaxActive {
				return types.ErrCareerNativeLimit
			}
			m, e := extractionMember(tx, s)
			if e != nil {
				return e
			}
			now := time.Now().UTC().Truncate(time.Microsecond)
			p := &types.CareerNativePolicy{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Scope: types.CareerNativePrivateScope, Generation: 1, Status: "active", MembershipID: m.MembershipID, MembershipUpdatedAt: m.MembershipUpdatedAt, UserUpdatedAt: m.UserUpdatedAt, CreatedAt: now}
			if e = tx.Create(p).Error; e != nil {
				return e
			}
			b := types.CareerNativeSourceBinding{PolicyID: p.ID, Generation: 1, TenantID: s.TenantID, SubjectID: s.SubjectID, DocumentKind: in.DocumentKind, DocumentID: in.DocumentID, VersionID: in.VersionID, ExtractionRunID: in.ExtractionRunID, ParserVersion: source.Basis.ParserVersion, SourceSHA256: source.Basis.SourceSHA256, TextSHA256: source.Basis.TextSHA256, SourceProvenance: source.Basis.SourceProvenance}
			if e = tx.Create(&b).Error; e != nil {
				return e
			}
			out = p
		}
		receipt = types.CareerNativePolicyReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fingerprint, PolicyID: &out.ID}
		return tx.Create(&receipt).Error
	})
	return
}
func (r *careerNativePrivateRepository) GetPolicy(ctx context.Context, id string) (out *types.CareerNativePolicy, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		p, e := nativePolicyFind(tx, s, id)
		if e != nil {
			return e
		}
		if p.Status == "active" {
			if _, e = nativePolicySource(tx, s, p); e != nil {
				return e
			}
		}
		out = p
		return nil
	})
	return
}
func (r *careerNativePrivateRepository) ListPolicies(ctx context.Context, limit, offset int) (out []types.CareerNativePolicy, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, types.ErrCareerNativeInvalid
	}
	out = []types.CareerNativePolicy{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := documentScope(tx, s).Model(&types.CareerNativePolicy{})
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		if e := q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&out).Error; e != nil {
			return e
		}
		for i := range out {
			if out[i].Status == "active" {
				if _, e := nativePolicySource(tx, s, &out[i]); e != nil {
					return e
				}
			}
		}
		return nil
	})
	return
}
func (r *careerNativePrivateRepository) TombstonePolicy(ctx context.Context, id string, expected int64) (out *types.CareerNativePolicy, err error) {
	if expected < 1 || expected > 2 {
		return nil, types.ErrCareerNativeInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		p, e := nativePolicyFind(tx, s, id)
		if e != nil {
			return e
		}
		if p.Generation != expected {
			return types.ErrCareerConflict
		}
		if p.Status == "tombstoned" {
			out = p
			return nil
		}
		// Current exact owner can revoke privacy authority despite old source/member snapshot.
		result := documentScope(tx, s).Where("policy_id=? AND generation=?", p.ID, p.Generation).Delete(&types.CareerNativeSourceBinding{})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		p, e = nativePolicyFind(tx, s, id)
		if e != nil {
			return e
		}
		if p.Status != "tombstoned" || p.Generation != 2 {
			return types.ErrCareerConflict
		}
		out = p
		return nil
	})
	return
}
func (r *careerNativePrivateRepository) WithAuthorizedSources(ctx context.Context, selections []types.CareerNativeSourceSelection, fn func(*gorm.DB, []types.CareerNativeAuthorizedSource) error) error {
	if len(selections) > types.CareerNativePrivateMaxSelection || fn == nil {
		return types.ErrCareerNativeInvalid
	}
	seen := map[string]bool{}
	for _, sel := range selections {
		if !structureID(sel.PolicyID) || sel.Generation != 1 || seen[sel.PolicyID] {
			return types.ErrCareerNativeInvalid
		}
		seen[sel.PolicyID] = true
	}
	// Fixed operation is native_pg_keyword_search only, never a publication/model capability.
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return r.owned(bounded, func(tx *gorm.DB, s types.CareerScope) error {
		if len(selections) == 0 {
			return nil
		} // Never call the engine with a wildcard empty selection.
		views := make([]types.CareerNativeAuthorizedSource, 0, len(selections))
		for _, sel := range selections {
			p, e := nativePolicyFind(tx, s, sel.PolicyID)
			if e != nil {
				return e
			}
			if p.Generation != sel.Generation {
				return types.ErrCareerConflict
			}
			v, e := nativePolicySource(tx, s, p)
			if e != nil {
				return e
			}
			views = append(views, *v)
		}
		if e := fn(tx, views); e != nil {
			return e
		}
		if e := bounded.Err(); e != nil {
			return e
		}
		// Callback outputs must be discarded by caller if ANY final validation fails.
		for _, sel := range selections {
			p, e := nativePolicyFind(tx, s, sel.PolicyID)
			if e != nil {
				return e
			}
			if p.Generation != sel.Generation {
				return types.ErrCareerConflict
			}
			if _, e = nativePolicySource(tx, s, p); e != nil {
				return e
			}
		}
		return nil
	})
}
func (r *careerNativePrivateRepository) PendingPurges(ctx context.Context, limit int) (out []types.CareerNativePurgeIntent, err error) {
	if limit < 1 || limit > 100 {
		return nil, types.ErrCareerNativeInvalid
	}
	out = []types.CareerNativePurgeIntent{}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		return documentScope(tx, s).Where("state='pending'").Order("created_at,id").Limit(limit).Find(&out).Error
	})
	return
}
