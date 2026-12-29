package careerparser

import (
	"archive/zip"
	"bytes"
	"context"
	"encoding/xml"
	"errors"
	"io"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

type readerFunc func(context.Context, *types.ReadRequest) (*types.ReadResult, error)

func (f readerFunc) Read(c context.Context, r *types.ReadRequest) (*types.ReadResult, error) {
	return f(c, r)
}

func docx(t *testing.T, extra map[string]string) []byte {
	t.Helper()
	var b bytes.Buffer
	w := zip.NewWriter(&b)
	files := map[string]string{"[Content_Types].xml": "<Types/>", "_rels/.rels": "<Relationships/>", "word/document.xml": `<w:document xmlns:w="http://schemas.openxmlformats.org/wordprocessingml/2006/main"><w:body><w:p><w:r><w:t>SYNTHETIC QA</w:t></w:r></w:p></w:body></w:document>`}
	for k, v := range extra {
		files[k] = v
	}
	for n, s := range files {
		f, e := w.Create(n)
		if e != nil {
			t.Fatal(e)
		}
		if _, e = io.WriteString(f, s); e != nil {
			t.Fatal(e)
		}
	}
	if e := w.Close(); e != nil {
		t.Fatal(e)
	}
	return b.Bytes()
}

func TestCareerParserValidation(t *testing.T) {
	tests := []struct {
		name, kind string
		data       []byte
		want       error
	}{
		{"valid docx", "docx", docx(t, nil), nil},
		{"pdf magic only is not parse proof", "pdf", []byte("%PDF-1.4\n"), nil},
		{"empty", "pdf", nil, ErrInvalidFile},
		{"oversize", "pdf", make([]byte, MaxFileBytes+1), ErrResourceLimit},
		{"renamed invalid", "pdf", []byte("not pdf"), ErrInvalidFile},
		{"no legacy doc", "doc", []byte("anything"), ErrInvalidFile},
		{"strict kind", ".DOCX", docx(t, nil), ErrInvalidFile},
		{"bad zip", "docx", []byte("PK"), ErrInvalidFile},
		{"traversal", "docx", docx(t, map[string]string{"../private": "x"}), ErrInvalidFile},
		{"windows path", "docx", docx(t, map[string]string{`word\bad.xml`: "x"}), ErrInvalidFile},
		{"macro", "docx", docx(t, map[string]string{"word/vbaProject.bin": "x"}), ErrInvalidFile},
		{"embedded package", "docx", docx(t, map[string]string{"word/embeddings/file.bin": "x"}), ErrInvalidFile},
		{"dtd", "docx", docx(t, map[string]string{"word/document.xml": `<!DOCTYPE document [<!ENTITY boom "private">]><document/>`}), ErrInvalidFile},
		{"external image", "docx", docx(t, map[string]string{"word/_rels/document.xml.rels": `<Relationships><Relationship Type="image" TargetMode="External" Target="http://example.invalid/"/></Relationships>`}), ErrInvalidFile},
		{"text hyperlink allowed", "docx", docx(t, map[string]string{"word/_rels/document.xml.rels": `<Relationships><Relationship Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" TargetMode="External" Target="https://example.invalid/"/></Relationships>`}), nil},
		{"deep XML", "docx", docx(t, map[string]string{"word/document.xml": strings.Repeat("<x>", 129) + strings.Repeat("</x>", 129)}), ErrResourceLimit},
		{"zip bomb", "docx", docx(t, map[string]string{"word/document.xml": strings.Repeat("x", MaxZIPEntryBytes+1)}), ErrResourceLimit},
		{"unknown large font", "docx", docx(t, map[string]string{"word/fonts/font1.odttf": strings.Repeat("x", 10595876)}), ErrResourceLimit},
		{"wrong font part", "docx", docx(t, map[string]string{"word/fonts/font2.odttf": strings.Repeat("x", 10595876)}), ErrResourceLimit},
	}
	for _, tc := range tests {
		t.Run(tc.name, func(t *testing.T) {
			if e := Validate(tc.data, tc.kind); !errors.Is(e, tc.want) {
				t.Fatalf("got %v want %v", e, tc.want)
			}
		})
	}
}

func TestCareerParserUnavailableAndSafeRequest(t *testing.T) {
	pdf := []byte("%PDF-1.4\n")
	if _, e := New(nil).Parse(context.Background(), pdf, "pdf"); !errors.Is(e, ErrUnavailable) {
		t.Fatal(e)
	}
	r := readerFunc(func(ctx context.Context, req *types.ReadRequest) (*types.ReadResult, error) {
		if req.FileName != "source.pdf" || req.FileType != "pdf" || req.ParserEngine != "builtin" || req.URL != "" || req.Title != "" || len(req.ParserEngineOverrides) != 0 {
			t.Fatalf("unsafe request: %+v", req)
		}
		deadline, ok := ctx.Deadline()
		if !ok || time.Until(deadline) > ParseTimeout {
			t.Fatal("missing deadline")
		}
		req.FileContent[0] = 'X'
		return &types.ReadResult{MarkdownContent: "SYNTHETIC QA", ImageDirPath: "/private", ImageRefs: []types.ImageRef{{StorageKey: "private", ImageData: []byte("secret")}}, Metadata: map[string]string{"secret": "do not forward", "page_count": "1"}, SourceBlocks: []types.SourceBlock{{Start: 0, End: 12, Locator: types.SourceLocator{Type: "pdf", Page: 1}}}}, nil
	})
	out, e := New(r).Parse(context.Background(), pdf, "pdf")
	if e != nil {
		t.Fatal(e)
	}
	if pdf[0] != '%' || out.ImageDirPath != "" || len(out.ImageRefs) != 0 || out.Metadata["secret"] != "" || out.Metadata["images_omitted"] != "true" || len(out.SourceBlocks[0].Locator.SourceHash) != 64 {
		t.Fatalf("unsafe output: %+v", out)
	}
}

func TestCareerParserNativeErrorsAreSafe(t *testing.T) {
	cases := []struct {
		name      string
		result    *types.ReadResult
		err, want error
	}{
		{"reader error", nil, errors.New("password and private text"), ErrParserFailure},
		{"result error", &types.ReadResult{Error: "secret"}, nil, ErrParserFailure},
		{"nil", nil, nil, ErrParserFailure},
		{"empty", &types.ReadResult{}, nil, ErrEmptyDocument},
		{"audio", &types.ReadResult{IsAudio: true}, nil, ErrParserFailure},
		{"scanned", &types.ReadResult{MarkdownContent: "![page](private)", Metadata: map[string]string{"image_source_type": "scanned_pdf"}}, nil, ErrNeedsOCR},
		{"mixed", &types.ReadResult{MarkdownContent: "partial text", Metadata: map[string]string{"scanned_page_count": "1"}}, nil, ErrNeedsOCR},
		{"huge", &types.ReadResult{MarkdownContent: strings.Repeat("x", MaxTextBytes+1)}, nil, ErrResourceLimit},
		{"utf8", &types.ReadResult{MarkdownContent: string([]byte{255})}, nil, ErrParserFailure},
		{"bad offset", &types.ReadResult{MarkdownContent: "abc", SourceBlocks: []types.SourceBlock{{Start: 0, End: 10, Locator: types.SourceLocator{Type: "pdf", Page: 1}}}}, nil, ErrParserFailure},
		{"false page", &types.ReadResult{MarkdownContent: "abc", SourceBlocks: []types.SourceBlock{{Start: 0, End: 3, Locator: types.SourceLocator{Type: "pdf"}}}}, nil, ErrParserFailure},
		{"bad bbox", &types.ReadResult{MarkdownContent: "abc", SourceBlocks: []types.SourceBlock{{Start: 0, End: 3, Locator: types.SourceLocator{Type: "pdf", Page: 1, BBox: []float64{0, 0, 2, 1}}}}}, nil, ErrParserFailure},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			p := New(readerFunc(func(context.Context, *types.ReadRequest) (*types.ReadResult, error) { return tc.result, tc.err }))
			_, e := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
			if !errors.Is(e, tc.want) {
				t.Fatalf("got %v want %v", e, tc.want)
			}
		})
	}
}

