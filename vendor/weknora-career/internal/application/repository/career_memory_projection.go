package repository

import (
	"context"
	"errors"
	"net"
	"net/url"
	"strings"
	"time"
	"unicode"

	domain "github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerProjectionRepository struct{ db *gorm.DB }

func NewCareerMemoryProjectionRepository(db *gorm.DB) interfaces.CareerMemoryProjectionRepository {
	return &careerProjectionRepository{db}
}

type projectionIntent struct {
	ID, MemoryID, Purpose, Destination, RecipientDigest, BodySHA256 string
	TenantID                                                        uint64
	SubjectID                                                       string
	MemoryRevision                                                  int64
	UseUntil, CreatedAt, ExpiresAt                                  time.Time
	MembershipID                                                    uint64
	MembershipUpdatedAt, UserUpdatedAt                              time.Time
	ConsumedAt                                                      *time.Time
	RequestKey, ProjectionID                                        *string
}

func (projectionIntent) TableName() string { return "career_memory_projection_intents" }

func projectionPurpose(p string) bool {
	return p == "interview_practice" || p == "learning_plan" || p == "career_coaching"
}
func projectionRecipient(digest, destination string) bool {
	if !validExtractionDigest(digest) || len(destination) > 2048 || strings.ContainsFunc(destination, unicode.IsControl) {
		return false
	}
	u, e := url.Parse(destination)
	if e != nil || u.Host == "" || u.User != nil || u.ForceQuery || u.RawQuery != "" || u.Fragment != "" || u.Opaque != "" || (u.Path != "" && u.Path != "/") {
		return false
	}
	return u.Scheme == "https" || u.Scheme == "http" && net.ParseIP(u.Hostname()) != nil && net.ParseIP(u.Hostname()).IsLoopback()
}
func projectionNow(tx *gorm.DB) (time.Time, error) {
	var now time.Time
	e := tx.Raw("SELECT clock_timestamp()").Scan(&now).Error
	return now.UTC(), e
}
func projectionFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerMemoryProjection, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerMemoryProjection
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(&row).Error
	return &row, structureNotFound(e)
}
func projectionMemory(tx *gorm.DB, s types.CareerScope, id string, revision int64, purpose string) (*types.CareerMemorySnapshot, error) {
	row, e := memoryFind(tx, s, id)
	if e != nil {
		return nil, e
	}
	if row.CurrentRevision != revision {
		return nil, types.ErrCareerConflict
	}
	v, e := memoryRead(tx, s, row, revision)
	if e != nil {
		return nil, e
	}
	if v.Status != types.CareerMemoryConfirmed || v.ConfirmedRevision == nil || *v.ConfirmedRevision != revision || v.SourceState.Changed {
		return nil, types.ErrCareerConflict
	}
	now, e := projectionNow(tx)
	if e != nil {
		return nil, e
	}
	if e = domain.CanUse(&v.CareerMemorySnapshot, purpose, now); e != nil {
		return nil, e
	}
	return &v.CareerMemorySnapshot, nil
}
func projectionRetire(tx *gorm.DB, row *types.CareerMemoryProjection, now time.Time) error {
	if row.RetiredAt != nil {
		return nil
	}
	e := tx.Model(row).Updates(map[string]any{"retired_at": now, "cleanup_state": "pending", "next_check_at": now}).Error
	if e == nil {
		row.RetiredAt = &now
		row.CleanupState = "pending"
	}
	return e
}

func projectionDenied(e error) bool {
	for _, denied := range []error{types.ErrCareerConflict, types.ErrCareerNotFound, types.ErrCareerForbidden, types.ErrCareerMemoryInvalid, types.ErrCareerMemoryLimit, types.ErrCareerMemoryContextChanged, types.ErrCareerMemoryDependencyCycle, types.ErrCareerMemoryContextLimit} {
		if errors.Is(e, denied) {
			return true
		}
	}
	return false
}

