package repository

import (
	"context"
	"encoding/json"
	"math"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func (r *careerRecallRepository) Consume(ctx context.Context, id, recipient, key string) (*types.CareerRecallDispatch, error) {
	if !validExtractionDigest(recipient) || !validExtractionDigest(key) {
		return nil, types.ErrCareerRecallInvalid
	}
	var out *types.CareerRecallDispatch
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, selected, e := recallAccess(tx, s, id, recipient)
		if e != nil || row == nil {
			return e
		}
		if row.SendConsumedAt != nil {
			if row.RequestKey == nil || *row.RequestKey != key {
				return types.ErrCareerConflict
			}
			out = &types.CareerRecallDispatch{View: *recallView(row, selected), Replayed: true}
			return nil
		}
		var used int64
		if e = documentScope(tx, s).Model(&careerRecallRecord{}).Where("request_key=?", key).Count(&used).Error; e != nil {
			return e
		}
		if used != 0 {
			return types.ErrCareerConflict
		}
		reason, e := careerAdmitModelRequest(tx, s, "openviking_recall", id, row.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return types.ErrCareerConflict
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		deadline := now.Add(20 * time.Second)
		if row.ExpiresAt.Before(deadline) {
			deadline = row.ExpiresAt
		}
		for _, memory := range selected {
			if memory.UseUntil.Before(deadline) {
				deadline = memory.UseUntil
			}
		}
		q := tx.Model(row).Where("status='awaiting_consent' AND expires_at>clock_timestamp() AND ?::timestamptz>clock_timestamp()", deadline).Updates(map[string]any{"status": "sending", "send_consumed_at": now, "deadline_at": deadline, "request_key": key})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		row.Status, row.SendConsumedAt, row.DeadlineAt, row.RequestKey = "sending", &now, &deadline, &key
		refs := make([]types.CareerRecallRef, 0, len(selected))
		for _, memory := range selected {
			refs = append(refs, types.CareerRecallRef{ProjectionID: memory.ProjectionID, MemoryID: memory.MemoryID, MemoryRevision: memory.MemoryRevision})
		}
		out = &types.CareerRecallDispatch{View: *recallView(row, selected), Text: row.QueryText, Refs: refs, DeadlineAt: deadline}
		return nil
	})
	if e == nil && out == nil {
		e = types.ErrCareerNotFound
	}
	return out, e
}
func recallSending(tx *gorm.DB, s types.CareerScope, row *careerRecallRecord) (bool, error) {
	if row.Status != "sending" {
		return false, nil
	}
	allowed, e := careerContinueModelRequest(tx, s, "openviking_recall", row.ID)
	if e != nil {
		return false, e
	}
	now, e := projectionNow(tx)
	if e != nil {
		return false, e
	}
	if !allowed || row.DeadlineAt == nil || !now.Before(*row.DeadlineAt) {
		return false, recallUnknown(tx, row, "configuration_changed")
	}
	return true, nil
}
func (r *careerRecallRepository) Check(ctx context.Context, id, recipient string) error {
	if !validExtractionDigest(recipient) {
		return types.ErrCareerRecallInvalid
	}
	valid := false
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, _, e := recallAccess(tx, s, id, recipient)
		if e != nil || row == nil {
			return e
		}
		valid, e = recallSending(tx, s, row)
		return e
	})
	if e == nil && !valid {
		e = types.ErrCareerConflict
	}
	return e
}
func (r *careerRecallRepository) Complete(ctx context.Context, id, recipient string, candidates []types.CareerRecallCandidate) error {
	if !validExtractionDigest(recipient) {
		return types.ErrCareerRecallInvalid
	}
	published := false
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, selected, e := recallAccess(tx, s, id, recipient)
		if e != nil || row == nil {
			return e
		}
		allowed, e := recallSending(tx, s, row)
		if e != nil || !allowed {
			return e
		}
		if len(candidates) > row.TopK {
			return types.ErrCareerRecallInvalid
		}
		ids := map[string]bool{}
		for _, memory := range selected {
			ids[memory.ProjectionID] = true
		}
		seen := map[string]bool{}
		for _, hit := range candidates {
			if !ids[hit.ProjectionID] || seen[hit.ProjectionID] || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
				return types.ErrCareerRecallInvalid
			}
			seen[hit.ProjectionID] = true
		}
		if candidates == nil {
			candidates = []types.CareerRecallCandidate{}
		}
		payload, e := json.Marshal(candidates)
		if e != nil {
			return types.ErrCareerRecallInvalid
		}
		q := tx.Model(row).Where("status='sending' AND deadline_at>clock_timestamp() AND expires_at>clock_timestamp()").Updates(map[string]any{"status": "succeeded", "candidates": gorm.Expr("?::jsonb", string(payload))})
		if q.Error != nil {
			return q.Error
		}
		published = q.RowsAffected == 1
		return nil
	})
	if e == nil && !published {
		e = types.ErrCareerConflict
	}
	return e
}
func (r *careerRecallRepository) Fail(ctx context.Context, id, code string) error {
	if code != "provider_failed" && code != "cancelled" && code != "configuration_changed" && code != "invalid_output" && code != "expired" && code != "context_changed" {
		return types.ErrCareerRecallInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, _, e := recallAccess(tx, s, id, "")
		if e != nil || row == nil {
			return e
		}
		return recallUnknown(tx, row, code)
	})
}
func (r *careerRecallRepository) Result(ctx context.Context, id, recipient string) (*types.CareerRecallResult, error) {
	if !validExtractionDigest(recipient) {
		return nil, types.ErrCareerRecallInvalid
	}
	var out *types.CareerRecallResult
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, selected, e := recallAccess(tx, s, id, recipient)
		if e != nil || row == nil {
			return e
		}
		out = &types.CareerRecallResult{Query: *recallView(row, selected), Reason: row.Status, Hits: []types.CareerRecallHit{}}
		if row.Status != "succeeded" {
			return nil
		}
		allowed, e := careerContinueModelRequest(tx, s, "openviking_recall", id)
		if e != nil {
			return e
		}
		if !allowed {
			out = nil
			return recallDelete(tx, s, id)
		}
		byID := map[string]types.CareerRecallMemory{}
		for _, memory := range selected {
			byID[memory.ProjectionID] = memory
		}
		seen := map[string]bool{}
		if len(row.Candidates) > row.TopK {
			return types.ErrCareerConflict
		}
		for _, hit := range row.Candidates {
			memory, ok := byID[hit.ProjectionID]
			if !ok || seen[hit.ProjectionID] || math.IsNaN(hit.Score) || math.IsInf(hit.Score, 0) {
				return types.ErrCareerConflict
			}
			seen[hit.ProjectionID] = true
			out.Hits = append(out.Hits, types.CareerRecallHit{CareerRecallMemory: memory, Score: hit.Score})
		}
		out.Available, out.Reason = true, "ready"
		return nil
	})
	if e == nil && out == nil {
		e = types.ErrCareerNotFound
	}
	return out, e
}
