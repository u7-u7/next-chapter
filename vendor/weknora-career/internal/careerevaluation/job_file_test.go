package careerevaluation

import (
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
	"testing"
)

func evaluationFileJob() *types.CareerEvaluationDatasetSnapshot {
	s, _ := fixture()
	run, parser := testID(800), "career-private-docreader/v2"
	for i := range s.Evidence {
		e := &s.Evidence[i]
		e.ExtractionRunID = &run
		e.Basis.ExtractionRunID = &run
		e.Basis.ParserVersion = &parser
		e.Basis.SourceProvenance = "extracted_job"
		e.Basis.SourceSHA256 = hash("synthetic PDF original bytes")
	}
	return s
}
func TestEvaluationFileJobAndManualCompatibility(t *testing.T) {
	manual, in := fixture()
	before, e := Compute(manual, in)
	require.NoError(t, e)
	file := evaluationFileJob()
	require.NotEqual(t, file.Evidence[0].Basis.SourceSHA256, file.Evidence[0].Basis.TextSHA256)
	after, e := Compute(file, in)
	require.NoError(t, e)
	require.Equal(t, before, after)
	for _, change := range []func(*types.CareerEvaluationEvidence){
		func(e *types.CareerEvaluationEvidence) { e.Basis.SourceProvenance = "extracted_resume" },
		func(e *types.CareerEvaluationEvidence) {
			e.DocumentKind = types.CareerResume
			e.Basis.DocumentKind = types.CareerResume
		},
		func(e *types.CareerEvaluationEvidence) { e.ExtractionRunID = nil; e.Basis.ExtractionRunID = nil },
		func(e *types.CareerEvaluationEvidence) { r := testID(801); e.Basis.ExtractionRunID = &r },
		func(e *types.CareerEvaluationEvidence) { e.Basis.ParserVersion = nil },
		func(e *types.CareerEvaluationEvidence) {
			r := "bad"
			e.ExtractionRunID = &r
			e.Basis.ExtractionRunID = &r
		},
	} {
		s := evaluationFileJob()
		change(&s.Evidence[0])
		require.Error(t, ValidateSnapshot(s))
	}
	// Source resolver remains responsible for rejecting a valid UUID belonging to
	// another document/run. A pure domain validator cannot assert DB ownership.
}
func TestEvaluationFileJobDuplicateUnitAcrossRuns(t *testing.T) {
	s := evaluationFileJob()
	copy := s.Evidence[0]
	copy.ID = testID(900)
	run := testID(901)
	copy.ExtractionRunID = &run
	copy.Basis.ExtractionRunID = &run
	s.Evidence = append(s.Evidence, copy)
	require.ErrorIs(t, ValidateSnapshot(s), types.ErrCareerEvaluationInvalid)
}