func TestCareerParserCancellation(t *testing.T) {
	ctx, cancel := context.WithCancel(context.Background())
	cancel()
	calls := 0
	p := New(readerFunc(func(ctx context.Context, _ *types.ReadRequest) (*types.ReadResult, error) {
		calls++
		<-ctx.Done()
		return nil, ctx.Err()
	}))
	if _, e := p.Parse(ctx, []byte("%PDF-1.4"), "pdf"); !errors.Is(e, context.Canceled) || calls != 0 {
		t.Fatalf("err=%v calls=%d", e, calls)
	}
	ctx, cancel = context.WithTimeout(context.Background(), time.Millisecond)
	defer cancel()
	if _, e := p.Parse(ctx, []byte("%PDF-1.4"), "pdf"); !errors.Is(e, context.DeadlineExceeded) || calls != 1 {
		t.Fatalf("err=%v calls=%d", e, calls)
	}
}

func TestCareerParserDOCXEvidenceAlignment(t *testing.T) {
	p := New(readerFunc(func(context.Context, *types.ReadRequest) (*types.ReadResult, error) {
		return &types.ReadResult{MarkdownContent: "SYNTHETIC QA"}, nil
	}))
	out, e := p.Parse(context.Background(), docx(t, nil), "docx")
	if e != nil {
		t.Fatal(e)
	}
	if len(out.SourceBlocks) != 1 || out.SourceBlocks[0].Locator.Type != "docx" || out.SourceBlocks[0].Locator.Block != 1 || out.SourceBlocks[0].Locator.Page != 0 {
		t.Fatalf("unexpected evidence: %+v", out)
	}
}

