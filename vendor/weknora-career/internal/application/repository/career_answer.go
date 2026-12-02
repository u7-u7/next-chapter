package repository

import (
	"context"
	"encoding/json"
	"reflect"
	"sort"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerAnswerRepository struct{ db *gorm.DB }

func NewCareerAnswerRepository(db *gorm.DB) interfaces.CareerAnswerRepository {
	return &careerAnswerRepository{db}
}
func (r *careerAnswerRepository) owned(ctx context.Context, fn func(*gorm.DB, types.CareerScope) error) error {
	return (&careerEmbeddingRepository{r.db}).owned(ctx, fn)
}
func (r *careerAnswerRepository) Available(ctx context.Context) error {
	return r.owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error {
		var ok bool
		e := tx.Raw("SELECT to_regclass('career_answers') IS NOT NULL AND to_regclass('career_answer_sources') IS NOT NULL AND to_regclass('career_answer_receipts') IS NOT NULL").Scan(&ok).Error
		if e != nil {
			return e
		}
		if !ok {
			return types.ErrCareerNativeIndexUnavailable
		}
		return nil
	})
}
func answerFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerAnswerRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerAnswerRecord
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error; e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func answerSize(tx *gorm.DB, s types.CareerScope, extra int) error {
	var size int64
	if e := tx.Raw("SELECT coalesce(sum(octet_length(question)+octet_length(evidence_json)+octet_length(messages_json)+coalesce(octet_length(output_json),0)),0) FROM career_answers WHERE tenant_id=? AND subject_id=?", s.TenantID, s.SubjectID).Scan(&size).Error; e != nil {
		return e
	}
	if size+int64(extra) > 16*1024*1024 {
		return types.ErrCareerNativeLimit
	}
	return nil
}

