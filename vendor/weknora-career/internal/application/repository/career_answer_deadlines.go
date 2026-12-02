package repository

import (
	"context"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
	"gorm.io/gorm/logger"
)

// Lock owner quotas before changing an answer, as the interactive and source
// deletion transactions do. A busy owner waits for another sweep.
const settleAnswerDeadlinesSQL = `
WITH due AS MATERIALIZED (
    SELECT id, tenant_id, subject_id FROM career_answers
    WHERE status = 'sending' AND deadline_at <= statement_timestamp()
    ORDER BY deadline_at, id LIMIT 64
),
owners AS MATERIALIZED (
    SELECT q.tenant_id, q.subject_id FROM career_source_quotas q
    JOIN (SELECT DISTINCT tenant_id, subject_id FROM due) d
         USING (tenant_id, subject_id)
    FOR UPDATE OF q SKIP LOCKED
)
UPDATE career_answers a
SET status = 'unknown', error_code = 'expired', completed_at = statement_timestamp()
FROM due d JOIN owners o USING (tenant_id, subject_id)
WHERE a.id = d.id AND a.tenant_id = d.tenant_id AND a.subject_id = d.subject_id
  AND a.status = 'sending' AND a.deadline_at <= statement_timestamp()`

// SettleExpiredSending has no model client, and preserves every receipt and
// reservation. An expired lease cannot be used to complete or retry delivery.
func (r *careerAnswerRepository) SettleExpiredSending(ctx context.Context) (int64, error) {
	if err := extractionWorkerContext(ctx); err != nil {
		return 0, err
	}
	if r == nil || r.db == nil || r.db.Statement == nil || r.db.Dialector == nil || r.db.Dialector.Name() != "postgres" {
		return 0, types.ErrCareerNativeIndexUnavailable
	}
	if _, nested := r.db.Statement.ConnPool.(gorm.TxCommitter); nested {
		return 0, types.ErrCareerNativeInvalid
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	db := r.db.Session(&gorm.Session{Logger: logger.Discard}).WithContext(bounded)
	var ready bool
	// A rolling deployment can still read older schemas. Avoid scanning the
	// answer history globally until the deadline index has been installed.
	if err := db.Raw("SELECT to_regclass('career_answers_sending_deadline') IS NOT NULL").Scan(&ready).Error; err != nil {
		return 0, nativeIndexSafeError(bounded, err)
	}
	if !ready {
		return 0, nil
	}
	result := db.Exec(settleAnswerDeadlinesSQL)
	if result.Error != nil {
		return 0, nativeIndexSafeError(bounded, result.Error)
	}
	return result.RowsAffected, nil
}
