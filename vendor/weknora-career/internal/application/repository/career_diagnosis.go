package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerDiagnosisRepository struct{ db *gorm.DB }

func NewCareerDiagnosisRepository(db *gorm.DB) interfaces.CareerDiagnosisRepository {
	return &careerDiagnosisRepository{db}
}
func diagnosisSafe(ctx context.Context, e error) error {
	if e == nil {
		return nil
	}
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, v := range []error{types.ErrCareerDiagnosisInvalid, types.ErrCareerDiagnosisLimit, types.ErrCareerDiagnosisUnavailable, types.ErrCareerNotFound, types.ErrCareerUnauthorized, types.ErrCareerForbidden, types.ErrCareerConflict, context.Canceled, context.DeadlineExceeded} {
		if errors.Is(e, v) {
			return v
		}
	}
	return types.ErrCareerDiagnosisUnavailable
}
func diagnosisNow(tx *gorm.DB) (time.Time, error) {
	var at time.Time
	if tx.Dialector.Name() == "postgres" {
		e := tx.Raw("SELECT clock_timestamp()").Scan(&at).Error
		return at.UTC().Truncate(time.Microsecond), e
	}
	return time.Now().UTC().Truncate(time.Microsecond), nil
}
func diagnosisScope(r *types.CareerDiagnosisRecord) types.CareerScope {
	return types.CareerScope{TenantID: r.TenantID, SubjectID: r.SubjectID}
}
func (r *careerDiagnosisRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return diagnosisSafe(ctx, (&careerMatchRepository{r.db}).transaction(ctx, fn))
}
func diagnosisSource(tx *gorm.DB, s types.CareerScope, doc, ver, run string, pin *types.CareerResumeDiagnosisReviewPin) (*types.CareerDiagnosisSource, error) {
	source, e := structureSource(tx, s, types.CareerResume, doc, ver, &run)
	if e != nil {
		return nil, e
	}
	out := &types.CareerDiagnosisSource{Original: source}
	if pin != nil {
		set, e := structureFind(tx, s, pin.StructureID)
		if e != nil {
			return nil, e
		}
		review, e := structureRead(tx, s, set, pin.Revision)
		if e != nil {
			return nil, e
		}
		if !reflect.DeepEqual(review.Basis, source.Basis) {
			return nil, types.ErrCareerConflict
		}
		out.Review = review
	}
	return out, nil
}
func (r *careerDiagnosisRepository) Source(ctx context.Context, doc, ver, run string, pin *types.CareerResumeDiagnosisReviewPin) (out *types.CareerDiagnosisSource, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var x error
		out, x = diagnosisSource(tx, s, doc, ver, run, pin)
		return x
	})
	return
}
func diagnosisPin(r *types.CareerDiagnosisRecord) *types.CareerResumeDiagnosisReviewPin {
	if r.StructureID == nil || r.StructureRevision == nil {
		return nil
	}
	return &types.CareerResumeDiagnosisReviewPin{StructureID: *r.StructureID, Revision: *r.StructureRevision}
}
func diagnosisRecordSource(tx *gorm.DB, r *types.CareerDiagnosisRecord) (*types.CareerDiagnosisSource, error) {
	owner, e := diagnosisOwnerContext(tx.Statement.Context, r)
	if e != nil {
		return nil, e
	}
	source, e := diagnosisSource(tx.WithContext(owner), diagnosisScope(r), r.DocumentID, r.VersionID, r.ExtractionRunID, diagnosisPin(r))
	if e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(source.Original.Basis, r.Basis) {
		return nil, types.ErrCareerConflict
	}
	if e = careerdiagnosis.ValidatePlan(r.Plan, source, r.Model.Profile); e != nil {
		return nil, e
	}
	return source, nil
}
func diagnosisFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerDiagnosisRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var v types.CareerDiagnosisRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&v, "id=?", id).Error
	return &v, structureNotFound(e)
}
func diagnosisCalls(tx *gorm.DB, r *types.CareerDiagnosisRecord) ([]types.CareerDiagnosisCallRecord, error) {
	out := []types.CareerDiagnosisCallRecord{}
	e := documentScope(tx, diagnosisScope(r)).Where("report_id=?", r.ID).Order("position").Find(&out).Error
	return out, e
}