// Returns nil without a driver error for a lifecycle denial, retiring it in the
// same transaction. Callers must commit this denial instead of rolling it back.
func projectionCanonical(tx *gorm.DB, row *types.CareerMemoryProjection, recipient string, now time.Time) (*types.CareerMemorySnapshot, error) {
	if row.RetiredAt != nil {
		return nil, nil
	}
	s := types.CareerScope{TenantID: row.TenantID, SubjectID: row.SubjectID}
	member, e := careerActiveMembership(tx, s, true)
	if e != nil && !errors.Is(e, types.ErrCareerForbidden) {
		return nil, e
	}
	valid := e == nil && member.MembershipID == row.MembershipID && member.MembershipUpdatedAt.Equal(row.MembershipUpdatedAt) && member.UserUpdatedAt.Equal(row.UserUpdatedAt)
	if !valid || !now.Before(row.UseUntil) || recipient != row.RecipientDigest {
		return nil, projectionRetire(tx, row, now)
	}
	if row.SendStartedAt != nil {
		allowed, e := careerContinueModelRequest(tx, s, "openviking_projection", row.ID)
		if e != nil {
			return nil, e
		}
		if !allowed {
			return nil, projectionRetire(tx, row, now)
		}
	}
	// Source helpers also check the principal. For maintenance this context is
	// derived only from the stored owner after the locked identity admission.
	owner := types.WithPrincipal(context.WithValue(tx.Statement.Context, types.TenantIDContextKey, s.TenantID), types.Principal{Type: types.PrincipalWebUser, ID: strings.TrimPrefix(s.SubjectID, "web_user:"), ActingVia: "career-memory-projection:" + row.ID})
	memory, e := projectionMemory(tx.WithContext(owner), s, row.MemoryID, row.MemoryRevision, row.Purpose)
	if e != nil && !projectionDenied(e) {
		return nil, e
	}
	if e != nil || structureDigest(memory.Content) != row.BodySHA256 || memory.UsagePolicy == nil || row.UseUntil.After(memory.UsagePolicy.UseUntil) {
		return nil, projectionRetire(tx, row, now)
	}
	checkedAt, e := projectionNow(tx)
	if e != nil {
		return nil, e
	}
	if !checkedAt.Before(row.UseUntil) {
		return nil, projectionRetire(tx, row, checkedAt)
	}
	return memory, nil
}

