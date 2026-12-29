// Package careerparser is a fail-closed adapter around the native DocReader.
// It never creates a knowledge base, stores files, fetches URLs, embeds content,
// or invokes a model. The caller owns tenant/subject authorization and immutable
// storage. A nil reader is the safe production default until a private, trusted
// DocReader deployment's logs, temporary files and transport are verified.
package careerparser

import (
	"archive/zip"
	"bytes"
	"context"
	"crypto/sha256"
	"encoding/hex"
	"encoding/xml"
	"errors"
	"io"
	"math"
	"net/url"
	"path"
	"strconv"
	"strings"
	"time"
	"unicode"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/sourceloc"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
)

const (
	MaxFileBytes        = 10 << 20
	MaxTextBytes        = 1 << 20
	MaxZIPEntries       = 1024
	MaxZIPEntryBytes    = 8 << 20
	MaxZIPExpandedBytes = 32 << 20
	MaxSourceBlocks     = 10000
	MaxLocalOCRPages    = 8
	LocalOCRCoverage    = "text_with_local_ocr"
	ParseTimeout        = 30 * time.Second
)

var (
	ErrUnavailable   = errors.New("private native parser is not configured")
	ErrInvalidFile   = errors.New("invalid or unsupported source file")
	ErrResourceLimit = errors.New("source exceeds parser resource limits")
	ErrNeedsOCR      = errors.New("source requires OCR; no OCR model was invoked")
	ErrOCRUnreadable = errors.New("local OCR could not transcribe the whole scan")
	ErrEmptyDocument = errors.New("source has no extractable text")
	ErrParserFailure = errors.New("native source parser failed")
)

type Parser struct{ reader interfaces.DocReader }

// New must receive only an explicitly approved private/self-hosted reader.
// It must not inherit tenant-selected cloud endpoints or fallback engines.
func New(reader interfaces.DocReader) *Parser { return &Parser{reader: reader} }

// Validate checks a bounded PDF or DOCX container before any parser sees it.
// PDF validity/encryption/text layers require the real native parser; a magic
// header alone is not advertised as a successful parse.
func Validate(content []byte, fileType string) error {
	if len(content) == 0 {
		return ErrInvalidFile
	}
	if len(content) > MaxFileBytes {
		return ErrResourceLimit
	}
	switch fileType {
	case "pdf":
		if !bytes.HasPrefix(content, []byte("%PDF-")) {
			return ErrInvalidFile
		}
		return nil
	case "docx":
		return validateDOCX(content)
	default:
		return ErrInvalidFile
	}
}

// Exported Word files embed one of the two bundled Noto SC fonts. OOXML
// varies the first 32 bytes per document. Check the remaining bytes in a
// bounded stream so this exception cannot admit arbitrary large ZIP parts.
func exportedFontDigest(name string, size uint64) string {
	if name == "word/fonts/font1.odttf" {
		switch size {
		case 10595876:
			return "fa8649ec30ba96c884a34172ec0625060c763253a74d90620e1f1c6ede55e28b"
		case 14854656:
			return "c57e2262920a9fa1411f683a661d1a6a7ea6849548b01672d2f93de69ace9daa"
		}
	}
	return ""
}

