package repository

import (
	"context"
	"encoding/json"
	"reflect"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

type evaluationAnswerPair struct {
	ID, RunID, CaseID, SubjectID, ModelID, ModelDigest string
	TenantID                                           uint64
	CreatedAt                                          time.Time
}

func (evaluationAnswerPair) TableName() string { return "career_evaluation_answer_pairs" }

type evaluationAnswerLink struct {
	PairID, Arm, AnswerID, SubjectID string
	TenantID                         uint64
}

func (evaluationAnswerLink) TableName() string { return "career_evaluation_answer_links" }

type evaluationAnswerPairReceipt struct {
	TenantID                           uint64
	SubjectID, RequestKey, Fingerprint string
	PairID                             *string
}

func (evaluationAnswerPairReceipt) TableName() string {
	return "career_evaluation_answer_pair_receipts"
}

type evaluationAnswerContext struct {
	run      *types.CareerEvaluationRunRecord
	inputs   *types.CareerEvaluationAnswerInputs
	corpus   map[string]careeranswer.MemoryCandidate
	question string
}

func loadEvaluationAnswerContext(tx *gorm.DB, s types.CareerScope, runID, caseID string) (*evaluationAnswerContext, error) {
	run, e := erFind(tx, s, runID)
	if e != nil {
		return nil, e
	}
	if erActive(run) || run.ConfirmedAt == nil {
		return nil, types.ErrCareerConflict
	}
	view, e := erView(tx, s, run)
	if e != nil {
		return nil, e
	}
	ds, e := evaluationFind(tx, s, run.DatasetID)
	if e != nil {
		return nil, e
	}
	snapshot, e := evaluationRead(tx, s, ds, run.DatasetRevision)
	if e != nil {
		return nil, e
	}
	pair, e := evaluationAnswerInputs(view, snapshot, caseID)
	if e != nil {
		return nil, e
	}
	corpus, e := answerInputCorpus(view, snapshot)
	if e != nil {
		return nil, e
	}
	for _, c := range snapshot.Cases {
		if c.ID == caseID {
			return &evaluationAnswerContext{run: run, inputs: pair, corpus: corpus, question: c.Question}, nil
		}
	}
	return nil, types.ErrCareerNotFound
}
func (c *evaluationAnswerContext) prepared(arm string) (*careeranswer.Prepared, []careeranswer.MemoryCandidate, error) {
	a := c.inputs.Native
	if arm == "openviking" {
		a = c.inputs.OpenViking
	} else if arm != "native" {
		return nil, nil, types.ErrCareerConflict
	}
	if a.Status == "not_observed" {
		return nil, nil, nil
	}
	pins := make([]careeranswer.MemoryCandidate, 0, len(a.Candidates))
	for _, x := range a.Candidates {
		pin, ok := c.corpus[x.EvidenceID]
		if !ok {
			return nil, nil, types.ErrCareerConflict
		}
		pins = append(pins, pin)
	}
	p, e := careeranswer.PrepareMemory(c.question, pins)
	if e != nil {
		return nil, nil, types.ErrCareerConflict
	}
	return p, pins, nil
}

func evaluationPrepared(tx *gorm.DB, s types.CareerScope, row *types.CareerAnswerRecord, live bool) (*careeranswer.Prepared, error) {
	var link evaluationAnswerLink
	if e := documentScope(tx, s).Take(&link, "answer_id=?", row.ID).Error; e != nil {
		return nil, structureNotFound(e)
	}
	var pair evaluationAnswerPair
	if e := documentScope(tx, s).Take(&pair, "id=?", link.PairID).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if row.ModelID != pair.ModelID || row.ModelDigest != pair.ModelDigest {
		return nil, types.ErrCareerConflict
	}
	c, e := loadEvaluationAnswerContext(tx, s, pair.RunID, pair.CaseID)
	if e != nil {
		return nil, e
	}
	if live {
		// Original retrieval permission never becomes send consent. Recheck
		// the currently allowed purpose, revisions and projections before each
		// live use, separately from the normal answer credential/budget fences.
		if e = erFresh(tx, s, c.run, c.run.Disclosure.RecipientDigest); e != nil {
			return nil, e
		}
	}
	p, pins, e := c.prepared(link.Arm)
	if e != nil {
		return nil, e
	}
	if p == nil || row.Question != c.question || row.SourceCount != len(pins) {
		return nil, types.ErrCareerConflict
	}
	raw, _ := json.Marshal(pins)
	d, e := model.BuildDisclosure(p)
	if e != nil || !reflect.DeepEqual(raw, row.EvidenceJSON) || d.PayloadDigest != row.PayloadDigest || d.EvidenceDigest != row.EvidenceDigest {
		return nil, types.ErrCareerConflict
	}
	messages, _ := json.Marshal(answerMessages(d))
	if live && (d.ProtocolDigest != row.ProtocolDigest || !reflect.DeepEqual(messages, row.MessagesJSON)) {
		return nil, types.ErrCareerConflict
	}
	return p, nil
}

func evaluationPairView(tx *gorm.DB, s types.CareerScope, pair *evaluationAnswerPair) (*types.CareerEvaluationAnswerPairView, error) {
	c, e := loadEvaluationAnswerContext(tx, s, pair.RunID, pair.CaseID)
	if e != nil {
		return nil, e
	}
	var links []evaluationAnswerLink
	if e = documentScope(tx, s).Find(&links, "pair_id=?", pair.ID).Error; e != nil {
		return nil, e
	}
	v := &types.CareerEvaluationAnswerPairView{ID: pair.ID, RunID: pair.RunID, CaseID: pair.CaseID, ModelID: pair.ModelID, CreatedAt: pair.CreatedAt.UTC()}
	for _, link := range links {
		a, e := answerFind(tx, s, link.AnswerID)
		if e != nil {
			return nil, e
		}
		if e = answerExpire(tx, a); e != nil {
			return nil, e
		}
		view, e := answerView(tx, s, a)
		if e != nil {
			return nil, e
		}
		if link.Arm == "native" {
			v.Native = view
		} else {
			v.OpenViking = view
		}
	}
	if (v.Native == nil) != (c.inputs.Native.Status == "not_observed") || (v.OpenViking == nil) != (c.inputs.OpenViking.Status == "not_observed") {
		return nil, types.ErrCareerConflict
	}
	return v, nil
}

func insertEvaluationArm(tx *gorm.DB, s types.CareerScope, pair *evaluationAnswerPair, c *evaluationAnswerContext, arm string, in types.CareerEvaluationAnswerPairPrepare, credentialRevision int64) error {
	p, pins, e := c.prepared(arm)
	if e != nil || p == nil {
		return e
	}
	d, e := model.BuildDisclosure(p)
	if e != nil {
		return types.ErrCareerConflict
	}
	raw, _ := json.Marshal(pins)
	messages, _ := json.Marshal(answerMessages(d))
	if e = answerSize(tx, s, len(raw)+len(messages)+len(c.question)+128); e != nil {
		return e
	}
	now := pair.CreatedAt
	row := types.CareerAnswerRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID,
		Question: c.question, RetrievalMode: "evaluation", EvidenceJSON: raw, MessagesJSON: messages, SourceCount: len(pins),
		ModelID: in.ModelID, ModelDigest: in.ModelDigest, CredentialRevision: credentialRevision, CredentialBinding: in.CredentialBinding,
		Provider: in.Provider, ModelName: in.ModelName, Destination: in.Destination,
		PayloadDigest: d.PayloadDigest, EvidenceDigest: d.EvidenceDigest, ProtocolDigest: d.ProtocolDigest,
		Status: "awaiting_consent", CreatedAt: now, ExpiresAt: now.Add(5 * time.Minute)}
	if refusal, ok := p.NoEvidence(); ok {
		row.Status, row.CompletedAt = "no_evidence", &now
		row.OutputJSON, _ = json.Marshal(refusal)
	}
	if e = tx.Create(&row).Error; e != nil {
		return e
	}
	if e = saveAnswerRate(tx, s, row, in.RateQuote); e != nil {
		return e
	}
	return tx.Create(&evaluationAnswerLink{PairID: pair.ID, Arm: arm, AnswerID: row.ID, TenantID: s.TenantID, SubjectID: s.SubjectID}).Error
}