func (r *careerProjectionRepository) Prepare(ctx context.Context, in types.CareerProjectionPrepare) (*types.CareerProjectionIntent, error) {
	if !projectionPurpose(in.Purpose) || !projectionRecipient(in.RecipientDigest, in.Destination) || in.ExpectedRevision < 2 || in.ExpectedRevision > types.CareerMemoryMaxRevisions {
		return nil, types.ErrCareerProjectionInvalid
	}
	var out *types.CareerProjectionIntent
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		until := in.UseUntil.UTC().Truncate(time.Microsecond)
		if !until.After(now) || until.After(now.Add(30*24*time.Hour)) {
			return types.ErrCareerProjectionInvalid
		}
		memory, e := projectionMemory(tx, s, in.MemoryID, in.ExpectedRevision, in.Purpose)
		if e != nil {
			return e
		}
		if memory.UsagePolicy == nil || until.After(memory.UsagePolicy.UseUntil) {
			return types.ErrCareerProjectionInvalid
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		var n int64
		if e = documentScope(tx, s).Where("consumed_at IS NULL AND expires_at<=clock_timestamp()").Delete(&projectionIntent{}).Error; e != nil {
			return e
		}
		if e = documentScope(tx, s).Model(&projectionIntent{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= 1000 {
			return types.ErrCareerMemoryLimit
		}
		row := projectionIntent{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, MemoryID: memory.ID, MemoryRevision: memory.Revision, BodySHA256: structureDigest(memory.Content), Purpose: in.Purpose, UseUntil: until, RecipientDigest: in.RecipientDigest, Destination: in.Destination, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt, CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		out = &types.CareerProjectionIntent{ID: row.ID, MemoryID: memory.ID, MemoryRevision: memory.Revision, Content: memory.Content, Purpose: row.Purpose, Destination: row.Destination, UseUntil: until, ExpiresAt: row.ExpiresAt}
		return nil
	})
	return out, e
}

func (r *careerProjectionRepository) Confirm(ctx context.Context, in types.CareerProjectionConfirm) (*types.CareerMemoryProjection, error) {
	if !in.ExplicitConfirm || !structureID(in.IntentID) || !validExtractionDigest(in.RequestKey) || !validExtractionDigest(in.RecipientDigest) {
		return nil, types.ErrCareerProjectionInvalid
	}
	var out *types.CareerMemoryProjection
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var intent projectionIntent
		if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", in.IntentID).Take(&intent).Error; e != nil {
			return structureNotFound(e)
		}
		if intent.ConsumedAt != nil {
			if intent.RequestKey == nil || *intent.RequestKey != in.RequestKey || intent.ProjectionID == nil {
				return types.ErrCareerConflict
			}
			var e error
			out, e = projectionFind(tx, s, *intent.ProjectionID)
			return e // Receipt recovery never consumes another send or restores retirement.
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		if !now.Before(intent.ExpiresAt) || !now.Before(intent.UseUntil) || intent.RecipientDigest != in.RecipientDigest {
			return types.ErrCareerConflict
		}
		preference, e := preferenceRow(tx, s)
		if e != nil {
			return e
		}
		if preference.Revision == 0 || !preference.AllowModelTransmission {
			return types.ErrCareerConflict
		}
		memory, e := projectionMemory(tx, s, intent.MemoryID, intent.MemoryRevision, intent.Purpose)
		if e != nil {
			return e
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		if memory.UsagePolicy == nil || intent.UseUntil.After(memory.UsagePolicy.UseUntil) || structureDigest(memory.Content) != intent.BodySHA256 || member.MembershipID != intent.MembershipID || !member.MembershipUpdatedAt.Equal(intent.MembershipUpdatedAt) || !member.UserUpdatedAt.Equal(intent.UserUpdatedAt) {
			return types.ErrCareerConflict
		}
		var rows []types.CareerMemoryProjection
		if e = documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("memory_id=? AND purpose=? AND retired_at IS NULL", intent.MemoryID, intent.Purpose).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			if _, e = projectionCanonical(tx, &rows[i], in.RecipientDigest, now); e != nil {
				return e
			}
			if rows[i].RetiredAt == nil {
				return types.ErrCareerConflict
			}
		}
		var n int64
		if e = documentScope(tx, s).Model(&types.CareerMemoryProjection{}).Where("request_key=?", in.RequestKey).Count(&n).Error; e != nil {
			return e
		}
		if n != 0 {
			return types.ErrCareerConflict
		}
		if e = documentScope(tx, s).Model(&types.CareerMemoryProjection{}).Count(&n).Error; e != nil {
			return e
		}
		if n >= 1000 {
			return types.ErrCareerMemoryLimit
		}
		now, e = projectionNow(tx)
		if e != nil {
			return e
		}
		if !now.Before(intent.ExpiresAt) || !now.Before(intent.UseUntil) {
			return types.ErrCareerConflict
		}
		out = &types.CareerMemoryProjection{ID: uuid.NewString(), IntentID: intent.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, MemoryID: intent.MemoryID, MemoryRevision: intent.MemoryRevision, BodySHA256: intent.BodySHA256, Purpose: intent.Purpose, UseUntil: intent.UseUntil, RecipientDigest: intent.RecipientDigest, Destination: intent.Destination, ModelID: "openviking:" + intent.RecipientDigest, MembershipID: intent.MembershipID, MembershipUpdatedAt: intent.MembershipUpdatedAt, UserUpdatedAt: intent.UserUpdatedAt, CreatedAt: now, RequestKey: in.RequestKey, CleanupState: "none", NextCheckAt: now}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		q := tx.Model(&intent).Where("consumed_at IS NULL AND expires_at>clock_timestamp() AND use_until>clock_timestamp()").Updates(map[string]any{"consumed_at": now, "request_key": in.RequestKey, "projection_id": out.ID})
		if q.Error != nil {
			return q.Error
		}
		if q.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
	return out, e
}

func (r *careerProjectionRepository) Revoke(ctx context.Context, id string) (*types.CareerMemoryProjection, error) {
	var out *types.CareerMemoryProjection
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var e error
		out, e = projectionFind(tx, s, id)
		if e != nil {
			return e
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		return projectionRetire(tx, out, now)
	})
	return out, e
}

func (r *careerProjectionRepository) Resolve(ctx context.Context, id, purpose, recipient string) (*types.CareerMemorySnapshot, error) {
	var out *types.CareerMemorySnapshot
	e := (&careerMatchRepository{r.db}).transaction(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, e := preferenceRow(tx, s); e != nil {
			return e
		}
		row, e := projectionFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.Purpose != purpose || row.ReadyAt == nil {
			return nil
		}
		now, e := projectionNow(tx)
		if e != nil {
			return e
		}
		out, e = projectionCanonical(tx, row, recipient, now)
		return e
	})
	if e == nil && out == nil {
		e = types.ErrCareerNotFound
	}
	return out, e
}
