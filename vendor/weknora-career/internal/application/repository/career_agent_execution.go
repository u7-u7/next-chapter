package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"reflect"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func agentCredential(tx *gorm.DB, s types.CareerScope, step *types.CareerAgentStepRecord) error {
	c, e := credentialRow(tx, s, step.ModelID)
	if e != nil {
		return e
	}
	if c.Mode == "blocked" || c.Revision != step.CredentialRevision || types.CareerCredentialBindingFor(s, step.ModelID, c.Revision, c.Mode) != step.CredentialBinding {
		return types.ErrCareerConflict
	}
	return nil
}

func (r *careerAgentRepository) Issue(ctx context.Context, id string, revision int64, in types.CareerAgentStepPrepare) (*types.CareerAgentStepRecord, error) {
	if revision < 1 || !intentText(in.ModelID, 256) || !validExtractionDigest(in.ModelDigest) || !intentText(in.Provider, 256) || !intentText(in.ModelName, 256) || !intentDestination(in.Destination) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerAgentStepRecord
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		session, e := agentSessionFind(tx, s, id)
		if e != nil {
			return e
		}
		if session.Status != "open" || session.Revision != revision || session.ModelID != in.ModelID {
			return types.ErrCareerConflict
		}
		p, _, e := agentCurrent(tx, s, session)
		if e != nil {
			return e
		}
		c, e := credentialRow(tx, s, in.ModelID)
		if e != nil {
			return e
		}
		if c.Mode == "blocked" || types.CareerCredentialBindingFor(s, in.ModelID, c.Revision, c.Mode) != in.CredentialBinding {
			return types.ErrCareerConflict
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerAgentStepRecord{}).Where("session_id=?", id).Count(&count).Error; e != nil {
			return e
		}
		if count >= 64 {
			return types.ErrCareerNativeLimit
		}
		d, e := model.BuildDisclosure(p)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		snapshot, e := json.Marshal(p.State())
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		messages := agentWire(d)
		if e = agentQuota(tx, s, len(snapshot)+len(messages)); e != nil {
			return e
		}
		// Only an unconsumed preview may be superseded. A completed observation
		// remains immutable and is included in the next explicit disclosure.
		if session.HeadStepID != nil {
			previous, e := agentStepFind(tx, s, *session.HeadStepID)
			if e != nil {
				return e
			}
			if previous.Status == "awaiting_consent" {
				if e = tx.Model(previous).Updates(map[string]any{"status": "cancelled", "error_code": "cancelled", "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
					return e
				}
			} else if previous.Status != "succeeded" || previous.Outcome == "" {
				return types.ErrCareerConflict
			}
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		step := types.CareerAgentStepRecord{ID: uuid.NewString(), SessionID: id, TenantID: s.TenantID, SubjectID: s.SubjectID, SessionRevision: revision + 1, Number: len(p.State().Observations) + 1, SnapshotJSON: snapshot, MessagesJSON: messages, ModelID: in.ModelID, ModelDigest: in.ModelDigest, CredentialRevision: c.Revision, CredentialBinding: in.CredentialBinding, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest, Status: "awaiting_consent", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&step).Error; e != nil {
			return e
		}
		if e = agentSessionUpdate(tx, session, map[string]any{"head_step_id": step.ID, "revision": revision + 1}); e != nil {
			return e
		}
		if _, e = agentStepPrepared(tx, s, session, &step, true); e != nil {
			return e
		}
		out = &step
		return nil
	})
	return out, e
}