func validateDOCX(content []byte) error {
	z, err := zip.NewReader(bytes.NewReader(content), int64(len(content)))
	if err != nil {
		return ErrInvalidFile
	}
	if len(z.File) > MaxZIPEntries {
		return ErrResourceLimit
	}
	seen := make(map[string]bool)
	var total uint64
	for _, f := range z.File {
		name := f.Name
		if name == "" || unsafePathText(name) || path.IsAbs(name) || path.Clean(name) != strings.TrimSuffix(name, "/") || strings.HasPrefix(name, "../") || seen[name] || !f.Mode().IsRegular() && !f.FileInfo().IsDir() || f.Flags&1 != 0 {
			return ErrInvalidFile
		}
		seen[name] = true
		fontDigest := exportedFontDigest(name, f.UncompressedSize64)
		if f.UncompressedSize64 > MaxZIPEntryBytes && fontDigest == "" {
			return ErrResourceLimit
		}
		total += f.UncompressedSize64
		if total > MaxZIPExpandedBytes {
			return ErrResourceLimit
		}
		// No macros/embedded packages; these are not part of a resume text source.
		lower := strings.ToLower(name)
		if strings.Contains(lower, "vbaproject") || strings.HasPrefix(lower, "word/embeddings/") {
			return ErrInvalidFile
		}
		if f.FileInfo().IsDir() {
			continue
		}
		rc, err := f.Open()
		if err != nil {
			return ErrInvalidFile
		}
		if fontDigest != "" {
			hash := sha256.New()
			_, headerErr := io.CopyN(io.Discard, rc, 32)
			size := int64(f.UncompressedSize64) - 32
			n, readErr := io.Copy(hash, io.LimitReader(rc, size+1))
			_ = rc.Close()
			if headerErr != nil || readErr != nil || n != size || hex.EncodeToString(hash.Sum(nil)) != fontDigest {
				return ErrResourceLimit
			}
			continue
		}
		data, readErr := io.ReadAll(io.LimitReader(rc, MaxZIPEntryBytes+1))
		_ = rc.Close()
		if readErr != nil {
			return ErrInvalidFile
		}
		if len(data) > MaxZIPEntryBytes {
			return ErrResourceLimit
		}
		// Check actual length too, not just attacker-controlled central directory.
		if uint64(len(data)) != f.UncompressedSize64 {
			return ErrInvalidFile
		}
		if strings.HasSuffix(lower, ".xml") || strings.HasSuffix(lower, ".rels") {
			if err := validateXML(data, name); err != nil {
				return err
			}
		}
	}
	if !seen["[Content_Types].xml"] || !seen["word/document.xml"] || !seen["_rels/.rels"] {
		return ErrInvalidFile
	}
	return nil
}

func validateXML(data []byte, entry string) error {
	relationships := strings.HasSuffix(strings.ToLower(entry), ".rels")
	d := xml.NewDecoder(bytes.NewReader(data))
	depth, nodes := 0, 0
	for {
		token, err := d.Token()
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return ErrInvalidFile
		}
		switch t := token.(type) {
		case xml.Directive:
			return ErrInvalidFile // no DTD/entity declarations
		case xml.StartElement:
			depth++
			nodes++
			if depth > 128 || nodes > 100000 {
				return ErrResourceLimit
			}
			if relationships && t.Name.Local == "Relationship" {
				var mode, relation, target string
				for _, a := range t.Attr {
					switch a.Name.Local {
					case "TargetMode":
						mode = a.Value
					case "Type":
						relation = a.Value
					case "Target":
						target = a.Value
					}
				}
				if !validRelationship(entry, mode, relation, target) {
					return ErrInvalidFile
				}
			}
		case xml.EndElement:
			depth--
		}
	}
}

// OPC package part names are slash-delimited, never OS paths. Reject names
// whose meaning differs across Windows, URL decoders and archive consumers.
func unsafePathText(value string) bool {
	return strings.ContainsAny(value, "\\:%") || strings.ContainsFunc(value, unicode.IsControl) || !utf8.ValidString(value)
}

func validRelationship(entry, mode, relation, target string) bool {
	if target == "" || len(target) > 2048 || strings.ContainsFunc(target, unicode.IsControl) || strings.Contains(target, "\\") {
		return false
	}
	parsed, err := url.Parse(target)
	if err != nil {
		return false
	}
	if strings.EqualFold(mode, "External") {
		// Only standard inert hyperlink relationships are allowed; these URLs are
		// never fetched, and consumers must still sanitize Markdown links at render.
		if relation != "http://schemas.openxmlformats.org/officeDocument/2006/relationships/hyperlink" && relation != "http://purl.oclc.org/ooxml/officeDocument/relationships/hyperlink" {
			return false
		}
		switch strings.ToLower(parsed.Scheme) {
		case "http", "https":
			return parsed.Host != "" && parsed.User == nil
		case "mailto":
			return parsed.Opaque != ""
		default:
			return false
		}
	}
	if mode != "" && mode != "Internal" {
		return false
	}
	if parsed.Scheme != "" || parsed.Host != "" || parsed.RawQuery != "" || unsafePathText(target) || path.IsAbs(parsed.Path) || parsed.Path == "" {
		return false
	}
	base := ""
	if entry != "_rels/.rels" {
		directory := path.Dir(entry)
		if path.Base(directory) != "_rels" {
			return false
		}
		base = path.Dir(directory)
	}
	resolved := path.Clean(path.Join(base, parsed.Path))
	return resolved != "." && resolved != ".." && !strings.HasPrefix(resolved, "../")
}

