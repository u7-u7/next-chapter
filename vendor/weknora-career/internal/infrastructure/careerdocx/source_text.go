package careerdocx

import (
	"archive/zip"
	"bytes"
	"errors"
	"io"
	"strings"
	"time"
)

const SourceTextTitle = "完整提取文本（原顺序）"
const SourceTextNotice = "仅导出本次提取结果的全部文本，不代表原件、原布局或图片还原；未经事实验证，不是已批准优化稿。"

// SourceTextBodyTag identifies the only original-text content control. Title and
// notice are outside it. Decode its w:t / w:br / w:tab only; no implicit newline
// is added at the end of its sole paragraph or at the content-control boundary.
const SourceTextBodyTag = "career-source-text-v1"

var ErrSourceTextInvalid = errors.New("invalid extracted source text")
var ErrSourceTextLimit = errors.New("extracted source text exceeds export limit")

func sourceTextError(err error) error {
	if errors.Is(err, ErrLimit) {
		return ErrSourceTextLimit
	}
	// Fixed errors only: neither source text nor internal ZIP details leave here.
	return ErrSourceTextInvalid
}
func sourceTextXML(text string) ([]byte, error) {
	var b limitedBuffer
	if e := b.text(`<?xml version="1.0" encoding="UTF-8" standalone="yes"?><w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body>`); e != nil {
		return nil, e
	}
	if e := paragraph(&b, SourceTextTitle, "Title", true); e != nil {
		return nil, e
	}
	if e := paragraph(&b, SourceTextNotice, "Notice", true); e != nil {
		return nil, e
	}
	if e := b.text(`<w:sdt><w:sdtPr><w:tag w:val="` + SourceTextBodyTag + `"/></w:sdtPr><w:sdtContent>`); e != nil {
		return nil, e
	}
	if e := paragraph(&b, text, "Normal", false); e != nil {
		return nil, e
	}
	if e := b.text(`</w:sdtContent></w:sdt><w:sectPr><w:pgSz w:w="11906" w:h="16838"/><w:pgMar w:top="1134" w:right="1134" w:bottom="1134" w:left="1134"/></w:sectPr></w:body></w:document>`); e != nil {
		return nil, e
	}
	return b.Bytes(), nil
}

// RenderSourceText serializes literal original extraction text, NOT an approved
// ordering Document. It does not authorize sources, parse Markdown, restore an
// original file, or fetch links. Callers must reauthorize before and after render.
// It intentionally does not apply the approved mode's paragraph/block limits.
func RenderSourceText(text string) ([]byte, error) {
	if len(text) > MaxInputBytes {
		return nil, ErrSourceTextLimit
	}
	if strings.ContainsRune(text, '\r') {
		return nil, ErrLineEnding
	}
	if !validXMLText(text) {
		return nil, ErrSourceTextInvalid
	}
	body, e := sourceTextXML(text)
	if e != nil {
		return nil, sourceTextError(e)
	}
	parts := []struct {
		name string
		data []byte
	}{{"[Content_Types].xml", []byte(contentTypes)}, {"_rels/.rels", []byte(rootRels)}, {"word/document.xml", body}, {"word/_rels/document.xml.rels", []byte(docRels)}, {"word/styles.xml", []byte(styles)}}
	// Enforce total uncompressed XML too, even if ZIP compression changes later.
	total := 0
	for _, p := range parts {
		total += len(p.data)
		if total > MaxOutputBytes {
			return nil, ErrSourceTextLimit
		}
	}
	var out limitedBuffer
	z := zip.NewWriter(&out)
	for _, p := range parts {
		h := &zip.FileHeader{Name: p.name, Method: zip.Store}
		h.SetModTime(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC))
		h.SetMode(0600)
		w, e := z.CreateHeader(h)
		if e != nil {
			return nil, sourceTextError(e)
		}
		if _, e = io.Copy(w, bytes.NewReader(p.data)); e != nil {
			return nil, sourceTextError(e)
		}
	}
	if e = z.Close(); e != nil {
		return nil, sourceTextError(e)
	}
	return out.Bytes(), nil
}
