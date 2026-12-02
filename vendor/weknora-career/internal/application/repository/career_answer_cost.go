package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func answerRateQuoteReady(tx *gorm.DB) (bool, error) {
	var ready bool
	err := tx.Raw("SELECT to_regclass('career_answer_rate_quotes') IS NOT NULL").Scan(&ready).Error
	return ready, err
}

func readAnswerRate(tx *gorm.DB, scope types.CareerScope, id string) (*types.CareerAnswerUnitRate, error) {
	ready, err := answerRateQuoteReady(tx)
	if err != nil || !ready {
		return nil, err
	}
	var rate types.CareerAnswerUnitRate
	row := tx.Raw(`SELECT currency, prompt_micros_per_million, completion_micros_per_million
		FROM career_answer_rate_quotes WHERE tenant_id=? AND subject_id=? AND answer_id=?`,
		scope.TenantID, scope.SubjectID, id).Scan(&rate)
	if row.Error != nil || row.RowsAffected == 0 {
		return nil, row.Error
	}
	if !rate.Valid() {
		return nil, types.ErrCareerConflict
	}
	return &rate, nil
}

func saveAnswerRate(tx *gorm.DB, scope types.CareerScope, answer types.CareerAnswerRecord, rate *types.CareerAnswerUnitRate) error {
	if rate == nil || answer.Status != "awaiting_consent" {
		return nil
	}
	if !rate.Valid() {
		return types.ErrCareerNativeInvalid
	}
	ready, err := answerRateQuoteReady(tx)
	if err != nil || !ready {
		return err
	}
	return tx.Exec(`INSERT INTO career_answer_rate_quotes (tenant_id, subject_id, answer_id, currency, prompt_micros_per_million, completion_micros_per_million)
		VALUES (?, ?, ?, ?, ?, ?)`, scope.TenantID, scope.SubjectID, answer.ID, rate.Currency,
		rate.PromptMicrosPerMillion, rate.CompletionMicrosPerMillion).Error
}
