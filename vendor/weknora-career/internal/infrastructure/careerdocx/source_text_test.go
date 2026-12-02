package careerdocx

import (
	"archive/zip"
	"bytes"
	"encoding/xml"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/stretchr/testify/require"
)

// Extract only the explicitly tagged body; document title/notice must not enter
// the returned original text. XML namespace-aware token parsing avoids regex or
// substring equality pretending to establish a complete original-text roundtrip.
func decodeSourceBody(t *testing.T, payload []byte) (string, map[string][]byte) {
	t.Helper()
	z, e := zip.NewReader(bytes.NewReader(payload), int64(len(payload)))
	require.NoError(t, e)
	parts := map[string][]byte{}
	for _, f := range z.File {
		require.NotContains(t, parts, f.Name)
		r, e := f.Open()
		require.NoError(t, e)
		b, e := io.ReadAll(r)
		require.NoError(t, e)
		require.NoError(t, r.Close())
		parts[f.Name] = b
	}
	require.Len(t, parts, 5)
	d := xml.NewDecoder(bytes.NewReader(parts["word/document.xml"]))
	var out strings.Builder
	const ns = "http://schemas.openxmlformats.org/wordprocessingml/2006/main"
	sdt, content, textNode, marked := false, false, false, false
	count := 0
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		require.NoError(t, e)
		switch v := tok.(type) {
		case xml.StartElement:
			if v.Name.Space != ns {
				continue
			}
			switch v.Name.Local {
			case "sdt":
				require.False(t, sdt)
				sdt = true
				marked = false
			case "tag":
				if sdt {
					for _, a := range v.Attr {
						if a.Name.Space == ns && a.Name.Local == "val" && a.Value == SourceTextBodyTag {
							marked = true
							count++
						}
					}
				}
			case "sdtContent":
				require.True(t, marked)
				content = true
			case "t":
				if content {
					textNode = true
					found := false
					for _, a := range v.Attr {
						if a.Name.Space == "http://www.w3.org/XML/1998/namespace" && a.Name.Local == "space" && a.Value == "preserve" {
							found = true
						}
					}
					require.True(t, found)
				}
			case "br":
				if content {
					out.WriteByte('\n')
				}
			case "tab":
				if content {
					out.WriteByte('\t')
				}
			}
		case xml.EndElement:
			if v.Name.Space == ns {
				switch v.Name.Local {
				case "sdt":
					sdt = false
				case "sdtContent":
					content = false
				case "t":
					textNode = false
				}
			}
		case xml.CharData:
			if content && textNode {
				out.Write([]byte(v))
			}
		}
	}
	require.Equal(t, 1, count)
	return out.String(), parts
}
func TestSourceTextExactUnicodeWhitespaceAndLiteralMarkdown(t *testing.T) {
	for name, text := range map[string]string{
		"empty": "", "unicode": " 中文😀e\u0301𠀀 \t尾 ", "blank_lines": "\n\n甲\n\n\n乙\n\n", "tabs": "\t\tA\t\n\t", "xml": "<&>\"' &amp; </w:sdtContent>", "markdown": "# 原文\n[链接](https://example.invalid/private?q=1)\n![图](file:///not-read)\n**不渲染**", "literal_notice": SourceTextNotice,
	} {
		t.Run(name, func(t *testing.T) {
			p, e := RenderSourceText(text)
			require.NoError(t, e)
			decoded, parts := decodeSourceBody(t, p)
			require.Equal(t, []byte(text), []byte(decoded))
			require.Contains(t, string(parts["word/document.xml"]), SourceTextTitle)
			require.Contains(t, string(parts["word/document.xml"]), SourceTextNotice)
		})
	}
}
func TestSourceTextDeterministicFixedSafePackage(t *testing.T) {
	p, e := RenderSourceText("[纯文本](https://example.invalid)")
	require.NoError(t, e)
	q, e := RenderSourceText("[纯文本](https://example.invalid)")
	require.NoError(t, e)
	require.Equal(t, p, q)
	_, parts := decodeSourceBody(t, p)
	for _, name := range []string{"[Content_Types].xml", "_rels/.rels", "word/document.xml", "word/_rels/document.xml.rels", "word/styles.xml"} {
		require.Contains(t, parts, name)
	}
	require.Equal(t, rootRels, string(parts["_rels/.rels"]))
	require.Equal(t, docRels, string(parts["word/_rels/document.xml.rels"]))
	require.Equal(t, contentTypes, string(parts["[Content_Types].xml"]))
	z, e := zip.NewReader(bytes.NewReader(p), int64(len(p)))
	require.NoError(t, e)
	var total uint64
	for _, f := range z.File {
		require.Equal(t, uint16(zip.Store), f.Method)
		require.True(t, f.Modified.Equal(time.Date(1980, 1, 1, 0, 0, 0, 0, time.UTC)))
		require.EqualValues(t, 0600, f.Mode().Perm())
		total += f.UncompressedSize64
	}
	require.LessOrEqual(t, total, uint64(MaxOutputBytes))
	require.LessOrEqual(t, len(p), MaxOutputBytes)
	// Relationship targets are constants, not source-generated external resources.
	require.NotContains(t, string(parts["word/document.xml"]), "<w:hyperlink")
}
func TestSourceTextRejectsCRInvalidUTF8AndXMLWithoutPartialZIP(t *testing.T) {
	for name, text := range map[string]string{"cr": "a\rb", "crlf": "a\r\nb", "nul": "a\x00b", "control": "a\x01b", "utf8": "a\xffb", "surrogate": "\xed\xa0\x80", "noncharacter": "\ufffe"} {
		t.Run(name, func(t *testing.T) {
			p, e := RenderSourceText(text)
			require.Error(t, e)
			require.Nil(t, p)
			if strings.ContainsRune(text, '\r') {
				require.ErrorIs(t, e, ErrLineEnding)
				require.Equal(t, UnsupportedLineEndingsCode, e.Error())
			} else {
				require.ErrorIs(t, e, ErrSourceTextInvalid)
			}
		})
	}
}
func TestSourceTextInputAndExpandedXMLBounds(t *testing.T) {
	text := strings.Repeat("x", MaxInputBytes)
	p, e := RenderSourceText(text)
	require.NoError(t, e)
	decoded, _ := decodeSourceBody(t, p)
	require.Equal(t, text, decoded)
	p, e = RenderSourceText(text + "x")
	require.ErrorIs(t, e, ErrSourceTextLimit)
	require.Nil(t, p)
	// Escaping and explicit LF/TAB markup can exceed the XML/output limit even
	// when original UTF8 bytes fit. Fail fully rather than truncate or normalize.
	for _, s := range []string{strings.Repeat("&", MaxInputBytes), strings.Repeat("\n", MaxInputBytes), strings.Repeat("\t", MaxInputBytes)} {
		p, e = RenderSourceText(s)
		require.ErrorIs(t, e, ErrSourceTextLimit)
		require.Nil(t, p)
	}
}
func TestSourceTextIsSeparateFromApprovedParagraphLimits(t *testing.T) {
	text := strings.Repeat("中", MaxParagraphRunes+1) + strings.Repeat("\n段", MaxParagraphs+1)
	p, e := RenderSourceText(text)
	require.NoError(t, e)
	decoded, _ := decodeSourceBody(t, p)
	require.Equal(t, text, decoded)
	_, e = Render(Document{Blocks: []Block{{Paragraphs: []string{text}}}})
	require.ErrorIs(t, e, ErrLimit)
	_, e = Render(Document{})
	require.ErrorIs(t, e, ErrInvalid)
}
