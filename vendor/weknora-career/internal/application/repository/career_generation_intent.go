package repository

import (
	"context"
	"encoding/json"
	"net/url"
	"reflect"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerGenerationIntentRepository struct{ db *gorm.DB }

func NewCareerGenerationIntentRepository(db *gorm.DB) interfaces.CareerGenerationIntentRepository {
	return &careerGenerationIntentRepository{db}
}
func intentText(s string, max int) bool {
	return s != "" && len(s) <= max && utf8.ValidString(s) && strings.TrimSpace(s) == s && !strings.ContainsFunc(s, unicode.IsControl)
}
func intentDestination(s string) bool {
	if !intentText(s, 2048) {
		return false
	}
	u, e := url.Parse(s)
	return e == nil && (u.Scheme == "https" || u.Scheme == "http") && u.Host != "" && u.User == nil && u.RawQuery == "" && !u.ForceQuery && u.Fragment == "" && u.Opaque == ""
}
func (r *careerGenerationIntentRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerCompositionRepository{r.db}).transaction(ctx, fn)
}
func intentFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerGenerationIntent, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerGenerationIntent
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func intentView(tx *gorm.DB, s types.CareerScope, row *types.CareerGenerationIntent, now time.Time) (*types.CareerGenerationIntentView, error) {
	if row.Operation == types.CareerGenerationRewrite && row.ConsumedAt != nil {
		// A consumed consent is history, not permission to transmit again. Do not
		// require a live deployment/model or republish its private prompt.
		base, e := compositionFind(tx, s, row.CompositionID)
		if e != nil {
			return nil, e
		}
		if _, _, e = compositionLive(tx, s, base); e != nil {
			return nil, e
		}
		return &types.CareerGenerationIntentView{Operation: row.Operation, RewriteTargetIDs: append([]string(nil), row.RewriteTargetIDs...), BaseApprovedID: row.BaseApprovedID, RunID: row.RunID, ID: row.ID, CompositionID: row.CompositionID, BoundaryRevision: row.BoundaryRevision, ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(), Consumed: true, ParentRunID: row.ParentRunID, PriorDeliveryMayHaveOccurred: row.PriorDeliveryMayHaveOccurred, IncludeRewriteReason: row.IncludeRewriteReason}, nil
	}
	member, e := extractionMember(tx, s)
	if e != nil {
		return nil, e
	}
	if member.MembershipID != row.MembershipID || !member.MembershipUpdatedAt.Equal(row.MembershipUpdatedAt) || !member.UserUpdatedAt.Equal(row.UserUpdatedAt) {
		return nil, types.ErrCareerConflict
	}
	if row.ConsumedAt == nil && !row.ExpiresAt.After(now) {
		return nil, types.ErrCareerConflict
	}
	seed := &types.CareerGenerationRun{TenantID: s.TenantID, SubjectID: s.SubjectID, CompositionID: row.CompositionID, BoundaryRevision: row.BoundaryRevision, PayloadDigest: row.PayloadDigest, Operation: row.Operation, RewriteTargetIDs: row.RewriteTargetIDs, BaseApprovedID: row.BaseApprovedID, ProtocolDigest: row.ProtocolDigest, IncludeRewriteReason: row.IncludeRewriteReason}
	material, e := generationMaterialSource(tx, seed, true, map[string]bool{})
	if e != nil {
		return nil, e
	}
	if row.Operation == types.CareerGenerationRewrite {
		return generationRewriteView(row, material)
	}
	payload, e := json.Marshal(material.ordering.ModelInput())
	if e != nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	return &types.CareerGenerationIntentView{ID: row.ID, CompositionID: row.CompositionID, BoundaryRevision: row.BoundaryRevision, ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, ExactPayload: payload, CreatedAt: row.CreatedAt.UTC(), ExpiresAt: row.ExpiresAt.UTC(), Consumed: row.ConsumedAt != nil, ParentRunID: row.ParentRunID, PriorDeliveryMayHaveOccurred: row.PriorDeliveryMayHaveOccurred, IncludeRewriteReason: row.IncludeRewriteReason}, nil
}
func (r *careerGenerationIntentRepository) Issue(ctx context.Context, in types.CareerGenerationIntentIssue) (out *types.CareerGenerationIntentView, err error) {
	if !generationRewriteOptions(in.Operation, in.RewriteTargetIDs, in.BaseApprovedID, "", false, in.IncludeRewriteReason) || !structureID(in.CompositionID) || in.BoundaryRevision < 2 || in.BoundaryRevision > 50 || !intentText(in.ModelID, 256) || !validExtractionDigest(in.ModelDigest) || !intentText(in.Provider, 64) || !intentText(in.ModelName, 256) || !intentDestination(in.Destination) || (in.ParentRunID != "" && !structureID(in.ParentRunID)) {
		return nil, types.ErrCareerGenerationInvalid
	}
	now := extractionNow(in.Now)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		member, e := extractionMember(tx, s)
		if e != nil {
			return e
		}
		base, e := compositionFind(tx, s, in.CompositionID)
		if e != nil {
			return e
		}
		if base.CurrentRevision != in.BoundaryRevision {
			return types.ErrCareerConflict
		}
		c, e := compositionRead(tx, s, base, in.BoundaryRevision)
		if e != nil {
			return e
		}
		sources, _, e := compositionLive(tx, s, base)
		if e != nil {
			return e
		}
		payload, protocol := "", ""
		if in.Operation == types.CareerGenerationRewrite {
			material, digest, e := generationNewRewriteMaterial(tx, s, in.CompositionID, in.BoundaryRevision, in.RewriteTargetIDs, in.BaseApprovedID, in.IncludeRewriteReason)
			if e != nil {
				return e
			}
			payload, protocol = material.payload(), digest
		} else {
			p, e := generationPrepared(sources, c.BoundaryReview)
			if e != nil {
				return e
			}
			payload = generationPayload(p)
		}
		slot, e := generationSlot(tx, s, in.CompositionID, in.Operation)
		if e != nil {
			return e
		}
		warning, e := generationSlotPermission(tx, s, slot, in.ParentRunID, in.BoundaryRevision, now)
		if e != nil {
			return e
		}
		// Abandoned expired previews carry no consent or model delivery. Reclaim
		// only these under the owner lock; consumed history and durable generation
		// receipts are never pruned or reset by preview creation.
		if e = documentScope(tx, s).Where("consumed_at IS NULL AND expires_at<=?", now).Delete(&types.CareerGenerationIntent{}).Error; e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerGenerationIntent{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerGenerationMaxOwnerIntents {
			return types.ErrCareerGenerationLimit
		}
		row := &types.CareerGenerationIntent{Operation: in.Operation, RewriteTargetIDs: append([]string(nil), in.RewriteTargetIDs...), BaseApprovedID: in.BaseApprovedID, ProtocolDigest: protocol, IncludeRewriteReason: in.IncludeRewriteReason, ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, CompositionID: in.CompositionID, BoundaryRevision: in.BoundaryRevision, ModelID: in.ModelID, ModelDigest: in.ModelDigest, PayloadDigest: payload, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(types.CareerGenerationIntentTTL)}
		epoch := slot.Epoch
		row.ExpectedSlotEpoch = &epoch
		row.ExpectedHeadRunID = slot.HeadRunID
		row.PriorDeliveryMayHaveOccurred = warning
		if in.ParentRunID != "" {
			previous, e := generationFind(tx, s, in.ParentRunID)
			if e != nil {
				return e
			}
			if !types.CareerGenerationTerminal(previous.Status) || (in.Operation == "" && previous.Status == types.CareerGenerationSucceeded && previous.BoundaryRevision == in.BoundaryRevision) || previous.CompositionID != in.CompositionID || previous.Operation != in.Operation || previous.Attempt >= types.CareerGenerationMaxAttempts {
				return types.ErrCareerConflict
			}
			row.ParentRunID = &previous.ID
			row.PriorDeliveryMayHaveOccurred = previous.SendConsumedAt != nil
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		out, e = intentView(tx, s, row, now)
		return e
	})
	return
}
func (r *careerGenerationIntentRepository) Get(ctx context.Context, id string, now time.Time) (out *types.CareerGenerationIntentView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := intentFind(tx, s, id)
		if e != nil {
			return e
		}
		out, e = intentView(tx, s, row, extractionNow(now))
		return e
	})
	return
}
func (r *careerGenerationIntentRepository) Confirm(ctx context.Context, in types.CareerGenerationIntentConfirm) (out *types.CareerGenerationRun, err error) {
	if !in.Approved || !validExtractionDigest(in.RequestKey) {
		return nil, types.ErrCareerGenerationInvalid
	}
	now := extractionNow(in.Now)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := intentFind(tx, s, in.IntentID)
		if e != nil {
			return e
		}
		if row.Operation == types.CareerGenerationRewrite && row.ConsumedAt != nil {
			if row.RequestKey == nil || *row.RequestKey != in.RequestKey || row.RunID == nil {
				return types.ErrCareerConflict
			}
			if _, e = intentView(tx, s, row, now); e != nil {
				return e
			}
			out, e = generationFind(tx, s, *row.RunID)
			if e != nil {
				return e
			}
			if out.IncludeRewriteReason != row.IncludeRewriteReason || out.Operation != row.Operation || out.CompositionID != row.CompositionID || out.BoundaryRevision != row.BoundaryRevision || out.PayloadDigest != row.PayloadDigest || out.ProtocolDigest != row.ProtocolDigest || out.ModelID != row.ModelID || out.ModelDigest != row.ModelDigest || out.ConsentDigest != structureDigest("career-generation-intent:"+row.ID) || !reflect.DeepEqual(out.RewriteTargetIDs, row.RewriteTargetIDs) || !reflect.DeepEqual(out.BaseApprovedID, row.BaseApprovedID) {
				return types.ErrCareerConflict
			}
			return nil
		}
		if !validExtractionDigest(in.CurrentModelDigest) {
			return types.ErrCareerGenerationInvalid
		}
		if _, e = intentView(tx, s, row, now); e != nil {
			return e
		}
		if row.ModelDigest != in.CurrentModelDigest {
			return types.ErrCareerConflict
		}
		if row.ConsumedAt != nil {
			if row.RequestKey == nil || *row.RequestKey != in.RequestKey || row.RunID == nil {
				return types.ErrCareerConflict
			}
			out, e = generationFind(tx, s, *row.RunID)
			return e
		}
		if row.ExpectedSlotEpoch == nil {
			return types.ErrCareerGenerationDisclosureStale
		}
		parent := ""
		if row.ParentRunID != nil {
			parent = *row.ParentRunID
		}
		// A nested GORM savepoint shares the outer transaction. Run insertion and
		// intent consumption either both commit or both roll back, including quota,
		// source/membership changes, SQL failures and concurrent duplicate confirms.
		out, e = (&careerGenerationRepository{tx}).Create(ctx, types.CareerGenerationCreate{CompositionID: row.CompositionID, BoundaryRevision: row.BoundaryRevision, ModelID: row.ModelID, ModelDigest: row.ModelDigest, PayloadDigest: row.PayloadDigest, ConsentDigest: structureDigest("career-generation-intent:" + row.ID), RequestKey: in.RequestKey, ParentRunID: parent, Now: now, ExpectedSlotEpoch: row.ExpectedSlotEpoch, ExpectedHeadRunID: row.ExpectedHeadRunID, PriorDeliveryMayHaveOccurred: row.PriorDeliveryMayHaveOccurred, Operation: row.Operation, RewriteTargetIDs: row.RewriteTargetIDs, BaseApprovedID: row.BaseApprovedID, ProtocolDigest: row.ProtocolDigest, IncludeRewriteReason: row.IncludeRewriteReason})
		if e != nil {
			return e
		}
		result := documentScope(tx, s).Model(&types.CareerGenerationIntent{}).Where("id=? AND consumed_at IS NULL", row.ID).Updates(map[string]any{"consumed_at": now, "request_key": in.RequestKey, "run_id": out.ID})
		if result.Error != nil {
			return result.Error
		}
		if result.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
	return
}
