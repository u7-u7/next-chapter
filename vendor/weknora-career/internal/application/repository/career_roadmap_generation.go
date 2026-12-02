package repository

import (
	"context"
	"encoding/json"
	"errors"
	model "github.com/Tencent/WeKnora/internal/application/careerroadmapmodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"slices"
	"time"
)

type careerRoadmapGenerationRepository struct{ db *gorm.DB }

func NewCareerRoadmapGenerationRepository(db *gorm.DB) interfaces.CareerRoadmapGenerationRepository {
	return &careerRoadmapGenerationRepository{db}
}
func (r *careerRoadmapGenerationRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func (r *careerRoadmapGenerationRepository) Authorize(ctx context.Context) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error { _, e := extractionMember(tx, s); return e })
}
func rgFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerRoadmapGenerationRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerRoadmapGenerationRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
	return &row, structureNotFound(e)
}
func rgInput(tx *gorm.DB, s types.CareerScope, id string, revision int64, adjustmentTaskIDs []string) (*types.CareerRoadmapGenerationInput, error) {
	row, e := roadmapFind(tx, s, id)
	if e != nil {
		return nil, e
	}
	if row.CurrentRevision != revision {
		return nil, types.ErrCareerConflict
	}
	view, e := roadmapRead(tx, s, row, revision)
	if e != nil {
		return nil, e
	}
	if view.SourceState.Changed {
		return nil, types.ErrCareerConflict
	}
	input := &types.CareerRoadmapGenerationInput{Snapshot: view.CareerRoadmapSnapshot, Evidence: []types.CareerRoadmapGenerationEvidence{}, AdjustmentTaskIDs: slices.Clone(adjustmentTaskIDs)}
	for _, ref := range roadmapRefs(view.CareerRoadmapPlanContent) {
		evidence, e := roadmapEvidence(tx, s, ref)
		if e != nil {
			return nil, e
		}
		input.Evidence = append(input.Evidence, *evidence)
	}
	b, e := json.Marshal(input)
	if e != nil {
		return nil, e
	}
	if len(b) > types.CareerRoadmapMaxSnapshotBytes {
		return nil, types.ErrCareerRoadmapLimit
	}
	return input, nil
}
func rgFresh(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapGenerationRecord) error {
	if e := igMember(tx, s, row.MembershipID, row.MembershipUpdatedAt, row.UserUpdatedAt); e != nil {
		return e
	}
	// Freshness must reconstruct the original local scope, never silently widen a
	// selected-task proposal to the legacy whole-plan protocol on recovery.
	input, e := rgInput(tx, s, row.RoadmapID, row.BaseRevision, row.Input.AdjustmentTaskIDs)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(*input, row.Input) {
		return types.ErrCareerConflict
	}
	messages, e := model.Messages(*input)
	if e != nil {
		return types.ErrCareerConflict
	}
	payload, e := model.PayloadDigest(*input)
	if e != nil {
		return types.ErrCareerConflict
	}
	protocol, e := model.ProtocolDigest(*input)
	if e != nil {
		return types.ErrCareerConflict
	}
	if !reflect.DeepEqual(messages, row.Messages) || payload != row.PayloadDigest || protocol != row.ProtocolDigest {
		return types.ErrCareerConflict
	}
	return nil
}
func rgSettle(tx *gorm.DB, s types.CareerScope, row *types.CareerRoadmapGenerationRecord, now time.Time) error {
	if row.Status != "running" && row.Status != "awaiting_consent" && row.Status != "succeeded" {
		return nil
	}
	code := ""
	if row.Status == "running" && row.ConsumedAt != nil {
		allowed, e := careerContinueModelRequest(tx, s, "roadmap", row.ID)
		if e != nil {
			return e
		}
		if !allowed {
			code = "configuration_changed"
		}
	}
	if row.Status == "running" && (row.DeadlineAt == nil || !now.Before(*row.DeadlineAt)) {
		code = "delivery_unknown"
	}
	if row.Status == "awaiting_consent" && !now.Before(row.ExpiresAt) {
		code = "intent_expired"
	}
	if code == "" {
		if e := rgFresh(tx, s, row); e != nil {
			if errors.Is(e, types.ErrCareerConflict) || errors.Is(e, types.ErrCareerNotFound) || errors.Is(e, types.ErrCareerForbidden) {
				code = "source_or_membership_changed"
			} else {
				return e
			}
		}
	}
	if code == "" {
		return nil
	}
	row.SafeCode = code
	row.Status = "failed"
	row.Proposal = nil
	if row.ConsumedAt != nil {
		row.Status = "unknown"
		row.DeliveryUnknown = true
	}
	row.UpdatedAt = now
	return tx.Save(row).Error
}

