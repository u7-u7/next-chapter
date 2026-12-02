package repository

import (
	"context"

	model "github.com/Tencent/WeKnora/internal/application/careeranswermodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/models/api"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func answerInputArm(question, retrievalState string, hits []types.CareerEvaluationRankedHit, corpus map[string]careeranswer.MemoryCandidate) (types.CareerEvaluationAnswerArm, error) {
	arm := types.CareerEvaluationAnswerArm{Status: "not_observed", RetrievalState: retrievalState,
		Messages: []types.CareerAnswerWireMessage{}, Candidates: []types.CareerEvaluationAnswerCandidate{}}
	if retrievalState != "succeeded" {
		return arm, nil
	}
	arm.Status = "no_evidence"
	if len(hits) == 0 {
		return arm, nil
	}
	pins := make([]careeranswer.MemoryCandidate, 0, len(hits))
	for _, hit := range hits {
		pin, ok := corpus[hit.EvidenceID]
		if !ok {
			return arm, types.ErrCareerConflict
		}
		pins = append(pins, pin)
	}
	prepared, e := careeranswer.PrepareMemory(question, pins)
	if e != nil {
		return arm, types.ErrCareerConflict
	}
	disclosure, e := model.BuildDisclosure(prepared)
	if e != nil {
		return arm, types.ErrCareerConflict
	}
	arm.Status, arm.PayloadDigest, arm.EvidenceDigest = "prepared", disclosure.PayloadDigest, disclosure.EvidenceDigest
	for i, c := range prepared.ModelInput().Candidates {
		arm.Candidates = append(arm.Candidates, types.CareerEvaluationAnswerCandidate{CandidateID: c.ID, EvidenceID: pins[i].EvidenceID})
	}
	for _, m := range disclosure.Messages {
		arm.Messages = append(arm.Messages, types.CareerAnswerWireMessage{Role: m.Role, Content: m.Content})
	}
	return arm, nil
}

func answerInputCorpus(run *types.CareerEvaluationRun, snapshot *types.CareerEvaluationDatasetView) (map[string]careeranswer.MemoryCandidate, error) {
	if snapshot.ID != run.DatasetID || snapshot.Revision != run.DatasetRevision ||
		len(snapshot.Evidence) != len(run.Disclosure.Manifest) {
		return nil, types.ErrCareerConflict
	}
	corpus := make(map[string]careeranswer.MemoryCandidate, len(snapshot.Evidence))
	for i, ev := range snapshot.Evidence {
		m := run.Disclosure.Manifest[i]
		b := ev.MemoryBasis
		if ev.SourceKind != "memory" || b == nil || m.EvidenceID != ev.ID || m.MemoryID != b.MemoryID ||
			m.Revision != b.Revision || m.ContentSHA256 != b.ContentSHA256 || ev.QuoteSHA256 != b.ContentSHA256 {
			return nil, types.ErrCareerConflict
		}
		corpus[ev.ID] = careeranswer.MemoryCandidate{EvidenceID: ev.ID, Basis: *b, Text: ev.Quote}
	}
	return corpus, nil
}

func evaluationAnswerInputs(run *types.CareerEvaluationRun, snapshot *types.CareerEvaluationDatasetView, caseID string) (*types.CareerEvaluationAnswerInputs, error) {
	corpus, e := answerInputCorpus(run, snapshot)
	if e != nil {
		return nil, e
	}
	for i, c := range snapshot.Cases {
		if c.ID != caseID {
			continue
		}
		if len(run.Cases) <= i || len(run.Disclosure.Cases) <= i || run.Cases[i].CaseID != c.ID ||
			run.Disclosure.Cases[i].CaseID != c.ID || run.Disclosure.Cases[i].Query != c.Question {
			return nil, types.ErrCareerConflict
		}
		var native []types.CareerEvaluationRankedHit
		if run.NativeStatus == "succeeded" {
			if run.Native == nil || len(run.Native.Cases) <= i || run.Native.Cases[i].CaseID != caseID {
				return nil, types.ErrCareerConflict
			}
			native = run.Native.Cases[i].Hits
		}
		a, e := answerInputArm(c.Question, run.NativeStatus, native, corpus)
		if e != nil {
			return nil, e
		}
		remote := run.Cases[i]
		b, e := answerInputArm(c.Question, remote.Status, remote.Hits, corpus)
		if e != nil {
			return nil, e
		}
		return &types.CareerEvaluationAnswerInputs{
			RunID: run.ID, CaseID: caseID, DatasetRevision: run.DatasetRevision,
			RunDigest: run.PayloadDigest, ProtocolVersion: model.PromptVersion, ProtocolDigest: model.ProtocolDigest(),
			Temperature: model.Temperature, MaxTokens: model.MaxTokens, CacheRetention: string(api.CacheRetentionNone),
			Native: a, OpenViking: b,
		}, nil
	}
	return nil, types.ErrCareerNotFound
}

func (r *careerEvaluationRunRepository) AnswerInputs(ctx context.Context, id, caseID string) (out *types.CareerEvaluationAnswerInputs, err error) {
	err = r.owned(ctx, func(tx *gorm.DB, scope types.CareerScope) error {
		run, e := erFind(tx, scope, id)
		if e != nil {
			return e
		}
		// A read never settles a live run, grants new consent, or reserves
		// budget. Only immutable, confirmed terminal results can be prepared.
		if erActive(run) || run.ConfirmedAt == nil {
			return types.ErrCareerConflict
		}
		view, e := erView(tx, scope, run)
		if e != nil {
			return e
		}
		ds, e := evaluationFind(tx, scope, run.DatasetID)
		if e != nil {
			return e
		}
		snapshot, e := evaluationRead(tx, scope, ds, run.DatasetRevision)
		if e != nil {
			return e
		}
		out, e = evaluationAnswerInputs(view, snapshot, caseID)
		return e
	})
	return
}
