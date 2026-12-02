package careerparser

import (
	"bufio"
	"bytes"
	"context"
	"errors"
	"fmt"
	"io/fs"
	"net/http"
	"os"
	"os/exec"
	"path/filepath"
	"strconv"
	"strings"
	"syscall"
	"testing"
	"time"
)

// This starts the deployable private Python service and drives it through the
// production Go HTTP client, not the test-only executable reader adapter.
func TestCareerPrivateRealHTTPService(t *testing.T) {
	testCareerPrivateRealHTTPService(t, privateProtocolVersion, false)
}

func TestCareerPrivateRealHTTPInjectedPartial(t *testing.T) {
	testCareerPrivateRealHTTPService(t, privateProtocolVersion, true)
}

func TestCareerPrivateRealHTTPServiceLocalOCR(t *testing.T) {
	testCareerPrivateRealHTTPService(t, LocalOCRVersion, false)
}

func testCareerPrivateRealHTTPService(t *testing.T, version string, injectPartial bool) {
	python := os.Getenv("CAREER_NATIVE_PYTHON")
	if python == "" {
		t.Skip("set CAREER_NATIVE_PYTHON with native dependencies")
	}
	root, e := filepath.Abs("../../..")
	if e != nil {
		t.Fatal(e)
	}
	privateTmp := t.TempDir()
	serviceScript := filepath.Join(root, "docreader/private_service.py")
	if injectPartial {
		serviceScript = filepath.Join(root, "internal/infrastructure/careerparser/testdata/private_partial_service.py")
	}
	cmd := exec.Command(python, serviceScript, "--port", "0")
	cmd.Env = append(os.Environ(), "CAREER_PRIVATE_DOCREADER_TOKEN="+syntheticServiceToken, "TMPDIR="+privateTmp,
		"CAREER_PRIVATE_DOCREADER_OCR="+strconv.FormatBool(version == LocalOCRVersion))
	var logs bytes.Buffer
	cmd.Stderr = &logs
	pipe, e := cmd.StdoutPipe()
	if e != nil {
		t.Fatal(e)
	}
	if e = cmd.Start(); e != nil {
		t.Fatal(e)
	}
	waited := make(chan error, 1)
	go func() { waited <- cmd.Wait() }()
	defer func() {
		_ = cmd.Process.Signal(syscall.SIGTERM)
		select {
		case <-waited:
		case <-time.After(5 * time.Second):
			_ = cmd.Process.Kill()
			<-waited
		}
		if strings.Contains(logs.String(), syntheticServiceToken) || strings.Contains(logs.String(), "SYNTHETIC CAREER QA ONLY") {
			t.Error("private service leaked secret/source to stderr")
		}
	}()
	ready := make(chan string, 1)
	go func() {
		s := bufio.NewScanner(pipe)
		if s.Scan() {
			ready <- s.Text()
		} else {
			ready <- ""
		}
	}()
	var line string
	select {
	case line = <-ready:
	case <-time.After(20 * time.Second):
		t.Fatal("private service failed startup deadline")
	}
	fields := strings.Fields(line)
	if len(fields) != 2 || fields[0] != "CAREER_PRIVATE_READY" {
		t.Fatalf("private service startup failed (no source diagnostics printed)")
	}
	port, e := strconv.Atoi(fields[1])
	if e != nil {
		t.Fatal("invalid service port")
	}
	address := fmt.Sprintf("http://127.0.0.1:%d", port)
	p, e := newPrivateHTTP(address, syntheticServiceToken, version)
	if e != nil {
		t.Fatal(e)
	}
	if e = p.Ready(); e != nil {
		t.Fatalf("real authenticated readiness failed: %v", e)
	}
	wrong, _ := newPrivateHTTP(address, syntheticServiceToken+"wrong", version)
	if !errors.Is(wrong.Ready(), ErrUnavailable) {
		t.Fatal("service accepted incorrect auth")
	}
	req, _ := http.NewRequest(http.MethodGet, address+"/health", nil)
	req.Header.Set("Authorization", "Bearer 非ASCII")
	resp, authErr := http.DefaultClient.Do(req)
	if authErr != nil {
		t.Fatal("non-ASCII auth caused connection failure")
	}
	resp.Body.Close()
	if resp.StatusCode != 401 {
		t.Fatal("non-ASCII auth was not denied")
	}
	fixtureScript := filepath.Join(root, "internal/infrastructure/careerparser/testdata/native_reader.py")
	if version == LocalOCRVersion {
		testLocalOCRResults(t, p, python, fixtureScript)
		return
	}
	for _, tc := range []struct {
		kind, fileType string
		want           error
	}{{"pdf", "pdf", nil}, {"docx", "docx", nil}, {"hyperlink", "docx", nil}, {"scanned", "pdf", ErrNeedsOCR}, {"mixed", "pdf", ErrNeedsOCR}, {"encrypted", "pdf", ErrInvalidFile}, {"malformed", "pdf", ErrInvalidFile}} {
		t.Run(tc.kind, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			data, e := exec.CommandContext(ctx, python, fixtureScript, "--fixture", tc.kind).Output()
			if e != nil {
				t.Fatal("fixture generation failed")
			}
			out, e := p.Parse(ctx, data, tc.fileType)
			if !errors.Is(e, tc.want) {
				t.Fatalf("real wire got %v want %v", e, tc.want)
			}
			if e == nil {
				if !strings.Contains(out.MarkdownContent, "SYNTHETIC CAREER QA ONLY") || len(out.SourceBlocks) == 0 {
					t.Fatal("real native evidence missing")
				}
				if injectPartial {
					for _, block := range out.SourceBlocks {
						if !block.Locator.Partial || block.Locator.Mapping != "" || block.Locator.Quote != "" {
							t.Fatal("injected native partial flag lost or untrusted attribution returned")
						}
					}
					t.Logf("actual HTTP + native parse with TEST-INJECTED partial %s: %d evidence blocks", tc.kind, len(out.SourceBlocks))
				} else {
					t.Logf("production HTTP -> native %s: %d evidence blocks", tc.kind, len(out.SourceBlocks))
				}
			}
			if e = filepath.WalkDir(privateTmp, func(path string, d fs.DirEntry, e error) error {
				if e != nil {
					return e
				}
				if !d.IsDir() || strings.HasPrefix(d.Name(), "request-") {
					return errors.New("private worker files survived request completion")
				}
				return nil
			}); e != nil {
				t.Fatal(e)
			}
		})
	}
	t.Run("active client cancellation cleans remote worker", func(t *testing.T) {
		data, e := exec.Command(python, fixtureScript, "--fixture", "pdf").Output()
		if e != nil {
			t.Fatal(e)
		}
		ctx, cancel := context.WithTimeout(context.Background(), 100*time.Millisecond)
		defer cancel()
		_, e = p.Parse(ctx, data, "pdf")
		if !errors.Is(e, context.DeadlineExceeded) {
			t.Fatalf("expected bounded cancellation, got %v", e)
		}
		clean := func() bool {
			return filepath.WalkDir(privateTmp, func(_ string, d fs.DirEntry, e error) error {
				if e != nil {
					return e
				}
				if !d.IsDir() || strings.HasPrefix(d.Name(), "request-") {
					return errors.New("worker files still present")
				}
				return nil
			}) == nil
		}
		deadline := time.Now().Add(3 * time.Second)
		for !clean() && time.Now().Before(deadline) {
			time.Sleep(10 * time.Millisecond)
		}
		if !clean() {
			t.Fatal("remote cancellation left worker files")
		}
		if e = p.Ready(); e != nil {
			t.Fatal("service unavailable after cancel")
		}
	})
	t.Run("cancel before dispatch fences future same ID", func(t *testing.T) {
		id := strings.Repeat("a", 32)
		req, _ := http.NewRequest(http.MethodDelete, address+"/parse/"+id, nil)
		req.Header.Set("Authorization", "Bearer "+syntheticServiceToken)
		resp, e := http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 200 {
			t.Fatal("cancel not acknowledged")
		}
		req, _ = http.NewRequest(http.MethodPost, address+"/parse/"+id, strings.NewReader("%PDF-1.4"))
		req.Header.Set("Authorization", "Bearer "+syntheticServiceToken)
		req.Header.Set("Content-Type", "application/octet-stream")
		req.Header.Set("X-Career-File-Type", "pdf")
		resp, e = http.DefaultClient.Do(req)
		if e != nil {
			t.Fatal(e)
		}
		resp.Body.Close()
		if resp.StatusCode != 409 {
			t.Fatal("cancelled ID resurrected")
		}
	})
}

