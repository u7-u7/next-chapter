package careerstructure

import (
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/stretchr/testify/require"
)

func fileJobBasis(text string) types.CareerStructureBasis {
	b := basisFor(text, "resume")
	b.DocumentKind = "job"
	b.SourceProvenance = "extracted_job"
	return b
}
func TestFileJobPreservesNativePDFAndDOCXLocators(t *testing.T) {
	text := "任职要求\n- Go 或 Python😀"
	for _, loc := range []types.SourceLocator{{Type: types.SourceLocatorPDF, Page: 3, BBox: []float64{0.1, 0.2, 0.8, 0.9}}, {Type: types.SourceLocatorDocx, Block: 7}} {
		t.Run(loc.Type, func(t *testing.T) {
			b := fileJobBasis(text)
			require.NotEqual(t, b.SourceSHA256, b.TextSHA256)
			blocks := []types.SourceBlock{{Start: 0, End: len([]rune(text)), Locator: loc}}
			r, e := Generate(b, text, blocks)
			require.NoError(t, e)
			require.NotEmpty(t, r.Claims)
			for _, c := range r.Claims {
				require.Contains(t, []string{"jd_requirement", "unclassified"}, c.Kind)
				require.Equal(t, "proposed", c.Status)
				for _, ev := range c.Evidence {
					require.Equal(t, string([]rune(text)[ev.Start:ev.End]), ev.Quote)
					require.Equal(t, "full", ev.Coverage)
					require.Len(t, ev.Locators, 1)
					require.Equal(t, loc.Type, ev.Locators[0].Type)
					require.Equal(t, loc.Page, ev.Locators[0].Page)
					require.Equal(t, loc.Block, ev.Locators[0].Block)
					require.Equal(t, loc.BBox, ev.Locators[0].BBox)
				}
			}
			require.Equal(t, loc, blocks[0].Locator)
		})
	}
}
func TestFileJobLegacyParserAndMissingBlocksNeverInventCoverage(t *testing.T) {
	text := "Go开发"
	b := fileJobBasis(text)
	legacy := "career-private-docreader/v1"
	b.ParserVersion = &legacy
	s, e := prepare(b, text, []types.SourceBlock{{Start: 0, End: len([]rune(text)), Locator: types.SourceLocator{Type: types.SourceLocatorPDF, Page: 1}}})
	require.NoError(t, e)
	ev, e := s.evidence(types.CareerStructureEvidenceInput{Start: 0, End: len([]rune(text))})
	require.NoError(t, e)
	require.Equal(t, "partial", ev.Coverage)
	s, e = prepare(fileJobBasis(text), text, nil)
	require.NoError(t, e)
	ev, e = s.evidence(types.CareerStructureEvidenceInput{Start: 0, End: len([]rune(text))})
	require.NoError(t, e)
	require.Equal(t, "unknown", ev.Coverage)
	require.Empty(t, ev.Locators)
}
func TestFileJobWrongKindRunAndProvenanceFailClosed(t *testing.T) {
	text := "合成JD"
	for name, change := range map[string]func(*types.CareerStructureBasis){
		"wrong_kind":                 func(b *types.CareerStructureBasis) { b.DocumentKind = "resume" },
		"resume_provenance":          func(b *types.CareerStructureBasis) { b.SourceProvenance = "extracted_resume" },
		"manual_provenance_with_run": func(b *types.CareerStructureBasis) { b.SourceProvenance = "provided_job_text" },
		"no_run":                     func(b *types.CareerStructureBasis) { b.ExtractionRunID = nil },
		"nil_uuid": func(b *types.CareerStructureBasis) {
			s := "00000000-0000-0000-0000-000000000000"
			b.ExtractionRunID = &s
		},
		"no_parser":       func(b *types.CareerStructureBasis) { b.ParserVersion = nil },
		"wrong_text_hash": func(b *types.CareerStructureBasis) { b.TextSHA256 = strings.Repeat("0", 64) },
	} {
		t.Run(name, func(t *testing.T) {
			b := fileJobBasis(text)
			change(&b)
			_, e := Generate(b, text, nil)
			require.ErrorIs(t, e, ErrInvalidBasis)
		})
	}
	b := fileJobBasis(text)
	_, e := prepare(b, text, []types.SourceBlock{{Start: 0, End: len([]rune(text)), Locator: types.SourceLocator{Type: types.SourceLocatorText, Start: 0, End: len([]rune(text))}}})
	require.ErrorIs(t, e, ErrInvalidBasis)
}
func TestManualJobStillUsesOriginalTextLocationsAndRuleset(t *testing.T) {
	text := "任职要求\n- Go"
	b := basisFor(text, "job")
	before, e := Generate(b, text, nil)
	require.NoError(t, e)
	// Caller-supplied file locators cannot convert a manual job into file evidence.
	after, e := Generate(b, text, []types.SourceBlock{{Start: 0, End: len([]rune(text)), Locator: types.SourceLocator{Type: types.SourceLocatorPDF, Page: 42}}})
	require.NoError(t, e)
	require.Equal(t, before, after)
	for _, c := range after.Claims {
		for _, ev := range c.Evidence {
			for _, l := range ev.Locators {
				require.Equal(t, types.SourceLocatorText, l.Type)
			}
		}
	}
	require.Equal(t, types.CareerStructureRulesetVersion, b.RulesetVersion)
}
