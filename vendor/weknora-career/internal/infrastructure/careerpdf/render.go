// Package careerpdf renders authorized approved text as a new A4 layout. It
// accepts no URLs, HTML, source files, images or model output protocols.
package careerpdf

import (
	"bytes"
	_ "embed"
	"errors"
	"fmt"
	"strings"
	"sync"
	"time"
	"unicode"

	"codeberg.org/go-pdf/fpdf"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerdocx"
	"golang.org/x/image/font/sfnt"
)

const MaxPages = 100
const Notice = "新排版 PDF。仅包含已确认内容与批准顺序，不还原原文件版式，不代表完整简历或事实核验。"
const UnsupportedGlyphCode = "unsupported_pdf_character"

var ErrUnsupportedGlyph = errors.New(UnsupportedGlyphCode)

//go:embed fonts/CareerSansSC-Regular.ttf
var fontBytes []byte

var fontOnce sync.Once
var parsedFont *sfnt.Font
var fontError error

func validateGlyphs(d careerdocx.Document) error {
	fontOnce.Do(func() { parsedFont, fontError = sfnt.Parse(fontBytes) })
	if fontError != nil {
		return careerdocx.ErrInvalid
	}
	var buffer sfnt.Buffer
	for _, block := range d.Blocks {
		for _, paragraph := range block.Paragraphs {
			for _, r := range paragraph {
				if r == '\n' || r == '\t' {
					continue
				}
				// fpdf's embedded-font cmap is format 4 (BMP only), even if the
				// source font also has supplementary-plane glyphs.
				if r > 0xffff {
					return ErrUnsupportedGlyph
				}
				index, err := parsedFont.GlyphIndex(&buffer, r)
				// Never substitute an invisible/tofu glyph for an approved value.
				if err != nil || index == 0 {
					return ErrUnsupportedGlyph
				}
			}
		}
	}
	return nil
}

type boundedOutput struct{ bytes.Buffer }

func (b *boundedOutput) Write(p []byte) (int, error) {
	if len(p) > careerdocx.MaxOutputBytes-b.Len() {
		return 0, careerdocx.ErrLimit
	}
	return b.Buffer.Write(p)
}

func latinWordRune(r rune) bool {
	return unicode.In(r, unicode.Latin) || unicode.IsDigit(r) || strings.ContainsRune("_'’-", r)
}

// 只在真正切入拉丁词时回退到词首，避免混排中文整行退回遥远的英文前缀。
// 禁止自动行首闭标点和行尾开标点；全为标点的极端输入仍必须前进且不丢字符。
func paragraphLineEnd(runes []rune, start, end int) int {
	if end == len(runes) {
		return end
	}
	originalEnd := end
	for end > start {
		if latinWordRune(runes[end-1]) && latinWordRune(runes[end]) {
			wordStart := end - 1
			for wordStart > start && latinWordRune(runes[wordStart-1]) {
				wordStart--
			}
			if wordStart > start {
				end = wordStart
			}
		}
		if strings.ContainsRune("，。、；：？！）》〉】〕］｝”’,.;:!?%)]}", runes[end]) ||
			strings.ContainsRune("（《〈【〔［｛“‘([{", runes[end-1]) {
			end--
			continue
		}
		return end
	}
	return originalEnd
}

// MultiCell/SplitText in fpdf v0.12.0 consume the Chinese character at a wrap
// boundary as if it were a space. Lay out rune spans ourselves: every approved
// character belongs to exactly one output line, including boundary spaces.
func paragraphLines(p *fpdf.Fpdf, text string) []string {
	const cellWidth = 174.0 // A4 width minus the two 18 mm margins.
	var lines []string
	for _, explicitLine := range strings.Split(strings.ReplaceAll(text, "\t", "    "), "\n") {
		runes := []rune(explicitLine)
		if len(runes) == 0 {
			lines = append(lines, "")
			continue
		}
		for start := 0; start < len(runes) && p.Error() == nil; {
			end, width := start, 0.0
			for end < len(runes) {
				next := p.GetStringWidth(string(runes[end]))
				if width+next > cellWidth-2*p.GetCellMargin() {
					break
				}
				width += next
				end++
			}
			if end == start {
				p.SetError(careerdocx.ErrLimit)
				return nil
			}
			end = paragraphLineEnd(runes, start, end)
			lines = append(lines, string(runes[start:end]))
			start = end
		}
	}
	return lines
}

