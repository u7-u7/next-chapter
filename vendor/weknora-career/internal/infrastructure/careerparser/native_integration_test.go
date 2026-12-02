package careerparser

import (
	"bytes"
	"context"
	"encoding/json"
	"errors"
	"os"
	"os/exec"
	"path/filepath"
	"strings"
	"testing"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
)

// This integration test calls the repository's real native Python parser on
// generated files, NOT a fake reader. It is opt-in because CI Go-only images do
// not install the native docreader Python dependencies. The subprocess is a
// test harness only: production remains explicitly unavailable by default.
func TestCareerParserRealNativeDocuments(t *testing.T) {
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("set CAREER_NATIVE_PYTHON to an interpreter with native docreader dependencies")
	}
	script, err := filepath.Abs("testdata/native_reader.py")
	if err != nil {
		t.Fatal(err)
	}
	native := readerFunc(func(ctx context.Context, req *types.ReadRequest) (*types.ReadResult, error) {
		cmd := exec.CommandContext(ctx, python, script, "--parse", req.FileType)
		cmd.Stdin = bytes.NewReader(req.FileContent)
		output, e := cmd.Output()
		if e != nil {
			return nil, e
		}
		var r types.ReadResult
		if e = json.Unmarshal(output, &r); e != nil {
			return nil, e
		}
		return &r, nil
	})
	for _, tc := range []struct {
		kind, fileType string
		want           error
	}{{"pdf", "pdf", nil}, {"docx", "docx", nil}, {"hyperlink", "docx", nil}, {"scanned", "pdf", ErrNeedsOCR}, {"mixed", "pdf", ErrNeedsOCR}, {"encrypted", "pdf", ErrParserFailure}, {"malformed", "pdf", ErrParserFailure}} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			data, e := exec.CommandContext(ctx, python, script, "--fixture", tc.kind).Output()
			if e != nil {
				t.Fatalf("synthetic fixture failed: %v", e)
			}
			out, e := New(native).Parse(ctx, data, tc.fileType)
			if !errors.Is(e, tc.want) {
				t.Fatalf("parse result err=%v want=%v", e, tc.want)
			}
			if e != nil {
				return
			}
			if !strings.Contains(out.MarkdownContent, "SYNTHETIC CAREER QA ONLY") || !strings.Contains(out.MarkdownContent, "Python") {
				t.Fatal("native parser omitted synthetic evidence")
			}
			if len(out.SourceBlocks) == 0 {
				t.Fatal("missing actual/aligned source evidence")
			}
			for _, b := range out.SourceBlocks {
				if b.Locator.Type != tc.fileType {
					t.Fatalf("wrong locator type %q", b.Locator.Type)
				}
				if tc.fileType == "docx" && b.Locator.Page != 0 {
					t.Fatal("fabricated DOCX page")
				}
				if tc.fileType == "pdf" && b.Locator.Page != 1 {
					t.Fatal("incorrect PDF page")
				}
			}
			t.Logf("native %s: %d source blocks, coverage=%s; no LLM/OCR/index invoked", tc.kind, len(out.SourceBlocks), out.Metadata["coverage"])
		})
	}
}