func (r *careerAnswerRepository) IssueEvaluationPair(ctx context.Context, in types.CareerEvaluationAnswerPairPrepare) (out *types.CareerEvaluationAnswerPairView, err error) {
	if !structureID(in.RunID) || !structureID(in.CaseID) || !validExtractionDigest(in.RequestKey) || !validExtractionDigest(in.ModelDigest) ||
		!intentText(in.ModelID, 256) || !intentText(in.ModelName, 256) || !intentText(in.Provider, 256) || !intentDestination(in.Destination) {
		return nil, types.ErrCareerNativeInvalid
	}
	fingerprint := erDigest(struct{ RunID, CaseID, ModelID string }{in.RunID, in.CaseID, in.ModelID})
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var old evaluationAnswerPairReceipt
		e := documentScope(tx, s).Take(&old, "request_key=?", in.RequestKey).Error
		if e == nil {
			if old.PairID == nil {
				return types.ErrCareerNotFound
			}
			if old.Fingerprint != fingerprint {
				return types.ErrCareerConflict
			}
			var pair evaluationAnswerPair
			if e = documentScope(tx, s).Take(&pair, "id=?", *old.PairID).Error; e != nil {
				return structureNotFound(e)
			}
			out, e = evaluationPairView(tx, s, &pair)
			return e
		}
		if e != gorm.ErrRecordNotFound {
			return e
		}
		c, e := loadEvaluationAnswerContext(tx, s, in.RunID, in.CaseID)
		if e != nil {
			return e
		}
		if c.inputs.Native.Status == "not_observed" && c.inputs.OpenViking.Status == "not_observed" {
			return types.ErrCareerConflict
		}
		if e = erFresh(tx, s, c.run, c.run.Disclosure.RecipientDigest); e != nil {
			return e
		}
		cred, e := credentialRow(tx, s, in.ModelID)
		if e != nil {
			return e
		}
		if cred.Mode == "blocked" || types.CareerCredentialBindingFor(s, in.ModelID, cred.Revision, cred.Mode) != in.CredentialBinding {
			return types.ErrCareerConflict
		}
		var count int64
		if e = documentScope(tx, s).Model(&evaluationAnswerPairReceipt{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 10000 {
			return types.ErrCareerNativeLimit
		}
		if e = documentScope(tx, s).Model(&types.CareerAnswerRecord{}).Count(&count).Error; e != nil {
			return e
		}
		need := int64(2)
		if c.inputs.Native.Status == "not_observed" || c.inputs.OpenViking.Status == "not_observed" {
			need = 1
		}
		if count+need > 1000 {
			return types.ErrCareerNativeLimit
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		pair := evaluationAnswerPair{ID: uuid.NewString(), RunID: in.RunID, CaseID: in.CaseID, TenantID: s.TenantID, SubjectID: s.SubjectID,
			ModelID: in.ModelID, ModelDigest: in.ModelDigest, CreatedAt: now}
		if e = tx.Create(&pair).Error; e != nil {
			return e
		}
		for _, arm := range []string{"native", "openviking"} {
			if e = insertEvaluationArm(tx, s, &pair, c, arm, in, cred.Revision); e != nil {
				return e
			}
		}
		if e = tx.Create(&evaluationAnswerPairReceipt{TenantID: s.TenantID, SubjectID: s.SubjectID, RequestKey: in.RequestKey, Fingerprint: fingerprint, PairID: &pair.ID}).Error; e != nil {
			return e
		}
		out, e = evaluationPairView(tx, s, &pair)
		return e
	})
	return
}

func (r *careerAnswerRepository) LatestEvaluationPair(ctx context.Context, runID, caseID string) (out *types.CareerEvaluationAnswerPairView, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var pair evaluationAnswerPair
		if e := documentScope(tx, s).Order("created_at DESC,id DESC").Take(&pair, "run_id=? AND case_id=?", runID, caseID).Error; e == gorm.ErrRecordNotFound {
			_, e = loadEvaluationAnswerContext(tx, s, runID, caseID)
			return e
		} else if e != nil {
			return structureNotFound(e)
		}
		var e error
		out, e = evaluationPairView(tx, s, &pair)
		return e
	})
	return
}
