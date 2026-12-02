package careerdiagnosis

import (
	"encoding/json"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"reflect"
	"strings"
	"unicode/utf8"
)

type rawEvidence struct {
	Kind  string `json:"kind"`
	Start int    `json:"start"`
	End   int    `json:"end"`
	Quote string `json:"quote"`
}
type rawFinding struct {
	Category   string        `json:"category"`
	Message    string        `json:"message"`
	Suggestion string        `json:"suggestion"`
	Scope      string        `json:"scope"`
	Evidence   []rawEvidence `json:"evidence"`
}
type rawResult struct {
	Complete *bool                       `json:"complete"`
	Core     *types.CareerDiagnosisRange `json:"core"`
	ChildIDs []string                    `json:"child_ids"`
	Summary  string                      `json:"summary"`
	Findings []rawFinding                `json:"findings"`
}

func validText(s string, max int) bool {
	return utf8.ValidString(s) && strings.TrimSpace(s) != "" && !strings.ContainsRune(s, 0) && utf8.RuneCountInString(s) <= max
}
func category(s string) bool {
	return s == "structure" || s == "clarity" || s == "evidence" || s == "consistency"
}
func exactObject(raw []byte, keys ...string) bool {
	var object map[string]json.RawMessage
	if json.Unmarshal(raw, &object) != nil || len(object) != len(keys) {
		return false
	}
	for _, k := range keys {
		v, ok := object[k]
		if !ok || len(v) == 0 || (string(v) == "null" && k != "core") {
			return false
		}
	}
	return true
}
func shape(raw []byte) bool {
	if !exactObject(raw, "complete", "core", "child_ids", "summary", "findings") {
		return false
	}
	var m map[string]json.RawMessage
	_ = json.Unmarshal(raw, &m)
	if string(m["core"]) != "null" && !exactObject(m["core"], "start", "end") {
		return false
	}
	var findings []json.RawMessage
	if json.Unmarshal(m["findings"], &findings) != nil || findings == nil {
		return false
	}
	for _, f := range findings {
		if !exactObject(f, "category", "message", "suggestion", "scope", "evidence") {
			return false
		}
		var x map[string]json.RawMessage
		_ = json.Unmarshal(f, &x)
		var refs []json.RawMessage
		if json.Unmarshal(x["evidence"], &refs) != nil || refs == nil {
			return false
		}
		for _, r := range refs {
			if !exactObject(r, "kind", "start", "end", "quote") {
				return false
			}
		}
	}
	return true
}
func locate(s *types.CareerDiagnosisSource, kind string, start, end int) (types.CareerDiagnosisEvidence, error) {
	var out types.CareerDiagnosisEvidence
	if kind == "original" {
		o := s.Original
		refs, e := careerstructure.LocateEvidence(o.Basis, o.Text, o.Blocks, []types.CareerStructureEvidenceInput{{Start: start, End: end}})
		if e != nil || len(refs) != 1 {
			return out, types.ErrCareerDiagnosisInvalid
		}
		return types.CareerDiagnosisEvidence{CareerStructureEvidence: refs[0], Kind: kind}, nil
	}
	text, e := sourceText(s, kind)
	if e != nil || kind != "user_review" {
		return out, types.ErrCareerDiagnosisInvalid
	}
	runes := []rune(text)
	if start < 0 || end <= start || end > len(runes) || end-start > types.CareerStructureMaxValueRunes {
		return out, types.ErrCareerDiagnosisInvalid
	}
	quote := string(runes[start:end])
	return types.CareerDiagnosisEvidence{CareerStructureEvidence: types.CareerStructureEvidence{Start: start, End: end, Quote: quote, QuoteSHA256: Digest(quote), Coverage: "full", Locators: []types.SourceLocator{}}, Kind: kind, ReviewID: s.Review.ID, ReviewRevision: s.Review.Revision}, nil
}
func findingID(f types.CareerDiagnosisFinding, s *types.CareerDiagnosisSource) string {
	f.ID = ""
	review := ""
	if s.Review != nil {
		text, _ := CanonicalReview(s.Review)
		review = Digest(text)
	}
	raw, _ := json.Marshal(struct {
		Original, Review string
		Finding          types.CareerDiagnosisFinding
	}{s.Original.Basis.TextSHA256, review, f})
	return Digest(string(raw))
}
func validateStoredFinding(f types.CareerDiagnosisFinding, s *types.CareerDiagnosisSource) error {
	if !validHash(f.ID) || f.ID != findingID(f, s) || !canonicalID(f.CallID) || !category(f.Category) || !validText(f.Message, 1000) || !validText(f.Suggestion, 1000) || (f.Scope != "source" && f.Scope != "document") || f.SemanticSupport != "not_verified" || f.Evidence == nil || len(f.Evidence) > 5 || (f.Scope == "source" && len(f.Evidence) == 0) {
		return types.ErrCareerDiagnosisInvalid
	}
	for _, e := range f.Evidence {
		actual, x := locate(s, e.Kind, e.Start, e.End)
		if x != nil || !reflect.DeepEqual(actual, e) {
			return types.ErrCareerDiagnosisInvalid
		}
	}
	return nil
}