func testLocalOCRResults(t *testing.T, p *Parser, python, fixtureScript string) {
	t.Helper()
	cases := []struct {
		fixture string
		ocrPage int
		want    error
	}{
		{"ocr_scan", 1, nil}, {"ocr_mixed", 2, nil},
		{"ocr_blank", 0, ErrOCRUnreadable}, {"ocr_oversize", 0, ErrResourceLimit},
		{"encrypted", 0, ErrInvalidFile}, {"malformed", 0, ErrInvalidFile},
	}
	for _, tc := range cases {
		t.Run(tc.fixture, func(t *testing.T) {
			ctx, cancel := context.WithTimeout(context.Background(), 30*time.Second)
			defer cancel()
			data, e := exec.CommandContext(ctx, python, fixtureScript, "--fixture", tc.fixture).Output()
			if e != nil {
				t.Fatalf("could not generate OCR fixture: %v", e)
			}
			out, e := p.Parse(ctx, data, "pdf")
			if !errors.Is(e, tc.want) {
				t.Fatalf("got %v, want %v", e, tc.want)
			}
			if tc.want != nil {
				if out != nil {
					t.Fatal("failed parse returned partial data")
				}
				return
			}
			if out.Metadata["coverage"] != "text_with_local_ocr" || out.Metadata["ocr_page_count"] != "1" {
				t.Fatal("OCR provenance missing")
			}
			runes := []rune(out.MarkdownContent)
			var seen bool
			for _, block := range out.SourceBlocks {
				if block.Locator.Page == tc.ocrPage {
					text := string(runes[block.Start:block.End])
					if !block.Locator.Partial || len(block.Locator.BBox) != 0 ||
						!strings.Contains(text, "项目经历本地学习练习") ||
						!strings.Contains(text, "Go and PostgreSQL practice") {
						t.Fatal("bilingual OCR or conservative page evidence missing")
					}
					seen = true
				}
			}
			if !seen || (tc.ocrPage == 2 && !strings.HasPrefix(out.MarkdownContent, "SYNTHETIC CAREER QA ONLY")) {
				t.Fatal("page order or native text lost")
			}
		})
	}
}
