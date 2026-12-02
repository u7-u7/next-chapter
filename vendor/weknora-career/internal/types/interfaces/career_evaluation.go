package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

// Every method reauthorizes private owner/member and retained source union. Historical
// snapshot/observation access is not an exemption. Privacy deletion bypasses quota
// and corrupt private content, but still requires current owner and deletion CAS.
type CareerEvaluationRepository interface {
	Create(context.Context, types.CareerEvaluationDatasetCreate) (*types.CareerEvaluationDatasetView, error)
	Get(context.Context, string, int64) (*types.CareerEvaluationDatasetView, error) // revision0 = latest
	List(context.Context, int, int) ([]types.CareerEvaluationDatasetSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerEvaluationRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerEvaluationDatasetEdit) (*types.CareerEvaluationDatasetView, error)
	Delete(context.Context, string, types.CareerEvaluationDatasetDelete) error
	ImportObservation(context.Context, string, types.CareerEvaluationObservationCreate) (*types.CareerEvaluationObservationView, error)
	GetObservation(context.Context, string, string) (*types.CareerEvaluationObservationView, error)
	GetPairedReplay(context.Context, string, string, string) (*types.CareerEvaluationPairedReplayView, error)
	ListObservations(context.Context, string, int, int) ([]types.CareerEvaluationObservationSummary, int64, error)
	DeleteObservation(context.Context, string, string, types.CareerEvaluationObservationDelete) error
}
type CareerEvaluationService interface {
	Create(context.Context, types.CareerEvaluationDatasetCreateWrite) (*types.CareerEvaluationDatasetView, error)
	Get(context.Context, string, int64) (*types.CareerEvaluationDatasetView, error)
	List(context.Context, int, int) ([]types.CareerEvaluationDatasetSummary, int64, error)
	Revisions(context.Context, string, int, int) ([]types.CareerEvaluationRevisionSummary, int64, error)
	Edit(context.Context, string, types.CareerEvaluationDatasetEditWrite) (*types.CareerEvaluationDatasetView, error)
	Delete(context.Context, string, types.CareerEvaluationDatasetDeleteWrite) error
	ImportObservation(context.Context, string, types.CareerEvaluationObservationWrite) (*types.CareerEvaluationObservationView, error)
	GetObservation(context.Context, string, string) (*types.CareerEvaluationObservationView, error)
	GetPairedReplay(context.Context, string, string, string) (*types.CareerEvaluationPairedReplayView, error)
	ListObservations(context.Context, string, int, int) ([]types.CareerEvaluationObservationSummary, int64, error)
	DeleteObservation(context.Context, string, string, types.CareerEvaluationObservationDeleteWrite) error
}
