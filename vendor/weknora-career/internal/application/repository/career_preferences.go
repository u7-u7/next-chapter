package repository

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"
)

type careerPreferencesRepository struct{ db *gorm.DB }

func NewCareerPreferencesRepository(db *gorm.DB) interfaces.CareerPreferencesRepository {
	return &careerPreferencesRepository{db}
}
func preferenceInput(in types.CareerPreferenceWrite) bool {
	return in.ExpectedRevision >= 0 && in.DailyModelCallLimit >= 0 && in.DailyModelCallLimit <= types.CareerDailyModelCallsMax && len(in.PreferredChatModelID) <= 256 && utf8.ValidString(in.PreferredChatModelID) && strings.TrimSpace(in.PreferredChatModelID) == in.PreferredChatModelID && strings.IndexFunc(in.PreferredChatModelID, unicode.IsControl) < 0
}
func preferenceRow(tx *gorm.DB, s types.CareerScope) (*types.CareerPreferences, error) {
	var p types.CareerPreferences
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&p).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return &types.CareerPreferences{}, nil
	}
	if e != nil {
		return nil, e
	}
	return &p, nil
}
func preferenceView(tx *gorm.DB, s types.CareerScope, p *types.CareerPreferences) (*types.CareerPreferenceView, error) {
	var date string
	if e := tx.Raw("SELECT (clock_timestamp() AT TIME ZONE 'UTC')::date::text").Scan(&date).Error; e != nil {
		return nil, e
	}
	var used int64
	if e := documentScope(tx, s).Model(&types.CareerModelRequestReservation{}).Where("utc_date=?::date", date).Count(&used).Error; e != nil {
		return nil, e
	}
	return &types.CareerPreferenceView{Preferences: *p, Usage: types.CareerPreferenceUsage{UTCDate: date, ReservedRequests: int(used), RemainingRequests: max(0, p.DailyModelCallLimit-int(used))}}, nil
}

// Creation and revision timestamps share the database clock. A worker host may
// lag behind PostgreSQL, and clock correction must not move a saved time back.
func careerPreferenceTime(tx *gorm.DB, previous time.Time) (time.Time, error) {
	var now time.Time
	err := tx.Raw("SELECT GREATEST(clock_timestamp(), ?::timestamptz)", previous).Scan(&now).Error
	return now.UTC(), err
}
func (r *careerPreferencesRepository) Get(ctx context.Context) (*types.CareerPreferenceView, error) {
	var out *types.CareerPreferenceView
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		p, e := preferenceRow(tx, s)
		if e != nil {
			return e
		}
		out, e = preferenceSettingsView(tx, s, p)
		return e
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}
func (r *careerPreferencesRepository) Put(ctx context.Context, in types.CareerPreferenceWrite) (*types.CareerPreferenceView, error) {
	if !preferenceInput(in) {
		return nil, types.ErrCareerPreferencesInvalid
	}
	var out *types.CareerPreferenceView
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		p, e := preferenceRow(tx, s)
		if e != nil {
			return e
		}
		if p.Revision != in.ExpectedRevision {
			return types.ErrCareerConflict
		}
		now, e := careerPreferenceTime(tx, p.UpdatedAt)
		if e != nil {
			return e
		}
		if p.Revision == 0 {
			p = &types.CareerPreferences{TenantID: s.TenantID, SubjectID: s.SubjectID, Revision: 1, CareerPreferenceFields: in.CareerPreferenceFields, CreatedAt: now, UpdatedAt: now}
			if e = tx.Create(p).Error; e != nil {
				return e
			}
		} else {
			q := documentScope(tx, s).Model(&types.CareerPreferences{}).Where("revision=?", p.Revision).Updates(map[string]any{"revision": p.Revision + 1, "preferred_chat_model_id": in.PreferredChatModelID, "allow_model_transmission": in.AllowModelTransmission, "allow_interview_memory": in.AllowInterviewMemory, "daily_model_call_limit": in.DailyModelCallLimit, "updated_at": now})
			if q.Error != nil {
				return q.Error
			}
			if q.RowsAffected != 1 {
				return types.ErrCareerConflict
			}
			p.Revision++
			p.CareerPreferenceFields = in.CareerPreferenceFields
			p.UpdatedAt = now
		}
		out, e = preferenceSettingsView(tx, s, p)
		return e
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}

// Called only inside the existing source-owner locked send transaction. A
// reservation counts possible delivery, including a later timeout/unknown result.
func careerAdmitModelRequest(tx *gorm.DB, s types.CareerScope, operation, id, model string, memory bool) (string, error) {
	p, e := preferenceRow(tx, s)
	if e != nil {
		return "", e
	}
	if p.Revision == 0 || !p.AllowModelTransmission || (memory && !p.AllowInterviewMemory) {
		return "configuration_changed", nil
	}
	v, e := preferenceView(tx, s, p)
	if e != nil {
		return "", e
	}
	if v.Usage.RemainingRequests <= 0 {
		return "capacity_limit", nil
	}
	var existing int64
	if e = documentScope(tx, s).Model(&types.CareerModelRequestReservation{}).Where("operation=? AND run_id=?", operation, id).Count(&existing).Error; e != nil {
		return "", e
	}
	if existing != 0 {
		return "configuration_changed", nil
	}
	credential, e := credentialRow(tx, s, model)
	if e != nil {
		return "", e
	}
	if credential.Mode == "blocked" {
		return "configuration_changed", nil
	}
	row := types.CareerModelRequestReservation{TenantID: s.TenantID, SubjectID: s.SubjectID, Operation: operation, RunID: id, ModelID: model, UsesMemory: memory, PreferencesRevision: p.Revision, CredentialRevision: credential.Revision, UTCDate: v.Usage.UTCDate}
	return "", tx.Create(&row).Error
}
func careerContinueModelRequest(tx *gorm.DB, s types.CareerScope, operation, id string) (bool, error) {
	p, e := preferenceRow(tx, s)
	if e != nil {
		return false, e
	}
	if p.Revision == 0 || !p.AllowModelTransmission {
		return false, nil
	}
	var row types.CareerModelRequestReservation
	e = documentScope(tx, s).Take(&row, "operation=? AND run_id=?", operation, id).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return false, nil
	}
	if e != nil {
		return false, e
	}
	credential, e := credentialRow(tx, s, row.ModelID)
	if e != nil {
		return false, e
	}
	return credential.Mode != "blocked" && credential.Revision == row.CredentialRevision && (!row.UsesMemory || p.AllowInterviewMemory), nil
}
