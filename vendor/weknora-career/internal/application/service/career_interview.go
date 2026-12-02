package service

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
)

type careerInterviewService struct {
	repo interfaces.CareerInterviewRepository
}

func NewCareerInterviewService(r interfaces.CareerInterviewRepository) interfaces.CareerInterviewService {
	return &careerInterviewService{r}
}
func interviewPublicKey(key string) (string, error) {
	parsed, e := uuid.Parse(key)
	if e != nil || parsed == uuid.Nil || parsed.String() != key {
		return "", types.ErrCareerInterviewInvalid
	}
	return careerRequestKey(key)
}
func interviewPublicState(s string) bool {
	return s == "draft" || s == "active" || s == "ended" || s == "cancelled"
}
func (s *careerInterviewService) Create(ctx context.Context, in types.CareerInterviewCreateWrite) (*types.CareerInterviewView, error) {
	if e := compositionIdentity(ctx, in.ResumeStructureID, in.JobStructureID); e != nil {
		return nil, e
	}
	if !types.InterviewModeValid(in.Mode) || in.ResumeRevision < 1 || in.ResumeRevision > types.CareerStructureMaxRevisions || in.JobRevision < 1 || in.JobRevision > types.CareerStructureMaxRevisions {
		return nil, types.ErrCareerInterviewInvalid
	}
	key, e := interviewPublicKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	return s.repo.Create(ctx, types.CareerInterviewCreate{Mode: in.Mode, ResumeStructureID: in.ResumeStructureID, ResumeRevision: in.ResumeRevision, JobStructureID: in.JobStructureID, JobRevision: in.JobRevision, RequestKey: key})
}
func (s *careerInterviewService) Get(ctx context.Context, id string) (*types.CareerInterviewView, error) {
	if e := compositionIdentity(ctx, id); e != nil {
		return nil, e
	}
	return s.repo.Get(ctx, id)
}
func (s *careerInterviewService) List(ctx context.Context, mode, status string, l, o int) ([]*types.CareerInterviewSession, int64, error) {
	if e := compositionIdentity(ctx); e != nil {
		return nil, 0, e
	}
	if (mode != "" && !types.InterviewModeValid(mode)) || (status != "" && !interviewPublicState(status)) || l < 1 || l > 100 || o < 0 || o > 10000 {
		return nil, 0, types.ErrCareerInterviewInvalid
	}
	return s.repo.List(ctx, mode, status, l, o)
}
func (s *careerInterviewService) Answer(ctx context.Context, id string, in types.CareerInterviewAnswerWrite) (*types.CareerInterviewAnswerResult, error) {
	if e := compositionIdentity(ctx, id, in.QuestionID); e != nil {
		return nil, e
	}
	if in.ExpectedRevision < 1 || in.QuestionSequence < 1 || in.QuestionSequence >= 2*types.CareerInterviewMaxQuestions || in.QuestionSequence%2 != 1 {
		return nil, types.ErrCareerInterviewInvalid
	}
	if (in.Skipped && in.Text != "") || (!in.Skipped && !types.InterviewTextValid(in.Text, types.CareerInterviewMaxAnswerRunes, false)) {
		return nil, types.ErrCareerInterviewInvalid
	}
	key, e := interviewPublicKey(in.IdempotencyKey)
	if e != nil {
		return nil, e
	}
	// Repository decides replay before live state/CAS transitions; a valid old key
	// can return its immutable answer together with today's authorized session.
	return s.repo.Answer(ctx, id, types.CareerInterviewAnswer{ExpectedRevision: in.ExpectedRevision, QuestionID: in.QuestionID, QuestionSequence: in.QuestionSequence, Text: in.Text, Skipped: in.Skipped, RequestKey: key})
}
func interviewPublicCAS(ctx context.Context, id string, r int64) error {
	if e := compositionIdentity(ctx, id); e != nil {
		return e
	}
	if r < 1 {
		return types.ErrCareerInterviewInvalid
	}
	return nil
}
func (s *careerInterviewService) End(ctx context.Context, id string, r int64) (*types.CareerInterviewSession, error) {
	if e := interviewPublicCAS(ctx, id, r); e != nil {
		return nil, e
	}
	return s.repo.End(ctx, id, r)
}
func (s *careerInterviewService) Cancel(ctx context.Context, id string, r int64) (*types.CareerInterviewSession, error) {
	if e := interviewPublicCAS(ctx, id, r); e != nil {
		return nil, e
	}
	return s.repo.Cancel(ctx, id, r)
}
func (s *careerInterviewService) Delete(ctx context.Context, id string, r int64) error {
	if e := interviewPublicCAS(ctx, id, r); e != nil {
		return e
	}
	return s.repo.Delete(ctx, id, r)
}
