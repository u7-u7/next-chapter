// Package careerdocx serializes an already-authorized, server-built ordering
// document. It does not authorize sources, verify facts, reconstruct incomplete
// resumes, access storage, or call models. Never bind Document directly from HTTP.
package careerdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"time"
	"unicode/utf8"
)

const (
	ModeRewrite       = "rewrite"
	RewriteTitle      = "用户批准文字稿"
	RewriteNotice     = "用户逐项审阅批准的文字稿，可能包含采用的文字建议；不代表独立事实验证、完整简历或原版式还原。"
	Title             = "已确认内容编排稿"
	Notice            = "仅包含用户已确认内容的编排，不代表完整简历、无损转换或事实验证。"
	MaxBlocks         = 200
	MaxParagraphs     = 200
	MaxParagraphRunes = 4000
	MaxInputBytes     = 1024 * 1024
	MaxOutputBytes    = 4 * 1024 * 1024
)

var ErrInvalid = errors.New("invalid approved ordering document")

const UnsupportedLineEndingsCode = "unsupported_line_endings"

var ErrLineEnding = errors.New(UnsupportedLineEndingsCode)
var ErrLimit = errors.New("approved ordering document exceeds export limit")

// Document contains only approved, ordered plain text. All authority/provenance
// stays outside the renderer. Blocks must be in the approved block_order; each
// paragraph is one complete approved value, without evidence or JD text. The
// caller alone selects rewrite mode after verifying its immutable approval.
type Document struct {
	Blocks []Block
	Mode   string `json:",omitempty"`
}
type Block struct{ Paragraphs []string }

// Header chooses fixed server-owned labels. Mode never grants permission or
// changes approved paragraphs; an empty mode preserves the legacy artifact.
func Header(mode string) (string, string, error) {
	switch mode {
	case "":
		return Title, Notice, nil
	case ModeRewrite:
		return RewriteTitle, RewriteNotice, nil
	default:
		return "", "", ErrInvalid
	}
}

func validXMLText(s string) bool {
	if !utf8.ValidString(s) {
		return false
	}
	for _, r := range s {
		if !(r == 9 || r == 10 || r == 13 || (r >= 0x20 && r <= 0xd7ff) || (r >= 0xe000 && r <= 0xfffd) || (r >= 0x10000 && r <= 0x10ffff)) {
			return false
		}
	}
	return true
}

// Validate checks the shared approved plain-text envelope before serialization.
func Validate(d Document) error {
	if _, _, e := Header(d.Mode); e != nil {
		return e
	}
	if len(d.Blocks) == 0 {
		return ErrInvalid
	}
	if len(d.Blocks) > MaxBlocks {
		return ErrLimit
	}
	count, total := 0, 0
	for _, b := range d.Blocks {
		if len(b.Paragraphs) == 0 {
			return ErrInvalid
		}
		for _, p := range b.Paragraphs {
			count++
			if count > MaxParagraphs || utf8.RuneCountInString(p) > MaxParagraphRunes {
				return ErrLimit
			}
			total += len(p)
			if total > MaxInputBytes {
				return ErrLimit
			}
			if strings.ContainsRune(p, '\r') {
				return ErrLineEnding
			}
			if p == "" || !validXMLText(p) {
				return ErrInvalid
			}
		}
	}
	return nil
}

type limitedBuffer struct{ bytes.Buffer }

func (b *limitedBuffer) Write(p []byte) (int, error) {
	if len(p) > MaxOutputBytes-b.Len() {
		return 0, ErrLimit
	}
	return b.Buffer.Write(p)
}
func (b *limitedBuffer) text(s string) error { _, e := b.Write([]byte(s)); return e }

