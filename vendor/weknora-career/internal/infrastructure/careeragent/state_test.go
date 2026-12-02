package careeragent

import (
	"encoding/json"
	"fmt"
	"strings"
	"testing"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"github.com/stretchr/testify/require"
)

func researchState() State {
	text := strings.Repeat("合", 100) + "😀é"
	digest := careerstructure.SHA256(text)
	return State{Question: "合成问题，不代表真实履历", Sources: []Source{{PolicyID: uuid.NewString(), Generation: 1, Runes: len([]rune(text)), Basis: types.CareerStructureBasis{DocumentID: uuid.NewString(), VersionID: uuid.NewString(), DocumentKind: "job", SourceSHA256: digest, TextSHA256: digest, SourceProvenance: "provided_job_text", SchemaVersion: types.CareerStructureSchemaVersion, RulesetVersion: types.CareerStructureRulesetVersion}}}, QueryIDs: []string{uuid.NewString()}, Observations: []Observation{}}
}
func researchHit(s State, start, end int) Hit {
	text := strings.Repeat("合", 100) + "😀é"
	quote := string([]rune(text)[start:end])
	source := s.Sources[0]
	return Hit{Source: 1, Citation: types.CareerNativeIndexHit{PolicyID: source.PolicyID, Generation: 1, Source: source.Basis, Evidence: types.CareerStructureEvidence{Start: start, End: end, Quote: quote, QuoteSHA256: careerstructure.SHA256(quote), Locators: []types.SourceLocator{}, Coverage: "unknown"}, Score: 1}}
}
func TestResearchActionsSelectOnlyFixedLocalTools(t *testing.T) {
	p, e := Prepare(researchState())
	require.NoError(t, e)
	require.Equal(t, 1, p.ModelInput().Step)
	require.Empty(t, p.ModelInput().Candidates)
	require.Len(t, p.ModelInput().Tools, 3)
	for _, raw := range []string{`{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"合成","limit":2}}`, `{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":100,"end":103}}`, `{"action":"tool","tool":"career_read_confirmed_query","arguments":{"query":1}}`} {
		a, e := p.Parse([]byte(raw))
		require.NoError(t, e)
		require.NotEmpty(t, a.Tool)
		require.Nil(t, a.Answer)
	}
	for _, raw := range []string{`{"action":"tool","tool":"shell_exec","arguments":{"command":"PRIVATE"}}`, `{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"PRIVATE","limit":"2"}}`, `{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"PRIVATE","limit":2,"owner":"bob"}}`, `{"action":"tool","tool":"career_read_private_range","arguments":{"source":2,"start":0,"end":2}}`, `{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":0,"end":104}}`, `{"action":"tool","tool":"career_read_confirmed_query","arguments":{"query":2}}`, `{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"PRIVATE","limit":2},"thought":"PRIVATE_REASONING"}`} {
		a, e := p.Parse([]byte(raw))
		require.Nil(t, a)
		require.ErrorIs(t, e, ErrOutput)
	}
}
func TestResearchObservationBindsActualReadAndSourceProvenance(t *testing.T) {
	s := researchState()
	p, e := Prepare(s)
	require.NoError(t, e)
	a, e := p.Parse([]byte(`{"action":"tool","tool":"career_read_private_range","arguments":{"source":1,"start":100,"end":103}}`))
	require.NoError(t, e)
	next, e := p.Advance(a, "success", []Hit{researchHit(s, 100, 103)})
	require.NoError(t, e)
	require.Equal(t, 2, next.ModelInput().Step)
	require.Equal(t, "😀é", next.ModelInput().Candidates[0].Text)
	require.Equal(t, []string{"c1"}, next.ModelInput().Observations[0].CandidateIDs)
	_, e = p.Advance(a, "success", []Hit{researchHit(s, 0, 3)})
	require.ErrorIs(t, e, ErrInput)
	_, e = p.Advance(a, "success", []Hit{})
	require.ErrorIs(t, e, ErrInput)
	h := researchHit(s, 100, 103)
	h.Citation.Source.VersionID = uuid.NewString()
	_, e = p.Advance(a, "success", []Hit{h})
	require.ErrorIs(t, e, ErrInput)
	_, e = p.Advance(a, "unavailable", []Hit{researchHit(s, 100, 103)})
	require.ErrorIs(t, e, ErrInput)
	failure, e := p.Advance(a, "unavailable", []Hit{})
	require.NoError(t, e)
	require.Empty(t, failure.ModelInput().Candidates)
}
func TestResearchManyCandidatesRemapOnlyCitedEvidenceWithoutRepair(t *testing.T) {
	s := researchState()
	first := Observation{Tool: SearchTool, Arguments: json.RawMessage(`{"query":"合成","limit":10}`), Outcome: "success", Hits: []Hit{}}
	for i := 0; i < 10; i++ {
		first.Hits = append(first.Hits, researchHit(s, i, i+1))
	}
	s.Observations = append(s.Observations, first, Observation{Tool: ReadTool, Arguments: json.RawMessage(`{"source":1,"start":10,"end":11}`), Outcome: "success", Hits: []Hit{researchHit(s, 10, 11)}})
	p, e := Prepare(s)
	require.NoError(t, e)
	require.Len(t, p.ModelInput().Candidates, 11)
	raw := `{"action":"final","answer":{"status":"answered","claims":[{"text":"资料存在这个字。","citations":[{"candidate_id":"c11","start":10,"end":11,"quote":"合"}]}]}}`
	a, e := p.Parse([]byte(raw))
	require.NoError(t, e)
	require.Equal(t, "c1", a.Answer.Claims[0].Citations[0].CandidateID)
	require.Len(t, a.Evidence, 1)
	require.Equal(t, 10, a.Evidence[0].Evidence.Start)
	require.Equal(t, raw, string(a.CopyRaw()))
	for _, bad := range []string{strings.Replace(raw, `"c11"`, `"c011"`, 1), strings.Replace(raw, `"c11"`, `"c12"`, 1), strings.Replace(raw, `"start":10`, `"start":null`, 1), strings.Replace(raw, `"start":10`, `"start":10.0`, 1), strings.Replace(raw, `"quote":"合"`, `"quote":"合","owner":"bob"`, 1), strings.Replace(raw, `"status":`, `"Status":`, 1), strings.Replace(raw, `"quote":"合"`, `"quote":"\ud800"`, 1), strings.Replace(raw, `"end":11`, `"end":12`, 1)} {
		a, e := p.Parse([]byte(bad))
		require.Nil(t, a)
		require.ErrorIs(t, e, ErrOutput)
	}
	claims := []any{}
	for start := 1; start <= 11; start += 2 {
		refs := []any{}
		for i := start; i <= min(start+1, 11); i++ {
			refs = append(refs, map[string]any{"candidate_id": fmt.Sprintf("c%d", i), "start": i - 1, "end": i, "quote": "合"})
		}
		claims = append(claims, map[string]any{"text": "合成", "citations": refs})
	}
	tooMany, _ := json.Marshal(map[string]any{"action": "final", "answer": map[string]any{"status": "answered", "claims": claims}})
	_, e = p.Parse(tooMany)
	require.ErrorIs(t, e, ErrOutput)
}
func TestResearchBoundedStepsAndExplicitNoEvidenceFinal(t *testing.T) {
	s := researchState()
	p, e := Prepare(s)
	require.NoError(t, e)
	refusal := []byte(`{"action":"final","answer":{"status":"insufficient_evidence","claims":[]}}`)
	a, e := p.Parse(refusal)
	require.NoError(t, e)
	require.Equal(t, "insufficient_evidence", a.Answer.Status)
	_, e = p.Parse([]byte(`{"action":"final","answer":{"status":"answered","claims":[{"text":"invented","citations":[]}]}}`))
	require.ErrorIs(t, e, ErrOutput)
	for i := 0; i < 7; i++ {
		s.Observations = append(s.Observations, Observation{Tool: SearchTool, Arguments: json.RawMessage(`{"query":"合成","limit":1}`), Outcome: "unavailable", Hits: []Hit{}})
	}
	p, e = Prepare(s)
	require.NoError(t, e)
	require.Equal(t, 8, p.ModelInput().Step)
	_, e = p.Parse([]byte(`{"action":"tool","tool":"career_search_private_sources","arguments":{"query":"合成","limit":1}}`))
	require.ErrorIs(t, e, ErrOutput)
	_, e = p.Parse(refusal)
	require.NoError(t, e)
	s.Observations = append(s.Observations, s.Observations[0])
	_, e = Prepare(s)
	require.ErrorIs(t, e, ErrInput)
}
func TestResearchSnapshotOwnsDataAndSeparatesModelFromPrivatePins(t *testing.T) {
	s := researchState()
	p, e := Prepare(s)
	require.NoError(t, e)
	digest, e := p.EvidenceDigest()
	require.NoError(t, e)
	sourceID := s.Sources[0].PolicyID
	s.Sources[0].Basis.VersionID = uuid.NewString()
	input := p.ModelInput()
	input.Sources[0].Kind = "changed"
	copy := p.State()
	copy.Sources[0].Runes = 1
	after, e := p.EvidenceDigest()
	require.NoError(t, e)
	require.Equal(t, digest, after)
	raw, e := json.Marshal(p.ModelInput())
	require.NoError(t, e)
	require.NotContains(t, string(raw), sourceID)
	require.NotContains(t, string(raw), p.State().QueryIDs[0])
	require.NotContains(t, fmt.Sprintf("%+v %#v", p, *p), s.Question)
	stored, e := json.Marshal(p.State())
	require.NoError(t, e)
	restored, e := ParseState(stored)
	require.NoError(t, e)
	again, e := restored.EvidenceDigest()
	require.NoError(t, e)
	require.Equal(t, digest, again)
	for _, zero := range []*Prepared{nil, {}} {
		_, e := zero.Parse([]byte(`{}`))
		require.ErrorIs(t, e, ErrOutput)
		_, e = zero.EvidenceDigest()
		require.ErrorIs(t, e, ErrInput)
	}
}

func TestResearchQueryIdentityChangesConsentEvenWithEqualModelPayload(t *testing.T) {
	state := researchState()
	a, e := Prepare(state)
	require.NoError(t, e)
	state.QueryIDs[0] = uuid.NewString()
	b, e := Prepare(state)
	require.NoError(t, e)
	require.Equal(t, a.ModelInput(), b.ModelInput())
	da, e := a.EvidenceDigest()
	require.NoError(t, e)
	db, e := b.EvidenceDigest()
	require.NoError(t, e)
	require.NotEqual(t, da, db)
}