// Validate checks citation mechanics only. The exact source is reconstructed by
// the caller's owned repository; quotation existence is not semantic support.
func Validate(in *types.CareerDiagnosisInput, raw []byte, s *types.CareerDiagnosisSource) (*types.CareerDiagnosisResult, error) {
	if ValidateInput(in, s) != nil {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	var out rawResult
	if careerjson.Decode(raw, MaxResultBytes, &out) != nil || !shape(raw) || out.Complete == nil || out.ChildIDs == nil || !validText(out.Summary, 1000) || len(out.Findings) > MaxFindings {
		return nil, types.ErrCareerDiagnosisInvalid
	}
	if in.Kind == "leaf" {
		if !reflect.DeepEqual(out.Core, in.Core) || len(out.ChildIDs) != 0 {
			return nil, types.ErrCareerDiagnosisInvalid
		}
	} else {
		if out.Core != nil || len(out.ChildIDs) != len(in.Children) {
			return nil, types.ErrCareerDiagnosisInvalid
		}
		for i, c := range in.Children {
			if out.ChildIDs[i] != c.ID {
				return nil, types.ErrCareerDiagnosisInvalid
			}
		}
	}
	result := &types.CareerDiagnosisResult{Protocol: types.CareerDiagnosisProtocol, Complete: *out.Complete, Summary: out.Summary, Findings: []types.CareerDiagnosisFinding{}}
	allowed := map[string]bool{}
	for _, child := range in.Children {
		for _, finding := range child.Result.Findings {
			for _, e := range finding.Evidence {
				key, _ := json.Marshal([]any{e.Kind, e.Start, e.End, e.Quote})
				allowed[string(key)] = true
			}
		}
	}
	seen := map[string]bool{}
	for _, f := range out.Findings {
		if !category(f.Category) || !validText(f.Message, 1000) || !validText(f.Suggestion, 1000) || (f.Scope != "source" && f.Scope != "document") || len(f.Evidence) > 5 || (f.Scope == "source" && len(f.Evidence) == 0) {
			return nil, types.ErrCareerDiagnosisInvalid
		}
		finding := types.CareerDiagnosisFinding{CallID: in.CallID, Category: f.Category, Message: f.Message, Suggestion: f.Suggestion, Scope: f.Scope, Evidence: []types.CareerDiagnosisEvidence{}, SemanticSupport: "not_verified"}
		for _, e := range f.Evidence {
			if in.Kind == "leaf" && (e.Kind != in.Channel || e.Start < in.Core.Start || e.End > in.Core.End) {
				return nil, types.ErrCareerDiagnosisInvalid
			}
			if in.Kind == "summary" {
				key, _ := json.Marshal([]any{e.Kind, e.Start, e.End, e.Quote})
				if !allowed[string(key)] {
					return nil, types.ErrCareerDiagnosisInvalid
				}
			}
			actual, x := locate(s, e.Kind, e.Start, e.End)
			if x != nil || actual.Quote != e.Quote {
				return nil, types.ErrCareerDiagnosisInvalid
			}
			finding.Evidence = append(finding.Evidence, actual)
		}
		finding.ID = findingID(finding, s)
		if seen[finding.ID] {
			return nil, types.ErrCareerDiagnosisInvalid
		}
		seen[finding.ID] = true
		result.Findings = append(result.Findings, finding)
	}
	encoded, e := json.Marshal(result)
	if e != nil || len(encoded) > MaxResultBytes {
		return nil, types.ErrCareerDiagnosisLimit
	}
	return result, nil
}

// ValidateResult revalidates a canonical in-process result at the persistence
// boundary, including server-generated IDs, provenance, hashes and locators.
func ValidateResult(in *types.CareerDiagnosisInput, result *types.CareerDiagnosisResult, s *types.CareerDiagnosisSource) error {
	if in == nil || result == nil {
		return types.ErrCareerDiagnosisInvalid
	}
	ids := []string{}
	for _, c := range in.Children {
		ids = append(ids, c.ID)
	}
	complete := result.Complete
	wire := rawResult{Complete: &complete, Core: in.Core, ChildIDs: ids, Summary: result.Summary, Findings: []rawFinding{}}
	for _, f := range result.Findings {
		r := rawFinding{Category: f.Category, Message: f.Message, Suggestion: f.Suggestion, Scope: f.Scope, Evidence: []rawEvidence{}}
		for _, e := range f.Evidence {
			r.Evidence = append(r.Evidence, rawEvidence{Kind: e.Kind, Start: e.Start, End: e.End, Quote: e.Quote})
		}
		wire.Findings = append(wire.Findings, r)
	}
	raw, e := json.Marshal(wire)
	if e != nil {
		return types.ErrCareerDiagnosisInvalid
	}
	expected, e := Validate(in, raw, s)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(expected, result) {
		return types.ErrCareerDiagnosisInvalid
	}
	return nil
}
