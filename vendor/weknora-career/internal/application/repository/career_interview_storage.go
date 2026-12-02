package repository

import (
	"context"
	"encoding/json"
	"errors"
	"github.com/Tencent/WeKnora/internal/application/careermatchreview"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
	"reflect"
	"time"
)

type careerInterviewRepository struct{ db *gorm.DB }

func NewCareerInterviewRepository(db *gorm.DB) interfaces.CareerInterviewRepository {
	return &careerInterviewRepository{db}
}
func (r *careerInterviewRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerMatchRepository{r.db}).transaction(ctx, fn)
}
func interviewMode(s string) bool { return types.InterviewModeValid(s) }

func interviewState(s string) bool {
	return s == "draft" || s == "active" || s == "ended" || s == "cancelled"
}
func interviewText(s string, max int, empty bool) bool {
	return types.InterviewTextValid(s, max, empty)
}

func interviewSession(row *types.CareerInterviewRecord) types.CareerInterviewSession {
	return types.CareerInterviewSession{ID: row.ID, TenantID: row.TenantID, SubjectID: row.SubjectID, Mode: row.Mode, Revision: row.Revision, Status: row.Status, Basis: row.Basis, CreatedAt: row.CreatedAt.UTC(), EndedAt: row.EndedAt}
}
func interviewFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerInterviewRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	v := &types.CareerInterviewRecord{}
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Where("id=?", id).Take(v).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if v.EndedAt != nil {
		t := v.EndedAt.UTC()
		v.EndedAt = &t
	}
	return v, nil
}
func interviewSources(tx *gorm.DB, s types.CareerScope, b types.CareerMatchBasis) ([]types.CareerInterviewSource, error) {
	sources, e := matchSources(tx, s, b.Resume.StructureID, b.Resume.Revision, b.Job.StructureID, b.Job.Revision)
	if e != nil {
		return nil, e
	}
	pins, e := careermatchreview.Pins(sources)
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(pins, b) {
		return nil, types.ErrCareerConflict
	}
	out := []types.CareerInterviewSource{}
	for _, pin := range []types.CareerMatchPin{b.Resume, b.Job} {
		set, e := structureFind(tx, s, pin.StructureID)
		if e != nil {
			return nil, e
		}
		source, e := structureLive(tx, s, set)
		if e != nil {
			return nil, e
		}
		if !reflect.DeepEqual(source.Basis, pin.Source) {
			return nil, types.ErrCareerConflict
		}
		if !interviewText(source.Text, types.CareerInterviewMaxSourceRunes, false) {
			return nil, types.ErrCareerInterviewInvalid
		}
		out = append(out, types.CareerInterviewSource{ID: pin.StructureID, Kind: source.Basis.DocumentKind, Text: source.Text})
	}
	return out, nil
}
func interviewPayloadSize(row *types.CareerInterviewRecord, sources []types.CareerInterviewSource, messages []types.CareerInterviewMessage) error {
	b, e := json.Marshal(types.CareerInterviewInput{Operation: "followup", Mode: row.Mode, SessionRevision: row.Revision, ExpectedNextSequence: row.NextSequence, Sources: sources, Transcript: messages, RubricVersion: types.CareerInterviewRubricVersion})
	if e != nil {
		return types.ErrCareerInterviewInvalid
	}
	if len(b) > types.CareerInterviewMaxInputBytes {
		return types.ErrCareerInterviewLimit
	}
	return nil
}
func interviewRead(tx *gorm.DB, s types.CareerScope, row *types.CareerInterviewRecord) (*types.CareerInterviewView, []types.CareerInterviewSource, error) {
	sources, e := interviewSources(tx, s, row.Basis)
	if e != nil {
		return nil, nil, e
	}
	if row.ResumeStructureID != row.Basis.Resume.StructureID || row.ResumeRevision != row.Basis.Resume.Revision || row.JobStructureID != row.Basis.Job.StructureID || row.JobRevision != row.Basis.Job.Revision {
		return nil, nil, types.ErrCareerConflict
	}
	var records []types.CareerInterviewMessageRecord
	if e = documentScope(tx, s).Where("session_id=?", row.ID).Order("sequence ASC").Limit(41).Find(&records).Error; e != nil {
		return nil, nil, e
	}
	if len(records) > 40 || row.NextSequence != len(records)+1 {
		return nil, nil, types.ErrCareerConflict
	}
	messages := []types.CareerInterviewMessage{}
	for i, v := range records {
		if v.Sequence != i+1 || !structureID(v.ID) {
			return nil, nil, types.ErrCareerConflict
		}
		if i%2 == 0 {
			if v.Role != "assistant" || v.Kind != "question" || !interviewText(v.Text, types.CareerInterviewMaxQuestionRunes, false) {
				return nil, nil, types.ErrCareerConflict
			}
		} else if v.Role != "user" || !((v.Kind == "answer" && interviewText(v.Text, types.CareerInterviewMaxAnswerRunes, false)) || (v.Kind == "skipped" && v.Text == "")) {
			return nil, nil, types.ErrCareerConflict
		}
		messages = append(messages, types.CareerInterviewMessage{ID: v.ID, Sequence: v.Sequence, Role: v.Role, Kind: v.Kind, Text: v.Text})
	}
	if !interviewMode(row.Mode) || !interviewState(row.Status) || (row.Status == "draft" && len(messages) != 0) || (row.Status == "active" && len(messages) == 0) || (row.Status == "ended" && (len(messages) < 2 || len(messages)%2 != 0)) {
		return nil, nil, types.ErrCareerConflict
	}
	if e = interviewPayloadSize(row, sources, messages); e != nil {
		return nil, nil, e
	}
	return &types.CareerInterviewView{Session: interviewSession(row), Messages: messages}, sources, nil
}
func interviewFingerprint(v any) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", types.ErrCareerInterviewInvalid
	}
	return structureDigest(string(b)), nil
}
func interviewReceipt(tx *gorm.DB, s types.CareerScope, key, fp, operation string) (*types.CareerInterviewReceipt, error) {
	if !validExtractionDigest(key) {
		return nil, types.ErrCareerInterviewInvalid
	}
	var r types.CareerInterviewReceipt
	e := documentScope(tx, s).Where("request_key=?", key).Take(&r).Error
	if e == nil {
		if r.Fingerprint == "" || r.SessionID == nil {
			return nil, types.ErrCareerNotFound
		}
		if r.Fingerprint != fp || r.Operation != operation {
			return nil, types.ErrCareerConflict
		}
		return &r, nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, e
	}
	var n int64
	if e = documentScope(tx, s).Model(&types.CareerInterviewReceipt{}).Count(&n).Error; e != nil {
		return nil, e
	}
	if n >= types.CareerInterviewMaxReceipts {
		return nil, types.ErrCareerInterviewLimit
	}
	return nil, nil
}
func (r *careerInterviewRepository) Create(ctx context.Context, in types.CareerInterviewCreate) (out *types.CareerInterviewView, err error) {
	if !interviewMode(in.Mode) {
		return nil, types.ErrCareerInterviewInvalid
	}
	fp, err := interviewFingerprint(in)
	if err != nil {
		return nil, err
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		receipt, e := interviewReceipt(tx, s, in.RequestKey, fp, "create")
		if e != nil {
			return e
		}
		if receipt != nil {
			row, e := interviewFind(tx, s, *receipt.SessionID)
			if e != nil {
				return e
			}
			out, _, e = interviewRead(tx, s, row)
			return e
		}
		sources, e := matchSources(tx, s, in.ResumeStructureID, in.ResumeRevision, in.JobStructureID, in.JobRevision)
		if e != nil {
			return e
		}
		basis, e := careermatchreview.Pins(sources)
		if e != nil {
			return e
		}
		actual, e := interviewSources(tx, s, basis)
		if e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerInterviewRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= types.CareerInterviewMaxSessions {
			return types.ErrCareerInterviewLimit
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		row := &types.CareerInterviewRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Mode: in.Mode, Revision: 1, Status: "draft", Basis: basis, ResumeStructureID: in.ResumeStructureID, ResumeRevision: in.ResumeRevision, JobStructureID: in.JobStructureID, JobRevision: in.JobRevision, NextSequence: 1, CreatedAt: now, UpdatedAt: now}
		if e = interviewPayloadSize(row, actual, []types.CareerInterviewMessage{}); e != nil {
			return e
		}
		if e = tx.Create(row).Error; e != nil {
			return e
		}
		if e = tx.Create(&types.CareerInterviewReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fp, Operation: "create", SessionID: &row.ID}).Error; e != nil {
			return e
		}
		out = &types.CareerInterviewView{Session: interviewSession(row), Messages: []types.CareerInterviewMessage{}}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerInterviewRepository) Get(ctx context.Context, id string) (out *types.CareerInterviewView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		out, _, e = interviewRead(tx, s, row)
		return e
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerInterviewRepository) PreparedSources(ctx context.Context, id string) (out *types.CareerInterviewPreparedSources, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		view, sources, e := interviewRead(tx, s, row)
		if e != nil {
			return e
		}
		out = &types.CareerInterviewPreparedSources{Session: view.Session, Sources: sources, Transcript: view.Messages}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerInterviewRepository) List(ctx context.Context, mode, status string, limit, offset int) (out []*types.CareerInterviewSession, total int64, err error) {
	if limit < 1 || limit > 100 || offset < 0 || offset > 10000 || (mode != "" && !interviewMode(mode)) || (status != "" && !interviewState(status)) {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := func() *gorm.DB {
			q := documentScope(tx, s).Model(&types.CareerInterviewRecord{})
			if mode != "" {
				q = q.Where("mode=?", mode)
			}
			if status != "" {
				q = q.Where("status=?", status)
			}
			return q
		}
		if e := q().Count(&total).Error; e != nil {
			return e
		}
		var rows []types.CareerInterviewRecord
		if e := q().Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&rows).Error; e != nil {
			return e
		}
		out = []*types.CareerInterviewSession{}
		for _, row := range rows {
			view, _, e := interviewRead(tx, s, &row)
			if e != nil {
				return e
			}
			session := view.Session
			out = append(out, &session)
		}
		return nil
	})
	if err != nil {
		return nil, 0, err
	}
	return
}
func (r *careerInterviewRepository) Answer(ctx context.Context, id string, in types.CareerInterviewAnswer) (out *types.CareerInterviewAnswerResult, err error) {
	if in.ExpectedRevision < 1 || !structureID(in.QuestionID) || in.QuestionSequence < 1 || in.QuestionSequence > 39 || in.QuestionSequence%2 != 1 || (in.Skipped && in.Text != "") || (!in.Skipped && !interviewText(in.Text, types.CareerInterviewMaxAnswerRunes, false)) {
		return nil, types.ErrCareerInterviewInvalid
	}
	fp, err := interviewFingerprint(struct {
		SessionID string
		Answer    types.CareerInterviewAnswer
	}{id, in})
	if err != nil {
		return nil, err
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		view, sources, e := interviewRead(tx, s, row)
		if e != nil {
			return e
		}
		receipt, e := interviewReceipt(tx, s, in.RequestKey, fp, "answer")
		if e != nil {
			return e
		}
		if receipt != nil {
			if *receipt.SessionID != id || receipt.MessageID == nil {
				return types.ErrCareerConflict
			}
			for _, m := range view.Messages {
				if m.ID == *receipt.MessageID {
					out = &types.CareerInterviewAnswerResult{Session: view.Session, Message: m}
					return nil
				}
			}
			return types.ErrCareerConflict
		}
		if row.Status != "active" || row.Revision != in.ExpectedRevision || len(view.Messages) == 0 || len(view.Messages)%2 != 1 || row.NextSequence > 40 {
			return types.ErrCareerConflict
		}
		last := view.Messages[len(view.Messages)-1]
		if last.ID != in.QuestionID || last.Sequence != in.QuestionSequence {
			return types.ErrCareerConflict
		}
		kind := "answer"
		if in.Skipped {
			kind = "skipped"
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		message := types.CareerInterviewMessageRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, SessionID: id, Sequence: row.NextSequence, Role: "user", Kind: kind, Text: in.Text, CreatedAt: now}
		public := types.CareerInterviewMessage{ID: message.ID, Sequence: message.Sequence, Role: message.Role, Kind: message.Kind, Text: message.Text}
		messages := append(view.Messages, public)
		row.NextSequence++
		row.Revision++
		if e = interviewPayloadSize(row, sources, messages); e != nil {
			return e
		}
		if e = tx.Create(&message).Error; e != nil {
			return e
		}
		res := documentScope(tx, s).Model(&types.CareerInterviewRecord{}).Where("id=? AND revision=?", id, in.ExpectedRevision).Updates(map[string]any{"revision": row.Revision, "next_sequence": row.NextSequence, "updated_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		if e = tx.Create(&types.CareerInterviewReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Operation: "answer", Fingerprint: fp, SessionID: &row.ID, MessageID: &message.ID}).Error; e != nil {
			return e
		}
		out = &types.CareerInterviewAnswerResult{Session: interviewSession(row), Message: public}
		return nil
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerInterviewRepository) terminal(ctx context.Context, id string, expected int64, status string) (out *types.CareerInterviewSession, err error) {
	if expected < 1 {
		return nil, types.ErrCareerInterviewInvalid
	}
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		view, _, e := interviewRead(tx, s, row)
		if e != nil {
			return e
		}
		if row.Revision != expected || (row.Status != "draft" && row.Status != "active") {
			return types.ErrCareerConflict
		}
		if status == "ended" && (row.Status != "active" || len(view.Messages) < 2 || len(view.Messages)%2 != 0) {
			return types.ErrCareerConflict
		}
		now := time.Now().UTC().Truncate(time.Microsecond)
		res := documentScope(tx, s).Model(&types.CareerInterviewRecord{}).Where("id=? AND revision=?", id, expected).Updates(map[string]any{"revision": expected + 1, "status": status, "updated_at": now, "ended_at": now})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		row.Revision++
		row.Status = status
		row.EndedAt = &now
		session := interviewSession(row)
		out = &session
		return nil
	})
	if err != nil {
		return nil, err
	}
	return
}
func (r *careerInterviewRepository) End(ctx context.Context, id string, expected int64) (*types.CareerInterviewSession, error) {
	return r.terminal(ctx, id, expected, "ended")
}
func (r *careerInterviewRepository) Cancel(ctx context.Context, id string, expected int64) (*types.CareerInterviewSession, error) {
	return r.terminal(ctx, id, expected, "cancelled")
}
func (r *careerInterviewRepository) Delete(ctx context.Context, id string, expected int64) error {
	if expected < 1 {
		return types.ErrCareerInterviewInvalid
	}
	return r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := interviewFind(tx, s, id)
		if e != nil {
			return e
		}
		if row.Revision != expected {
			return types.ErrCareerConflict
		}
		// Delete rechecks current source ownership, not transcript formatting/size:
		// a damaged transcript must not become impossible to remove privately.
		if _, e = interviewSources(tx, s, row.Basis); e != nil {
			return e
		}
		if e = careerRequireLegacyDeletionConsent(tx, s, types.CareerDeletionTarget{Kind: "interview", ID: id, ExpectedRevision: expected, Operation: "delete"}); e != nil {
			return e
		}
		res := documentScope(tx, s).Where("id=? AND revision=?", id, expected).Delete(&types.CareerInterviewRecord{})
		if res.Error != nil {
			return res.Error
		}
		if res.RowsAffected != 1 {
			return types.ErrCareerConflict
		}
		return nil
	})
}