func allowPDFPageBreak(p *fpdf.Fpdf) bool {
	if p.PageNo() >= MaxPages {
		p.SetError(careerdocx.ErrLimit)
		return false
	}
	return true
}

func visibleParagraphLines(lines []string) int {
	count := 0
	for _, line := range lines {
		if strings.TrimSpace(line) != "" {
			count++
		}
	}
	return count
}

func paragraphFragmentLines(lines []string, available int, freshPage bool) int {
	if available <= 0 || available == 1 && len(lines) > 1 || available == 2 && len(lines) == 3 {
		return 0
	}
	count := min(available, len(lines))
	if len(lines)-count == 1 {
		count--
	}
	physicalCount, totalVisible := count, visibleParagraphLines(lines)
	if count == len(lines) || totalVisible < 2 {
		return count
	}
	before := visibleParagraphLines(lines[:count])
	for count > 0 && totalVisible-before < 2 {
		count--
		if strings.TrimSpace(lines[count]) != "" {
			before--
		}
	}
	if before >= 2 {
		return count
	}
	// 显式长空行不能删除，也不能反复换空页；满页仍无法满足时按物理行前进。
	if freshPage {
		return physicalCount
	}
	return 0
}

func writeParagraph(p *fpdf.Fpdf, text string, height float64) {
	lines := paragraphLines(p, text)
	_, pageHeight := p.GetPageSize()
	_, bottom := p.GetAutoPageBreak()
	_, top, _, _ := p.GetMargins()
	for len(lines) > 0 && p.Error() == nil {
		available := int((pageHeight - bottom - p.GetY()) / height)
		count := paragraphFragmentLines(lines, available, p.GetY() <= top)
		if count == 0 {
			if !allowPDFPageBreak(p) {
				return
			}
			p.AddPage()
			continue
		}
		for _, line := range lines[:count] {
			p.CellFormat(174, height, line, "", 1, "L", false, 0, "")
		}
		lines = lines[count:]
	}
}

// Render consumes the same plain-text AST as DOCX, never DOCX bytes. Text is
// laid out with an embedded font; unsupported glyphs or limits reject the file.
func Render(d careerdocx.Document) ([]byte, error) {
	if err := careerdocx.Validate(d); err != nil {
		return nil, err
	}
	title, notice, err := careerdocx.Header(d.Mode)
	if err != nil {
		return nil, err
	}
	if d.Mode == "" {
		notice = Notice
	} // Preserve the original PDF-specific legacy notice.
	if err := validateGlyphs(d); err != nil {
		return nil, err
	}
	p := fpdf.New("P", "mm", "A4", "")
	p.SetCatalogSort(true)
	p.SetMargins(18, 18, 18)
	p.SetAutoPageBreak(true, 20)
	p.SetCreationDate(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
	p.SetModificationDate(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
	p.SetTitle(title+" - 新排版 PDF", true)
	p.AddUTF8FontFromBytes("career", "", fontBytes)
	p.SetAcceptPageBreakFunc(func() bool { return allowPDFPageBreak(p) })
	p.SetFooterFunc(func() {
		p.SetY(-13)
		p.SetFont("career", "", 9)
		p.CellFormat(0, 6, fmt.Sprintf("第 %d 页", p.PageNo()), "", 0, "C", false, 0, "")
	})
	p.AddPage()
	p.SetFont("career", "", 18)
	writeParagraph(p, title, 9)
	p.SetFont("career", "", 9)
	writeParagraph(p, notice, 5)
	p.Ln(5)
	p.SetFont("career", "", 11)
	for i, block := range d.Blocks {
		for _, paragraph := range block.Paragraphs {
			writeParagraph(p, paragraph, 6)
			p.Ln(2)
			if err := p.Error(); err != nil {
				return nil, err
			}
		}
		if i+1 < len(d.Blocks) {
			p.Ln(3)
		}
	}
	var out boundedOutput
	if err := p.Output(&out); err != nil {
		return nil, err
	}
	if out.Len() == 0 {
		return nil, careerdocx.ErrInvalid
	}
	return out.Bytes(), nil
}
