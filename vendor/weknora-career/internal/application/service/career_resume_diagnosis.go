package service

import (
	"context"
	"errors"
	"reflect"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
)

// Diagnose is a read-only report. It neither creates a candidate set nor stores
// inferred diagnoses in the private source, memory, index or model history.
func (s *careerStructureService) Diagnose(ctx context.Context, documentID, versionID string, input types.CareerResumeDiagnosisWrite) (*types.CareerResumeDiagnosis, error) {
	if e := structureIdentity(ctx, documentID, versionID); e != nil {
		return nil, e
	}
	if _, e := careerDocumentID(input.ExtractionRunID); e != nil {
		return nil, types.ErrCareerStructureInvalid
	}
	if input.Review != nil {
		if _, e := careerDocumentID(input.Review.StructureID); e != nil {
			return nil, types.ErrCareerStructureInvalid
		}
		if input.Review.Revision < 1 || input.Review.Revision > types.CareerStructureMaxRevisions {
			return nil, types.ErrCareerStructureInvalid
		}
	}
	source, e := s.repo.Basis(ctx, types.CareerResume, documentID, versionID, &input.ExtractionRunID)
	if e != nil {
		return nil, e
	}
	if source == nil {
		return nil, types.ErrCareerConflict
	}
	var saved *types.CareerStructure
	if input.Review != nil {
		saved, e = s.repo.Get(ctx, input.Review.StructureID, input.Review.Revision)
		if e != nil {
			return nil, e
		}
		if saved == nil || saved.ID != input.Review.StructureID || saved.Revision != input.Review.Revision || !structureSameBasis(saved.Basis, source.Basis) {
			return nil, types.ErrCareerConflict
		}
	}
	result, e := careerstructure.Diagnose(source.Basis, source.Text, source.Blocks, saved)
	if errors.Is(e, careerstructure.ErrLimit) {
		return nil, types.ErrCareerResumeDiagnosisLimit
	}
	if e != nil {
		return nil, structureEngineError(e)
	}
	// Recheck the current owner/membership and live source after computation.
	// Immutable pins make a concurrent new version harmless; deletion is not.
	if input.Review != nil {
		current, e := s.repo.Get(ctx, input.Review.StructureID, input.Review.Revision)
		if e != nil {
			return nil, e
		}
		if current == nil || !reflect.DeepEqual(current, saved) {
			return nil, types.ErrCareerConflict
		}
	} else {
		current, e := s.repo.Basis(ctx, types.CareerResume, documentID, versionID, &input.ExtractionRunID)
		if e != nil {
			return nil, e
		}
		if current == nil || !reflect.DeepEqual(current.Basis, source.Basis) {
			return nil, types.ErrCareerConflict
		}
	}
	return result, nil
}