// Parse returns native text/evidence and, with the local OCR reader, a
// transcribed scanned layer with conservative page locations.
// MarkdownContent remains untrusted source data, NOT sanitized HTML or safe
// remote-resource markup: consumers must render it as text with no fetching,
// or use a separately reviewed sanitizer that preserves/remaps evidence offsets.
// ImageRefs being empty does not imply Markdown contains no links/images/HTML.
// Context limits cooperative RPC readers; it cannot forcibly kill an arbitrary
// in-process engine. Deployment-level resource isolation remains required.
func (p *Parser) Parse(ctx context.Context, content []byte, fileType string) (*types.ReadResult, error) {
	if err := ctx.Err(); err != nil {
		return nil, err
	}
	if err := Validate(content, fileType); err != nil {
		return nil, err
	}
	if p == nil || p.reader == nil {
		return nil, ErrUnavailable
	}
	callCtx, cancel := context.WithTimeout(ctx, ParseTimeout)
	defer cancel()
	result, err := p.reader.Read(callCtx, &types.ReadRequest{FileContent: bytes.Clone(content), FileName: "source." + fileType, FileType: fileType, ParserEngine: "builtin"})
	if callCtx.Err() != nil {
		return nil, callCtx.Err()
	}
	if err != nil {
		for _, safe := range []error{ErrUnavailable, ErrInvalidFile, ErrResourceLimit, ErrNeedsOCR, ErrOCRUnreadable, ErrEmptyDocument, context.Canceled, context.DeadlineExceeded} {
			if errors.Is(err, safe) {
				return nil, safe
			}
		}
		return nil, ErrParserFailure
	}
	if result == nil || result.Error != "" {
		return nil, ErrParserFailure
	}
	if result.IsAudio {
		return nil, ErrParserFailure
	}
	if result.Metadata["image_source_type"] == "scanned_pdf" && p.Version() != LocalOCRVersion {
		return nil, ErrNeedsOCR
	}
	scannedPages := 0
	if value, exists := result.Metadata["scanned_page_count"]; exists {
		n, e := strconv.Atoi(value)
		if e != nil || n < 0 || n > 10000 {
			return nil, ErrParserFailure
		}
		if n > 0 && p.Version() != LocalOCRVersion {
			return nil, ErrNeedsOCR
		}
		scannedPages = n
	}
	if len(result.MarkdownContent) > MaxTextBytes || len(result.SourceBlocks) > MaxSourceBlocks {
		return nil, ErrResourceLimit
	}
	if !utf8.ValidString(result.MarkdownContent) {
		return nil, ErrParserFailure
	}
	if strings.TrimSpace(result.MarkdownContent) == "" {
		return nil, ErrEmptyDocument
	}
	// Embedded images cannot be silently treated as evidence that was parsed.
	// Retain text but explicitly mark extraction coverage, without exposing raw
	// asset bytes, paths or an unsafe remote image resolver.
	out := &types.ReadResult{MarkdownContent: result.MarkdownContent, Metadata: map[string]string{"parser": "native_docreader", "coverage": "text_only"}}
	if len(result.ImageRefs) > 0 {
		out.Metadata["images_omitted"] = "true"
	}
	pageCount := 0
	if value, exists := result.Metadata["page_count"]; exists {
		n, e := strconv.Atoi(value)
		if e != nil || n < 1 || n > 10000 {
			return nil, ErrParserFailure
		}
		pageCount = n
		out.Metadata["page_count"] = strconv.Itoa(n)
	}
	if scannedPages > 0 {
		if fileType != "pdf" || scannedPages > MaxLocalOCRPages || scannedPages > pageCount ||
			result.Metadata["coverage"] != LocalOCRCoverage ||
			result.Metadata["ocr_page_count"] != strconv.Itoa(scannedPages) {
			return nil, ErrParserFailure
		}
		out.Metadata["coverage"] = LocalOCRCoverage
		out.Metadata["ocr_page_count"] = strconv.Itoa(scannedPages)
	} else if result.Metadata["coverage"] == LocalOCRCoverage ||
		result.Metadata["ocr_page_count"] != "" || result.Metadata["image_source_type"] == "scanned_pdf" {
		return nil, ErrParserFailure
	}
	blocks := result.SourceBlocks
	nativePartial := false
	for _, block := range blocks {
		nativePartial = nativePartial || block.Locator.Partial
	}
	if fileType == "docx" {
		// Word has no stable page numbering. Re-align against the immutable
		// package structure rather than trusting engine-provided block IDs.
		blocks, _ = sourceloc.AlignStructure(fileType, content, result.MarkdownContent)
	}
	if len(blocks) > MaxSourceBlocks {
		return nil, ErrResourceLimit
	}
	hash := sha256.Sum256(content)
	sourceHash := hex.EncodeToString(hash[:])
	runeCount := utf8.RuneCountInString(result.MarkdownContent)
	pageOnlyPartial := map[int]bool{}
	for _, b := range blocks {
		if !validBlock(b, runeCount, fileType) || (fileType == "pdf" && pageCount > 0 && b.Locator.Page > pageCount) {
			return nil, ErrParserFailure
		}
		// Only source positions and the locally computed hash cross this
		// boundary. Do not forward arbitrary Quote/Title/SourceID/Mapping or
		// unrelated position fields supplied by a parser.
		loc := types.SourceLocator{Type: fileType, SourceHash: sourceHash, Partial: b.Locator.Partial}
		if fileType == "docx" {
			// Re-alignment must not upgrade a native partial-read warning to full.
			// Native and aligned block segmentation can differ; conservatively
			// retain that limitation on all Word blocks rather than guess scope.
			loc.Partial = loc.Partial || nativePartial
		}
		if fileType == "pdf" {
			loc.Page = b.Locator.Page
			loc.BBox = append([]float64(nil), b.Locator.BBox...)
			if loc.Partial && len(loc.BBox) == 0 {
				pageOnlyPartial[loc.Page] = true
			}
		} else {
			loc.Block = b.Locator.Block
		}
		out.SourceBlocks = append(out.SourceBlocks, types.SourceBlock{Start: b.Start, End: b.End, Locator: loc})
	}
	if scannedPages > len(pageOnlyPartial) {
		return nil, ErrParserFailure
	}
	if len(out.SourceBlocks) == 0 {
		out.Metadata["locator_granularity"] = "unknown"
	} else if fileType == "docx" {
		out.Metadata["locator_granularity"] = "block"
	} else {
		out.Metadata["locator_granularity"] = "page"
	}
	return out, nil
}

func validBlock(b types.SourceBlock, n int, fileType string) bool {
	if b.Start < 0 || b.End <= b.Start || b.End > n || b.Locator.Type != fileType {
		return false
	}
	if fileType == "pdf" && (b.Locator.Page < 1 || b.Locator.Page > 10000) {
		return false
	}
	if fileType == "docx" && b.Locator.Block < 1 {
		return false
	}
	if len(b.Locator.BBox) != 0 && len(b.Locator.BBox) != 4 {
		return false
	}
	for _, v := range b.Locator.BBox {
		if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
			return false
		}
	}
	if len(b.Locator.BBox) == 4 && (b.Locator.BBox[0] > b.Locator.BBox[2] || b.Locator.BBox[1] > b.Locator.BBox[3]) {
		return false
	}
	return true
}
