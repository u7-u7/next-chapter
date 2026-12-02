package careerstructure

import (
	"fmt"
	"strings"
	"unicode"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

type line struct{ start, end int }

// Generate produces literal candidates only. Whitespace/bullet/label boundaries
// are selected in the original rune array; original text itself is never
// normalized. Headings classify candidates, not the truth of their statements.
func Generate(basis types.CareerStructureBasis, text string, blocks []types.SourceBlock) (*Result, error) {
	s, err := prepare(basis, text, blocks)
	if err != nil {
		return nil, err
	}
	inputs := []types.CareerStructureClaimInput{}
	rules := []string{}
	section := ""
	group := ""
	groupKind := ""
	sourceLines := lines(s.runes)
	for i := 0; i < len(sourceLines); i++ {
		ln := sourceLines[i]
		start, end := trimRange(s.runes, ln.start, ln.end)
		if start == end {
			group = ""
			groupKind = ""
			continue
		}
		raw := string(s.runes[start:end])
		if kind, ok := heading(raw, basis.DocumentKind); ok {
			section = kind
			group = ""
			groupKind = ""
			continue
		}
		if looksHeading(raw) {
			section = ""
			group = ""
			groupKind = ""
		}
		start, bullet := afterBullet(s.runes, start, end)
		start, end = trimRange(s.runes, start, end)
		if start == end {
			continue
		}
		kind, field, rule := section, "statement", "section_literal"
		if kind == "" {
			kind = "unclassified"
			rule = "unclassified_line"
		}
		if kind == "jd_requirement" {
			field = "requirement"
		}
		if labelEnd, k, f, ok := fieldLabel(s.runes, start, end, kind, basis.DocumentKind); ok {
			start = labelEnd
			start, end = trimRange(s.runes, start, end)
			kind = k
			field = f
			rule = "explicit_field"
			if start == end {
				continue
			} // An empty label is not an invented qualification.
		}
		// Preserve physical-line continuations as one exact paragraph. In
		// particular "Java or\nPython" and "is not\nrequired" must not
		// become independently consumable, misleading requirements.
		if !looksHeading(raw) {
			for i+1 < len(sourceLines) {
				next := sourceLines[i+1]
				a, z := trimRange(s.runes, next.start, next.end)
				if a == z {
					break
				}
				nextText := string(s.runes[a:z])
				if _, ok := heading(nextText, basis.DocumentKind); ok || looksHeading(nextText) {
					break
				}
				if _, newBullet := afterBullet(s.runes, a, z); newBullet {
					break
				}
				if _, _, _, explicit := fieldLabel(s.runes, a, z, kind, basis.DocumentKind); explicit {
					break
				}
				end = z
				i++
				if end-start > types.CareerStructureMaxValueRunes {
					return nil, ErrLimit
				}
			}
		}
		if end-start > types.CareerStructureMaxValueRunes || len(inputs) >= types.CareerStructureMaxClaims {
			return nil, ErrLimit
		}
		if group == "" || bullet || kind != groupKind {
			group = stableID(basis, "group", kind, "", start, end)
			groupKind = kind
		}
		input := types.CareerStructureClaimInput{ID: stableID(basis, "claim", kind, field, start, end), GroupID: group, Kind: kind, Field: field, Value: string(s.runes[start:end]), Status: "proposed", Evidence: []types.CareerStructureEvidenceInput{{Start: start, End: end}}}
		inputs = append(inputs, input)
		rules = append(rules, rule)
	}
	result, err := review(s, nil, inputs, basis)
	if err != nil {
		return nil, err
	}
	for i := range result.Claims {
		rule := rules[i]
		result.Claims[i].RuleID = &rule
	}
	if err := bound(result); err != nil {
		return nil, err
	}
	return result, nil
}

func stableID(b types.CareerStructureBasis, purpose, kind, field string, start, end int) string {
	run := ""
	if b.ExtractionRunID != nil {
		run = *b.ExtractionRunID
	}
	key := fmt.Sprintf("%s|%s|%s|%s|%s|%s|%s|%s|%d|%d", b.DocumentID, b.VersionID, b.TextSHA256, run, b.RulesetVersion, purpose, kind, field, start, end)
	return uuid.NewSHA1(uuid.NameSpaceOID, []byte(key)).String()
}
func lines(r []rune) []line {
	out := []line{}
	start := 0
	for i, c := range r {
		if c == '\n' {
			out = append(out, line{start, i})
			start = i + 1
		}
	}
	if start < len(r) {
		out = append(out, line{start, len(r)})
	}
	return out
}
func trimRange(r []rune, start, end int) (int, int) {
	for start < end && unicode.IsSpace(r[start]) {
		start++
	}
	for end > start && unicode.IsSpace(r[end-1]) {
		end--
	}
	return start, end
}
func afterBullet(r []rune, start, end int) (int, bool) {
	if start >= end {
		return start, false
	}
	if strings.ContainsRune("-*+•·", r[start]) && start+1 < end && unicode.IsSpace(r[start+1]) {
		return start + 1, true
	}
	i := start
	for i < end && r[i] >= '0' && r[i] <= '9' {
		i++
	}
	if i > start && i < end && (r[i] == '.' || r[i] == ')' || r[i] == '、') && i+1 < end && unicode.IsSpace(r[i+1]) {
		return i + 1, true
	}
	return start, false
}
func heading(raw, documentKind string) (string, bool) {
	key := strings.TrimSpace(raw)
	key = strings.TrimLeft(key, "#")
	key = strings.TrimSpace(key)
	if strings.HasPrefix(key, "**") && strings.HasSuffix(key, "**") && len(key) > 4 {
		key = key[2 : len(key)-2]
	}
	key = strings.TrimSpace(strings.TrimSuffix(strings.TrimSuffix(strings.TrimSpace(key), ":"), "："))
	key = strings.ToLower(key)
	if documentKind == "job" {
		switch key {
		case "岗位要求", "任职要求", "职位要求", "任职资格", "岗位职责", "工作职责", "职责", "requirements", "job requirements", "qualifications", "preferred qualifications", "responsibilities", "job responsibilities":
			return "jd_requirement", true
		}
		return "", false
	}
	switch key {
	case "教育背景", "教育经历", "教育", "education", "education background", "educational background", "academic background":
		return "education", true
	case "工作经历", "工作经验", "实习经历", "实习经验", "职业经历", "work experience", "professional experience", "experience", "internship experience":
		return "experience", true
	case "项目经历", "项目经验", "个人项目", "项目", "projects", "project experience", "personal projects":
		return "project", true
	case "技能", "技能清单", "专业技能", "技术技能", "skills", "technical skills", "professional skills":
		return "skill", true
	}
	return "", false
}
func looksHeading(s string) bool {
	return strings.HasPrefix(s, "# ") || strings.HasPrefix(s, "##") || (strings.HasPrefix(s, "**") && strings.HasSuffix(s, "**")) || strings.HasSuffix(s, ":") || strings.HasSuffix(s, "：")
}

// Labels are exact explicit markers; no NLP inference, split of alternatives,
// year/proficiency estimation or required/preferred weighting is performed.
func fieldLabel(r []rune, start, end int, kind, documentKind string) (int, string, string, bool) {
	colon := -1
	for i := start; i < end && i-start < 48; i++ {
		if r[i] == ':' || r[i] == '：' {
			colon = i
			break
		}
	}
	if colon < 0 {
		return start, kind, "", false
	}
	key := strings.ToLower(strings.TrimSpace(string(r[start:colon])))
	if strings.HasPrefix(key, "**") && strings.HasSuffix(key, "**") {
		key = strings.TrimSpace(key[2 : len(key)-2])
	}
	field := ""
	inferred := kind
	if documentKind == "job" {
		switch key {
		case "要求", "岗位要求", "任职要求", "职位要求", "职责", "岗位职责", "requirement", "requirements", "responsibility", "responsibilities":
			inferred = "jd_requirement"
			field = "requirement"
		}
	} else {
		switch key {
		case "学校", "院校", "institution", "university":
			inferred = "education"
			field = "institution"
		case "学历", "学位", "degree":
			inferred = "education"
			field = "degree"
		case "专业", "major":
			inferred = "education"
			field = "major"
		case "公司", "组织", "organization", "company":
			if kind != "project" {
				inferred = "experience"
			}
			field = "organization"
		case "职位", "岗位", "role", "position":
			if kind != "project" {
				inferred = "experience"
			}
			field = "role"
		case "项目名称", "project name":
			inferred = "project"
			field = "name"
		case "技能名称", "技能", "skill", "skill name":
			inferred = "skill"
			field = "skill_name"
		case "描述", "description":
			if kind != "unclassified" {
				field = "description"
			}
		}
	}
	if field == "" || !validField(inferred, field) {
		return start, kind, "", false
	}
	return colon + 1, inferred, field, true
}
