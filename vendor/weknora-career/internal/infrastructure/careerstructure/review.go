package careerstructure

import (
	"encoding/json"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

// AllowedFields returns a copy of the frozen kind/field compatibility matrix.
func AllowedFields(kind string) []string {
	switch kind {
	case "education":
		return []string{"statement", "institution", "degree", "major", "description"}
	case "experience":
		return []string{"statement", "organization", "role", "description"}
	case "project":
		return []string{"statement", "name", "organization", "role", "description"}
	case "skill":
		return []string{"statement", "skill_name", "description"}
	case "jd_requirement":
		return []string{"statement", "requirement", "description"}
	case "unclassified":
		return []string{"statement", "description"}
	default:
		return nil
	}
}
func validField(kind, field string) bool {
	for _, f := range AllowedFields(kind) {
		if f == field {
			return true
		}
	}
	return false
}
func validValue(value string) bool {
	if !utf8.ValidString(value) || strings.TrimSpace(value) == "" {
		return false
	}
	for _, r := range value {
		if unicode.IsControl(r) && r != '\r' && r != '\n' && r != '\t' {
			return false
		}
	}
	return true
}

// Review validates exact-source anchors and recomputes provenance. A new/manual
// selection can be source_literal if it is exactly one source slice; this proves
// only source occurrence, never fact truth or automatic extraction. Authority,
// current membership, CAS and source deletion fences belong to the repository.
func Review(previous []types.CareerStructureClaim, inputs []types.CareerStructureClaimInput, basis types.CareerStructureBasis, text string, blocks []types.SourceBlock) (*Result, error) {
	s, err := prepare(basis, text, blocks)
	if err != nil {
		return nil, err
	}
	return review(s, previous, inputs, basis)
}

func review(s *source, previous []types.CareerStructureClaim, inputs []types.CareerStructureClaimInput, basis types.CareerStructureBasis) (*Result, error) {
	if len(inputs) > types.CareerStructureMaxClaims || len(previous) > types.CareerStructureMaxClaims {
		return nil, ErrLimit
	}
	old := make(map[string]types.CareerStructureClaim, len(previous))
	for _, c := range previous {
		if _, dup := old[c.ID]; dup {
			return nil, ErrInvalidBasis
		}
		old[c.ID] = c
	}
	seen := make(map[string]bool, len(inputs))
	groups := make(map[string]string)
	out := &Result{Claims: make([]types.CareerStructureClaim, 0, len(inputs)), Diagnostics: []types.CareerStructureDiagnostic{}}
	for _, in := range inputs {
		if !canonicalID(in.ID) || !canonicalID(in.GroupID) || seen[in.ID] || !validField(in.Kind, in.Field) || !validValue(in.Value) {
			return nil, ErrInvalidInput
		}
		if in.Status != "proposed" && in.Status != "confirmed" && in.Status != "rejected" {
			return nil, ErrInvalidInput
		}
		if basis.DocumentKind == "resume" && in.Kind == "jd_requirement" || basis.DocumentKind == "job" && in.Kind != "jd_requirement" && in.Kind != "unclassified" {
			return nil, ErrInvalidInput
		}
		if kind, ok := groups[in.GroupID]; ok && kind != in.Kind {
			return nil, ErrInvalidInput
		}
		groups[in.GroupID] = in.Kind
		seen[in.ID] = true
		if utf8.RuneCountInString(in.Value) > types.CareerStructureMaxValueRunes || len(in.Evidence) > types.CareerStructureMaxEvidence {
			return nil, ErrLimit
		}
		c := types.CareerStructureClaim{ID: in.ID, GroupID: in.GroupID, Kind: in.Kind, Field: in.Field, Value: in.Value, Status: in.Status, Origin: "manual", EvidenceUse: "none", Evidence: make([]types.CareerStructureEvidence, 0, len(in.Evidence))}
		ranges := make(map[types.CareerStructureEvidenceInput]bool, len(in.Evidence))
		for _, r := range in.Evidence {
			if ranges[r] {
				return nil, ErrInvalidInput
			}
			ranges[r] = true
			e, err := s.evidence(r)
			if err != nil {
				return nil, err
			}
			c.Evidence = append(c.Evidence, e)
		}
		if len(c.Evidence) > 0 {
			c.EvidenceUse = "context"
		}
		if len(c.Evidence) == 1 && c.Value == c.Evidence[0].Quote {
			c.Origin = "source_literal"
			c.EvidenceUse = "support"
		}
		if prior, ok := old[c.ID]; ok && sameAttribution(prior, c) && prior.RuleID != nil {
			rule := *prior.RuleID
			c.RuleID = &rule
		}
		out.Claims = append(out.Claims, c)
		// Bound each intermediate result too, rather than building an unbounded final snapshot.
		if err := bound(out); err != nil {
			return nil, err
		}
	}
	out.Diagnostics = diagnostics(out.Claims, basis.DocumentKind)
	if err := bound(out); err != nil {
		return nil, err
	}
	return out, nil
}
func sameAttribution(a, b types.CareerStructureClaim) bool {
	if a.Origin != "source_literal" || b.Origin != "source_literal" || a.ID != b.ID || a.GroupID != b.GroupID || a.Kind != b.Kind || a.Field != b.Field || a.Value != b.Value || len(a.Evidence) != len(b.Evidence) {
		return false
	}
	for i, e := range a.Evidence {
		if e.Start != b.Evidence[i].Start || e.End != b.Evidence[i].End {
			return false
		}
	}
	return true
}
func bound(r *Result) error {
	data, err := json.Marshal(r)
	if err != nil {
		return ErrInvalidInput
	}
	if len(data) > types.CareerStructureMaxSnapshotBytes {
		return ErrLimit
	}
	return nil
}

func diagnostics(claims []types.CareerStructureClaim, documentKind string) []types.CareerStructureDiagnostic {
	out := []types.CareerStructureDiagnostic{}
	recognized := false
	proposed := false
	unclassified := false
	manual := false
	for _, c := range claims {
		if c.Status == "rejected" {
			continue
		}
		recognized = recognized || c.Kind != "unclassified"
		proposed = proposed || c.Status == "proposed"
		unclassified = unclassified || c.Kind == "unclassified"
		manual = manual || c.Origin == "manual"
	}
	add := func(code, message string) {
		out = append(out, types.CareerStructureDiagnostic{Code: code, Message: message})
	}
	if !recognized {
		add("missing_recognized_section", "未发现已分类的条目；请查看原文并手动分类，这不代表源文件缺少相关经历。")
	}
	if proposed {
		add("proposed_claims", "仍有待审阅条目；确认只记录用户决定，不独立验证事实。")
	}
	if unclassified {
		add("unclassified_claims", "存在未分类原文，请人工判断类别，不会自动推断资历或岗位权重。")
	}
	if manual {
		add("manual_claims", "存在手工自述或改写；上下文引用不等于直接原文支持，请自行核实。")
	}
	return out
}
