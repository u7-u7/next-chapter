package careerdocx

import (
	"archive/zip"
	"bytes"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"github.com/stretchr/testify/require"
	"io"
	"strings"
	"testing"
)

func readParts(t *testing.T, b []byte) map[string][]byte {
	t.Helper()
	z, e := zip.NewReader(bytes.NewReader(b), int64(len(b)))
	require.NoError(t, e)
	require.Len(t, z.File, 5)
	out := map[string][]byte{}
	allowed := map[string]bool{"[Content_Types].xml": true, "_rels/.rels": true, "word/document.xml": true, "word/_rels/document.xml.rels": true, "word/styles.xml": true}
	for _, f := range z.File {
		require.True(t, allowed[f.Name], f.Name)
		require.NotContains(t, out, f.Name)
		require.Equal(t, uint16(zip.Store), f.Method)
		require.Equal(t, 1980, f.Modified.Year())
		r, e := f.Open()
		require.NoError(t, e)
		out[f.Name], e = io.ReadAll(r)
		require.NoError(t, e)
		require.NoError(t, r.Close())
		decoder := xml.NewDecoder(bytes.NewReader(out[f.Name]))
		for {
			_, e := decoder.Token()
			if e == io.EOF {
				break
			}
			require.NoError(t, e)
		}
	}
	return out
}
func paragraphs(t *testing.T, b []byte) []string {
	t.Helper()
	d := xml.NewDecoder(bytes.NewReader(b))
	out := []string{}
	var text strings.Builder
	insideText := false
	for {
		tok, e := d.Token()
		if e == io.EOF {
			break
		}
		require.NoError(t, e)
		switch v := tok.(type) {
		case xml.StartElement:
			switch v.Name.Local {
			case "p":
				text.Reset()
			case "t":
				insideText = true
			case "tab":
				text.WriteByte('\t')
			case "br":
				text.WriteByte('\n')
			case "cr":
				text.WriteByte('\r')
			}
		case xml.EndElement:
			if v.Name.Local == "t" {
				insideText = false
			}
			if v.Name.Local == "p" {
				out = append(out, text.String())
			}
		case xml.CharData:
			if insideText {
				text.Write(v)
			}
		}
	}
	return out
}
func TestRenderDOCXExactTextOrderAndDeterminism(t *testing.T) {
	d := Document{Blocks: []Block{{Paragraphs: []string{"合成公司 B — 工程师", " 研发 <Agent> & RAG\t原样保留\n第二行\n第三行 "}}, {Paragraphs: []string{"合成公司 A", `https://example.invalid/plain-text 不是自动链接 "quote" 😀`}}}}
	b, e := Render(d)
	require.NoError(t, e)
	second, e := Render(d)
	require.NoError(t, e)
	require.Equal(t, b, second)
	parts := readParts(t, b)
	require.Equal(t, []string{Title, Notice, d.Blocks[0].Paragraphs[0], d.Blocks[0].Paragraphs[1], d.Blocks[1].Paragraphs[0], d.Blocks[1].Paragraphs[1]}, paragraphs(t, parts["word/document.xml"]))
	require.Contains(t, string(parts["word/document.xml"]), `xml:space="preserve"`)
	require.Contains(t, string(parts["word/styles.xml"]), `w:eastAsia="SimSun"`)
	require.NotContains(t, string(parts["word/document.xml"]), "w:hyperlink")
	require.NotContains(t, string(parts["word/document.xml"]), "w:instrText")
	for name, body := range parts {
		require.NotContains(t, string(body), `TargetMode="External"`, name)
		require.NotContains(t, string(body), "vbaProject", name)
		require.NotContains(t, string(body), "altChunk", name)
		require.NotContains(t, string(body), "<w:object", name)
	}
	require.Equal(t, rootRels, string(parts["_rels/.rels"]))
	require.Equal(t, docRels, string(parts["word/_rels/document.xml.rels"]))
}
func TestRenderDOCXRejectsInvalidWithoutTruncation(t *testing.T) {
	for _, text := range []string{"", "bad\x00text", "bad\x01text", "bad\x0btext", "bad\ufffetext", "bad\ufffftext", string([]byte{0xff})} {
		b, e := Render(Document{Blocks: []Block{{Paragraphs: []string{text}}}})
		require.ErrorIs(t, e, ErrInvalid)
		require.Nil(t, b)
	}
	for _, d := range []Document{{}, {Blocks: []Block{{}}}} {
		b, e := Render(d)
		require.ErrorIs(t, e, ErrInvalid)
		require.Nil(t, b)
	}
	long := Document{Blocks: []Block{{Paragraphs: []string{strings.Repeat("a", MaxParagraphRunes+1)}}}}
	b, e := Render(long)
	require.ErrorIs(t, e, ErrLimit)
	require.Nil(t, b)
	tooMany := Document{Blocks: make([]Block, MaxBlocks+1)}
	b, e = Render(tooMany)
	require.ErrorIs(t, e, ErrLimit)
	require.Nil(t, b)
	total := Document{Blocks: []Block{{Paragraphs: make([]string, MaxParagraphs+1)}}}
	for i := range total.Blocks[0].Paragraphs {
		total.Blocks[0].Paragraphs[i] = "x"
	}
	b, e = Render(total)
	require.ErrorIs(t, e, ErrLimit)
	require.Nil(t, b)
	large := Document{Blocks: []Block{{Paragraphs: make([]string, MaxParagraphs)}}}
	for i := range large.Blocks[0].Paragraphs {
		large.Blocks[0].Paragraphs[i] = strings.Repeat("中", MaxParagraphRunes)
	}
	b, e = Render(large)
	require.ErrorIs(t, e, ErrLimit)
	require.Nil(t, b)
}
func TestRenderDOCXBoundsAndEscaping(t *testing.T) {
	// At both count and per-paragraph limits, text is preserved rather than clipped.
	d := Document{Blocks: []Block{{Paragraphs: make([]string, MaxParagraphs)}}}
	for i := range d.Blocks[0].Paragraphs {
		d.Blocks[0].Paragraphs[i] = strings.Repeat("&", MaxParagraphRunes)
	}
	b, e := Render(d)
	require.NoError(t, e)
	require.LessOrEqual(t, len(b), MaxOutputBytes)
	parts := readParts(t, b)
	out := paragraphs(t, parts["word/document.xml"])
	require.Len(t, out, MaxParagraphs+2)
	require.Equal(t, d.Blocks[0].Paragraphs, out[2:])
	var limited limitedBuffer
	_, e = limited.Write(make([]byte, MaxOutputBytes))
	require.NoError(t, e)
	_, e = limited.Write([]byte("x"))
	require.ErrorIs(t, e, ErrLimit)
	require.Equal(t, MaxOutputBytes, limited.Len())
}

