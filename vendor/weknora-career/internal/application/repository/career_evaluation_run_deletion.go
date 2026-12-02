package repository

import (
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type evaluationAnswerImpact struct {
	RunID, Digest                          string
	Pending, Unknown, Completed, Delivered int
}

func deletionEvaluationAnswers(tx *gorm.DB, s types.CareerScope, datasets []string) (map[string]evaluationAnswerImpact, error) {
	out := map[string]evaluationAnswerImpact{}
	var present bool
	if e := tx.Raw("SELECT to_regclass('career_evaluation_answer_links') IS NOT NULL").Scan(&present).Error; e != nil || !present {
		return out, e
	}
	var rows []evaluationAnswerImpact
	// The raw records remain erasable even when an upgrade cannot decode them.
	e := tx.Raw(`SELECT p.run_id, encode(sha256(convert_to(jsonb_agg(
  encode(sha256(convert_to(to_jsonb(p)::text||to_jsonb(l)::text||to_jsonb(a)::text,'UTF8')),'hex')
  ORDER BY p.id,l.arm)::text,'UTF8')),'hex') AS digest,
 count(*) FILTER(WHERE a.status='awaiting_consent') AS pending,
 count(*) FILTER(WHERE a.status='unknown') AS unknown,
 count(*) FILTER(WHERE a.output_json IS NOT NULL) AS completed,
 count(*) FILTER(WHERE a.send_consumed_at IS NOT NULL) AS delivered
 FROM career_evaluation_runs r
 JOIN career_evaluation_answer_pairs p ON p.run_id=r.id AND p.tenant_id=r.tenant_id AND p.subject_id=r.subject_id
 JOIN career_evaluation_answer_links l ON l.pair_id=p.id AND l.tenant_id=p.tenant_id AND l.subject_id=p.subject_id
 JOIN career_answers a ON a.id=l.answer_id AND a.tenant_id=l.tenant_id AND a.subject_id=l.subject_id
 WHERE r.tenant_id=? AND r.subject_id=? AND r.dataset_id IN ? GROUP BY p.run_id`, s.TenantID, s.SubjectID, datasets).Scan(&rows).Error
	for _, row := range rows {
		out[row.RunID] = row
	}
	return out, e
}

func deletionEvaluationRunPins(tx *gorm.DB, s types.CareerScope, datasets []string, out *types.CareerDeletionImpactPreview, add func(types.CareerDeletionImpactItem) error) ([]map[string]any, error) {
	pins := []map[string]any{}
	if len(datasets) == 0 {
		return pins, nil
	}
	// Privacy deletion must not decode disclosure/results: corrupt or future JSON
	// may be unreadable to this binary while still requiring complete erasure.
	// Hash raw JSONB in SQL and bind every non-body field through metadata_digest.
	var runs []struct {
		ID                                                      string
		DatasetRevision                                         int64
		CreatedAt                                               time.Time
		Status, NativeStatus                                    string
		NativePresent                                           bool
		MetadataDigest, DisclosureDigest, NativeDigest          string
		CaseSetDigest                                           string
		CaseCount, UnknownCount, SucceededCount, DeliveredCount int
	}
	if e := tx.Raw(`SELECT r.id,r.dataset_revision,r.created_at,r.status,r.native_status,
 (r.native IS NOT NULL) AS native_present,
 encode(sha256(convert_to((to_jsonb(r)-ARRAY['disclosure','native'])::text,'UTF8')),'hex') AS metadata_digest,
 encode(sha256(convert_to(r.disclosure::text,'UTF8')),'hex') AS disclosure_digest,
 encode(sha256(convert_to(COALESCE(r.native::text,''),'UTF8')),'hex') AS native_digest,
 cs.case_set_digest,cs.case_count,cs.unknown_count,cs.succeeded_count,cs.delivered_count
 FROM career_evaluation_runs r
 CROSS JOIN LATERAL (
  SELECT count(*) AS case_count,
   count(*) FILTER(WHERE c.status='unknown') AS unknown_count,
   count(*) FILTER(WHERE c.status='succeeded') AS succeeded_count,
   count(*) FILTER(WHERE c.send_consumed_at IS NOT NULL) AS delivered_count,
   encode(sha256(convert_to(COALESCE(jsonb_agg(
    encode(sha256(convert_to(to_jsonb(c)::text,'UTF8')),'hex') ORDER BY c.position,c.id
   )::text,'[]'),'UTF8')),'hex') AS case_set_digest
  FROM career_evaluation_run_cases c
  WHERE c.tenant_id=r.tenant_id AND c.subject_id=r.subject_id AND c.run_id=r.id
 ) cs WHERE r.tenant_id=? AND r.subject_id=? AND r.dataset_id IN ? ORDER BY r.id LIMIT ?`,
		s.TenantID, s.SubjectID, datasets, types.CareerDeletionMaxImpactItems+1).Scan(&runs).Error; e != nil {
		return nil, e
	}
	answers, e := deletionEvaluationAnswers(tx, s, datasets)
	if e != nil {
		return nil, e
	}
	for _, run := range runs {
		a := answers[run.ID]
		// One bounded approval item represents the batch. All case rows still
		// influence its digest, without spending an item per allowed case.
		out.Counts.UnknownRuns += run.UnknownCount + a.Unknown
		out.Counts.Outputs += run.SucceededCount + a.Completed
		out.Counts.PendingIntents += a.Pending
		if e := add(types.CareerDeletionImpactItem{Kind: "evaluation_run", ID: run.ID, Revision: run.DatasetRevision, CreatedAt: run.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: run.DeliveredCount+a.Delivered > 0}); e != nil {
			return nil, e
		}
		out.Counts.DisclosureSnapshots++
		if run.Status == "queued" || run.Status == "running" {
			out.Counts.PendingRuns++
		}
		if run.Status == "awaiting_consent" {
			out.Counts.PendingIntents++
		}
		if run.NativePresent {
			out.Counts.Outputs++
		}
		pins = append(pins, map[string]any{"kind": "evaluation_run", "id": run.ID, "metadata_digest": run.MetadataDigest, "disclosure_digest": run.DisclosureDigest, "native_digest": run.NativeDigest, "case_set_digest": run.CaseSetDigest, "case_count": run.CaseCount, "unknown_count": run.UnknownCount, "succeeded_count": run.SucceededCount, "delivered_count": run.DeliveredCount})
		if a.Digest != "" {
			pins = append(pins, map[string]any{"kind": "evaluation_answers", "run_id": run.ID, "digest": a.Digest})
		}
	}
	return pins, nil
}
