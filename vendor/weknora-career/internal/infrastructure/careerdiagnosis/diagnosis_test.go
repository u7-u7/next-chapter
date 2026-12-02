package careerdiagnosis

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
	"strings"
	"testing"
	"unicode/utf8"
)

func testSource(text string) *types.CareerDiagnosisSource {
	run, parser := uuid.NewString(), "career-private-docreader/v2"
	basis := types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: types.CareerResume, SourceSHA256: Digest("synthetic-file"), TextSHA256: Digest(text), SourceProvenance: "extracted_resume", ExtractionRunID: &run, ParserVersion: &parser, SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}
	return &types.CareerDiagnosisSource{Original: &types.CareerStructureSource{Basis: basis, Text: text, Blocks: []types.SourceBlock{{Start: 0, End: utf8.RuneCountInString(text), Locator: types.SourceLocator{Type: types.SourceLocatorPDF, SourceHash: basis.SourceSHA256, Page: 2}}}}}
}
func testProfile() types.CareerDiagnosisProfile {
	return types.CareerDiagnosisProfile{ContextWindow: 131072, MaxInputBytes: 65536, CoreBytes: 4096, MaxOutputTokens: 2048}
}
func leaf(s *types.CareerDiagnosisSource, channel string, core types.CareerDiagnosisRange) *types.CareerDiagnosisInput {
	text, _ := sourceText(s, channel)
	in := &types.CareerDiagnosisInput{Protocol: types.CareerDiagnosisProtocol, CallID: uuid.NewString(), Kind: "leaf", Channel: channel, Basis: s.Original.Basis, Core: &core, Text: string([]rune(text)[core.Start:core.End]), Children: []types.CareerDiagnosisChild{}}
	if s.Review != nil {
		in.Review = &types.CareerResumeDiagnosisReviewPin{StructureID: s.Review.ID, Revision: s.Review.Revision}
	}
	return in
}
func TestWholeSourceCoverageAtMaximumAndBeyondClaims(t *testing.T) {
	for _, unit := range []string{"a", "😀é中\n", strings.Repeat("x", 3888) + "\n"} {
		t.Run(Digest(unit)[:8], func(t *testing.T) {
			var b strings.Builder
			for b.Len()+len(unit) <= MaxSourceBytes {
				b.WriteString(unit)
			}
			b.WriteString(strings.Repeat("z", MaxSourceBytes-b.Len()))
			s := testSource(b.String())
			p, e := Plan(s, testProfile())
			require.NoError(t, e)
			require.Equal(t, MaxSourceBytes, p.TextBytes)
			require.Greater(t, len(p.Cores), 200)
			require.LessOrEqual(t, len(p.Cores), 272)
			runes := []rune(s.Original.Text)
			var joined strings.Builder
			next := 0
			for _, c := range p.Cores {
				require.Equal(t, next, c.Start)
				require.Greater(t, c.End, c.Start)
				part := string(runes[c.Start:c.End])
				require.LessOrEqual(t, len(part), 4096)
				joined.WriteString(part)
				next = c.End
			}
			require.Equal(t, s.Original.Text, joined.String())
			require.Equal(t, len(runes), next)
			require.NoError(t, ValidatePlan(p, s, testProfile()))
			p.Cores[len(p.Cores)-1].End--
			require.Error(t, ValidatePlan(p, s, testProfile()))
		})
	}
}
func TestCanonicalReviewHasIndependentCompleteCoverage(t *testing.T) {
	s := testSource("原件😀 用户新自述不等于原件")
	s.Review = &types.CareerStructure{ID: uuid.NewString(), Revision: 2, Basis: s.Original.Basis, Claims: []types.CareerStructureClaim{}, Diagnostics: []types.CareerStructureDiagnostic{{Code: "manual_note", Message: "SYNTHETIC 最后一条状态"}}}
	for n := 0; n < 200; n++ {
		s.Review.Claims = append(s.Review.Claims, types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "project", Field: "description", Value: strings.Repeat("A", 3800), Status: "confirmed", Origin: "manual", EvidenceUse: "context", Evidence: []types.CareerStructureEvidence{}})
	}
	review, e := CanonicalReview(s.Review)
	require.NoError(t, e)
	require.Contains(t, review, "SYNTHETIC 最后一条状态")
	require.Contains(t, review, `"origin":"manual"`)
	require.Contains(t, review, `"status":"confirmed"`)
	p, e := Plan(s, testProfile())
	require.NoError(t, e)
	require.Equal(t, len(review), p.ReviewBytes)
	require.Equal(t, Digest(review), p.ReviewTextSHA256)
	require.Greater(t, len(p.ReviewCores), 150)
	var reconstructed strings.Builder
	runes := []rune(review)
	for _, c := range p.ReviewCores {
		reconstructed.WriteString(string(runes[c.Start:c.End]))
	}
	require.Equal(t, review, reconstructed.String())
	require.LessOrEqual(t, p.MaxCalls, types.CareerDiagnosisMaxCalls)
	s.Review.Revision = 0
	_, e = Plan(s, testProfile())
	require.Error(t, e)
}
func output(in *types.CareerDiagnosisInput, refs []rawEvidence) []byte {
	children := []string{}
	for _, c := range in.Children {
		children = append(children, c.ID)
	}
	findings := []rawFinding{}
	if refs != nil {
		findings = append(findings, rawFinding{Category: "clarity", Message: "本次材料表述待核对", Suggestion: "请自行确认职责范围", Scope: "source", Evidence: refs})
	}
	yes := true
	raw, _ := json.Marshal(rawResult{Complete: &yes, Core: in.Core, ChildIDs: children, Summary: "SYNTHETIC checked assigned scope, not verified facts", Findings: findings})
	return raw
}
func TestOriginalAndReviewEvidenceCannotBeConfused(t *testing.T) {
	s := testSource("SYNTHETIC😀职责")
	in := leaf(s, "original", types.CareerDiagnosisRange{Start: 0, End: utf8.RuneCountInString(s.Original.Text)})
	raw := output(in, []rawEvidence{{Kind: "original", Start: 9, End: 10, Quote: "😀"}})
	result, e := Validate(in, raw, s)
	require.NoError(t, e)
	require.Equal(t, 2, result.Findings[0].Evidence[0].Locators[0].Page)
	require.Equal(t, "not_verified", result.Findings[0].SemanticSupport)
	require.Error(t, validateStoredFinding(types.CareerDiagnosisFinding{ID: result.Findings[0].ID}, s))
	for _, bad := range []string{strings.Replace(string(raw), "😀", "invented", 1), strings.Replace(string(raw), `"original"`, `"user_review"`, 1), strings.Replace(string(raw), `"complete":true`, `"complete":true,"complete":true`, 1), strings.Replace(string(raw), `"findings":`, `"owner":"bob","findings":`, 1), strings.Replace(string(raw), `"suggestion":`, `"Suggestion":`, 1)} {
		_, e = Validate(in, []byte(bad), s)
		require.Error(t, e)
	}
	s.Review = &types.CareerStructure{ID: uuid.NewString(), Revision: 3, Basis: s.Original.Basis, Claims: []types.CareerStructureClaim{{ID: uuid.NewString(), Value: "我改写了职责", Status: "confirmed", Origin: "manual"}}, Diagnostics: []types.CareerStructureDiagnostic{}}
	text, e := CanonicalReview(s.Review)
	require.NoError(t, e)
	reviewIn := leaf(s, "user_review", types.CareerDiagnosisRange{Start: 0, End: utf8.RuneCountInString(text)})
	part := []rune(text)
	raw = output(reviewIn, []rawEvidence{{Kind: "user_review", Start: 0, End: 10, Quote: string(part[:10])}})
	reviewResult, e := Validate(reviewIn, raw, s)
	require.NoError(t, e)
	ev := reviewResult.Findings[0].Evidence[0]
	require.Empty(t, ev.Locators)
	require.Equal(t, s.Review.ID, ev.ReviewID)
	require.Equal(t, 3, ev.ReviewRevision)
	_, e = Validate(reviewIn, output(reviewIn, []rawEvidence{{Kind: "original", Start: 0, End: 9, Quote: "SYNTHETIC"}}), s)
	require.Error(t, e)
}
func TestSummaryMustIncludeAllChildrenAndOnlyTheirEvidence(t *testing.T) {
	s := testSource("alpha beta")
	a := leaf(s, "original", types.CareerDiagnosisRange{Start: 0, End: 5})
	ra, e := Validate(a, output(a, []rawEvidence{{Kind: "original", Start: 0, End: 5, Quote: "alpha"}}), s)
	require.NoError(t, e)
	b := leaf(s, "original", types.CareerDiagnosisRange{Start: 5, End: 10})
	rb, e := Validate(b, output(b, []rawEvidence{{Kind: "original", Start: 6, End: 10, Quote: "beta"}}), s)
	require.NoError(t, e)
	summary := &types.CareerDiagnosisInput{Protocol: types.CareerDiagnosisProtocol, CallID: uuid.NewString(), Kind: "summary", Channel: "aggregate", Basis: s.Original.Basis, Children: []types.CareerDiagnosisChild{{ID: a.CallID, Result: *ra}, {ID: b.CallID, Result: *rb}}}
	raw := output(summary, []rawEvidence{{Kind: "original", Start: 0, End: 5, Quote: "alpha"}})
	_, e = Validate(summary, raw, s)
	require.NoError(t, e)
	_, e = Validate(summary, []byte(strings.Replace(string(raw), `"`+b.CallID+`"`, `"`+uuid.NewString()+`"`, 1)), s)
	require.Error(t, e)
	_, e = Validate(summary, output(summary, []rawEvidence{{Kind: "original", Start: 0, End: 10, Quote: s.Original.Text}}), s)
	require.Error(t, e)
	summary.Children[1].Result.Complete = false
	require.Error(t, ValidateInput(summary, s))
}