// Source locks follow policy-ID order, while the candidate order stays exactly
// as retrieved/disclosed. Rebuild every original location, never trust hit URLs.
func answerEvidence(tx *gorm.DB, s types.CareerScope, hits []types.CareerNativeIndexHit) ([]types.CareerNativeIndexHit, map[string]*types.CareerNativeAuthorizedSource, error) {
	ids := map[string]bool{}
	for _, h := range hits {
		ids[h.PolicyID] = true
	}
	ordered := make([]string, 0, len(ids))
	for id := range ids {
		ordered = append(ordered, id)
	}
	sort.Strings(ordered)
	sources := map[string]*types.CareerNativeAuthorizedSource{}
	for _, id := range ordered {
		v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: id, Generation: 1})
		if e != nil {
			return nil, nil, e
		}
		sources[id] = v
	}
	out := make([]types.CareerNativeIndexHit, 0, len(hits))
	for _, h := range hits {
		v := sources[h.PolicyID]
		if !reflect.DeepEqual(v.Source.Basis, h.Source) || h.Generation != 1 {
			return nil, nil, types.ErrCareerConflict
		}
		evidence, e := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: h.Evidence.Start, End: h.Evidence.End}})
		if e != nil || len(evidence) != 1 || evidence[0].Quote != h.Evidence.Quote || evidence[0].QuoteSHA256 != h.Evidence.QuoteSHA256 {
			return nil, nil, types.ErrCareerConflict
		}
		h.Evidence = evidence[0]
		out = append(out, h)
	}
	return out, sources, nil
}
func answerMessages(d *model.Disclosure) []types.CareerAnswerWireMessage {
	out := make([]types.CareerAnswerWireMessage, 0, len(d.Messages))
	for _, m := range d.Messages {
		out = append(out, types.CareerAnswerWireMessage{Role: m.Role, Content: m.Content})
	}
	return out
}
func answerPrepared(tx *gorm.DB, s types.CareerScope, row *types.CareerAnswerRecord, currentProtocol bool) (*careeranswer.Prepared, map[string]*types.CareerNativeAuthorizedSource, error) {
	if row.RetrievalMode == "evaluation" {
		p, e := evaluationPrepared(tx, s, row, currentProtocol)
		return p, nil, e
	}
	var hits []types.CareerNativeIndexHit
	if json.Unmarshal(row.EvidenceJSON, &hits) != nil || hits == nil {
		return nil, nil, types.ErrCareerConflict
	}
	rebuilt, sources, e := answerEvidence(tx, s, hits)
	if e != nil {
		return nil, nil, e
	}
	var dependencies []types.CareerAnswerSource
	if e = documentScope(tx, s).Where("answer_id=?", row.ID).Find(&dependencies).Error; e != nil {
		return nil, nil, e
	}
	if len(dependencies) != row.SourceCount || len(sources) != row.SourceCount {
		return nil, nil, types.ErrCareerConflict
	}
	for _, dep := range dependencies {
		if sources[dep.PolicyID] == nil || dep.Generation != 1 {
			return nil, nil, types.ErrCareerConflict
		}
	}
	p, e := careeranswer.Prepare(row.Question, rebuilt)
	if e != nil {
		return nil, nil, types.ErrCareerConflict
	}
	d, e := model.BuildDisclosure(p)
	if e != nil || d.PayloadDigest != row.PayloadDigest || d.EvidenceDigest != row.EvidenceDigest {
		return nil, nil, types.ErrCareerConflict
	}
	if currentProtocol {
		raw, _ := json.Marshal(answerMessages(d))
		if d.ProtocolDigest != row.ProtocolDigest || !reflect.DeepEqual(raw, row.MessagesJSON) {
			return nil, nil, types.ErrCareerConflict
		}
	}
	return p, sources, nil
}
func answerView(tx *gorm.DB, s types.CareerScope, row *types.CareerAnswerRecord) (*types.CareerAnswerView, error) {
	p, sources, e := answerPrepared(tx, s, row, false)
	if e != nil {
		return nil, e
	}
	var hits []types.CareerNativeIndexHit
	var messages []types.CareerAnswerWireMessage
	var memoryEvidence []types.CareerAnswerMemoryCandidate
	if row.RetrievalMode == "evaluation" {
		hits = []types.CareerNativeIndexHit{}
		e = json.Unmarshal(row.EvidenceJSON, &memoryEvidence)
	} else {
		e = json.Unmarshal(row.EvidenceJSON, &hits)
	}
	if e != nil || json.Unmarshal(row.MessagesJSON, &messages) != nil {
		return nil, types.ErrCareerConflict
	}
	v := &types.CareerAnswerView{ID: row.ID, Question: row.Question, Mode: row.RetrievalMode, QueryID: row.RetrievalQueryID, ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, Messages: messages, Evidence: hits, Status: row.Status, ErrorCode: row.ErrorCode, DeliveryMayHaveOccurred: row.SendConsumedAt != nil, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, Citations: []types.CareerNativeIndexHit{}}
	v.MemoryEvidence = memoryEvidence
	if row.Status != "no_evidence" {
		v.RateQuote, e = readAnswerRate(tx, s, row.ID)
		if e != nil {
			return nil, e
		}
	}
	v.TokenUsage, e = readAnswerTokenUsage(tx, s, row)
	if e != nil {
		return nil, e
	}
	v.EstimatedCost = v.RateQuote.Estimate(v.TokenUsage)
	if len(row.OutputJSON) == 0 {
		return v, nil
	}
	a, e := p.Parse(row.OutputJSON)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	if row.RetrievalMode == "evaluation" {
		v.Output = append(json.RawMessage(nil), row.OutputJSON...)
		return v, nil
	}
	for _, claim := range a.Claims {
		for _, ref := range claim.Citations {
			h, e := p.Hit(ref.CandidateID)
			if e != nil {
				return nil, types.ErrCareerConflict
			}
			source := sources[h.PolicyID]
			evidence, e := careerstructure.LocateEvidence(source.Source.Basis, source.Source.Text, source.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: ref.Start, End: ref.End}})
			if e != nil || len(evidence) != 1 || evidence[0].Quote != ref.Quote {
				return nil, types.ErrCareerConflict
			}
			h.Evidence = evidence[0]
			v.Citations = append(v.Citations, *h)
		}
	}
	v.Output = append(json.RawMessage(nil), row.OutputJSON...)
	return v, nil
}
func answerCredential(tx *gorm.DB, s types.CareerScope, row *types.CareerAnswerRecord) error {
	c, e := credentialRow(tx, s, row.ModelID)
	if e != nil {
		return e
	}
	if c.Mode == "blocked" || c.Revision != row.CredentialRevision || types.CareerCredentialBindingFor(s, row.ModelID, c.Revision, c.Mode) != row.CredentialBinding {
		return types.ErrCareerConflict
	}
	return nil
}
func (r *careerAnswerRepository) Issue(ctx context.Context, in types.CareerAnswerPrepare) (*types.CareerAnswerView, error) {
	if !intentText(in.ModelID, 256) || !validExtractionDigest(in.ModelDigest) || !intentText(in.Provider, 256) || !intentText(in.ModelName, 256) || !intentDestination(in.Destination) || in.Mode != "keyword" && in.Mode != "vector" && in.Mode != "hybrid" || in.Mode == "keyword" && in.QueryID != nil || in.Mode != "keyword" && (in.QueryID == nil || !structureID(*in.QueryID)) {
		return nil, types.ErrCareerNativeInvalid
	}
	if _, e := careeranswer.Prepare(in.Question, in.Hits); e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerAnswerView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if in.QueryID != nil {
			q, e := vectorQueryFind(tx, s, *in.QueryID)
			if e != nil {
				return e
			}
			if q.Status != "succeeded" || q.QueryText != in.Question || q.Mode != in.Mode {
				return types.ErrCareerConflict
			}
		}
		c, e := credentialRow(tx, s, in.ModelID)
		if e != nil {
			return e
		}
		if c.Mode == "blocked" || types.CareerCredentialBindingFor(s, in.ModelID, c.Revision, c.Mode) != in.CredentialBinding {
			return types.ErrCareerConflict
		}
		hits, sources, e := answerEvidence(tx, s, in.Hits)
		if e != nil {
			return e
		}
		p, e := careeranswer.Prepare(in.Question, hits)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		d, e := model.BuildDisclosure(p)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		raw, _ := json.Marshal(hits)
		messages, _ := json.Marshal(answerMessages(d))
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		if e = documentScope(tx, s).Where("retrieval_mode<>'evaluation' AND status='awaiting_consent' AND expires_at<=?", now).Delete(&types.CareerAnswerRecord{}).Error; e != nil {
			return e
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerAnswerRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 1000 {
			return types.ErrCareerNativeLimit
		}
		if e = answerSize(tx, s, len(raw)+len(messages)+len(in.Question)+128); e != nil {
			return e
		}
		row := types.CareerAnswerRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Question: in.Question, RetrievalMode: in.Mode, RetrievalQueryID: in.QueryID, EvidenceJSON: raw, MessagesJSON: messages, SourceCount: len(sources), ModelID: in.ModelID, ModelDigest: in.ModelDigest, CredentialBinding: in.CredentialBinding, CredentialRevision: c.Revision, Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination, PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest, Status: "awaiting_consent", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
		if refusal, ok := p.NoEvidence(); ok {
			row.Status = "no_evidence"
			row.CompletedAt = &now
			row.OutputJSON, _ = json.Marshal(refusal)
		}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		if e = saveAnswerRate(tx, s, row, in.RateQuote); e != nil {
			return e
		}
		for policy := range sources {
			dep := types.CareerAnswerSource{AnswerID: row.ID, PolicyID: policy, TenantID: s.TenantID, SubjectID: s.SubjectID, Generation: 1}
			if e = tx.Create(&dep).Error; e != nil {
				return e
			}
		}
		out, e = answerView(tx, s, &row)
		return e
	})
	return out, e
}
func answerUnknown(tx *gorm.DB, row *types.CareerAnswerRecord, code string) error {
	if row.Status != "sending" {
		return nil
	}
	if e := tx.Model(row).Updates(map[string]any{"status": "unknown", "error_code": code, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
		return e
	}
	row.Status = "unknown"
	row.ErrorCode = code
	return nil
}
func answerExpire(tx *gorm.DB, row *types.CareerAnswerRecord) error {
	now, e := careerPreferenceTime(tx, time.Time{})
	if e != nil {
		return e
	}
	if row.Status == "sending" && row.DeadlineAt != nil && !now.Before(*row.DeadlineAt) {
		return answerUnknown(tx, row, "expired")
	}
	return nil
}
func (r *careerAnswerRepository) View(ctx context.Context, id string) (*types.CareerAnswerView, error) {
	var out *types.CareerAnswerView
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := answerFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = answerExpire(tx, row); e != nil {
			return e
		}
		out, e = answerView(tx, s, row)
		return e
	})
	return out, e
}
func (r *careerAnswerRepository) Recent(ctx context.Context) ([]types.CareerAnswerView, error) {
	out := []types.CareerAnswerView{}
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var rows []types.CareerAnswerRecord
		if e := documentScope(tx, s).Where("retrieval_mode<>'evaluation'").Order("created_at DESC,id").Limit(20).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			row := &rows[i]
			if e := answerExpire(tx, row); e != nil {
				return e
			}
			v, e := answerView(tx, s, row)
			if e != nil {
				return e
			}
			out = append(out, *v)
		}
		return nil
	})
	return out, e
}
