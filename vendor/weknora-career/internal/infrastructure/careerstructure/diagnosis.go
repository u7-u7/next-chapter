package careerstructure

import (
	"encoding/json"
	"fmt"
	"reflect"
	"regexp"
	"strings"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
)

type diagnosisRule struct {
	code, category, message string
	pattern                 *regexp.Regexp
}

var resumeTextRules = []diagnosisRule{
	{"placeholder_marker", "clarity", "发现字面占位标记；请确认它是待补内容，还是项目名称或引用，不自动认定材料有误。", regexp.MustCompile(`(?i)\b(?:TODO|TBD)\b|待补充|待填写|待完善`)},
	{"vague_responsibility", "clarity", "这处表述较笼统；可核对具体任务、自己的行动和已有结果，不应为了量化而补造数字或经历。", regexp.MustCompile(`负责相关工作|参与相关工作|协助完成工作|熟悉相关技术|具有较强的能力`)},
}
var resumeYearMarker = regexp.MustCompile(`\b(?:19|20)[0-9]{2}\b`)

type diagnosisBuilder struct {
	err      error
	source   *source
	report   *types.CareerResumeDiagnosis
	headings map[string]*types.CareerStructureEvidenceInput
	content  map[string]bool
}

// Diagnose scans all extracted text, including text outside a saved candidate
// set. It cannot recover OCR omissions or decide whether a qualification is true.
func Diagnose(basis types.CareerStructureBasis, text string, blocks []types.SourceBlock, saved *types.CareerStructure) (*types.CareerResumeDiagnosis, error) {
	if basis.DocumentKind != types.CareerResume || strings.TrimSpace(text) == "" {
		return nil, ErrInvalidBasis
	}
	s, e := prepare(basis, text, blocks)
	if e != nil {
		return nil, e
	}
	b := &diagnosisBuilder{source: s, headings: map[string]*types.CareerStructureEvidenceInput{}, content: map[string]bool{}, report: &types.CareerResumeDiagnosis{ProtocolVersion: types.CareerResumeDiagnosisProtocol, RulesetVersion: types.CareerResumeDiagnosisRuleset, Mode: "local_rules", Basis: basis, TextRunes: len(s.runes), ScannedRunes: len(s.runes), Sections: []types.CareerResumeDiagnosisSection{}, Findings: []types.CareerResumeDiagnosisFinding{}}}
	b.scanSections()
	if saved != nil {
		if e = b.reviewClaims(saved, basis); e != nil {
			return nil, e
		}
	}
	if e = b.sectionFindings(); e != nil {
		return nil, e
	}
	if !resumeYearMarker.MatchString(text) {
		b.add("year_marker_not_found", "structure", "全文未识别到常见的四位年份标记；如需表达经历时间，请核对。其他日期写法可能未被识别，识别到年份也不证明时间线正确。", nil, nil)
	}
	if b.err != nil {
		return nil, b.err
	}
	for _, rule := range resumeTextRules {
		if e = b.scanText(text, rule); e != nil {
			return nil, e
		}
	}
	b.report.Truncated = b.report.FindingCount > len(b.report.Findings)
	encoded, e := json.Marshal(b.report)
	if e != nil || len(encoded) > types.CareerStructureMaxSnapshotBytes {
		return nil, ErrLimit
	}
	return b.report, nil
}

func (b *diagnosisBuilder) scanSections() {
	section := ""
	for _, ln := range lines(b.source.runes) {
		start, end := trimRange(b.source.runes, ln.start, ln.end)
		if start == end {
			continue
		}
		raw := string(b.source.runes[start:end])
		if kind, ok := heading(raw, types.CareerResume); ok {
			section = kind
			if b.headings[kind] == nil {
				b.headings[kind] = &types.CareerStructureEvidenceInput{Start: start, End: end}
			}
			continue
		}
		if looksHeading(raw) {
			section = ""
			continue
		}
		if !strings.ContainsFunc(raw, func(r rune) bool { return unicode.IsLetter(r) || unicode.IsDigit(r) }) {
			continue
		}
		if valueStart, kind, _, ok := fieldLabel(b.source.runes, start, end, section, types.CareerResume); ok {
			if a, z := trimRange(b.source.runes, valueStart, end); a < z {
				b.content[kind] = true
			}
		} else if section != "" {
			b.content[section] = true
		}
	}
}

