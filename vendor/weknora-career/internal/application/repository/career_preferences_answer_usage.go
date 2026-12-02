package repository

import (
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

// The request reservation supplies the owner and UTC day even after the
// answer is deleted. Optional fields in older usage schemas remain missing.
const dailyAnswerUsageSQL = `
WITH daily AS (
    SELECT u.run_id, u.prompt_tokens, u.completion_tokens, u.total_tokens, to_jsonb(u) AS accounting
    FROM career_model_request_reservations r
    LEFT JOIN career_answer_token_usage u USING (tenant_id, subject_id, operation, run_id)
    WHERE r.tenant_id=? AND r.subject_id=? AND r.operation='answer' AND r.utc_date=?::date
)
SELECT COALESCE(accounting->>'currency', '') AS currency, COUNT(*) AS reserved_requests,
       COUNT(run_id) AS reported_requests,
       COUNT(*) FILTER (WHERE accounting->>'response_status'='invalid_output') AS reported_failures,
       COALESCE(SUM(prompt_tokens), 0) AS prompt_tokens,
       COALESCE(SUM(completion_tokens), 0) AS completion_tokens,
       COALESCE(SUM(total_tokens), 0) AS total_tokens,
       COALESCE(SUM(prompt_tokens::numeric * (accounting->>'prompt_micros_per_million')::numeric +
                    completion_tokens::numeric * (accounting->>'completion_micros_per_million')::numeric), 0)::text AS amount_picos
FROM daily
GROUP BY COALESCE(accounting->>'currency', '')
ORDER BY currency`

func dailyAnswerUsage(tx *gorm.DB, scope types.CareerScope, utcDate string) (*types.CareerDailyAnswerUsage, error) {
	ready, err := answerTokenUsageReady(tx)
	if err != nil || !ready {
		return nil, err
	}
	var rows []struct {
		Currency, AmountPicos                                string
		ReservedRequests, ReportedRequests, ReportedFailures int64
		PromptTokens, CompletionTokens, TotalTokens          int64
	}
	if err = tx.Raw(dailyAnswerUsageSQL, scope.TenantID, scope.SubjectID, utcDate).Scan(&rows).Error; err != nil {
		return nil, err
	}
	totals := &types.CareerDailyAnswerUsage{Estimates: []types.CareerDailyAnswerEstimate{}}
	for _, row := range rows {
		totals.ReservedRequests += row.ReservedRequests
		totals.ReportedRequests += row.ReportedRequests
		totals.ReportedFailures += row.ReportedFailures
		totals.PromptTokens += row.PromptTokens
		totals.CompletionTokens += row.CompletionTokens
		totals.TotalTokens += row.TotalTokens
		if row.Currency != "" {
			totals.Estimates = append(totals.Estimates, types.CareerDailyAnswerEstimate{
				Currency: row.Currency, AmountPicos: row.AmountPicos, Requests: row.ReportedRequests,
			})
		}
	}
	return totals, nil
}

// Keep daily accounting on the settings path. Request admission continues
// to depend only on its existing request-count query.
func preferenceSettingsView(tx *gorm.DB, scope types.CareerScope, p *types.CareerPreferences) (*types.CareerPreferenceView, error) {
	view, err := preferenceView(tx, scope, p)
	if err != nil {
		return nil, err
	}
	view.Usage.Answers, err = dailyAnswerUsage(tx, scope, view.Usage.UTCDate)
	if err != nil {
		return nil, err
	}
	return view, nil
}
