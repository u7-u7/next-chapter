package repository

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerdiagnosis"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

func diagnosisInput(tx *gorm.DB, r *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord, source *types.CareerDiagnosisSource) (*types.CareerDiagnosisInput, error) {
	in := &types.CareerDiagnosisInput{Protocol: types.CareerDiagnosisProtocol, CallID: c.ID, Kind: c.Kind, Channel: c.Channel, Basis: r.Basis, Core: c.Core, Review: diagnosisPin(r), Children: []types.CareerDiagnosisChild{}}
	if c.Kind == "leaf" {
		text := source.Original.Text
		if c.Channel == "user_review" {
			var e error
			text, e = careerdiagnosis.CanonicalReview(source.Review)
			if e != nil {
				return nil, e
			}
		}
		runes := []rune(text)
		if c.Core == nil || c.Core.Start < 0 || c.Core.End > len(runes) || c.Core.End <= c.Core.Start {
			return nil, types.ErrCareerDiagnosisInvalid
		}
		in.Text = string(runes[c.Core.Start:c.Core.End])
	} else {
		for _, id := range c.Children {
			child, e := diagnosisCall(tx, r, id)
			if e != nil {
				return nil, e
			}
			if child.Status != "succeeded" || child.Result == nil {
				return nil, types.ErrCareerConflict
			}
			in.Children = append(in.Children, types.CareerDiagnosisChild{ID: id, Result: *child.Result})
		}
	}
	if e := careerdiagnosis.ValidateInput(in, source); e != nil {
		return nil, e
	}
	return in, nil
}
func (r *careerDiagnosisRepository) Issue(ctx context.Context, report, call, modelDigest, inputDigest, protocolDigest string, input types.CareerDiagnosisInput) (out *types.CareerDiagnosisIntentRecord, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, report)
		if e != nil {
			return e
		}
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if at.After(v.ExpiresAt) || v.Status == "complete" || v.Status == "cancelled" || v.Status == "expired" || modelDigest != v.ModelDigest {
			return types.ErrCareerConflict
		}
		source, e := diagnosisRecordSource(tx, v)
		if e != nil {
			return e
		}
		c, e := diagnosisCall(tx, v, call)
		if e != nil {
			return e
		}
		if c.Status != "pending" && c.Status != "awaiting_consent" {
			return types.ErrCareerConflict
		}
		actual, e := diagnosisInput(tx, v, c, source)
		if e != nil {
			return e
		}
		digest, e := diagnosisDigest(actual)
		if e != nil || digest != inputDigest || !reflect.DeepEqual(actual, &input) || !validExtractionDigest(protocolDigest) {
			return types.ErrCareerConflict
		}
		var existing types.CareerDiagnosisIntentRecord
		x := documentScope(tx, s).Where("call_id=? AND consumed_at IS NULL AND expires_at>?", c.ID, at).Take(&existing).Error
		if x == nil {
			out = &existing
			return nil
		}
		if !errors.Is(x, gorm.ErrRecordNotFound) {
			return x
		}
		raw, _ := json.Marshal(input)
		extra := int64(len(raw))
		if c.Input != nil {
			extra = 0
		}
		if e = diagnosisCapacity(tx, s, extra); e != nil {
			return e
		}
		c.Input = &input
		c.InputDigest = inputDigest
		c.ProtocolDigest = protocolDigest
		c.Status = "awaiting_consent"
		c.ByteSize += extra
		if e = diagnosisCallSave(tx, c, at); e != nil {
			return e
		}
		out = &types.CareerDiagnosisIntentRecord{ID: uuid.NewString(), CallID: c.ID, ReportID: v.ID, TenantID: s.TenantID, SubjectID: s.SubjectID, ModelDigest: modelDigest, InputDigest: inputDigest, ProtocolDigest: protocolDigest, CreatedAt: at, ExpiresAt: at.Add(5 * time.Minute)}
		if e = tx.Create(out).Error; e != nil {
			return e
		}
		v.Status = "awaiting_consent"
		return diagnosisReportSave(tx, v, at)
	})
	return
}
func (r *careerDiagnosisRepository) Intent(ctx context.Context, id string) (out *types.CareerDiagnosisIntentRecord, report *types.CareerDiagnosisRecord, call *types.CareerDiagnosisCallRecord, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if !structureID(id) {
			return types.ErrCareerNotFound
		}
		var row types.CareerDiagnosisIntentRecord
		if x := documentScope(tx, s).Take(&row, "id=?", id).Error; x != nil {
			return structureNotFound(x)
		}
		out = &row
		var x error
		report, x = diagnosisFind(tx, s, row.ReportID)
		if x != nil {
			return x
		}
		if _, x = diagnosisRecordSource(tx, report); x != nil {
			return x
		}
		call, x = diagnosisCall(tx, report, row.CallID)
		return x
	})
	return
}
func (r *careerDiagnosisRepository) Confirm(ctx context.Context, id, key, modelDigest string) (reportID, callID string, e error) {
	if !validExtractionDigest(key) {
		return "", "", types.ErrCareerDiagnosisInvalid
	}
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var intent types.CareerDiagnosisIntentRecord
		if x := documentScope(tx, s).Take(&intent, "id=?", id).Error; x != nil {
			return structureNotFound(x)
		}
		v, x := diagnosisFind(tx, s, intent.ReportID)
		if x != nil {
			return x
		}
		if _, x = diagnosisRecordSource(tx, v); x != nil {
			return x
		}
		reportID, callID = v.ID, intent.CallID
		if intent.ConsumedAt != nil {
			if intent.RequestKey == nil || *intent.RequestKey != key {
				return types.ErrCareerConflict
			}
			return nil
		}
		at, x := diagnosisNow(tx)
		if x != nil {
			return x
		}
		if !at.Before(intent.ExpiresAt) || !at.Before(v.ExpiresAt) || v.Status == "cancelled" || v.Status == "expired" || modelDigest != intent.ModelDigest || modelDigest != v.ModelDigest {
			return types.ErrCareerConflict
		}
		c, x := diagnosisCall(tx, v, intent.CallID)
		if x != nil {
			return x
		}
		if c.Status != "awaiting_consent" || c.InputDigest != intent.InputDigest || c.ProtocolDigest != intent.ProtocolDigest {
			return types.ErrCareerConflict
		}
		if x = tx.Model(&intent).Updates(map[string]any{"consumed_at": at, "request_key": key}).Error; x != nil {
			return x
		}
		c.Status = "queued"
		c.ConfirmedAt = &at
		c.ConsentExpiresAt = &intent.ExpiresAt
		if x = diagnosisCallSave(tx, c, at); x != nil {
			return x
		}
		v.Status = "queued"
		return diagnosisReportSave(tx, v, at)
	})
	return
}
func (r *careerDiagnosisRepository) Cancel(ctx context.Context, id string) (out *types.CareerDiagnosisReport, e error) {
	e = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		v, e := diagnosisFind(tx, s, id)
		if e != nil {
			return e
		}
		src, e := diagnosisRecordSource(tx, v)
		if e != nil {
			return e
		}
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if v.Status == "complete" || v.Status == "expired" || v.Status == "cancelled" {
			out, e = diagnosisView(tx, v, src)
			return e
		}
		v.Status = "cancelled"
		if e = diagnosisReportSave(tx, v, at); e != nil {
			return e
		}
		calls, e := diagnosisCalls(tx, v)
		if e != nil {
			return e
		}
		for i := range calls {
			c := &calls[i]
			switch c.Status {
			case "pending", "awaiting_consent", "queued", "leased", "sending":
				c.Status = "cancelled"
				c.SafeCode = "cancelled"
				c.FinishedAt = &at
				if e = diagnosisCallSave(tx, c, at); e != nil {
					return e
				}
			}
		}
		out, e = diagnosisView(tx, v, src)
		return e
	})
	return
}
func (r *careerDiagnosisRepository) worker(ctx context.Context, id string, fn func(*gorm.DB, *types.CareerDiagnosisRecord, *types.CareerDiagnosisCallRecord) error) error {
	if e := extractionWorkerContext(ctx); e != nil {
		return e
	}
	if !structureID(id) {
		return types.ErrCareerDiagnosisInvalid
	}
	db, e := (&careerExtractionRepository{r.db}).base(ctx)
	if e != nil {
		return diagnosisSafe(ctx, e)
	}
	var seed types.CareerDiagnosisCallRecord
	if e = db.Select("id", "report_id", "tenant_id", "subject_id").Take(&seed, "id=?", id).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			return nil
		}
		return diagnosisSafe(ctx, e)
	}
	e = db.Transaction(func(tx *gorm.DB) error {
		s := types.CareerScope{TenantID: seed.TenantID, SubjectID: seed.SubjectID}
		if x := lockCareerSourceOwner(tx, s); x != nil {
			return x
		}
		v, x := diagnosisFind(tx, s, seed.ReportID)
		if x != nil {
			return x
		}
		c, x := diagnosisCall(tx, v, id)
		if x != nil {
			return x
		}
		return fn(tx, v, c)
	})
	return diagnosisSafe(ctx, e)
}
func diagnosisLive(tx *gorm.DB, r *types.CareerDiagnosisRecord) (*types.CareerDiagnosisSource, error) {
	member, e := careerActiveMembership(tx, diagnosisScope(r), true)
	if e != nil {
		return nil, e
	}
	if member.MembershipID != r.MembershipID || !member.MembershipUpdatedAt.Equal(r.MembershipUpdatedAt) || !member.UserUpdatedAt.Equal(r.UserUpdatedAt) {
		return nil, types.ErrCareerForbidden
	}
	return diagnosisRecordSource(tx, r)
}
func (r *careerDiagnosisRepository) Claim(ctx context.Context, id string) (out *types.CareerDiagnosisLease, e error) {
	e = r.worker(ctx, id, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if e = diagnosisExpire(tx, v, at); e != nil {
			return e
		}
		if c.Status != "queued" || c.SendConsumedAt != nil || v.Status == "cancelled" || v.Status == "expired" {
			return nil
		}
		if c.ConsentExpiresAt == nil || !at.Before(*c.ConsentExpiresAt) {
			c.Status = "expired"
			c.SafeCode = "expired"
			c.FinishedAt = &at
			if e = diagnosisCallSave(tx, c, at); e != nil {
				return e
			}
			// This call leaves the pending scan permanently. Recompute its
			// report now so it cannot remain queued until the report expires.
			return diagnosisAdvance(tx, v, at)
		}
		src, e := diagnosisLive(tx, v)
		if e != nil {
			return e
		}
		var active int64
		if e = documentScope(tx, diagnosisScope(v)).Model(&types.CareerDiagnosisCallRecord{}).Where("status IN ?", []string{"leased", "sending"}).Count(&active).Error; e != nil {
			return e
		}
		if active >= 2 {
			return nil
		}
		input, e := diagnosisInput(tx, v, c, src)
		if e != nil {
			return e
		}
		if c.Input == nil || !reflect.DeepEqual(c.Input, input) {
			return types.ErrCareerConflict
		}
		token := uuid.NewString()
		deadline := at.Add(30 * time.Second)
		c.Status = "leased"
		c.LeaseToken = &token
		c.DeadlineAt = &deadline
		if e = diagnosisCallSave(tx, c, at); e != nil {
			return e
		}
		v.Status = "running"
		if e = diagnosisReportSave(tx, v, at); e != nil {
			return e
		}
		out = &types.CareerDiagnosisLease{Report: v, Call: c, Source: src, Token: token}
		return nil
	})
	return
}
func (r *careerDiagnosisRepository) Consume(ctx context.Context, id, token, modelDigest, inputDigest, protocolDigest string) (out bool, e error) {
	e = r.worker(ctx, id, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if c.Status != "leased" || c.LeaseToken == nil || *c.LeaseToken != token || c.SendConsumedAt != nil || c.DeadlineAt == nil || !at.Before(*c.DeadlineAt) || c.ConsentExpiresAt == nil || !at.Before(*c.ConsentExpiresAt) || v.Status == "cancelled" || v.Status == "expired" || !at.Before(v.ExpiresAt) {
			return nil
		}
		if _, e = diagnosisLive(tx, v); e != nil {
			return e
		}
		if modelDigest != v.ModelDigest || inputDigest != c.InputDigest || protocolDigest != c.ProtocolDigest {
			return types.ErrCareerConflict
		}
		code, e := careerAdmitModelRequest(tx, diagnosisScope(v), "diagnosis", c.ID, v.ModelID, false)
		if e != nil {
			return e
		}
		if code != "" {
			c.Status = "failed"
			c.SafeCode = code
			c.FinishedAt = &at
			if e = diagnosisCallSave(tx, c, at); e != nil {
				return e
			}
			return diagnosisAdvance(tx, v, at)
		}
		c.Status = "sending"
		c.SendConsumedAt = &at
		if e = diagnosisCallSave(tx, c, at); e != nil {
			return e
		}
		out = true
		return nil
	})
	return
}
func (r *careerDiagnosisRepository) Check(ctx context.Context, id, token string) error {
	found := false
	err := r.worker(ctx, id, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
		found = true
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if c.Status != "sending" || c.LeaseToken == nil || *c.LeaseToken != token || c.DeadlineAt == nil || !at.Before(*c.DeadlineAt) || v.Status == "cancelled" || v.Status == "expired" || !at.Before(v.ExpiresAt) {
			return types.ErrCareerConflict
		}
		if _, e = diagnosisLive(tx, v); e != nil {
			return e
		}
		ok, e := careerContinueModelRequest(tx, diagnosisScope(v), "diagnosis", c.ID)
		if e != nil {
			return e
		}
		if !ok {
			return types.ErrCareerConflict
		}
		return nil
	})
	if err == nil && !found {
		return types.ErrCareerNotFound
	}
	return err
}
func diagnosisAdvance(tx *gorm.DB, v *types.CareerDiagnosisRecord, at time.Time) error {
	if v.Status == "cancelled" || v.Status == "expired" || v.Status == "complete" {
		return nil
	}
	calls, e := diagnosisMetadata(tx, v)
	if e != nil {
		return e
	}
	failed, pending := false, false
	parents := map[string]bool{}
	for _, c := range calls {
		for _, id := range c.Children {
			parents[id] = true
		}
		switch c.Status {
		case "failed", "unknown", "cancelled", "expired", "skipped":
			failed = true
		case "pending", "awaiting_consent", "queued", "leased", "sending":
			pending = true
		}
	}
	if failed {
		v.Status = "partial"
		return diagnosisReportSave(tx, v, at)
	}
	if pending {
		v.Status = "awaiting_consent"
		return diagnosisReportSave(tx, v, at)
	}
	roots := []types.CareerDiagnosisCallRecord{}
	for _, c := range calls {
		if !parents[c.ID] {
			roots = append(roots, c)
		}
	}
	if len(roots) == 1 {
		v.Status = "complete"
		v.Summary = roots[0].Result.Summary
		return diagnosisReportSave(tx, v, at)
	}
	if len(roots) < 2 || len(calls) >= types.CareerDiagnosisMaxCalls {
		return types.ErrCareerDiagnosisLimit
	}
	c := types.CareerDiagnosisCallRecord{ID: uuid.NewString(), ReportID: v.ID, TenantID: v.TenantID, SubjectID: v.SubjectID, ModelID: v.ModelID, Position: len(calls), Kind: "summary", Channel: "aggregate", Children: []string{roots[0].ID, roots[1].ID}, Status: "pending", CreatedAt: at, UpdatedAt: at}
	if e = tx.Create(&c).Error; e != nil {
		return e
	}
	v.Status = "awaiting_consent"
	return diagnosisReportSave(tx, v, at)
}
func (r *careerDiagnosisRepository) Complete(ctx context.Context, id, token string, result *types.CareerDiagnosisResult, code string) error {
	return r.worker(ctx, id, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
		at, e := diagnosisNow(tx)
		if e != nil {
			return e
		}
		if (c.Status != "sending" && c.Status != "leased") || c.LeaseToken == nil || *c.LeaseToken != token {
			return nil
		}
		c.FinishedAt = &at
		c.SafeCode = code
		c.Status = "failed"
		if c.SendConsumedAt != nil {
			c.Status = "unknown"
			if code == "invalid_output" || code == "incomplete_output" {
				c.Status = "failed"
			}
		}
		src, live := diagnosisLive(tx, v)
		if result != nil && result.Complete && live == nil && c.SendConsumedAt != nil && c.DeadlineAt != nil && at.Before(*c.DeadlineAt) && at.Before(v.ExpiresAt) && v.Status != "cancelled" && v.Status != "expired" {
			input, e := diagnosisInput(tx, v, c, src)
			if e != nil {
				return e
			}
			if c.Input == nil || !reflect.DeepEqual(input, c.Input) {
				return types.ErrCareerConflict
			}
			if e = careerdiagnosis.ValidateResult(input, result, src); e != nil {
				return e
			}
			permitted, e := careerContinueModelRequest(tx, diagnosisScope(v), "diagnosis", c.ID)
			if e != nil {
				return e
			}
			if !permitted {
				c.Status = "unknown"
				c.SafeCode = "configuration_changed"
				if e = diagnosisCallSave(tx, c, at); e != nil {
					return e
				}
				return diagnosisAdvance(tx, v, at)
			}
			raw, e := json.Marshal(result)
			if e != nil || len(raw) > careerdiagnosis.MaxResultBytes {
				return types.ErrCareerDiagnosisInvalid
			}
			if e = diagnosisCapacity(tx, diagnosisScope(v), int64(len(raw))); e != nil {
				return e
			}
			c.Result = result
			c.ByteSize += int64(len(raw))
			c.Status = "succeeded"
			c.SafeCode = ""
		}
		if c.Status != "succeeded" && c.SafeCode == "" {
			c.SafeCode = "delivery_unknown"
		}
		if e = diagnosisCallSave(tx, c, at); e != nil {
			return e
		}
		return diagnosisAdvance(tx, v, at)
	})
}
func (r *careerDiagnosisRepository) Pending(ctx context.Context) (out []string, e error) {
	out = []string{}
	if e = extractionWorkerContext(ctx); e != nil {
		return
	}
	db, x := (&careerExtractionRepository{r.db}).base(ctx)
	if x != nil {
		return nil, x
	}
	var rows []types.CareerDiagnosisCallRecord
	e = db.Select("id", "status").Where("status IN ?", []string{"queued", "leased", "sending"}).Order("created_at").Limit(100).Find(&rows).Error
	if e != nil {
		return nil, diagnosisSafe(ctx, e)
	}
	for _, seed := range rows {
		if seed.Status == "queued" {
			ready := false
			x = r.worker(ctx, seed.ID, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
				if c.Status != "queued" {
					return nil
				}
				at, e := diagnosisNow(tx)
				if e != nil {
					return e
				}
				_, live := diagnosisLive(tx, v)
				expired := !at.Before(v.ExpiresAt) || c.ConsentExpiresAt == nil || !at.Before(*c.ConsentExpiresAt)
				if live == nil && !expired && v.Status != "cancelled" && v.Status != "expired" {
					ready = true
					return nil
				}
				if live != nil && !errors.Is(live, types.ErrCareerForbidden) && !errors.Is(live, types.ErrCareerNotFound) && !errors.Is(live, types.ErrCareerConflict) {
					return live
				}
				c.Status = "failed"
				c.SafeCode = "configuration_changed"
				if expired {
					c.Status = "expired"
					c.SafeCode = "expired"
				}
				c.FinishedAt = &at
				if e = diagnosisCallSave(tx, c, at); e != nil {
					return e
				}
				return diagnosisAdvance(tx, v, at)
			})
			if x != nil {
				return nil, x
			}
			if ready {
				out = append(out, seed.ID)
			}
			continue
		}
		x = r.worker(ctx, seed.ID, func(tx *gorm.DB, v *types.CareerDiagnosisRecord, c *types.CareerDiagnosisCallRecord) error {
			at, e := diagnosisNow(tx)
			if e != nil {
				return e
			}
			if c.DeadlineAt == nil || at.Before(*c.DeadlineAt) {
				return nil
			}
			if c.Status != "leased" && c.Status != "sending" {
				return nil
			}
			c.Status = "failed"
			c.SafeCode = "lease_lost"
			if c.SendConsumedAt != nil {
				c.Status = "unknown"
				c.SafeCode = "delivery_unknown"
			}
			c.FinishedAt = &at
			if e = diagnosisCallSave(tx, c, at); e != nil {
				return e
			}
			return diagnosisAdvance(tx, v, at)
		})
		if x != nil && !errors.Is(x, types.ErrCareerNotFound) {
			return nil, x
		}
	}
	return
}

// The owner context is used only to resolve the already persisted private model.
func diagnosisOwnerContext(ctx context.Context, r *types.CareerDiagnosisRecord) (context.Context, error) {
	if r == nil || !strings.HasPrefix(r.SubjectID, "web_user:") {
		return nil, types.ErrCareerForbidden
	}
	p := types.Principal{Type: types.PrincipalWebUser, ID: strings.TrimPrefix(r.SubjectID, "web_user:")}
	if !p.Valid() {
		return nil, types.ErrCareerForbidden
	}
	return types.WithPrincipal(context.WithValue(ctx, types.TenantIDContextKey, r.TenantID), p), nil
}