func TestRenderDOCXRejectsUnverifiedCRWithoutNormalization(t *testing.T) {
	for _, value := range []string{"first\rsecond", "first\r\nsecond"} {
		data, err := Render(Document{Blocks: []Block{{Paragraphs: []string{value}}}})
		require.ErrorIs(t, err, ErrLineEnding)
		require.Nil(t, data)
	}
}

func TestRenderDOCXLegacyHeaderByteGolden(t *testing.T) {
	d := Document{Blocks: []Block{{Paragraphs: []string{"合成资料", " 既有中文 & <Agent>\t保留\n换行"}}}}
	body, e := Render(d)
	require.NoError(t, e)
	sum := sha256.Sum256(body)
	require.Equal(t, "8fc2b5d79ca93c0e6350a617a172e3777addb33847df53ef04632e9de7f87eea", hex.EncodeToString(sum[:]), "empty mode must keep the measured pre-change artifact bytes")
}

func TestRenderDOCXRewriteHeaderPreservesApprovedBody(t *testing.T) {
	d := Document{Blocks: []Block{{Paragraphs: []string{"用户批准的新措辞", "来源保留段落 <不解释为HTML>\t保留\n第二行"}}}}
	legacy, e := Render(d)
	require.NoError(t, e)
	old := readParts(t, legacy)
	d.Mode = ModeRewrite
	rewritten, e := Render(d)
	require.NoError(t, e)
	parts := readParts(t, rewritten)
	require.Equal(t, []string{RewriteTitle, RewriteNotice, d.Blocks[0].Paragraphs[0], d.Blocks[0].Paragraphs[1]}, paragraphs(t, parts["word/document.xml"]))
	withOldHeaders := strings.ReplaceAll(string(parts["word/document.xml"]), RewriteTitle, Title)
	withOldHeaders = strings.ReplaceAll(withOldHeaders, RewriteNotice, Notice)
	require.Equal(t, string(old["word/document.xml"]), withOldHeaders, "only the fixed labels change; body and XML layout remain intact")
	for name, body := range parts {
		if name != "word/document.xml" {
			require.Equal(t, old[name], body, name)
		}
	}
}
func TestRenderDOCXRejectsUnknownMode(t *testing.T) {
	for _, mode := range []string{"ordering", "Rewrite", "untrusted"} {
		d := Document{Mode: mode, Blocks: []Block{{Paragraphs: []string{"unchanged approved text"}}}}
		require.ErrorIs(t, Validate(d), ErrInvalid)
		body, e := Render(d)
		require.ErrorIs(t, e, ErrInvalid)
		require.Nil(t, body)
	}
}
