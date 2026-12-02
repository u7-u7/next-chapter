package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerProposalReviewService interface {
	Review(context.Context, string, int, ...string) (*types.CareerProposalReviewView, error)
	SaveReview(context.Context, string, types.CareerProposalReviewWrite) (*types.CareerProposalReviewView, error)
	Approve(context.Context, string, types.CareerProposalApproveWrite) (*types.CareerApprovedComposition, error)
	Approved(context.Context, string, ...string) (*types.CareerApprovedComposition, error)
	ListApproved(context.Context, string, int, int, ...string) ([]*types.CareerApprovedComposition, int64, error)
}
