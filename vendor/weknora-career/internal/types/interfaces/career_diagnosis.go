package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerDiagnosisService interface {
	Capabilities(context.Context) (*types.CareerDiagnosisCapabilities, error)
	Create(context.Context, string, string, types.CareerDiagnosisCreateWrite) (*types.CareerDiagnosisReport, error)
	Get(context.Context, string) (*types.CareerDiagnosisReport, error)
	List(context.Context, string, string, int, int) ([]types.CareerDiagnosisReport, int64, error)
	Issue(context.Context, string, string) (*types.CareerDiagnosisIntentView, error)
	Intent(context.Context, string) (*types.CareerDiagnosisIntentView, error)
	Confirm(context.Context, string, types.CareerDiagnosisConfirmWrite) (*types.CareerDiagnosisReport, error)
	Cancel(context.Context, string) (*types.CareerDiagnosisReport, error)
	Findings(context.Context, string, int, int) ([]types.CareerDiagnosisFinding, int64, error)
	GetReview(context.Context, string, int) (*types.CareerDiagnosisReview, error)
	Review(context.Context, string, types.CareerDiagnosisReviewWrite) (*types.CareerDiagnosisReview, error)
}

type CareerDiagnosisRepository interface {
	Source(context.Context, string, string, string, *types.CareerResumeDiagnosisReviewPin) (*types.CareerDiagnosisSource, error)
	Create(context.Context, types.CareerDiagnosisCreate) (*types.CareerDiagnosisReport, error)
	Get(context.Context, string) (*types.CareerDiagnosisReport, error)
	List(context.Context, string, string, int, int) ([]types.CareerDiagnosisReport, int64, error)
	Ready(context.Context, string, string) (*types.CareerDiagnosisRecord, *types.CareerDiagnosisCallRecord, *types.CareerDiagnosisSource, error)
	Issue(context.Context, string, string, string, string, string, types.CareerDiagnosisInput) (*types.CareerDiagnosisIntentRecord, error)
	Intent(context.Context, string) (*types.CareerDiagnosisIntentRecord, *types.CareerDiagnosisRecord, *types.CareerDiagnosisCallRecord, error)
	Confirm(context.Context, string, string, string) (string, string, error)
	Cancel(context.Context, string) (*types.CareerDiagnosisReport, error)
	Findings(context.Context, string, int, int) ([]types.CareerDiagnosisFinding, int64, error)
	GetReview(context.Context, string, int) (*types.CareerDiagnosisReview, error)
	Review(context.Context, string, types.CareerDiagnosisReviewWrite) (*types.CareerDiagnosisReview, error)
	Claim(context.Context, string) (*types.CareerDiagnosisLease, error)
	Consume(context.Context, string, string, string, string, string) (bool, error)
	Check(context.Context, string, string) error
	Complete(context.Context, string, string, *types.CareerDiagnosisResult, string) error
	Pending(context.Context) ([]string, error)
}
