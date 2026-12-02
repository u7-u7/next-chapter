package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func answerTokenUsageReady(tx *gorm.DB) (bool, error) {
	var ready bool
	err := tx.Raw("SELECT to_regclass('career_answer_token_usage') IS NOT NULL").Scan(&ready).Error
	return ready, err
}

func readAnswerTokenUsage(tx *gorm.DB, scope types.CareerScope, row *types.CareerAnswerRecord) (*types.CareerAnswerTokenCounts, error) {
	if row.SendConsumedAt == nil || (row.Status != "succeeded" && (row.Status != "unknown" || row.ErrorCode != "invalid_output")) {
		return nil, nil
	}
	ready, err := answerTokenUsageReady(tx)
	if err != nil || !ready {
		return nil, err
	}
	var counts types.CareerAnswerTokenCounts
	found := tx.Raw(`SELECT prompt_tokens, completion_tokens, total_tokens FROM career_answer_token_usage
		WHERE tenant_id=? AND subject_id=? AND operation='answer' AND run_id=?`,
		scope.TenantID, scope.SubjectID, row.ID).Scan(&counts)
	if found.Error != nil || found.RowsAffected == 0 {
		return nil, found.Error
	}
	if !counts.Valid() {
		return nil, types.ErrCareerConflict
	}
	return &counts, nil
}

func saveAnswerTokenUsage(tx *gorm.DB, scope types.CareerScope, answer *types.CareerAnswerRecord, counts *types.CareerAnswerTokenCounts) error {
	if counts == nil || !counts.Valid() {
		return nil
	}
	// Older schemas can still accept a valid answer during a rolling release.
	ready, err := answerTokenUsageReady(tx)
	if err != nil || !ready {
		return err
	}
	fields := map[string]any{
		"tenant_id": scope.TenantID, "subject_id": scope.SubjectID, "run_id": answer.ID,
		"prompt_tokens": counts.PromptTokens, "completion_tokens": counts.CompletionTokens, "total_tokens": counts.TotalTokens,
	}
	if answer.Status == "unknown" && answer.ErrorCode == "invalid_output" {
		// Older deployments can preserve the failure without storing its
		// accounting observation until the outcome constraint is installed.
		var supportsFailure bool
		err = tx.Raw(`SELECT EXISTS (SELECT 1 FROM pg_attribute
			WHERE attrelid=to_regclass('career_answer_token_usage') AND attname='response_status' AND NOT attisdropped)`).Scan(&supportsFailure).Error
		if err != nil || !supportsFailure {
			return err
		}
		fields["response_status"] = "invalid_output"
	}
	rate, err := readAnswerRate(tx, scope, answer.ID)
	if err != nil {
		return err
	}
	if rate != nil {
		fields["currency"] = rate.Currency
		fields["prompt_micros_per_million"] = rate.PromptMicrosPerMillion
		fields["completion_micros_per_million"] = rate.CompletionMicrosPerMillion
	}
	return tx.Table("career_answer_token_usage").Create(fields).Error
}
