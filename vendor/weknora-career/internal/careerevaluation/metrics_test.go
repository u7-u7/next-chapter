package careerevaluation

import (
	"encoding/json"
	"fmt"
	"math/big"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func testID(n int) string { return fmt.Sprintf("00000000-0000-4000-8000-%012d", n) }
func fixture() (*types.CareerEvaluationDatasetSnapshot, types.CareerEvaluationObservationContent) {
	now := time.Date(2026, 10, 30, 0, 0, 0, 0, time.UTC)
	s := &types.CareerEvaluationDatasetSnapshot{ID: testID(100), Revision: 1, Title: "人工标注的合成数据", CreatedAt: now, UpdatedAt: now}
	full := "甲😀乙丁"
	for i, r := range []rune(full) {
		q := string(r)
		s.Evidence = append(s.Evidence, types.CareerEvaluationEvidence{CareerEvaluationEvidenceInput: types.CareerEvaluationEvidenceInput{ID: testID(i + 1), DocumentKind: types.CareerJob, DocumentID: testID(200), VersionID: testID(201), Start: i, End: i + 1}, Basis: types.CareerStructureBasis{DocumentID: testID(200), VersionID: testID(201), DocumentKind: types.CareerJob, SourceSHA256: hash(full), TextSHA256: hash(full), SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Quote: q, QuoteSHA256: hash(q), Locators: []types.SourceLocator{}})
	}
	s.Cases = []types.CareerEvaluationCase{{ID: testID(300), Question: "合成问题，不代表已执行模型", AnnotationState: "human_confirmed", RelevantEvidenceIDs: []string{testID(1), testID(3)}, ReferenceAnswer: ""}}
	latency := int64(123)
	in := types.CareerEvaluationObservationContent{DatasetRevision: 1, K: 3, ProviderLabel: "用户自述 Native（未验证）", Cases: []types.CareerEvaluationCaseObservation{{CaseID: testID(300), State: "observed", RetrievedEvidenceIDs: []string{testID(2), testID(1), testID(4)}, Answer: "答😀案", Citations: []types.CareerEvaluationCitation{{AnswerStart: 1, AnswerEnd: 2, EvidenceID: testID(1), Support: "supported"}}, ReportedLatencyMS: &latency}}}
	return s, in
}

func TestExplicitV1MetricsKeepHistoricalFormulaAndNulls(t *testing.T) {
	s, in := fixture()
	v1, err := ComputeV1(s, in)
	require.NoError(t, err)
	require.Equal(t, "career-catalog-eval-v1", v1.AlgorithmVersion)
	require.EqualValues(t, 1, v1.Cases[0].PrecisionAtK.Numerator)
	require.EqualValues(t, 3, v1.Cases[0].PrecisionAtK.Denominator)
	require.EqualValues(t, 2, v1.Cases[0].RecallAtK.Denominator)
	require.EqualValues(t, 2, v1.Cases[0].ReciprocalRankAtK.Denominator)
	current, err := Compute(s, in)
	require.NoError(t, err)
	require.Equal(t, v1, current)
	s.Cases[0].AnnotationState = "unlabeled"
	s.Cases[0].RelevantEvidenceIDs = []string{}
	v1, err = ComputeV1(s, in)
	require.NoError(t, err)
	require.Zero(t, v1.Macro.EligibleCases)
	require.Nil(t, v1.Macro.PrecisionAtK)
	require.Nil(t, v1.Macro.RecallAtK)
	require.Nil(t, v1.Macro.MRRAtK)
}

func TestMemoryCatalogUnitsAndStrictSourceUnion(t *testing.T) {
	s, in := fixture()
	q := "人工确认的成长记录😀é"
	m := types.CareerEvaluationEvidence{CareerEvaluationEvidenceInput: types.CareerEvaluationEvidenceInput{ID: testID(1), SourceKind: "memory", MemoryRef: &types.CareerEvaluationMemoryRef{MemoryID: testID(900), Revision: 2}}, MemoryBasis: &types.CareerEvaluationMemoryBasis{MemoryID: testID(900), Revision: 2, ContentSHA256: hash(q)}, Quote: q, QuoteSHA256: hash(q), Locators: []types.SourceLocator{}}
	s.Evidence[0] = m
	report, e := Compute(s, in)
	require.NoError(t, e)
	require.Equal(t, 1, report.Cases[0].HitCount)
	raw, e := json.Marshal(s)
	require.NoError(t, e)
	var round types.CareerEvaluationDatasetSnapshot
	require.NoError(t, json.Unmarshal(raw, &round))
	require.Equal(t, s, &round)
	for _, mutate := range []func(*types.CareerEvaluationEvidence){
		func(v *types.CareerEvaluationEvidence) { v.SourceKind = "unknown" },
		func(v *types.CareerEvaluationEvidence) { v.MemoryRef = nil },
		func(v *types.CareerEvaluationEvidence) { v.DocumentID = testID(200) },
		func(v *types.CareerEvaluationEvidence) { v.End = 1 },
		func(v *types.CareerEvaluationEvidence) { v.Basis.DocumentKind = "job" },
		func(v *types.CareerEvaluationEvidence) { v.MemoryBasis = nil },
		func(v *types.CareerEvaluationEvidence) { b := *v.MemoryBasis; b.Revision = 3; v.MemoryBasis = &b },
		func(v *types.CareerEvaluationEvidence) { v.Quote = "substring"; v.QuoteSHA256 = hash(v.Quote) },
		func(v *types.CareerEvaluationEvidence) { v.Locators = nil },
	} {
		broken := *s
		broken.Evidence = append([]types.CareerEvaluationEvidence{}, s.Evidence...)
		mutate(&broken.Evidence[0])
		require.Error(t, ValidateSnapshot(&broken))
	}
	duplicate := m
	duplicate.ID = testID(901)
	s.Evidence = append(s.Evidence, duplicate)
	require.ErrorIs(t, ValidateSnapshot(s), types.ErrCareerEvaluationInvalid)
}

func TestLegacyEvidenceWireBytesRemainUnchanged(t *testing.T) {
	s, _ := fixture()
	v := s.Evidence[0]
	// Explicit pre171 shapes protect both nested snapshot bytes and trusted
	// request fingerprints from optional-source fields changing old receipts.
	oldInput := struct {
		ID              string  `json:"id"`
		DocumentKind    string  `json:"document_kind"`
		DocumentID      string  `json:"document_id"`
		VersionID       string  `json:"version_id"`
		ExtractionRunID *string `json:"extraction_run_id,omitempty"`
		Start           int     `json:"start"`
		End             int     `json:"end"`
	}{v.ID, v.DocumentKind, v.DocumentID, v.VersionID, v.ExtractionRunID, v.Start, v.End}
	oldEvidence := struct {
		ID              string                     `json:"id"`
		DocumentKind    string                     `json:"document_kind"`
		DocumentID      string                     `json:"document_id"`
		VersionID       string                     `json:"version_id"`
		ExtractionRunID *string                    `json:"extraction_run_id,omitempty"`
		Start           int                        `json:"start"`
		End             int                        `json:"end"`
		Basis           types.CareerStructureBasis `json:"basis"`
		Quote           string                     `json:"quote"`
		QuoteSHA256     string                     `json:"quote_sha256"`
		Locators        []types.SourceLocator      `json:"locators"`
	}{v.ID, v.DocumentKind, v.DocumentID, v.VersionID, v.ExtractionRunID, v.Start, v.End, v.Basis, v.Quote, v.QuoteSHA256, v.Locators}
	encode := func(v any) []byte { b, e := json.Marshal(v); require.NoError(t, e); return b }
	require.Equal(t, encode(oldInput), encode(v.CareerEvaluationEvidenceInput))
	require.Equal(t, encode(oldEvidence), encode(v))
	var oldDecoded types.CareerEvaluationEvidence
	require.NoError(t, json.Unmarshal(encode(oldEvidence), &oldDecoded))
	require.Equal(t, v, oldDecoded)
	ref := &types.CareerEvaluationMemoryRef{MemoryID: testID(900), Revision: 2}
	mem := types.CareerEvaluationEvidenceInput{ID: testID(1), SourceKind: "memory", MemoryRef: ref}
	require.JSONEq(t, `{"id":"00000000-0000-4000-8000-000000000001","source_kind":"memory","memory_ref":{"memory_id":"00000000-0000-4000-8000-000000000900","revision":2}}`, string(encode(mem)))
}
func TestExactCountsPreserveIrrelevantRankAndUnicodeCitation(t *testing.T) {
	s, in := fixture()
	before, _ := json.Marshal(s)
	inputBefore, _ := json.Marshal(in)
	out, e := Compute(s, in)
	require.NoError(t, e)
	m := out.Cases[0]
	require.EqualValues(t, 1, m.PrecisionAtK.Numerator)
	require.EqualValues(t, 3, m.PrecisionAtK.Denominator)
	require.EqualValues(t, 2, m.RecallAtK.Denominator)
	require.EqualValues(t, 2, m.ReciprocalRankAtK.Denominator)
	require.Equal(t, 3, m.ReturnedCount)
	require.Equal(t, 1, m.HitCount)
	require.Equal(t, 1, out.Macro.EligibleCases)
	require.InDelta(t, 1.0/3, *out.Macro.PrecisionAtK, 1e-15)
	require.Equal(t, "reported_unverified", out.Latency.Provenance)
	require.EqualValues(t, 123, *out.Latency.MinMS)
	require.EqualValues(t, 123, *out.Latency.MaxMS)
	require.Equal(t, 1, m.Citations.Resolved)
	require.Equal(t, 1, m.Citations.Supported)
	after, _ := json.Marshal(s)
	inputAfter, _ := json.Marshal(in)
	require.Equal(t, before, after)
	require.Equal(t, inputBefore, inputAfter)
	*out.Latency.MinMS = 0
	require.EqualValues(t, 123, *in.Cases[0].ReportedLatencyMS)
}
func TestNoObservationAndUnlabeledAreNotZeros(t *testing.T) {
	s, in := fixture()
	s.Cases[0].AnnotationState = "unlabeled"
	s.Cases[0].RelevantEvidenceIDs = []string{}
	out, e := Compute(s, in)
	require.NoError(t, e)
	require.Nil(t, out.Cases[0].PrecisionAtK)
	require.Nil(t, out.Macro.MRRAtK)
	require.Equal(t, "unlabeled", out.Cases[0].IneligibleReason)
	in.Cases[0] = types.CareerEvaluationCaseObservation{CaseID: s.Cases[0].ID, State: "not_observed", Reason: "output_unavailable"}
	out, e = Compute(s, in)
	require.NoError(t, e)
	require.Equal(t, "not_observed", out.Cases[0].IneligibleReason)
	require.Equal(t, 1, out.UnlabeledCases)
	require.Equal(t, 1, out.NotObservedCases)
	require.Nil(t, out.Latency.MeanMS)
	require.Nil(t, out.PooledCitations.SupportPrecision)
	s.Cases[0].AnnotationState = "human_confirmed"
	in.Cases[0].State = "observed"
	in.Cases[0].Reason = ""
	out, e = Compute(s, in)
	require.NoError(t, e)
	require.Equal(t, "no_relevant_gold", out.Cases[0].IneligibleReason)
	require.Equal(t, 1, out.ConfirmedEmptyCases)
}
func TestEmptyObservedAndFewerThanKHaveExplicitDenominators(t *testing.T) {
	s, in := fixture()
	in.Cases[0].RetrievedEvidenceIDs = []string{}
	out, e := Compute(s, in)
	require.NoError(t, e)
	require.EqualValues(t, 0, out.Cases[0].PrecisionAtK.Numerator)
	require.EqualValues(t, 3, out.Cases[0].PrecisionAtK.Denominator)
	require.EqualValues(t, 1, out.Cases[0].ReciprocalRankAtK.Denominator)
	in.Cases[0].RetrievedEvidenceIDs = []string{testID(1)}
	out, e = Compute(s, in)
	require.NoError(t, e)
	require.EqualValues(t, 3, out.Cases[0].PrecisionAtK.Denominator)
	require.Equal(t, 1, out.Cases[0].EvaluatedCount)
	in.K = 1
	in.Cases[0].RetrievedEvidenceIDs = []string{testID(2), testID(1)}
	out, e = Compute(s, in)
	require.NoError(t, e)
	require.Equal(t, 2, out.Cases[0].ReturnedCount)
	require.Zero(t, out.Cases[0].HitCount)
}
func TestMalformedObservationsFailClosed(t *testing.T) {
	tests := map[string]func(*types.CareerEvaluationDatasetSnapshot, *types.CareerEvaluationObservationContent){
		"duplicate_rank": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].RetrievedEvidenceIDs = []string{testID(1), testID(1)}
		},
		"foreign_result": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].RetrievedEvidenceIDs = []string{testID(999)}
		},
		"missing_case": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases = nil
		},
		"duplicate_case": func(s *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			other := s.Cases[0]
			other.ID = testID(301)
			s.Cases = append(s.Cases, other)
			in.Cases = append(in.Cases, in.Cases[0])
		},
		"revision": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.DatasetRevision = 2
		},
		"unobserved_data": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].State = "not_observed"
			in.Cases[0].Reason = "not_attempted"
		},
		"invented_reason": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0] = types.CareerEvaluationCaseObservation{CaseID: testID(300), State: "not_observed", Reason: "provider_success"}
		},
		"bad_utf8": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].Answer = "\xff"
		},
		"negative_latency": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			*in.Cases[0].ReportedLatencyMS = -1
		},
		"oversized_latency": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			*in.Cases[0].ReportedLatencyMS = types.CareerEvaluationMaxLatencyMS + 1
		},
		"utf16_span": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].Citations[0].AnswerEnd = 4
		},
		"duplicate_citation": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].Citations = append(in.Cases[0].Citations, in.Cases[0].Citations[0])
		},
		"unknown_support": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) {
			in.Cases[0].Citations[0].Support = "model_verified"
		},
		"k_zero": func(_ *types.CareerEvaluationDatasetSnapshot, in *types.CareerEvaluationObservationContent) { in.K = 0 },
	}
	for name, mutate := range tests {
		t.Run(name, func(t *testing.T) {
			s, in := fixture()
			mutate(s, &in)
			out, e := Compute(s, in)
			require.Error(t, e)
			require.Nil(t, out)
		})
	}
}
func TestCitationJudgmentCoverageIsSeparateAndPooled(t *testing.T) {
	s, in := fixture()
	in.Cases[0].Citations = []types.CareerEvaluationCitation{{AnswerStart: 0, AnswerEnd: 1, EvidenceID: testID(1), Support: "supported"}, {AnswerStart: 1, AnswerEnd: 2, EvidenceID: testID(2), Support: "unsupported"}, {AnswerStart: 2, AnswerEnd: 3, EvidenceID: testID(3), Support: "unreviewed"}}
	out, e := Compute(s, in)
	require.NoError(t, e)
	m := out.PooledCitations
	require.Equal(t, 3, m.Resolved)
	require.EqualValues(t, 1, m.SupportPrecision.Numerator)
	require.EqualValues(t, 2, m.SupportPrecision.Denominator)
	require.EqualValues(t, 2, m.JudgmentCoverage.Numerator)
	require.EqualValues(t, 3, m.JudgmentCoverage.Denominator)
}
func TestDuplicateEvidenceAcrossExtractionRunsIsNotNewUnit(t *testing.T) {
	s, _ := fixture()
	a := s.Evidence[0]
	a.DocumentKind = types.CareerResume
	a.Basis.DocumentKind = types.CareerResume
	a.Basis.SourceProvenance = "extracted_resume"
	parser := "synthetic-parser-v1"
	a.Basis.ParserVersion = &parser
	r1, r2 := testID(700), testID(701)
	a.ExtractionRunID = &r1
	a.Basis.ExtractionRunID = &r1
	b := a
	b.ID = testID(702)
	b.ExtractionRunID = &r2
	b.Basis.ExtractionRunID = &r2
	s.Evidence = []types.CareerEvaluationEvidence{a, b}
	s.Cases[0].RelevantEvidenceIDs = []string{a.ID}
	ka, e := EvidenceUnitKey(a)
	require.NoError(t, e)
	kb, e := EvidenceUnitKey(b)
	require.NoError(t, e)
	require.Equal(t, ka, kb)
	require.ErrorIs(t, ValidateSnapshot(s), types.ErrCareerEvaluationInvalid)
}
func TestSourceQuoteAndBasisBindingsFailClosed(t *testing.T) {
	for _, mutate := range []func(*types.CareerEvaluationDatasetSnapshot){
		func(s *types.CareerEvaluationDatasetSnapshot) { s.Evidence[0].Quote = "错" },
		func(s *types.CareerEvaluationDatasetSnapshot) { s.Evidence[0].Basis.DocumentID = testID(999) },
		func(s *types.CareerEvaluationDatasetSnapshot) { s.Evidence[0].Basis.TextSHA256 = "bad" },
		func(s *types.CareerEvaluationDatasetSnapshot) { s.Evidence[0].End = 2 },
		func(s *types.CareerEvaluationDatasetSnapshot) { s.Cases[0].AnnotationState = "unlabeled" },
		func(s *types.CareerEvaluationDatasetSnapshot) {
			s.Cases[0].RelevantEvidenceIDs = []string{testID(1), testID(1)}
		},
	} {
		s, _ := fixture()
		mutate(s)
		require.Error(t, ValidateSnapshot(s))
	}
	require.Error(t, ValidateSnapshot(nil))
}
func TestMacroUsesExactSafeRationalsNotPooledDenominators(t *testing.T) {
	s, in := fixture()
	s.Cases = nil
	in.Cases = nil
	s.Evidence = nil
	full := strings.Repeat("字", 50)
	for n := 0; n < 50; n++ {
		e := types.CareerEvaluationEvidence{CareerEvaluationEvidenceInput: types.CareerEvaluationEvidenceInput{ID: testID(n + 1), DocumentKind: types.CareerJob, DocumentID: testID(200), VersionID: testID(201), Start: n, End: n + 1}, Basis: types.CareerStructureBasis{DocumentID: testID(200), VersionID: testID(201), DocumentKind: types.CareerJob, SourceSHA256: hash(full), TextSHA256: hash(full), SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}, Quote: "字", QuoteSHA256: hash("字")}
		s.Evidence = append(s.Evidence, e)
	}
	expected := new(big.Rat)
	for n := 1; n <= 50; n++ {
		gold := []string{}
		for k := 1; k <= n; k++ {
			gold = append(gold, testID(k))
		}
		s.Cases = append(s.Cases, types.CareerEvaluationCase{ID: testID(1000 + n), Question: "人工", AnnotationState: "human_confirmed", RelevantEvidenceIDs: gold})
		in.Cases = append(in.Cases, types.CareerEvaluationCaseObservation{CaseID: testID(1000 + n), State: "observed", RetrievedEvidenceIDs: []string{testID(1)}})
		expected.Add(expected, new(big.Rat).SetFrac64(1, int64(n)))
	}
	out, e := Compute(s, in)
	require.NoError(t, e)
	expected.Quo(expected, big.NewRat(50, 1))
	v, _ := expected.Float64()
	require.Equal(t, v, *out.Macro.RecallAtK)
	require.Equal(t, 50, out.Macro.EligibleCases)
	require.NotEqual(t, 50.0/1275, *out.Macro.RecallAtK)
}
func TestReportFrozenOrderingAndDatasetEditsDoNotMutateOldResult(t *testing.T) {
	s, in := fixture()
	c := s.Cases[0]
	c.ID = testID(301)
	s.Cases = append(s.Cases, c)
	o := in.Cases[0]
	o.CaseID = c.ID
	in.Cases = append([]types.CareerEvaluationCaseObservation{o}, in.Cases...)
	out, e := Compute(s, in)
	require.NoError(t, e)
	require.Equal(t, s.Cases[0].ID, out.Cases[0].CaseID)
	before, _ := json.Marshal(out)
	s.Revision = 2
	s.Cases[0].RelevantEvidenceIDs = []string{testID(2)}
	in.DatasetRevision = 2
	_, e = Compute(s, in)
	require.NoError(t, e)
	after, _ := json.Marshal(out)
	require.Equal(t, before, after)
}
func TestBoundsAndManualDataset(t *testing.T) {
	s, in := fixture()
	s.Evidence = nil
	s.Cases[0].AnnotationState = "unlabeled"
	s.Cases[0].RelevantEvidenceIDs = []string{}
	in.Cases[0] = types.CareerEvaluationCaseObservation{CaseID: s.Cases[0].ID, State: "not_observed", Reason: "not_attempted"}
	out, e := Compute(s, in)
	require.NoError(t, e)
	require.Nil(t, out.Macro.PrecisionAtK)
	s.Title = strings.Repeat("中", types.CareerEvaluationMaxTitleRunes+1)
	require.Error(t, ValidateSnapshot(s))
	s, in = fixture()
	in.Cases[0].Answer = strings.Repeat("中", types.CareerEvaluationMaxAnswerRunes+1)
	_, e = Compute(s, in)
	require.Error(t, e)
}