// Status polling and graph advancement never load every saved private message.
// Full inputs/results are read only for a selected call, findings or cancellation.
func diagnosisMetadata(tx *gorm.DB, r *types.CareerDiagnosisRecord) ([]types.CareerDiagnosisCallRecord, error) {
	rows := []types.CareerDiagnosisCallRecord{}
	columns := "id,report_id,tenant_id,subject_id,model_id,position,kind,channel,core,children,status,safe_code,byte_size,created_at,updated_at,finished_at,confirmed_at,consent_expires_at,send_consumed_at,lease_token,deadline_at,CASE WHEN result IS NULL THEN NULL ELSE jsonb_build_object('summary',result->>'summary') END AS result"
	e := documentScope(tx, diagnosisScope(r)).Select(columns).Where("report_id=?", r.ID).Order("position").Find(&rows).Error
	return rows, e
}
func diagnosisCall(tx *gorm.DB, r *types.CareerDiagnosisRecord, id string) (*types.CareerDiagnosisCallRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var v types.CareerDiagnosisCallRecord
	e := documentScope(tx, diagnosisScope(r)).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&v, "id=? AND report_id=?", id, r.ID).Error
	return &v, structureNotFound(e)
}
func diagnosisCapacity(tx *gorm.DB, s types.CareerScope, extra int64) error {
	var n int64
	if e := documentScope(tx, s).Model(&types.CareerDiagnosisCallRecord{}).Select("COALESCE(sum(byte_size),0)").Scan(&n).Error; e != nil {
		return e
	}
	var reviews int64
	if e := documentScope(tx, s).Model(&types.CareerDiagnosisReviewRecord{}).Select("COALESCE(sum(octet_length(decisions::text)),0)").Scan(&reviews).Error; e != nil {
		return e
	}
	if n+reviews+extra > types.CareerDiagnosisMaxBytes {
		return types.ErrCareerDiagnosisLimit
	}
	return nil
}
func diagnosisReportSave(tx *gorm.DB, r *types.CareerDiagnosisRecord, at time.Time) error {
	r.UpdatedAt = at
	return documentScope(tx, diagnosisScope(r)).Model(r).Where("id=?", r.ID).Updates(map[string]any{"status": r.Status, "summary": r.Summary, "review_revision": r.ReviewRevision, "updated_at": at}).Error
}
func diagnosisCallSave(tx *gorm.DB, c *types.CareerDiagnosisCallRecord, at time.Time) error {
	c.UpdatedAt = at
	return tx.Model(c).Where("id=? AND tenant_id=? AND subject_id=?", c.ID, c.TenantID, c.SubjectID).Updates(map[string]any{"status": c.Status, "safe_code": c.SafeCode, "input": gorm.Expr("?::jsonb", diagnosisJSON(c.Input)), "input_digest": c.InputDigest, "protocol_digest": c.ProtocolDigest, "result": gorm.Expr("?::jsonb", diagnosisJSON(c.Result)), "byte_size": c.ByteSize, "finished_at": c.FinishedAt, "confirmed_at": c.ConfirmedAt, "consent_expires_at": c.ConsentExpiresAt, "send_consumed_at": c.SendConsumedAt, "lease_token": c.LeaseToken, "deadline_at": c.DeadlineAt, "updated_at": at}).Error
}
func diagnosisDigest(v any) (string, error) {
	b, e := json.Marshal(v)
	if e != nil {
		return "", e
	}
	return careerdiagnosis.Digest(string(b)), nil
}
func diagnosisJSON(v any) any {
	b, e := json.Marshal(v)
	if e != nil || string(b) == "null" {
		return nil
	}
	return string(b)
}
func diagnosisExpire(tx *gorm.DB, r *types.CareerDiagnosisRecord, at time.Time) error {
	if at.Before(r.ExpiresAt) || r.Status == "complete" || r.Status == "cancelled" || r.Status == "expired" {
		return nil
	}
	r.Status = "expired"
	if e := diagnosisReportSave(tx, r, at); e != nil {
		return e
	}
	calls, e := diagnosisCalls(tx, r)
	if e != nil {
		return e
	}
	for i := range calls {
		c := &calls[i]
		switch c.Status {
		case "pending", "awaiting_consent", "queued", "leased":
			c.Status = "expired"
			c.SafeCode = "expired"
			c.FinishedAt = &at
		case "sending":
			c.Status = "unknown"
			c.SafeCode = "expired"
			c.FinishedAt = &at
		default:
			continue
		}
		if e = diagnosisCallSave(tx, c, at); e != nil {
			return e
		}
	}
	return nil
}
func diagnosisView(tx *gorm.DB, r *types.CareerDiagnosisRecord, source *types.CareerDiagnosisSource) (*types.CareerDiagnosisReport, error) {
	calls, e := diagnosisMetadata(tx, r)
	if e != nil {
		return nil, e
	}
	text, e := careerdiagnosis.CanonicalReview(source.Review)
	if e != nil {
		return nil, e
	}
	out := &types.CareerDiagnosisReport{ID: r.ID, Basis: r.Basis, Review: diagnosisPin(r), ReviewText: text, Model: r.Model, Plan: r.Plan, Status: r.Status, CoverageComplete: r.Status == "complete", Calls: []types.CareerDiagnosisCallView{}, Summary: r.Summary, ReviewRevision: r.ReviewRevision, CreatedAt: r.CreatedAt, ExpiresAt: r.ExpiresAt}
	for _, c := range calls {
		summary := ""
		if c.Result != nil {
			summary = c.Result.Summary
		}
		out.Calls = append(out.Calls, types.CareerDiagnosisCallView{ID: c.ID, Kind: c.Kind, Channel: c.Channel, Position: c.Position, Core: c.Core, Children: c.Children, Status: c.Status, SafeCode: c.SafeCode, DeliveryMayHaveOccurred: c.SendConsumedAt != nil, Summary: summary, CreatedAt: c.CreatedAt, FinishedAt: c.FinishedAt})
		if c.Status == "unknown" {
			out.UnknownCalls++
		}
		if c.Status == "succeeded" && c.Kind == "leaf" && c.Core != nil {
			if c.Channel == "original" {
				out.CompletedRunes += c.Core.End - c.Core.Start
			} else {
				out.CompletedReviewRunes += c.Core.End - c.Core.Start
			}
		}
	}
	return out, nil
}
func (r *careerDiagnosisRepository) Create(ctx context.Context, in types.CareerDiagnosisCreate) (out *types.CareerDiagnosisReport, e error) {
	if !validExtractionDigest(in.RequestKey) || !validExtractionDigest(in.ModelDigest) {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		source, e := diagnosisSource(tx, s, in.DocumentID, in.VersionID, in.ExtractionRunID, in.Review)
		if e != nil {
			return e
		}
		if e = careerdiagnosis.ValidatePlan(in.Plan, source, in.Model.Profile); e != nil {
			return e
		}
		fingerprint, _ := diagnosisDigest(in)
		var prior types.CareerDiagnosisReceipt
		find := documentScope(tx, s).Take(&prior, "request_key=?", in.RequestKey).Error
		if find == nil {
			if prior.ReportID == nil {
				return types.ErrCareerNotFound
			}
			if prior.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			v, e := diagnosisFind(tx, s, *prior.ReportID)
			if e != nil {
				return e
			}
			out, e = diagnosisView(tx, v, source)
			return e
		}
		if !errors.Is(find, gorm.ErrRecordNotFound) {
			return find
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerDiagnosisRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 100 {
			return types.ErrCareerDiagnosisLimit
		}
		if e = diagnosisCapacity(tx, s, 0); e != nil {
			return e
		}
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		member, e := careerActiveMembership(tx, s, true)
		if e != nil {
			return e
		}
		v := &types.CareerDiagnosisRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, DocumentID: in.DocumentID, VersionID: in.VersionID, ExtractionRunID: in.ExtractionRunID, Basis: source.Original.Basis, Model: in.Model, ModelID: in.Model.ID, ModelDigest: in.ModelDigest, Plan: in.Plan, Status: "draft", CreatedAt: at, ExpiresAt: at.Add(7 * 24 * time.Hour), UpdatedAt: at, MembershipID: member.MembershipID, MembershipUpdatedAt: member.MembershipUpdatedAt, UserUpdatedAt: member.UserUpdatedAt}
		if in.Review != nil {
			v.StructureID = &in.Review.StructureID
			v.StructureRevision = &in.Review.Revision
		}
		if e = tx.Create(v).Error; e != nil {
			return e
		}
		position := 0
		for _, channel := range []string{"original", "user_review"} {
			ranges := in.Plan.Cores
			if channel == "user_review" {
				ranges = in.Plan.ReviewCores
			}
			for _, core := range ranges {
				c := types.CareerDiagnosisCallRecord{ID: uuid.NewString(), ReportID: v.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, ModelID: v.ModelID, Position: position, Kind: "leaf", Channel: channel, Core: &types.CareerDiagnosisRange{Start: core.Start, End: core.End}, Children: []string{}, Status: "pending", CreatedAt: at, UpdatedAt: at}
				if e = tx.Create(&c).Error; e != nil {
					return e
				}
				position++
			}
		}
		if e = tx.Create(&types.CareerDiagnosisReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fingerprint, ReportID: &v.ID}).Error; e != nil {
			return e
		}
		out, e = diagnosisView(tx, v, source)
		return e
	})
	return
}
func (r *careerDiagnosisRepository) Get(ctx context.Context, id string) (out *types.CareerDiagnosisReport, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, id)
		if e != nil {
			return e
		}
		source, e := diagnosisRecordSource(tx, v)
		if e != nil {
			return e
		}
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if e = diagnosisExpire(tx, v, at); e != nil {
			return e
		}
		out, e = diagnosisView(tx, v, source)
		return e
	})
	return
}
func (r *careerDiagnosisRepository) List(ctx context.Context, doc, ver string, limit, offset int) (out []types.CareerDiagnosisReport, total int64, e error) {
	out = []types.CareerDiagnosisReport{}
	if limit < 1 || limit > 50 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerDiagnosisInvalid
	}
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if _, x := documentFind(tx, s, types.CareerResume, doc, false); x != nil {
			return x
		}
		var records []types.CareerDiagnosisRecord
		q := documentScope(tx, s).Where("document_id=? AND version_id=?", doc, ver)
		if x := q.Model(&types.CareerDiagnosisRecord{}).Count(&total).Error; x != nil {
			return x
		}
		if x := q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&records).Error; x != nil {
			return x
		}
		for i := range records {
			src, x := diagnosisRecordSource(tx, &records[i])
			if x != nil {
				return x
			}
			v, x := diagnosisView(tx, &records[i], src)
			if x != nil {
				return x
			}
			out = append(out, *v)
		}
		return nil
	})
	return
}
func (r *careerDiagnosisRepository) Ready(ctx context.Context, id, call string) (report *types.CareerDiagnosisRecord, node *types.CareerDiagnosisCallRecord, source *types.CareerDiagnosisSource, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var x error
		report, x = diagnosisFind(tx, s, id)
		if x != nil {
			return x
		}
		node, x = diagnosisCall(tx, report, call)
		if x != nil {
			return x
		}
		source, x = diagnosisRecordSource(tx, report)
		if x != nil {
			return x
		}
		node.Input, x = diagnosisInput(tx, report, node, source)
		return x
	})
	return
}
func diagnosisResults(calls []types.CareerDiagnosisCallRecord) []types.CareerDiagnosisFinding {
	out := []types.CareerDiagnosisFinding{}
	seen := map[string]bool{}
	for _, c := range calls {
		if c.Status == "succeeded" && c.Result != nil {
			for _, f := range c.Result.Findings {
				if !seen[f.ID] {
					seen[f.ID] = true
					out = append(out, f)
				}
			}
		}
	}
	sort.Slice(out, func(i, j int) bool { return out[i].ID < out[j].ID })
	return out
}
func (r *careerDiagnosisRepository) Findings(ctx context.Context, id string, limit, offset int) (out []types.CareerDiagnosisFinding, total int64, e error) {
	out = []types.CareerDiagnosisFinding{}
	if limit < 1 || limit > 100 || offset < 0 {
		return nil, 0, types.ErrCareerDiagnosisInvalid
	}
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, id)
		if e != nil {
			return e
		}
		if _, e = diagnosisRecordSource(tx, v); e != nil {
			return e
		}
		calls, e := diagnosisCalls(tx, v)
		if e != nil {
			return e
		}
		all := diagnosisResults(calls)
		total = int64(len(all))
		if offset < len(all) {
			out = all[offset:min(offset+limit, len(all))]
		}
		return nil
	})
	return
}
