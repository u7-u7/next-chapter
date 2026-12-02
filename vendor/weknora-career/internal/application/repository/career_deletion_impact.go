package repository

import (
	"context"
	"encoding/json"
	"errors"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type careerDeletionPreviewRecord struct {
	ID                   string `gorm:"type:uuid;primaryKey"`
	TenantID             uint64
	SubjectID            string
	Content              types.CareerDeletionImpactPreview `gorm:"serializer:json;type:jsonb"`
	ByteSize             int64
	CreatedAt, ExpiresAt time.Time
}

func (careerDeletionPreviewRecord) TableName() string { return "career_deletion_previews" }

type careerDeletionReceipt struct {
	TenantID                           uint64
	SubjectID, RequestKey, Fingerprint string
}

func (careerDeletionReceipt) TableName() string { return "career_deletion_receipts" }

type careerDeletionImpactRepository struct{ db *gorm.DB }

func NewCareerDeletionImpactRepository(db *gorm.DB) interfaces.CareerDeletionImpactRepository {
	return &careerDeletionImpactRepository{db}
}
func (r *careerDeletionImpactRepository) owned(ctx context.Context, f func(*gorm.DB, types.CareerScope) error) error {
	if e := careerContextPostgres(r.db); e != nil {
		return e
	}
	return (&careerMatchRepository{db: r.db}).transaction(ctx, f)
}
func deletionNow(t time.Time) time.Time {
	if t.IsZero() {
		return time.Now().UTC()
	}
	return t.UTC()
}
func deletionValidateTarget(tx *gorm.DB, s types.CareerScope, t types.CareerDeletionTarget) error {
	if !structureID(t.ID) || t.ExpectedRevision < 1 {
		return types.ErrCareerConflict
	}
	switch t.Kind {
	case "resume", "job", "match", "roadmap", "memory", "interview":
	default:
		return types.ErrCareerConflict
	}
	if t.Operation != "delete" && (t.Operation != "reject" || t.Kind != "memory") {
		return types.ErrCareerConflict
	}
	item, e := careerGraphRootItem(tx, s, careerGraphNode{t.Kind, t.ID})
	if e != nil {
		return e
	}
	if item.Revision != t.ExpectedRevision {
		return types.ErrCareerConflict
	}
	if t.Operation == "reject" {
		var snap types.CareerMemorySnapshotRecord
		if e = documentScope(tx, s).Where("memory_id=? AND revision=?", t.ID, t.ExpectedRevision).Take(&snap).Error; e != nil {
			return structureNotFound(e)
		}
		if snap.Content.Status != types.CareerMemoryPending {
			return types.ErrCareerConflict
		}
	}
	// Preserve original source-authorization rules of these legacy delete methods.
	if t.Kind == "match" {
		v, e := matchFind(tx, s, t.ID)
		if e != nil {
			return e
		}
		if _, e = matchLive(tx, s, v); e != nil {
			return e
		}
	}
	if t.Kind == "interview" {
		v, e := interviewFind(tx, s, t.ID)
		if e != nil {
			return e
		}
		if _, e = interviewSources(tx, s, v.Basis); e != nil {
			return e
		}
	}
	return nil
}
func careerDeletionGraph(tx *gorm.DB, s types.CareerScope, t types.CareerDeletionTarget) (*types.CareerDeletionImpactPreview, error) {
	return careerDeletionGraphState(tx, s, t, true)
}

// Only durable retention authorization may erase after membership withdrawal.
// Web previews still require their exact active-member pin. The retention
// repository additionally locks and verifies the current owner policy.
func careerDeletionGraphForRetention(tx *gorm.DB, s types.CareerScope, t types.CareerDeletionTarget) (*types.CareerDeletionImpactPreview, error) {
	if tx == nil || tx.Statement == nil || extractionWorkerContext(tx.Statement.Context) != nil {
		return nil, types.ErrCareerForbidden
	}
	return careerDeletionGraphState(tx, s, t, false)
}

func careerDeletionGraphState(tx *gorm.DB, s types.CareerScope, t types.CareerDeletionTarget, requireMembership bool) (*types.CareerDeletionImpactPreview, error) {
	if e := deletionValidateTarget(tx, s, t); e != nil {
		return nil, e
	}
	nodes, edges, e := careerGraphWalk(tx, s, []careerGraphNode{{t.Kind, t.ID}}, true, false)
	if e != nil {
		return nil, e
	}
	out := &types.CareerDeletionImpactPreview{Target: t, Items: []types.CareerDeletionImpactItem{}}
	keys := map[string]bool{}
	sessions := []string{}
	roadmaps := []string{}
	memories := []string{}
	docs := []string{}
	comps := []string{}
	evals := []string{}
	add := func(v types.CareerDeletionImpactItem) error {
		key := v.Kind + ":" + v.ID
		if keys[key] {
			return nil
		}
		keys[key] = true
		out.Items = append(out.Items, v)
		if len(out.Items) > types.CareerDeletionMaxImpactItems {
			return types.ErrCareerMemoryContextLimit
		}
		return nil
	}
	for _, n := range nodes {
		v, e := careerGraphRootItem(tx, s, n)
		if e != nil {
			return nil, e
		}
		if e = add(v); e != nil {
			return nil, e
		}
		switch n.Kind {
		case "interview":
			sessions = append(sessions, n.ID)
		case "memory":
			memories = append(memories, n.ID)
			out.Counts.Memories++
		case "roadmap":
			roadmaps = append(roadmaps, n.ID)
			out.Counts.Roadmaps++
		case "resume", "job":
			docs = append(docs, n.ID)
		case "composition":
			comps = append(comps, n.ID)
		case "evaluation":
			evals = append(evals, n.ID)
		}
	}
	// Roadmap disclosures/runs are one durable row. Include every send-state
	// transition in deletion approval, not merely its eventual FK cascade.
	var roadmapRuns []types.CareerRoadmapGenerationRecord
	if len(roadmaps) > 0 {
		if e = documentScope(tx, s).Where("roadmap_id IN ?", roadmaps).Order("id").Limit(types.CareerDeletionMaxImpactItems + 1).Find(&roadmapRuns).Error; e != nil {
			return nil, e
		}
	}
	for _, v := range roadmapRuns {
		if e = add(types.CareerDeletionImpactItem{Kind: "roadmap_generation", ID: v.ID, Revision: v.BaseRevision, CreatedAt: v.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: v.ConsumedAt != nil}); e != nil {
			return nil, e
		}
		out.Counts.DisclosureSnapshots++
		if v.Status == "awaiting_consent" {
			out.Counts.PendingIntents++
		}
		if v.Status == "running" {
			out.Counts.PendingRuns++
		}
		if v.Status == "unknown" || v.DeliveryUnknown {
			out.Counts.UnknownRuns++
		}
		if v.Proposal != nil {
			out.Counts.Outputs++
		}
	}
	compositionPins, e := deletionCompositionPins(tx, s, comps, out, add)
	if e != nil {
		return nil, e
	}
	diagnosisPins, e := deletionDiagnosisPins(tx, s, docs, out, add)
	if e != nil {
		return nil, e
	}
	evaluationPins, e := deletionEvaluationRunPins(tx, s, evals, out, add)
	if e != nil {
		return nil, e
	}
	// Projection rows must survive source deletion to finish remote cleanup.
	// Include their send facts in explicit cascade approval, never as DB erasure.
	var projections []types.CareerMemoryProjection
	if len(memories) > 0 {
		if e = documentScope(tx, s).Where("memory_id IN ?", memories).Order("id").Limit(types.CareerDeletionMaxImpactItems + 1).Find(&projections).Error; e != nil {
			return nil, e
		}
	}
	for _, v := range projections {
		if e = add(types.CareerDeletionImpactItem{Kind: "memory_projection", ID: v.ID, Revision: v.MemoryRevision, CreatedAt: v.CreatedAt, Action: "retire_projection", DeliveryMayHaveOccurred: v.SendStartedAt != nil}); e != nil {
			return nil, e
		}
	}
	// Query text is separate private user input. Show its cascade instead of
	// silently discarding it when a selected projection is retired.
	var recalls []careerRecallRecord
	if len(projections) > 0 {
		ids := make([]string, 0, len(projections))
		for _, p := range projections {
			ids = append(ids, p.ID)
		}
		if e = documentScope(tx, s).Where("id IN (SELECT query_id FROM career_memory_recall_selections WHERE tenant_id=? AND subject_id=? AND projection_id IN ?)", s.TenantID, s.SubjectID, ids).Order("id").Limit(types.CareerDeletionMaxImpactItems + 1).Find(&recalls).Error; e != nil {
			return nil, e
		}
	}
	for _, v := range recalls {
		if e = add(types.CareerDeletionImpactItem{Kind: "memory_recall", ID: v.ID, CreatedAt: v.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: v.SendConsumedAt != nil}); e != nil {
			return nil, e
		}
	}
	var publishedCount int64
	if e = documentScope(tx, s).Table("career_interview_session_memory_links").Where("session_id IN ?", sessions).Distinct("session_id").Count(&publishedCount).Error; e != nil {
		return nil, e
	}
	out.Counts.PublishedSessions = int(publishedCount)
	// Each ledger influencing the deletion binds state/send risk/epoch/attempt to
	// the digest, including pending context outside the published root closure.
	var intents []types.CareerInterviewIntentRecord
	var runs []types.CareerInterviewRunRecord
	q := documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Where("session_id IN ?", sessions)
	if len(memories) > 0 {
		q = documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Where("session_id IN ? OR id IN (SELECT intent_id FROM career_interview_intent_memory_links WHERE tenant_id=? AND subject_id=? AND memory_id IN ?)", sessions, s.TenantID, s.SubjectID, memories)
	}
	if e = q.Order("id").Limit(types.CareerDeletionMaxImpactItems + 1).Find(&intents).Error; e != nil {
		return nil, e
	}
	intentIDs := []string{}
	sessionSet := map[string]bool{}
	for _, id := range sessions {
		sessionSet[id] = true
	}
	for _, v := range intents {
		intentIDs = append(intentIDs, v.ID)
		action := "erase_context"
		if sessionSet[v.SessionID] {
			action = "delete"
		}
		if e = add(types.CareerDeletionImpactItem{Kind: "intent", ID: v.ID, Revision: v.SessionRevision, CreatedAt: v.CreatedAt, Action: action}); e != nil {
			return nil, e
		}
		if v.ConsumedAt == nil {
			out.Counts.PendingIntents++
		}
	}
	if e = documentScope(tx, s).Where("session_id IN ? OR intent_id IN ?", sessions, intentIDs).Order("id").Limit(types.CareerDeletionMaxImpactItems + 1).Find(&runs).Error; e != nil {
		return nil, e
	}
	runIDs := []string{}
	for _, v := range runs {
		runIDs = append(runIDs, v.ID)
		action := "retain_opaque"
		if sessionSet[v.SessionID] {
			action = "delete"
		}
		if e = add(types.CareerDeletionImpactItem{Kind: "run", ID: v.ID, Revision: v.SessionRevision, CreatedAt: v.CreatedAt, Action: action, DeliveryMayHaveOccurred: v.SendConsumedAt != nil}); e != nil {
			return nil, e
		}
		if v.Status == "unknown" {
			out.Counts.UnknownRuns++
		} else if v.Status == "queued" || v.Status == "running" {
			out.Counts.PendingRuns++
		}
	}
	var slots []types.CareerInterviewGenerationSlot
	if e = documentScope(tx, s).Where("session_id IN ? OR session_id IN (SELECT session_id FROM career_interview_generation_runs WHERE tenant_id=? AND subject_id=? AND id IN ?)", sessions, s.TenantID, s.SubjectID, runIDs).Order("session_id").Find(&slots).Error; e != nil {
		return nil, e
	}
	// Enumerate identifiable private children rather than claiming only roots
	// disappear. Root snapshots/opaque receipts are checked in absence verifier.
	specs := []struct {
		Table, Kind, ID, Filter string
		IDs                     []string
	}{
		{"career_interview_messages", "message", "id", "session_id", sessions},
		{"career_interview_generation_outputs", "output", "run_id", "session_id", sessions},
		{"career_interview_intent_disclosures", "disclosure", "intent_id", "intent_id", intentIDs},
		{"career_structure_sets", "structure", "id", "document_id", docs},
		{"career_extraction_runs", "extraction", "id", "document_id", docs},
		{"career_native_source_bindings", "native_binding", "policy_id", "document_id", docs},
		{"career_evaluation_observations", "evaluation_observation", "id", "dataset_id", evals},
	}
	for _, spec := range specs {
		if len(spec.IDs) == 0 {
			continue
		}
		var ids []string
		if e = documentScope(tx, s).Table(spec.Table).Where(spec.Filter+" IN ?", spec.IDs).Order(spec.ID).Limit(types.CareerDeletionMaxImpactItems+1).Pluck(spec.ID, &ids).Error; e != nil {
			return nil, e
		}
		for _, id := range ids {
			if e = add(types.CareerDeletionImpactItem{Kind: spec.Kind, ID: id, Action: "delete"}); e != nil {
				return nil, e
			}
			switch spec.Kind {
			case "message":
				out.Counts.Messages++
			case "output":
				out.Counts.Outputs++
			case "disclosure":
				out.Counts.DisclosureSnapshots++
			}
		}
	}
	sort.Slice(out.Items, func(i, j int) bool {
		a, b := out.Items[i], out.Items[j]
		if a.Kind == b.Kind {
			return a.ID < b.ID
		}
		return a.Kind < b.Kind
	})
	var member any
	if requireMembership {
		active, err := careerActiveMembership(tx, s, true)
		if err != nil {
			return nil, err
		}
		member = active
	}
	// Hash-only persisted authorization binding includes all exact ledger state,
	// not its bodies; no digest is accepted in lieu of rebuilding this graph.
	runtimePins := []map[string]any{}
	runtimePins = append(runtimePins, compositionPins...)
	runtimePins = append(runtimePins, evaluationPins...)
	runtimePins = append(runtimePins, diagnosisPins...)
	for _, v := range runs {
		runtimePins = append(runtimePins, map[string]any{"id": v.ID, "epoch": v.Epoch, "send_consumed_at": v.SendConsumedAt, "lease_token": v.LeaseToken, "model_digest": v.ModelDigest, "protocol_digest": v.ProtocolDigest, "payload_digest": v.PayloadDigest, "membership_id": v.MembershipID, "membership_updated_at": v.MembershipUpdatedAt, "user_updated_at": v.UserUpdatedAt, "context_erased_at": v.ContextErasedAt})
	}
	for _, v := range roadmapRuns {
		proposal, err := json.Marshal(v.Proposal)
		if err != nil {
			return nil, err
		}
		runtimePins = append(runtimePins, map[string]any{"kind": "roadmap_generation", "id": v.ID, "roadmap_id": v.RoadmapID, "base_revision": v.BaseRevision, "status": v.Status, "safe_code": v.SafeCode, "consumed_at": v.ConsumedAt, "deadline_at": v.DeadlineAt, "expires_at": v.ExpiresAt, "updated_at": v.UpdatedAt, "delivery_unknown": v.DeliveryUnknown, "model_digest": v.ModelDigest, "payload_digest": v.PayloadDigest, "protocol_digest": v.ProtocolDigest, "proposal_digest": structureDigest(string(proposal)), "membership_id": v.MembershipID, "membership_updated_at": v.MembershipUpdatedAt, "user_updated_at": v.UserUpdatedAt})
	}
	for _, v := range projections {
		runtimePins = append(runtimePins, map[string]any{"kind": "memory_projection", "id": v.ID, "memory_id": v.MemoryID, "revision": v.MemoryRevision, "purpose": v.Purpose, "use_until": v.UseUntil, "retired_at": v.RetiredAt, "send_started_at": v.SendStartedAt, "recipient_digest": v.RecipientDigest})
	}
	for _, v := range recalls {
		runtimePins = append(runtimePins, map[string]any{"kind": "memory_recall", "id": v.ID, "status": v.Status, "send_consumed_at": v.SendConsumedAt, "expires_at": v.ExpiresAt, "recipient_digest": v.RecipientDigest})
	}
	data, e := json.Marshal(struct {
		RuntimePins []map[string]any
		Target      types.CareerDeletionTarget
		Items       []types.CareerDeletionImpactItem
		Edges       []careerGraphEdge
		Intents     []types.CareerInterviewIntentRecord
		Runs        []types.CareerInterviewRunRecord
		Slots       []types.CareerInterviewGenerationSlot
		Member      any
	}{runtimePins, t, out.Items, edges, intents, runs, slots, member})
	if e != nil {
		return nil, e
	}
	out.Digest = structureDigest(string(data))
	return out, nil
}
func (r *careerDeletionImpactRepository) Preview(ctx context.Context, in types.CareerDeletionPreviewCreate) (out *types.CareerDeletionImpactPreview, err error) {
	now := deletionNow(in.Now)
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = careerDeletionGraph(tx, s, in.Target)
		if e != nil {
			return e
		}
		if e = documentScope(tx, s).Where("expires_at<=?", now).Delete(&careerDeletionPreviewRecord{}).Error; e != nil {
			return e
		}
		var total, bytes int64
		if e = documentScope(tx, s).Model(&careerDeletionPreviewRecord{}).Count(&total).Error; e != nil {
			return e
		}
		if total >= types.CareerDeletionMaxActivePreviews || total >= types.CareerDeletionMaxRetainedPreviews {
			return types.ErrCareerMemoryContextLimit
		}
		out.ID = uuid.NewString()
		out.CreatedAt = now
		out.ExpiresAt = now.Add(types.CareerDeletionPreviewTTL)
		b, e := json.Marshal(out)
		if e != nil || len(b) > types.CareerDeletionMaxPreviewBytes {
			return types.ErrCareerMemoryContextLimit
		}
		if e = documentScope(tx, s).Model(&careerDeletionPreviewRecord{}).Select("COALESCE(SUM(byte_size),0)").Scan(&bytes).Error; e != nil {
			return e
		}
		if bytes+int64(len(b)) > types.CareerDeletionMaxOwnerPreviewBytes {
			return types.ErrCareerMemoryContextLimit
		}
		return tx.Create(&careerDeletionPreviewRecord{ID: out.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, Content: *out, ByteSize: int64(len(b)), CreatedAt: now, ExpiresAt: out.ExpiresAt}).Error
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerDeletionImpactRepository) GetPreview(ctx context.Context, id string) (out *types.CareerDeletionImpactPreview, err error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var row careerDeletionPreviewRecord
		if e := documentScope(tx, s).Where("id=?", id).Take(&row).Error; e != nil {
			return structureNotFound(e)
		}
		out = &row.Content
		return nil
	})
	return
}
func (r *careerDeletionImpactRepository) Apply(ctx context.Context, in types.CareerDeletionApply) (out *types.CareerDeletionResult, err error) {
	if !in.ExplicitCascadeConsent || !structureID(in.PreviewID) || !validExtractionDigest(in.ExpectedDigest) || !validExtractionDigest(in.RequestKey) {
		return nil, types.ErrCareerConflict
	}
	now := deletionNow(in.Now)
	b, _ := json.Marshal(struct {
		PreviewID, Digest string
		Approved          bool
	}{in.PreviewID, in.ExpectedDigest, in.ExplicitCascadeConsent})
	fp := structureDigest(string(b))
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var rec careerDeletionReceipt
		e := documentScope(tx, s).Where("request_key=?", in.RequestKey).Take(&rec).Error
		if e == nil {
			if rec.Fingerprint != fp {
				return types.ErrCareerConflict
			}
			out = deletionResult()
			return nil
		}
		if !errors.Is(e, gorm.ErrRecordNotFound) {
			return e
		}
		var row careerDeletionPreviewRecord
		if e = documentScope(tx, s).Where("id=?", in.PreviewID).Take(&row).Error; e != nil {
			return structureNotFound(e)
		}
		if !now.Before(row.ExpiresAt) || row.Content.Digest != in.ExpectedDigest {
			return types.ErrCareerDeletionPreviewStale
		}
		live, e := careerDeletionGraph(tx, s, row.Content.Target)
		if e != nil {
			return e
		}
		if live.Digest != in.ExpectedDigest {
			return types.ErrCareerDeletionPreviewStale
		}
		var receiptCount int64
		if e = documentScope(tx, s).Model(&careerDeletionReceipt{}).Count(&receiptCount).Error; e != nil {
			return e
		}
		if receiptCount >= types.CareerDeletionMaxReceipts {
			return types.ErrCareerMemoryContextLimit
		}
		if e = careerDeleteVerifiedTarget(tx, s, row.Content.Target); e != nil {
			return e
		}
		if e = careerDeletionAbsent(tx, s, live.Items); e != nil {
			return e
		}
		if e = tx.Create(&careerDeletionReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fp}).Error; e != nil {
			return e
		}
		out = deletionResult()
		return nil
	})
	if err != nil {
		return nil, err
	}
	return
}
func deletionResult() *types.CareerDeletionResult {
	return &types.CareerDeletionResult{Deleted: true, DatabaseState: "db_absence_verified", ExternalDeliveryState: "not_recalled"}
}
func careerDeleteVerifiedTarget(tx *gorm.DB, s types.CareerScope, t types.CareerDeletionTarget) error {
	table := ""
	rev := "current_revision"
	switch t.Kind {
	case "resume", "job":
		table = "career_documents"
		rev = "revision"
	case "match":
		table = "career_match_reports"
	case "roadmap":
		table = "career_roadmaps"
	case "memory":
		table = "career_memories"
	case "interview":
		table = "career_interview_sessions"
		rev = "revision"
	default:
		return types.ErrCareerConflict
	}
	if t.Kind == "resume" || t.Kind == "job" {
		if e := documentScope(tx, s).Model(&types.CareerDocumentReceipt{}).Where("document_id=?", t.ID).Updates(map[string]any{"document_id": nil, "version_id": nil, "fingerprint": "", "deleted": true}).Error; e != nil {
			return e
		}
	}
	// Real PG source root FK cascades versions/blobs and pre-existing receipts.
	res := documentScope(tx, s).Table(table).Where("id=? AND "+rev+"=?", t.ID, t.ExpectedRevision).Delete(map[string]any{})
	if res.Error != nil {
		return res.Error
	}
	if res.RowsAffected != 1 {
		return types.ErrCareerConflict
	}
	return nil
}
func careerDeletionAbsent(tx *gorm.DB, s types.CareerScope, items []types.CareerDeletionImpactItem) error {
	tables := map[string][2]string{"memory_recall": {"career_memory_recalls", "id"}, "roadmap_generation": {"career_roadmap_generations", "id"}, "resume": {"career_documents", "id"}, "job": {"career_documents", "id"}, "match": {"career_match_reports", "id"}, "roadmap": {"career_roadmaps", "id"}, "memory": {"career_memories", "id"}, "interview": {"career_interview_sessions", "id"}, "composition": {"career_compositions", "id"}, "evaluation": {"career_evaluation_datasets", "id"}, "intent": {"career_interview_generation_intents", "id"}, "run": {"career_interview_generation_runs", "id"}, "message": {"career_interview_messages", "id"}, "output": {"career_interview_generation_outputs", "run_id"}, "disclosure": {"career_interview_intent_disclosures", "intent_id"}, "structure": {"career_structure_sets", "id"}, "extraction": {"career_extraction_runs", "id"}, "native_binding": {"career_native_source_bindings", "policy_id"}, "composition_run": {"career_composition_generations", "id"}, "approved_composition": {"career_approved_compositions", "id"}, "evaluation_observation": {"career_evaluation_observations", "id"}}
	tables["composition_intent"] = [2]string{"career_composition_generation_intents", "id"}
	tables["composition_proposal"] = [2]string{"career_composition_proposals", "run_id"}
	tables["diagnosis_report"] = [2]string{"career_diagnosis_reports", "id"}
	tables["evaluation_run"] = [2]string{"career_evaluation_runs", "id"}
	tables["evaluation_run_case"] = [2]string{"career_evaluation_run_cases", "id"}
	for _, v := range items {
		if v.Kind == "memory_projection" {
			var retained int64
			if e := documentScope(tx, s).Model(&types.CareerMemoryProjection{}).Where("id=? AND retired_at IS NOT NULL", v.ID).Count(&retained).Error; e != nil {
				return e
			}
			if v.Action != "retire_projection" || retained != 1 {
				return types.ErrCareerConflict
			}
			continue
		}
		spec, ok := tables[v.Kind]
		if !ok {
			return types.ErrCareerConflict
		}
		var n int64
		q := documentScope(tx, s).Table(spec[0]).Where(spec[1]+"=?", v.ID)
		if v.Action == "delete" {
			if e := q.Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return types.ErrCareerConflict
			}
		} else {
			if e := q.Count(&n).Error; e != nil {
				return e
			}
			if n != 1 {
				return types.ErrCareerConflict
			}
			if e := q.Where("context_erased_at IS NULL").Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return types.ErrCareerConflict
			}
		}
	}
	// Explicit private-row proofs; do not infer snapshots were deleted merely
	// from a missing public root. Opaque idempotency receipts intentionally stay.
	children := map[string][][2]string{
		"memory":           {{"career_memory_snapshots", "memory_id"}, {"career_memory_source_links", "memory_id"}, {"career_interview_intent_memory_links", "memory_id"}, {"career_interview_run_memory_links", "memory_id"}, {"career_interview_session_memory_links", "memory_id"}, {"career_evaluation_evidence", "memory_id"}},
		"roadmap":          {{"career_roadmap_generations", "roadmap_id"}, {"career_roadmap_snapshots", "roadmap_id"}, {"career_roadmap_events", "roadmap_id"}, {"career_roadmap_source_links", "roadmap_id"}},
		"interview":        {{"career_interview_messages", "session_id"}, {"career_interview_generation_outputs", "session_id"}, {"career_interview_generation_intents", "session_id"}, {"career_interview_generation_runs", "session_id"}, {"career_interview_intent_disclosures", "session_id"}, {"career_interview_session_memory_links", "session_id"}},
		"match":            {{"career_match_snapshots", "report_id"}},
		"composition":      {{"career_composition_snapshots", "composition_id"}, {"career_composition_proposals", "composition_id"}, {"career_approved_compositions", "composition_id"}, {"career_composition_generation_intents", "composition_id"}, {"career_composition_generations", "composition_id"}, {"career_composition_generation_slots", "composition_id"}},
		"composition_run":  {{"career_proposal_reviews", "run_id"}},
		"evaluation":       {{"career_evaluation_snapshots", "dataset_id"}, {"career_evaluation_evidence", "dataset_id"}, {"career_evaluation_observations", "dataset_id"}, {"career_evaluation_runs", "dataset_id"}},
		"diagnosis_report": {{"career_diagnosis_calls", "report_id"}, {"career_diagnosis_intents", "report_id"}, {"career_diagnosis_review_snapshots", "report_id"}},
		"evaluation_run":   {{"career_evaluation_run_cases", "run_id"}, {"career_evaluation_run_receipts", "run_id"}},
		"resume":           {{"career_document_versions", "document_id"}, {"career_source_blobs", "document_id"}},
		"job":              {{"career_document_versions", "document_id"}, {"career_source_blobs", "document_id"}},
	}
	for _, v := range items {
		if v.Action != "delete" {
			continue
		}
		for _, c := range children[v.Kind] {
			var n int64
			if e := documentScope(tx, s).Table(c[0]).Where(c[1]+"=?", v.ID).Count(&n).Error; e != nil {
				return e
			}
			if n != 0 {
				return types.ErrCareerConflict
			}
		}
	}

	return nil
}