func TestCanonicalPersistenceBoundaryRejectsForgedIdentityAndLocation(t *testing.T) {
	s := testSource("alpha")
	input := leaf(s, "original", types.CareerDiagnosisRange{Start: 0, End: 5})
	result, e := Validate(input, output(input, []rawEvidence{{Kind: "original", Start: 0, End: 5, Quote: "alpha"}}), s)
	require.NoError(t, e)
	require.NoError(t, ValidateResult(input, result, s))
	raw, _ := json.Marshal(result)
	for _, kind := range []string{"id", "semantic", "locator", "hash", "scope"} {
		var changed types.CareerDiagnosisResult
		require.NoError(t, json.Unmarshal(raw, &changed))
		switch kind {
		case "id":
			changed.Findings[0].ID = Digest("forged")
		case "semantic":
			changed.Findings[0].SemanticSupport = "verified"
		case "locator":
			changed.Findings[0].Evidence[0].Locators[0].Page = 99
		case "hash":
			changed.Findings[0].Evidence[0].QuoteSHA256 = Digest("wrong")
		case "scope":
			changed.Findings[0].Scope = "other"
		}
		require.Error(t, ValidateResult(input, &changed, s), kind)
	}
	s.Review = &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: s.Original.Basis, Claims: []types.CareerStructureClaim{{Value: string([]byte{0xff})}}}
	_, e = CanonicalReview(s.Review)
	require.Error(t, e, "invalid UTF8 cannot be silently normalized")
}