func TestCareerParserRejectsCrossPlatformPathsAndOPCEscapes(t *testing.T) {
	for _, name := range []string{"C:/evil", "C:evil", "word/\x00evil", "word/\nevil", "word/%2e%2e/evil"} {
		t.Run(name, func(t *testing.T) {
			if e := Validate(docx(t, map[string]string{name: "x"}), "docx"); !errors.Is(e, ErrInvalidFile) {
				t.Fatalf("accepted path: %v", e)
			}
		})
	}
	for _, target := range []string{"", "http://example.invalid/a", "file:///tmp/private", "C:/private", "../../private", "%2e%2e/private", "/etc/private", `..\private`} {
		t.Run("relationship_"+target, func(t *testing.T) {
			var escaped bytes.Buffer
			if e := xml.EscapeText(&escaped, []byte(target)); e != nil {
				t.Fatal(e)
			}
			rel := `<Relationships><Relationship Type="image" Target="` + escaped.String() + `"/></Relationships>`
			if e := Validate(docx(t, map[string]string{"word/_rels/document.xml.rels": rel}), "docx"); !errors.Is(e, ErrInvalidFile) {
				t.Fatalf("accepted relationship: %v", e)
			}
		})
	}
	// A relationship inside word/ may refer back to a package-root part, never
	// above that root. Legitimate package-relative paths remain compatible.
	if e := Validate(docx(t, map[string]string{"word/_rels/document.xml.rels": `<Relationships><Relationship Type="image" Target="../media/image.png"/></Relationships>`, "media/image.png": "synthetic"}), "docx"); e != nil {
		t.Fatal(e)
	}
	for _, target := range []string{"javascript:alert(1)", "file:///tmp/private", "data:text/html,private"} {
		rel := `<Relationships><Relationship Type="http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" TargetMode="External" Target="` + target + `"/></Relationships>`
		if e := Validate(docx(t, map[string]string{"word/_rels/document.xml.rels": rel}), "docx"); !errors.Is(e, ErrInvalidFile) {
			t.Fatal("accepted unsafe hyperlink")
		}
	}
}