// Settle all expired owner sends before quota checks. This never authorizes resend;
// crashed runs on another roadmap must not permanently occupy owner admission.
func rgSettleOwnerDeadlines(tx *gorm.DB, s types.CareerScope, now time.Time) error {
	return documentScope(tx, s).Model(&types.CareerRoadmapGenerationRecord{}).Where("status='running' AND deadline_at<=?", now).Updates(map[string]any{"status": "unknown", "safe_code": "delivery_unknown", "delivery_unknown": true, "updated_at": now}).Error
}
func (r *careerRoadmapGenerationRepository) IssueIntent(ctx context.Context, in types.CareerRoadmapGenerationIssue) (out *types.CareerRoadmapGenerationRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := rgSettleOwnerDeadlines(tx, s, in.Now); e != nil {
			return e
		}
		input, e := rgInput(tx, s, in.RoadmapID, in.ExpectedRevision, in.AdjustmentTaskIDs)
		if e != nil {
			return e
		}
		member, e := extractionMember(tx, s)
		if e != nil {
			return e
		}
		var total int64
		if e = documentScope(tx, s).Model(&types.CareerRoadmapGenerationRecord{}).Count(&total).Error; e != nil {
			return e
		}
		if total >= 100 {
			return types.ErrCareerRoadmapLimit
		}
		var prior []types.CareerRoadmapGenerationRecord
		if e = documentScope(tx, s).Where("roadmap_id=?", in.RoadmapID).Order("created_at").Find(&prior).Error; e != nil {
			return e
		}
		if len(prior) >= 50 {
			return types.ErrCareerRoadmapLimit
		}
		warning := false
		for i := range prior {
			v := &prior[i]
			if e = rgSettle(tx, s, v, in.Now); e != nil {
				return e
			}
			warning = warning || v.DeliveryUnknown || v.DeliveryWarning
			if v.Status == "running" {
				return types.ErrCareerConflict
			}
			if v.Status == "awaiting_consent" {
				v.Status = "cancelled"
				v.SafeCode = "superseded"
				v.UpdatedAt = in.Now
				if e = tx.Save(v).Error; e != nil {
					return e
				}
			}
		}
		// Owner advisory lock inherited from structureLock bounds concurrent owner runs.
		var active int64
		if e = documentScope(tx, s).Model(&types.CareerRoadmapGenerationRecord{}).Where("status='running'").Count(&active).Error; e != nil {
			return e
		}
		if active >= 2 {
			return types.ErrCareerRoadmapLimit
		}
		messages, e := model.Messages(*input)
		if e != nil {
			return e
		}
		payload, e := model.PayloadDigest(*input)
		if e != nil {
			return e
		}
		protocol, e := model.ProtocolDigest(*input)
		if e != nil {
			return e
		}
		out = &types.CareerRoadmapGenerationRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, RoadmapID: in.RoadmapID, BaseRevision: in.ExpectedRevision, ModelID: in.ModelID, ModelDigest: in.ModelDigest, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, PayloadDigest: payload, ProtocolDigest: protocol, Input: *input, Messages: messages, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, Status: "awaiting_consent", DeliveryWarning: warning, ExpiresAt: in.Now.Add(5 * time.Minute), CreatedAt: in.Now, UpdatedAt: in.Now}
		return tx.Create(out).Error
	})
	return
}
func (r *careerRoadmapGenerationRepository) Get(ctx context.Context, id string, now time.Time) (out *types.CareerRoadmapGenerationRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = rgFind(tx, s, id)
		if e != nil {
			return e
		}
		return rgSettle(tx, s, out, now)
	})
	return
}
func (r *careerRoadmapGenerationRepository) Confirm(ctx context.Context, in types.CareerRoadmapGenerationConfirm) (out *types.CareerRoadmapGenerationRecord, fresh bool, err error) {
	var post error
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := rgSettleOwnerDeadlines(tx, s, in.Now); e != nil {
			return e
		}
		if !validExtractionDigest(in.RequestKey) || in.Timeout < time.Second || in.Timeout > 30*time.Second {
			return types.ErrCareerRoadmapInvalid
		}
		var receipt types.CareerRoadmapGenerationReceipt
		e := documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&receipt).Error
		if e == nil {
			if receipt.IntentID != in.IntentID {
				return types.ErrCareerConflict
			}
			if receipt.RunID == nil {
				return types.ErrCareerNotFound
			}
			out, e = rgFind(tx, s, *receipt.RunID)
			if e != nil {
				return e
			}
			return rgSettle(tx, s, out, in.Now)
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		out, e = rgFind(tx, s, in.IntentID)
		if e != nil {
			return e
		}
		if e = rgSettle(tx, s, out, in.Now); e != nil {
			return e
		}
		if out.ConsumedAt != nil {
			return nil
		} // Another key cannot authorize a second send.
		if out.Status != "awaiting_consent" || out.ModelDigest != in.ModelDigest {
			post = types.ErrCareerConflict
			return nil
		}
		var active int64
		if e = documentScope(tx, s).Model(&types.CareerRoadmapGenerationRecord{}).Where("status='running'").Count(&active).Error; e != nil {
			return e
		}
		if active >= 2 {
			return types.ErrCareerRoadmapLimit
		}
		var receipts int64
		if e = documentScope(tx, s).Model(&types.CareerRoadmapGenerationReceipt{}).Count(&receipts).Error; e != nil {
			return e
		}
		if receipts >= 1000 {
			return types.ErrCareerRoadmapLimit
		}
		deadline := in.Now.Add(in.Timeout)
		code, e := careerAdmitModelRequest(tx, s, "roadmap", out.ID, out.ModelID, false)
		if e != nil {
			return e
		}
		if code != "" {
			out.Status = "failed"
			out.SafeCode = code
			out.UpdatedAt = in.Now
			if e = tx.Save(out).Error; e != nil {
				return e
			}
			post = types.ErrCareerConflict
			return nil
		}
		out.ConsumedAt = &in.Now
		out.DeadlineAt = &deadline
		out.Status = "running"
		out.UpdatedAt = in.Now
		if e = tx.Save(out).Error; e != nil {
			return e
		}
		receipt = types.CareerRoadmapGenerationReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, IntentID: out.ID, RunID: &out.ID}
		if e = tx.Create(&receipt).Error; e != nil {
			return e
		}
		fresh = true
		return nil
	})
	if err == nil {
		err = post
	}
	return
}
func (r *careerRoadmapGenerationRepository) Continue(ctx context.Context, id string, now time.Time) (ok bool, err error) {
	row, e := r.Get(ctx, id, now)
	if e != nil {
		return false, e
	}
	return row.Status == "running", nil
}
func (r *careerRoadmapGenerationRepository) Complete(ctx context.Context, id string, proposal *types.CareerRoadmapPlanContent, code string, now time.Time) (out *types.CareerRoadmapGenerationRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = rgFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = rgSettle(tx, s, out, now); e != nil {
			return e
		}
		if out.Status != "running" {
			return nil
		}
		if proposal != nil {
			b, e := json.Marshal(proposal)
			if e != nil {
				return e
			}
			validated, e := model.ValidateOutput(out.Input, b)
			if e != nil {
				code = "invalid_model_output"
			} else {
				out.Proposal = validated
				out.Status = "succeeded"
			}
		}
		if out.Proposal == nil {
			out.Status = "unknown"
			out.DeliveryUnknown = true
			switch code {
			case "invalid_model_output", "model_unavailable", "model_transmission_not_authorized", "model_timeout", "model_canceled", "model_failed":
				out.SafeCode = code
			default:
				out.SafeCode = "model_failed"
			}
		}
		out.UpdatedAt = now
		return tx.Save(out).Error
	})
	return
}
func (r *careerRoadmapGenerationRepository) Cancel(ctx context.Context, id string, now time.Time) (out *types.CareerRoadmapGenerationRecord, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = rgFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = rgSettle(tx, s, out, now); e != nil {
			return e
		}
		if out.Status == "running" || out.Status == "awaiting_consent" {
			out.Status = "cancelled"
			out.SafeCode = "cancelled"
			out.DeliveryUnknown = out.ConsumedAt != nil
			out.UpdatedAt = now
			return tx.Save(out).Error
		}
		return nil
	})
	return
}
