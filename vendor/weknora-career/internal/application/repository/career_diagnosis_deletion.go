package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"time"
)

// Raw JSON digests allow privacy deletion even when a future/corrupt report
// cannot be decoded by this application version. No diagnostic text is exposed.
func deletionDiagnosisPins(tx *gorm.DB, s types.CareerScope, docs []string, out *types.CareerDeletionImpactPreview, add func(types.CareerDeletionImpactItem) error) ([]map[string]any, error) {
	pins := []map[string]any{}
	if len(docs) == 0 {
		return pins, nil
	}
	var rows []struct {
		ID, State, BodyDigest, CallDigest, IntentDigest, ReviewDigest string
		Revision                                                      int
		CreatedAt                                                     time.Time
		Pending, Unknown, Delivered, Outputs, Disclosures, Intents    int
	}
	e := tx.Raw(`SELECT r.id,r.status AS state,r.review_revision AS revision,r.created_at,
 encode(sha256(convert_to(to_jsonb(r)::text,'UTF8')),'hex') AS body_digest,
 c.call_digest,c.pending,c.unknown,c.delivered,c.outputs,c.disclosures,i.intent_digest,i.intents,v.review_digest
 FROM career_diagnosis_reports r
 CROSS JOIN LATERAL (SELECT
 encode(sha256(convert_to(COALESCE(jsonb_agg(encode(sha256(convert_to(to_jsonb(x)::text,'UTF8')),'hex') ORDER BY x.position,x.id)::text,'[]'),'UTF8')),'hex') AS call_digest,
 count(*) FILTER(WHERE x.status IN('queued','leased','sending')) AS pending,
 count(*) FILTER(WHERE x.status='unknown') AS unknown,
 count(*) FILTER(WHERE x.send_consumed_at IS NOT NULL) AS delivered,
 count(*) FILTER(WHERE x.result IS NOT NULL) AS outputs,
 count(*) FILTER(WHERE x.input IS NOT NULL) AS disclosures
 FROM career_diagnosis_calls x WHERE x.report_id=r.id AND x.tenant_id=r.tenant_id AND x.subject_id=r.subject_id) c
 CROSS JOIN LATERAL (SELECT
 encode(sha256(convert_to(COALESCE(jsonb_agg(encode(sha256(convert_to(to_jsonb(x)::text,'UTF8')),'hex') ORDER BY x.id)::text,'[]'),'UTF8')),'hex') AS intent_digest,
 count(*) FILTER(WHERE x.consumed_at IS NULL AND x.expires_at>clock_timestamp()) AS intents
 FROM career_diagnosis_intents x WHERE x.report_id=r.id AND x.tenant_id=r.tenant_id AND x.subject_id=r.subject_id) i
 CROSS JOIN LATERAL (SELECT encode(sha256(convert_to(COALESCE(jsonb_agg(encode(sha256(convert_to(to_jsonb(x)::text,'UTF8')),'hex') ORDER BY x.revision)::text,'[]'),'UTF8')),'hex') AS review_digest
 FROM career_diagnosis_review_snapshots x WHERE x.report_id=r.id AND x.tenant_id=r.tenant_id AND x.subject_id=r.subject_id) v
 WHERE r.tenant_id=? AND r.subject_id=? AND r.document_id IN ? ORDER BY r.id LIMIT ?`, s.TenantID, s.SubjectID, docs, types.CareerDeletionMaxImpactItems+1).Scan(&rows).Error
	if e != nil {
		return nil, e
	}
	for _, row := range rows {
		out.Counts.PendingRuns += row.Pending
		out.Counts.UnknownRuns += row.Unknown
		out.Counts.Outputs += row.Outputs
		out.Counts.DisclosureSnapshots += row.Disclosures
		out.Counts.PendingIntents += row.Intents
		if e = add(types.CareerDeletionImpactItem{Kind: "diagnosis_report", ID: row.ID, Revision: int64(row.Revision), CreatedAt: row.CreatedAt, Action: "delete", DeliveryMayHaveOccurred: row.Delivered > 0}); e != nil {
			return nil, e
		}
		pins = append(pins, map[string]any{"kind": "diagnosis_report", "id": row.ID, "body_digest": row.BodyDigest, "call_digest": row.CallDigest, "intent_digest": row.IntentDigest, "review_digest": row.ReviewDigest})
	}
	return pins, nil
}
