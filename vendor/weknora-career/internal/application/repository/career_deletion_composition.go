package repository

import (
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// IDs alone do not capture a send, a new review or accepted wording. Bind body
// hashes so old deletion approval cannot cover materially different history.
// No body or lease token enters the public deletion preview.
func deletionCompositionPins(tx *gorm.DB, s types.CareerScope, ids []string, out *types.CareerDeletionImpactPreview, add func(types.CareerDeletionImpactItem) error) ([]map[string]any, error) {
	pins := []map[string]any{}
	if len(ids) == 0 {
		return pins, nil
	}
	var intents []types.CareerGenerationIntent
	var runs []types.CareerGenerationRun
	var proposals []types.CareerGenerationProposal
	var approved []types.CareerApprovedComposition
	limit := types.CareerDeletionMaxImpactItems + 1
	if e := documentScope(tx, s).Where("composition_id IN ?", ids).Order("id").Limit(limit).Find(&intents).Error; e != nil {
		return nil, e
	}
	if e := documentScope(tx, s).Where("composition_id IN ?", ids).Order("id").Limit(limit).Find(&runs).Error; e != nil {
		return nil, e
	}
	if e := documentScope(tx, s).Where("composition_id IN ?", ids).Order("run_id").Limit(limit).Find(&proposals).Error; e != nil {
		return nil, e
	}
	if e := documentScope(tx, s).Where("composition_id IN ?", ids).Order("id").Limit(limit).Find(&approved).Error; e != nil {
		return nil, e
	}
	sentRuns := map[string]bool{}
	for _, run := range runs {
		sentRuns[run.ID] = run.SendConsumedAt != nil
	}
	for _, v := range intents {
		// Intent consumption only queues work. Delivery risk starts when the
		// associated run consumes its separate durable send authorization.
		sent := v.RunID != nil && sentRuns[*v.RunID]
		if e := add(types.CareerDeletionImpactItem{Kind: "composition_intent", ID: v.ID, Revision: int64(v.BoundaryRevision), CreatedAt: v.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: sent}); e != nil {
			return nil, e
		}
		out.Counts.DisclosureSnapshots++
		if v.ConsumedAt == nil {
			out.Counts.PendingIntents++
		}
		pins = append(pins, map[string]any{"kind": "composition_intent", "id": v.ID, "operation": v.Operation, "targets": v.RewriteTargetIDs, "base": v.BaseApprovedID, "payload": v.PayloadDigest, "protocol": v.ProtocolDigest, "model": v.ModelDigest, "expires_at": v.ExpiresAt, "consumed_at": v.ConsumedAt, "run_id": v.RunID, "slot_epoch": v.ExpectedSlotEpoch, "slot_head": v.ExpectedHeadRunID})
	}
	runIDs := make([]string, 0, len(runs))
	for _, v := range runs {
		runIDs = append(runIDs, v.ID)
		if e := add(types.CareerDeletionImpactItem{Kind: "composition_run", ID: v.ID, Revision: int64(v.BoundaryRevision), CreatedAt: v.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: v.SendConsumedAt != nil}); e != nil {
			return nil, e
		}
		if v.Status == types.CareerGenerationUnknown {
			out.Counts.UnknownRuns++
		}
		if v.Status == types.CareerGenerationQueued || v.Status == types.CareerGenerationRunning {
			out.Counts.PendingRuns++
		}
		pins = append(pins, map[string]any{"kind": "composition_run", "id": v.ID, "operation": v.Operation, "targets": v.RewriteTargetIDs, "base": v.BaseApprovedID, "revision": v.BoundaryRevision, "status": v.Status, "error": v.ErrorCode, "has_proposal": v.HasProposal, "consumed_at": v.SendConsumedAt, "deadline": v.DeadlineAt, "lease": v.LeaseToken, "payload": v.PayloadDigest, "protocol": v.ProtocolDigest, "model": v.ModelDigest, "membership": v.MembershipID, "membership_updated_at": v.MembershipUpdatedAt, "user_updated_at": v.UserUpdatedAt})
	}
	for _, v := range proposals {
		if e := add(types.CareerDeletionImpactItem{Kind: "composition_proposal", ID: v.RunID, Revision: int64(v.BoundaryRevision), CreatedAt: v.CreatedAt, Action: "delete"}); e != nil {
			return nil, e
		}
		out.Counts.Outputs++
		pins = append(pins, map[string]any{"kind": "composition_proposal", "id": v.RunID, "digest": structureDigest(string(v.CanonicalJSON)), "bytes": v.ByteSize})
	}
	var reviews []types.CareerProposalReview
	if len(runIDs) > 0 {
		if e := documentScope(tx, s).Where("run_id IN ?", runIDs).Order("run_id,revision").Limit(limit).Find(&reviews).Error; e != nil {
			return nil, e
		}
	}
	if len(reviews) > types.CareerDeletionMaxImpactItems {
		return nil, types.ErrCareerMemoryContextLimit
	}
	for _, v := range reviews {
		raw, e := json.Marshal(v.Decisions)
		if e != nil {
			return nil, e
		}
		pins = append(pins, map[string]any{"kind": "composition_review", "id": v.RunID, "revision": v.Revision, "digest": structureDigest(string(raw)), "created_at": v.CreatedAt})
	}
	for _, v := range approved {
		if e := add(types.CareerDeletionImpactItem{Kind: "approved_composition", ID: v.ID, Revision: int64(v.ReviewRevision), CreatedAt: v.CreatedAt, Action: "delete"}); e != nil {
			return nil, e
		}
		order, e := json.Marshal(v.BlockOrder)
		if e != nil {
			return nil, e
		}
		pins = append(pins, map[string]any{"kind": "approved_composition", "id": v.ID, "run_id": v.RunID, "operation": v.Operation, "review_revision": v.ReviewRevision, "boundary_revision": v.BoundaryRevision, "base": v.BaseApprovedID, "order_digest": structureDigest(string(order)), "rewrite_digest": v.RewriteDigest, "actual_body_digest": structureDigest(string(v.RewriteJSON)), "bytes": v.RewriteByteSize})
	}
	return pins, nil
}