func TestMaximumOriginalAndNearMaximumValidReviewBothRemainCovered(t *testing.T) {
	s := testSource(strings.Repeat("x", MaxSourceBytes))
	s.Review = &types.CareerStructure{ID: uuid.NewString(), Revision: 1, Basis: s.Original.Basis, Claims: []types.CareerStructureClaim{}, Diagnostics: []types.CareerStructureDiagnostic{}}
	for n := 0; n < 200; n++ {
		s.Review.Claims = append(s.Review.Claims, types.CareerStructureClaim{ID: uuid.NewString(), GroupID: uuid.NewString(), Kind: "project", Field: "statement", Value: "A", Status: "confirmed", Origin: "manual", EvidenceUse: "none", Evidence: []types.CareerStructureEvidence{}})
	}
	text, e := CanonicalReview(s.Review)
	require.NoError(t, e)
	remaining := MaxSourceBytes - 4096 - len(text)
	for i := range s.Review.Claims {
		if remaining <= 0 {
			break
		}
		add := min(remaining+1, 12000)
		count := add / 3
		s.Review.Claims[i].Value = strings.Repeat("中", count)
		delta := 3*count - 1
		remaining -= delta
		if remaining > 0 && count < 4000 {
			extra := min(remaining, 4000-count)
			s.Review.Claims[i].Value += strings.Repeat("B", extra)
			remaining -= extra
		}
	}
	require.Zero(t, remaining)
	whole, e := json.Marshal(s.Review)
	require.NoError(t, e)
	require.LessOrEqual(t, len(whole), types.CareerStructureMaxSnapshotBytes)
	p, e := Plan(s, testProfile())
	require.NoError(t, e)
	require.Equal(t, MaxSourceBytes, p.TextBytes)
	require.Equal(t, MaxSourceBytes-4096, p.ReviewBytes)
	require.Greater(t, len(p.Cores)+len(p.ReviewCores), 500)
	require.LessOrEqual(t, len(p.Cores)+len(p.ReviewCores), types.CareerDiagnosisMaxLeaves)
	require.LessOrEqual(t, p.MaxCalls, types.CareerDiagnosisMaxCalls)
	require.NoError(t, ValidatePlan(p, s, testProfile()))
}