func TestCareerParserEvidenceIsRebuiltNotBlindlyTrusted(t *testing.T) {
	reader := func(r *types.ReadResult) *Parser {
		return New(readerFunc(func(context.Context, *types.ReadRequest) (*types.ReadResult, error) { return r, nil }))
	}
	for _, scanned := range []string{"secret", "-1", "", "10001"} {
		p := reader(&types.ReadResult{MarkdownContent: "abc", Metadata: map[string]string{"scanned_page_count": scanned}})
		if _, e := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf"); !errors.Is(e, ErrParserFailure) {
			t.Fatalf("accepted scanned count %q: %v", scanned, e)
		}
	}
	p := reader(&types.ReadResult{MarkdownContent: "abc", Metadata: map[string]string{"page_count": "1"}, SourceBlocks: []types.SourceBlock{{Start: 0, End: 3, Locator: types.SourceLocator{Type: "pdf", Page: 999}}}})
	if _, e := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf"); !errors.Is(e, ErrParserFailure) {
		t.Fatal("accepted out of range page")
	}
	p = reader(&types.ReadResult{MarkdownContent: "abc", SourceBlocks: []types.SourceBlock{{Start: 0, End: 3, Locator: types.SourceLocator{Type: "pdf", Page: 1, Block: 9, Quote: strings.Repeat("forged", 10000), Title: "secret", Mapping: "verified", SourceID: "fake", StartMs: 44}}}})
	out, e := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
	if e != nil {
		t.Fatal(e)
	}
	loc := out.SourceBlocks[0].Locator
	if loc.Quote != "" || loc.Title != "" || loc.SourceID != "" || loc.Mapping != "" || loc.Block != 0 || loc.StartMs != 0 {
		t.Fatalf("unsafe locator metadata retained: %+v", loc)
	}
	p = reader(&types.ReadResult{MarkdownContent: "SYNTHETIC QA", SourceBlocks: []types.SourceBlock{{Start: 0, End: 12, Locator: types.SourceLocator{Type: "docx", Block: 999, Page: 9}}}})
	out, e = p.Parse(context.Background(), docx(t, nil), "docx")
	if e != nil {
		t.Fatal(e)
	}
	if len(out.SourceBlocks) != 1 || out.SourceBlocks[0].Locator.Block != 1 || out.SourceBlocks[0].Locator.Page != 0 {
		t.Fatalf("DOCX locator not realigned: %+v", out.SourceBlocks)
	}
}

func TestCareerParserPreservesUntrustedTextAndOffsetsWithoutRendering(t *testing.T) {
	text := `<img src="https://example.invalid/private"><script>untrusted()</script> ![x](file:///private)`
	p := New(readerFunc(func(context.Context, *types.ReadRequest) (*types.ReadResult, error) {
		return &types.ReadResult{MarkdownContent: text, Metadata: map[string]string{"page_count": "1"}, SourceBlocks: []types.SourceBlock{{Start: 0, End: len(text), Locator: types.SourceLocator{Type: "pdf", Page: 1}}}}, nil
	}))
	out, e := p.Parse(context.Background(), []byte("%PDF-1.4"), "pdf")
	if e != nil {
		t.Fatal(e)
	}
	if out.MarkdownContent != text || out.SourceBlocks[0].Start != 0 || out.SourceBlocks[0].End != len(text) {
		t.Fatal("adapter transformed source without remapping evidence")
	}
	// No renderer, ImageResolver, URL client or filesystem read is used. This
	// assertion intentionally does NOT call the untrusted Markdown safe HTML.
}

func TestCareerParserPreservesConservativePartialOnly(t *testing.T) {
	for _, kind := range []string{"pdf", "docx"} {
		t.Run(kind, func(t *testing.T) {
			data := []byte("%PDF-1.4\n")
			if kind == "docx" {
				data = docx(t, nil)
			}
			p := New(readerFunc(func(context.Context, *types.ReadRequest) (*types.ReadResult, error) {
				return &types.ReadResult{MarkdownContent: "SYNTHETIC QA", SourceBlocks: []types.SourceBlock{{Start: 0, End: 12, Locator: types.SourceLocator{Type: kind, Page: 1, Block: 1, Partial: true, Mapping: "UNTRUSTED", Quote: "NOT THE QUOTE"}}}}, nil
			}))
			result, err := p.Parse(context.Background(), data, kind)
			if err != nil {
				t.Fatal(err)
			}
			if len(result.SourceBlocks) == 0 {
				t.Fatal("fixture missing source blocks")
			}
			for _, b := range result.SourceBlocks {
				if !b.Locator.Partial || b.Locator.Mapping != "" || b.Locator.Quote != "" {
					t.Fatal("conservative metadata boundary was lost")
				}
			}
		})
	}
}