func agentBinding(step *types.CareerAgentStepRecord) types.CareerAgentBinding {
	return types.CareerAgentBindingForStep(step)
}
func agentBound(step *types.CareerAgentStepRecord, b types.CareerAgentBinding) bool {
	x := agentBinding(step)
	return x.IntentID == b.IntentID && x.RunID == b.RunID && x.LeaseToken == b.LeaseToken && x.PayloadDigest == b.PayloadDigest && x.EvidenceDigest == b.EvidenceDigest && x.ProtocolDigest == b.ProtocolDigest && x.ModelDigest == b.ModelDigest && x.DeadlineAt.Equal(b.DeadlineAt) && x.SessionID == b.SessionID && x.SessionRevision == b.SessionRevision && x.Step == b.Step
}
func agentHead(session *types.CareerAgentSessionRecord, step *types.CareerAgentStepRecord) bool {
	return session.HeadStepID != nil && *session.HeadStepID == step.ID && session.ID == step.SessionID && session.Revision == step.SessionRevision
}
func agentContinue(tx *gorm.DB, s types.CareerScope, session *types.CareerAgentSessionRecord, step *types.CareerAgentStepRecord, b types.CareerAgentBinding) error {
	now, e := careerPreferenceTime(tx, time.Time{})
	if e != nil {
		return e
	}
	if !agentHead(session, step) || !agentBound(step, b) || step.Status != session.Status || step.Status != "sending" && step.Status != "tool_pending" || step.DeadlineAt == nil || !now.Before(*step.DeadlineAt) {
		return types.ErrCareerConflict
	}
	if e = agentCredential(tx, s, step); e != nil {
		return e
	}
	p, _, e := agentCurrent(tx, s, session)
	if e != nil {
		return e
	}
	prepared, e := agentStepPrepared(tx, s, session, step, true)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(p.State(), prepared.State()) {
		return types.ErrCareerConflict
	}
	allowed, e := careerContinueModelRequest(tx, s, "agent", step.ID)
	if e != nil {
		return e
	}
	if !allowed {
		return types.ErrCareerConflict
	}
	var unchanged bool
	e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_model_request_reservations r JOIN career_preferences p ON p.tenant_id=r.tenant_id AND p.subject_id=r.subject_id WHERE r.tenant_id=? AND r.subject_id=? AND r.operation='agent' AND r.run_id=? AND r.preferences_revision=p.revision)`, s.TenantID, s.SubjectID, step.ID).Scan(&unchanged).Error
	if e != nil {
		return e
	}
	if !unchanged {
		return types.ErrCareerConflict
	}
	return nil
}

func (r *careerAgentRepository) Consume(ctx context.Context, id, digest, key string) (*types.CareerAgentDispatch, error) {
	if !validExtractionDigest(digest) || !validExtractionDigest(key) {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerAgentDispatch
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		step, e := agentStepFind(tx, s, id)
		if e != nil {
			return e
		}
		session, e := agentSessionFind(tx, s, step.SessionID)
		if e != nil {
			return e
		}
		if e = agentExpire(tx, s, session); e != nil {
			return e
		}
		if !agentHead(session, step) || session.Status != "open" || step.Status != "awaiting_consent" {
			if _, e = agentBundle(tx, s, session); e != nil {
				return e
			}
			if e = tx.Take(step, "id=?", id).Error; e != nil {
				return e
			}
			out = &types.CareerAgentDispatch{Step: step, Replayed: true}
			return nil
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if digest != step.ModelDigest || !now.Before(step.ExpiresAt) {
			return types.ErrCareerConflict
		}
		if e = agentCredential(tx, s, step); e != nil {
			return e
		}
		if _, _, e = agentCurrent(tx, s, session); e != nil {
			return e
		}
		if _, e = agentStepPrepared(tx, s, session, step, true); e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerAgentStepReceipt{}).Where("request_key=?", key).Count(&count).Error; e != nil {
			return e
		}
		if count != 0 {
			return types.ErrCareerConflict
		}
		if e = documentScope(tx, s).Model(&types.CareerAgentStepReceipt{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 10000 {
			return types.ErrCareerNativeLimit
		}
		if e = documentScope(tx, s).Model(&types.CareerAgentStepRecord{}).Where("status IN ('sending','tool_pending') AND deadline_at>?", now).Count(&count).Error; e != nil {
			return e
		}
		if count >= 2 {
			return types.ErrCareerNativeLimit
		}
		reason, e := careerAdmitModelRequest(tx, s, "agent", step.ID, step.ModelID, false)
		if e != nil {
			return e
		}
		if reason != "" {
			return types.ErrCareerConflict
		}
		if e = tx.Create(&types.CareerAgentStepReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: key, StepID: &step.ID}).Error; e != nil {
			return e
		}
		lease, deadline := uuid.NewString(), now.Add(90*time.Second)
		if e = tx.Model(step).Updates(map[string]any{"status": "sending", "send_consumed_at": now, "deadline_at": deadline, "lease_token": lease, "request_key": key}).Error; e != nil {
			return e
		}
		if e = agentSessionUpdate(tx, session, map[string]any{"status": "sending"}); e != nil {
			return e
		}
		if e = tx.Take(step, "id=?", id).Error; e != nil {
			return e
		}
		out = &types.CareerAgentDispatch{Step: step, Binding: agentBinding(step)}
		return agentContinue(tx, s, session, step, out.Binding)
	})
	return out, e
}
func (r *careerAgentRepository) Continue(ctx context.Context, b types.CareerAgentBinding) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		step, e := agentStepFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		session, e := agentSessionFind(tx, s, b.SessionID)
		if e != nil {
			return e
		}
		return agentContinue(tx, s, session, step, b)
	})
}
func (r *careerAgentRepository) AcceptModel(ctx context.Context, b types.CareerAgentBinding, raw []byte) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		step, e := agentStepFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		session, e := agentSessionFind(tx, s, b.SessionID)
		if e != nil {
			return e
		}
		if agentBound(step, b) && bytes.Equal(step.OutputJSON, raw) && (step.Status == "tool_pending" || step.Status == "succeeded") {
			_, e = agentBundle(tx, s, session)
			return e
		}
		if e = agentContinue(tx, s, session, step, b); e != nil {
			return e
		}
		if step.Status != "sending" {
			return types.ErrCareerConflict
		}
		p, e := agentStepPrepared(tx, s, session, step, true)
		if e != nil {
			return e
		}
		action, e := p.Parse(raw)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		if e = agentQuota(tx, s, len(raw)); e != nil {
			return e
		}
		values := map[string]any{"output_json": raw, "status": "tool_pending"}
		sessionValues := map[string]any{"status": "tool_pending"}
		if action.Answer != nil {
			values["status"] = "succeeded"
			values["completed_at"] = gorm.Expr("clock_timestamp()")
			sessionValues["status"] = action.Answer.Status
			sessionValues["revision"] = session.Revision + 1
		}
		if e = tx.Model(step).Updates(values).Error; e != nil {
			return e
		}
		if e = agentSessionUpdate(tx, session, sessionValues); e != nil {
			return e
		}
		_, e = agentBundle(tx, s, session)
		return e
	})
}
func (r *careerAgentRepository) Observe(ctx context.Context, b types.CareerAgentBinding, outcome string, raw []byte) error {
	var hits []careeragent.Hit
	if careerjson.Decode(raw, 1024*1024, &hits) != nil || hits == nil {
		return types.ErrCareerNativeInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		step, e := agentStepFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		session, e := agentSessionFind(tx, s, b.SessionID)
		if e != nil {
			return e
		}
		if step.Status == "succeeded" && agentBound(step, b) && step.Outcome == outcome && bytes.Equal(step.ObservedJSON, raw) {
			_, e = agentBundle(tx, s, session)
			return e
		}
		if e = agentContinue(tx, s, session, step, b); e != nil {
			return e
		}
		if step.Status != "tool_pending" {
			return types.ErrCareerConflict
		}
		p, sources, e := agentCurrent(tx, s, session)
		if e != nil {
			return e
		}
		action, e := p.Parse(step.OutputJSON)
		if e != nil || action.Answer != nil {
			return types.ErrCareerConflict
		}
		rebuilt, e := agentOriginalHits(sources, hits)
		if e != nil {
			return e
		}
		if !reflect.DeepEqual(rebuilt, hits) {
			return types.ErrCareerNativeInvalid
		}
		next, e := p.Advance(action, outcome, rebuilt)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		state, e := json.Marshal(next.State())
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		if e = agentQuota(tx, s, len(raw)+len(state)-len(session.StateJSON)); e != nil {
			return e
		}
		// A durable observation advances state exactly once; it never consumes
		// consent for another model call. The next step must be previewed again.
		if e = tx.Model(step).Updates(map[string]any{"status": "succeeded", "observed_json": raw, "outcome": outcome, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
			return e
		}
		if e = agentSessionUpdate(tx, session, map[string]any{"status": "open", "revision": session.Revision + 1, "state_json": state}); e != nil {
			return e
		}
		_, e = agentBundle(tx, s, session)
		return e
	})
}
func (r *careerAgentRepository) Fail(ctx context.Context, b types.CareerAgentBinding, code string) error {
	if code != "provider_failed" && code != "cancelled" && code != "configuration_changed" && code != "invalid_output" {
		return types.ErrCareerNativeInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		step, e := agentStepFind(tx, s, b.RunID)
		if e != nil {
			return e
		}
		session, e := agentSessionFind(tx, s, b.SessionID)
		if e != nil {
			return e
		}
		if !agentBound(step, b) {
			return types.ErrCareerConflict
		}
		if step.Status == "unknown" {
			return nil
		}
		if !agentHead(session, step) || step.Status != "sending" && step.Status != "tool_pending" {
			return types.ErrCareerConflict
		}
		return agentTerminal(tx, session, step, "unknown", code)
	})
}
func (r *careerAgentRepository) Cancel(ctx context.Context, id string, revision int64) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		session, e := agentSessionFind(tx, s, id)
		if e != nil {
			return e
		}
		if session.Status == "cancelled" && (session.Revision == revision || session.Revision == revision+1) {
			return nil
		}
		if session.Revision != revision || session.Status != "open" && session.Status != "sending" && session.Status != "tool_pending" {
			return types.ErrCareerConflict
		}
		if _, _, e = agentCurrent(tx, s, session); e != nil {
			return e
		}
		if session.HeadStepID != nil {
			step, e := agentStepFind(tx, s, *session.HeadStepID)
			if e != nil {
				return e
			}
			if step.Status == "awaiting_consent" || step.Status == "sending" || step.Status == "tool_pending" {
				if e = tx.Model(step).Updates(map[string]any{"status": "cancelled", "error_code": "cancelled", "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
					return e
				}
			}
		}
		return agentSessionUpdate(tx, session, map[string]any{"status": "cancelled", "revision": session.Revision + 1})
	})
}
func (r *careerAgentRepository) Delete(ctx context.Context, id string) error {
	return r.delete(ctx, id, 0)
}
func (r *careerAgentRepository) DeleteAtRevision(ctx context.Context, id string, revision int64) error {
	if revision < 1 {
		return types.ErrCareerNativeInvalid
	}
	return r.delete(ctx, id, revision)
}
func (r *careerAgentRepository) delete(ctx context.Context, id string, revision int64) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		session, e := agentSessionFind(tx, s, id)
		if e != nil {
			return e
		}
		if revision > 0 && session.Revision != revision {
			return types.ErrCareerConflict
		}
		return tx.Delete(session).Error
	})
}
