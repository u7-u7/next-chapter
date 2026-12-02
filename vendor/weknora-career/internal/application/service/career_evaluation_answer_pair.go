package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

func (s *CareerAnswerService) EvaluationModels(ctx context.Context) (*types.CareerAnswerCapabilities, error) {
	// This flow has its own saved retrieval results, so it doesn't depend on
	// the regular document knowledge retrieval feature being ready.
	return s.readiness.Inspect(ctx)
}

func (s *CareerAnswerService) IssueEvaluationPair(ctx context.Context, runID, caseID string, in types.CareerEvaluationAnswerPairIssue) (*types.CareerEvaluationAnswerPairView, error) {
	if e := structureIdentity(ctx, runID, caseID); e != nil {
		return nil, e
	}
	key, e := applicationKey(in.IdempotencyKey)
	if e != nil {
		return nil, types.ErrCareerNativeInvalid
	}
	d, credential, e := s.selected(ctx, in.ModelID)
	if e != nil {
		return nil, e
	}
	return s.repo.IssueEvaluationPair(ctx, types.CareerEvaluationAnswerPairPrepare{
		RunID: runID, CaseID: caseID, RequestKey: key,
		ModelID: in.ModelID, ModelDigest: d.Digest, CredentialBinding: credential, Provider: d.Provider, ModelName: d.ModelName, Destination: d.Destination,
		RateQuote: s.answerRate(in.ModelID),
	})
}

func (s *CareerAnswerService) LatestEvaluationPair(ctx context.Context, runID, caseID string) (*types.CareerEvaluationAnswerPairView, error) {
	if e := structureIdentity(ctx, runID, caseID); e != nil {
		return nil, e
	}
	return s.repo.LatestEvaluationPair(ctx, runID, caseID)
}
