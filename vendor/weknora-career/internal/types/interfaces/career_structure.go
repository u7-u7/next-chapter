package interfaces

import (
	"context"
	"github.com/Tencent/WeKnora/internal/types"
)

type CareerStructureRepository interface {
	Basis(context.Context, string, string, string, *string) (*types.CareerStructureSource, error)
	Create(context.Context, types.CareerStructureCreate) (*types.CareerStructure, error)
	Get(context.Context, string, int) (*types.CareerStructure, error)
	List(context.Context, string, string, string, int, int) ([]*types.CareerStructureSummary, int64, error)
	Review(context.Context, string, int, []types.CareerStructureClaim, []types.CareerStructureDiagnostic) (*types.CareerStructure, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerStructureRevisionSummary, int64, error)
}

type CareerStructureService interface {
	Diagnose(context.Context, string, string, types.CareerResumeDiagnosisWrite) (*types.CareerResumeDiagnosis, error)
	Generate(context.Context, string, string, string, types.CareerStructureCreateWrite) (*types.CareerStructure, error)
	Get(context.Context, string, int) (*types.CareerStructure, error)
	List(context.Context, string, string, string, int, int) ([]*types.CareerStructureSummary, int64, error)
	Review(context.Context, string, types.CareerStructureReviewWrite) (*types.CareerStructure, error)
	Revisions(context.Context, string, int, int) ([]*types.CareerStructureRevisionSummary, int64, error)
}