func (b *diagnosisBuilder) reviewClaims(saved *types.CareerStructure, basis types.CareerStructureBasis) error {
	if !canonicalID(saved.ID) || saved.Revision < 1 || !reflect.DeepEqual(saved.Basis, basis) {
		return ErrInvalidBasis
	}
	inputs := make([]types.CareerStructureClaimInput, 0, len(saved.Claims))
	for _, c := range saved.Claims {
		input := types.CareerStructureClaimInput{ID: c.ID, GroupID: c.GroupID, Kind: c.Kind, Field: c.Field, Value: c.Value, Status: c.Status, Evidence: []types.CareerStructureEvidenceInput{}}
		for _, e := range c.Evidence {
			input.Evidence = append(input.Evidence, types.CareerStructureEvidenceInput{Start: e.Start, End: e.End})
		}
		inputs = append(inputs, input)
	}
	checked, e := review(b.source, saved.Claims, inputs, basis)
	if e != nil {
		return e
	}
	b.report.Review = &types.CareerResumeDiagnosisReviewPin{StructureID: saved.ID, Revision: saved.Revision}
	for _, c := range checked.Claims {
		if b.err != nil {
			return b.err
		}
		switch c.Status {
		case "rejected":
			b.report.RejectedCount++
			continue
		case "proposed":
			b.report.ProposedCount++
		case "confirmed":
			b.report.ConfirmedCount++
		}
		b.content[c.Kind] = true
		id := c.ID
		if c.EvidenceUse != "support" {
			b.add("claim_needs_source_review", "evidence", "此审阅条目没有逐字原文支持；手工自述或上下文引用需自行核实，不自动判定为虚假。", &id, c.Evidence)
		} else {
			for _, e := range c.Evidence {
				if e.Coverage != "full" {
					b.add("source_location_incomplete", "evidence", "该条目的原文位置覆盖为局部或未知；请核对原件，不补造页码或坐标。", &id, c.Evidence)
					break
				}
			}
		}
	}
	if b.report.ProposedCount > 0 {
		b.add("claims_awaiting_review", "review", fmt.Sprintf("已选修订还有 %d 项待人工审阅；确认只记录你的决定，不验证事实。", b.report.ProposedCount), nil, nil)
	}
	return b.err
}

func (b *diagnosisBuilder) sectionFindings() error {
	for _, section := range []struct {
		kind, label string
		kinds       []string
	}{{"education", "教育信息", []string{"education"}}, {"experience_or_project", "经历或项目", []string{"experience", "project"}}, {"skill", "技能", []string{"skill"}}} {
		state := "not_identified"
		var anchor *types.CareerStructureEvidenceInput
		for _, k := range section.kinds {
			if b.headings[k] != nil {
				anchor = b.headings[k]
			}
			if b.content[k] {
				state = "identified"
			}
		}
		if state != "identified" && anchor != nil {
			state = "heading_only"
		}
		b.report.Sections = append(b.report.Sections, types.CareerResumeDiagnosisSection{Kind: section.kind, State: state})
		if state == "identified" {
			continue
		}
		message := "未识别到" + section.label + "分节或已选审阅分类；请回看原文。这不证明原件缺少相关内容，不要求编造经历。"
		if state == "heading_only" {
			message = "识别到" + section.label + "标题，但未识别内容；请核对提取结果、章节内容与分类。"
		}
		evidence := []types.CareerStructureEvidence{}
		if anchor != nil {
			e, err := b.source.evidence(*anchor)
			if err != nil {
				return err
			}
			evidence = append(evidence, e)
		}
		b.add("section_"+section.kind+"_"+state, "structure", message, nil, evidence)
		if b.err != nil {
			return b.err
		}
	}
	return nil
}

func (b *diagnosisBuilder) scanText(text string, rule diagnosisRule) error {
	byteOffset, runeOffset := 0, 0
	for byteOffset < len(text) {
		match := rule.pattern.FindStringIndex(text[byteOffset:])
		if match == nil {
			break
		}
		start := runeOffset + utf8.RuneCountInString(text[byteOffset:byteOffset+match[0]])
		end := start + utf8.RuneCountInString(text[byteOffset+match[0]:byteOffset+match[1]])
		evidence := []types.CareerStructureEvidence{}
		if len(b.report.Findings) < types.CareerResumeDiagnosisMaxFindings {
			e, err := b.source.evidence(types.CareerStructureEvidenceInput{Start: start, End: end})
			if err != nil {
				return err
			}
			evidence = append(evidence, e)
		}
		b.add(rule.code, rule.category, rule.message, nil, evidence)
		if b.err != nil {
			return b.err
		}
		byteOffset += match[1]
		runeOffset = end
	}
	return nil
}

func (b *diagnosisBuilder) add(code, category, message string, claimID *string, evidence []types.CareerStructureEvidence) {
	b.report.FindingCount++
	if len(b.report.Findings) >= types.CareerResumeDiagnosisMaxFindings {
		return
	}
	if evidence == nil {
		evidence = []types.CareerStructureEvidence{}
	}
	identity := b.report.Basis.TextSHA256 + "\x00" + code
	if claimID != nil {
		identity += "\x00" + *claimID
	}
	for _, e := range evidence {
		identity += fmt.Sprintf("\x00%d:%d", e.Start, e.End)
	}
	b.report.Findings = append(b.report.Findings, types.CareerResumeDiagnosisFinding{ID: SHA256(identity), Code: code, Category: category, Message: strings.TrimSpace(message), ClaimID: claimID, Evidence: evidence})
	// Check each retained result: many legitimate overlapping native locators
	// must not accumulate a huge report before the final response-size check.
	encoded, e := json.Marshal(b.report)
	if e != nil || len(encoded) > types.CareerStructureMaxSnapshotBytes {
		b.err = ErrLimit
	}
}