// paragraph uses WordprocessingML break/tab elements instead of silently
// flattening whitespace. CR/CRLF input is rejected before rendering: converting
// it to LF silently would change input; two Word breaks would add a blank line.
func paragraph(w *limitedBuffer, text string, style string, keepNext bool) error {
	if e := w.text(`<w:p><w:pPr><w:pStyle w:val="` + style + `"/>`); e != nil {
		return e
	}
	if keepNext {
		if e := w.text(`<w:keepNext/>`); e != nil {
			return e
		}
	}
	if e := w.text(`</w:pPr><w:r>`); e != nil {
		return e
	}
	start := 0
	flush := func(end int) error {
		if start == end {
			return nil
		}
		if e := w.text(`<w:t xml:space="preserve">`); e != nil {
			return e
		}
		if e := xml.EscapeText(w, []byte(text[start:end])); e != nil {
			return e
		}
		return w.text(`</w:t>`)
	}
	for i, r := range text {
		var token string
		switch r {
		case '\t':
			token = `<w:tab/>`
		case '\n':
			token = `<w:br/>`
		default:
			continue
		}
		if e := flush(i); e != nil {
			return e
		}
		if e := w.text(token); e != nil {
			return e
		}
		start = i + 1
	}
	if e := flush(len(text)); e != nil {
		return e
	}
	return w.text(`</w:r></w:p>`)
}
func documentXML(d Document) ([]byte, error) {
	title, notice, e := Header(d.Mode)
	if e != nil {
		return nil, e
	}
	var b limitedBuffer
	if e := b.text(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`); e != nil {
		return nil, e
	}
	if e := paragraph(&b, title, "Title", true); e != nil {
		return nil, e
	}
	if e := paragraph(&b, notice, "Notice", true); e != nil {
		return nil, e
	}
	for _, block := range d.Blocks {
		for i, p := range block.Paragraphs {
			if e := paragraph(&b, p, "Normal", i < len(block.Paragraphs)-1); e != nil {
				return nil, e
			}
		}
	}
	if e := b.text(`<w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134"/></w:sectPr></w:body></w:document>`); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

const contentTypes = `<?xml version="1.0" encoding="UTF-8"?><Types xmlns="http://schemas.openxmlformats.org/package/2006/content-types"><Default Extension="rels" ContentType="application/vnd.openxmlformats-package.relationships+xml"/><Default Extension="xml" ContentType="application/xml"/><Override PartName="/word/document.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.document.main+xml"/><Override PartName="/word/styles.xml" ContentType="application/vnd.openxmlformats-officedocument.wordprocessingml.styles+xml"/></Types>`
const rootRels = `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/officeDocument" Target="word/document.xml"/></Relationships>`
const docRels = `<?xml version="1.0" encoding="UTF-8"?><Relationships xmlns="http://schemas.openxmlformats.org/package/2006/relationships"><Relationship Id="rId1" Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/styles" Target="styles.xml"/></Relationships>`
const styles = `<?xml version="1.0" encoding="UTF-8"?><w:styles xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:docDefaults><w:rPrDefault><w:rPr><w:rFonts w:ascii="Calibri" w:hAnsi="Calibri" w:eastAsia="SimSun"/><w:sz w:val="22"/><w:lang w:val="en-US" w:eastAsia="zh-CN"/></w:rPr></w:rPrDefault></w:docDefaults><w:style w:type="paragraph" w:default="1" w:styleId="Normal"><w:name w:val="Normal"/><w:pPr><w:spacing w:after="120"/></w:pPr></w:style><w:style w:type="paragraph" w:styleId="Title"><w:name w:val="Title"/><w:basedOn w:val="Normal"/><w:rPr><w:b/><w:sz w:val="32"/></w:rPr></w:style><w:style w:type="paragraph" w:styleId="Notice"><w:name w:val="Notice"/><w:basedOn w:val="Normal"/><w:rPr><w:sz w:val="20"/></w:rPr></w:style></w:styles>`

// Render emits a deterministic five-part DOCX with internal-only relationships,
// no macros, hyperlinks, embedded resources, author metadata or network access.
// Font names are hints; this is not proof of rendering on any Word installation.
func Render(d Document) ([]byte, error) {
	if e := Validate(d); e != nil {
		return nil, e
	}
	body, e := documentXML(d)
	if e != nil {
		return nil, e
	}
	parts := []struct {
		name string
		data []byte
	}{{"[Content_Types].xml", []byte(contentTypes)}, {"_rels/.rels", []byte(rootRels)}, {"word/document.xml", body}, {"word/_rels/document.xml.rels", []byte(docRels)}, {"word/styles.xml", []byte(styles)}}
	var out limitedBuffer
	z := zip.NewWriter(&out)
	for _, p := range parts {
		h := &zip.FileHeader{Name: p.name, Method: zip.Store}
		h.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		h.SetMode(0600)
		w, e := z.CreateHeader(h)
		if e != nil {
			return nil, e
		}
		if _, e = io.Copy(w, bytes.NewReader(p.data)); e != nil {
			return nil, e
		}
	}
	if e = z.Close(); e != nil {
		return nil, e
	}
	return out.Bytes(), nil
}
