package repository

import (
	"context"
	"errors"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerRecallRepository struct{ db *gorm.DB }

func NewCareerMemoryRecallRepository(db *gorm.DB) interfaces.CareerMemoryRecallRepository {
	return &careerRecallRepository{db}
}

type careerRecallRecord struct {
	ID, SubjectID, QueryText, Purpose, RecipientDigest, Destination, ModelID string
	TenantID                                                                 uint64
	TopK, SourceCount                                                        int
	MembershipID                                                             uint64
	MembershipUpdatedAt, UserUpdatedAt, CreatedAt, ExpiresAt                 time.Time
	Status, ErrorCode                                                        string
	Candidates                                                               []types.CareerRecallCandidate `gorm:"type:jsonb;serializer:json"`
	SendConsumedAt, DeadlineAt                                               *time.Time
	RequestKey                                                               *string
}

func (careerRecallRecord) TableName() string            { return "career_memory_recalls" }
func (careerRecallRecord) String() string               { return "private recall record [redacted]" }
func (careerRecallRecord) GoString() string             { return "private recall record [redacted]" }
func (careerRecallRecord) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

type careerRecallSelection struct {
	QueryID, ProjectionID, SubjectID string
	TenantID                         uint64
}

func (careerRecallSelection) TableName() string            { return "career_memory_recall_selections" }
func (careerRecallSelection) String() string               { return "private recall selection [redacted]" }
func (careerRecallSelection) GoString() string             { return "private recall selection [redacted]" }
func (careerRecallSelection) MarshalJSON() ([]byte, error) { return []byte("{}"), nil }

func (r *careerRecallRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	if ctx == nil {
		return types.ErrCareerForbidden
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return (&careerMatchRepository{r.db}).transaction(bounded, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := preferenceRow(tx, s); e != nil {
			return e
		}
		return fn(tx, s)
	})
}
func recallInput(in types.CareerRecallIssue) bool {
	if !projectionPurpose(in.Purpose) || in.TopK < 1 || in.TopK > 5 || len(in.ProjectionIDs) < 1 || len(in.ProjectionIDs) > 5 || len(in.Query) > 4096 || !types.InterviewTextValid(in.Query, 1000, false) {
		return false
	}
	seen := map[string]bool{}
	for _, id := range in.ProjectionIDs {
		if !structureID(id) || seen[id] {
			return false
		}
		seen[id] = true
	}
	return true
}
func recallPurgeExpired(tx *gorm.DB, s types.CareerScope) error {
	return tx.Exec("DELETE FROM career_memory_recalls WHERE id IN (SELECT id FROM career_memory_recalls WHERE tenant_id=? AND subject_id=? AND expires_at<=clock_timestamp() ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)", s.TenantID, s.SubjectID).Error
}

// Local-only bounded retention maintenance, independent of remote configuration
// and active owner membership. Query budget facts have no cascading query FK.
func (r *careerRecallRepository) PurgeExpired(ctx context.Context) error {
	return (&careerProjectionRepository{r.db}).workerTransaction(ctx, func(tx *gorm.DB) error {
		if tx.Dialector.Name() != "postgres" {
			return types.ErrCareerNativeIndexUnavailable
		}
		return tx.Exec("DELETE FROM career_memory_recalls WHERE id IN (SELECT id FROM career_memory_recalls WHERE expires_at<=clock_timestamp() ORDER BY expires_at,id LIMIT 100 FOR UPDATE SKIP LOCKED)").Error
	})
}
func recallFind(tx *gorm.DB, s types.CareerScope, id string) (*careerRecallRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row careerRecallRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func recallDelete(tx *gorm.DB, s types.CareerScope, id string) error {
	return documentScope(tx, s).Where("id=?", id).Delete(&careerRecallRecord{}).Error
}

// Invalid lifecycle authorization is committed as erasure, never rolled back
// merely to return a not-found response. Dependency errors do not erase data.
func recallSelected(tx *gorm.DB, s types.CareerScope, ids []string, purpose, recipient string, now time.Time) ([]types.CareerRecallMemory, error) {
	out := make([]types.CareerRecallMemory, 0, len(ids))
	for _, id := range ids {
		projection, e := projectionFind(tx, s, id)
		if e != nil {
			return nil, e
		}
		if projection.Purpose != purpose || projection.RecipientDigest != recipient || projection.ReadyAt == nil {
			return nil, types.ErrCareerConflict
		}
		memory, e := projectionCanonical(tx, projection, recipient, now)
		if e != nil {
			return nil, e
		}
		if memory == nil {
			return nil, types.ErrCareerConflict
		}
		out = append(out, types.CareerRecallMemory{ProjectionID: projection.ID, MemoryID: memory.ID, MemoryRevision: memory.Revision, Kind: memory.Kind, Content: memory.Content, UseUntil: projection.UseUntil, UsagePolicy: memory.UsagePolicy})
	}
	return out, nil
}
func recallUnknown(tx *gorm.DB, row *careerRecallRecord, code string) error {
	if row.Status != "sending" {
		return nil
	}
	if e := tx.Model(row).Updates(map[string]any{"status": "unknown", "error_code": code}).Error; e != nil {
		return e
	}
	row.Status, row.ErrorCode = "unknown", code
	return nil
}
func recallAccess(tx *gorm.DB, s types.CareerScope, id, recipient string) (*careerRecallRecord, []types.CareerRecallMemory, error) {
	row, e := recallFind(tx, s, id)
	if e != nil {
		return nil, nil, e
	}
	now, e := projectionNow(tx)
	if e != nil {
		return nil, nil, e
	}
	if !now.Before(row.ExpiresAt) {
		return nil, nil, recallDelete(tx, s, id)
	}
	if recipient != "" && row.RecipientDigest != recipient {
		return nil, nil, types.ErrCareerConflict
	}
	member, e := careerActiveMembership(tx, s, true)
	if e != nil {
		return nil, nil, e
	}
	if member.MembershipID != row.MembershipID || !member.MembershipUpdatedAt.Equal(row.MembershipUpdatedAt) || !member.UserUpdatedAt.Equal(row.UserUpdatedAt) {
		return nil, nil, recallDelete(tx, s, id)
	}
	var links []careerRecallSelection
	if e = documentScope(tx, s).Where("query_id=?", id).Order("projection_id").Find(&links).Error; e != nil {
		return nil, nil, e
	}
	ids := make([]string, 0, len(links))
	for _, link := range links {
		ids = append(ids, link.ProjectionID)
	}
	if len(ids) != row.SourceCount {
		return nil, nil, recallDelete(tx, s, id)
	}
	selected, e := recallSelected(tx, s, ids, row.Purpose, row.RecipientDigest, now)
	if projectionDenied(e) {
		return nil, nil, recallDelete(tx, s, id)
	}
	if e != nil {
		return nil, nil, e
	}
	now, e = projectionNow(tx)
	if e != nil {
		return nil, nil, e
	}
	if !now.Before(row.ExpiresAt) {
		return nil, nil, recallDelete(tx, s, id)
	}
	if row.Status == "sending" && (row.DeadlineAt == nil || !now.Before(*row.DeadlineAt)) {
		if e = recallUnknown(tx, row, "expired"); e != nil {
			return nil, nil, e
		}
	}
	return row, selected, nil
}
func recallView(row *careerRecallRecord, selected []types.CareerRecallMemory) *types.CareerRecallView {
	return &types.CareerRecallView{ID: row.ID, Query: row.QueryText, Purpose: row.Purpose, Destination: row.Destination, TopK: row.TopK, Status: row.Status, ErrorCode: row.ErrorCode, DeliveryMayHaveOccurred: row.SendConsumedAt != nil, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Selected: selected}
}
func (r *careerRecallRepository) Issue(ctx context.Context, in types.CareerRecallPrepare) (*types.CareerRecallView, error) {
	if !recallInput(in.CareerRecallIssue) || !projectionRecipient(in.RecipientDigest, in.Destination) {
		return nil, types.ErrCareerRecallInvalid
	}
	var out *types.CareerRecallView
	var denied error
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := recallPurgeExpired(tx, s); e != nil {
			return e
		}
		var count int64
		if e := documentScope(tx, s).Model(&careerRecallRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 1000 {
			return types.ErrCareerMemoryLimit
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		ids := append([]string(nil), in.ProjectionIDs...)
		sort.Strings(ids)
		selected, e := recallSelected(tx, s, ids, in.Purpose, in.RecipientDigest, now)
		if projectionDenied(e) {
			denied = e
			return nil
		}
		if e != nil {
			return e
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		row := careerRecallRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, QueryText: in.Query, Purpose: in.Purpose, TopK: in.TopK, SourceCount: len(ids), RecipientDigest: in.RecipientDigest, Destination: in.Destination, ModelID: "openviking:" + in.RecipientDigest, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute), Status: "awaiting_consent", Candidates: []types.CareerRecallCandidate{}}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		for _, id := range ids {
			if e = tx.Create(&careerRecallSelection{QueryID: row.ID, ProjectionID: id, TenantID: s.TenantID, SubjectID: s.SubjectID}).Error; e != nil {
				return e
			}
		}
		out = recallView(&row, selected)
		return nil
	})
	if e == nil && denied != nil {
		e = denied
	}
	return out, e
}
func (r *careerRecallRepository) View(ctx context.Context, id string) (*types.CareerRecallView, error) {
	var out *types.CareerRecallView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, selected, e := recallAccess(tx, s, id, "")
		if e != nil || row == nil {
			return e
		}
		out = recallView(row, selected)
		return nil
	})
	if e == nil && out == nil {
		e = types.ErrCareerNotFound
	}
	return out, e
}
func (r *careerRecallRepository) Recent(ctx context.Context) ([]types.CareerRecallView, error) {
	out := []types.CareerRecallView{}
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := recallPurgeExpired(tx, s); e != nil {
			return e
		}
		var rows []careerRecallRecord
		if e := documentScope(tx, s).Where("expires_at>clock_timestamp()").Order("created_at DESC,id").Limit(20).Find(&rows).Error; e != nil {
			return e
		}
		for _, item := range rows {
			row, selected, e := recallAccess(tx, s, item.ID, "")
			if errors.Is(e, types.ErrCareerNotFound) {
				continue // A prior canonical retirement can erase several previews.
			}
			if e != nil {
				return e
			}
			if row != nil {
				out = append(out, *recallView(row, selected))
			}
		}
		return nil
	})
	return out, e
}
func (r *careerRecallRepository) Delete(ctx context.Context, id string) error {
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := recallFind(tx, s, id); e != nil {
			return e
		}
		return recallDelete(tx, s, id)
	})
}
