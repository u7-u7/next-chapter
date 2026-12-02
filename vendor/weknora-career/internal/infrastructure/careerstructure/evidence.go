package careerstructure

import (
	"crypto/sha256"
	"encoding/hex"
	"math"
	"sort"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerparser"
	"github.com/Tencent/WeKnora/internal/sourceloc"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
)

const maxTextBytes = 1024 * 1024
const maxBlocks = 10000

type source struct {
	runes  []rune
	blocks []types.SourceBlock
}

// SHA256 hashes the original bytes, without whitespace/Unicode normalization.
func SHA256(text string) string { h := sha256.Sum256([]byte(text)); return hex.EncodeToString(h[:]) }
func canonicalID(id string) bool {
	u, err := uuid.Parse(id)
	return err == nil && u != uuid.Nil && u.String() == id
}
func validHash(s string) bool {
	if len(s) != 64 || strings.ToLower(s) != s {
		return false
	}
	_, e := hex.DecodeString(s)
	return e == nil
}

func prepare(b types.CareerStructureBasis, text string, blocks []types.SourceBlock) (*source, error) {
	if len(text) > maxTextBytes || len(blocks) > maxBlocks {
		return nil, ErrLimit
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) || !canonicalID(b.DocumentID) || !canonicalID(b.VersionID) || !validHash(b.SourceSHA256) || b.TextSHA256 != SHA256(text) || b.SchemaVersion != types.CareerStructureSchemaVersion || b.RulesetVersion != types.CareerStructureRulesetVersion {
		return nil, ErrInvalidBasis
	}
	extracted := false
	switch b.DocumentKind {
	case "resume":
		extracted = true
		if b.SourceProvenance != "extracted_resume" || b.ExtractionRunID == nil || !canonicalID(*b.ExtractionRunID) || b.ParserVersion == nil || len(*b.ParserVersion) == 0 || len(*b.ParserVersion) > 128 || !utf8.ValidString(*b.ParserVersion) {
			return nil, ErrInvalidBasis
		}
	case "job":
		switch b.SourceProvenance {
		case "provided_job_text":
			if b.ExtractionRunID != nil || b.ParserVersion != nil || b.SourceSHA256 != b.TextSHA256 {
				return nil, ErrInvalidBasis
			}
			// Only manually provided JD text gets derived text-block locations.
			if textBlockLimitExceeded(text) {
				return nil, ErrLimit
			}
			blocks = sourceloc.TextBlocks(text)
		case "extracted_job":
			extracted = true
			if b.ExtractionRunID == nil || !canonicalID(*b.ExtractionRunID) || b.ParserVersion == nil || len(*b.ParserVersion) == 0 || len(*b.ParserVersion) > 128 || !utf8.ValidString(*b.ParserVersion) {
				return nil, ErrInvalidBasis
			}
			// Preserve native file locators. File SHA and extracted-text SHA bind
			// different byte sequences and must not be assumed equal.
		default:
			return nil, ErrInvalidBasis
		}
	default:
		return nil, ErrInvalidBasis
	}
	s := &source{runes: []rune(text), blocks: make([]types.SourceBlock, 0, len(blocks))}
	for _, block := range blocks {
		if block.Start < 0 || block.End <= block.Start || block.End > len(s.runes) {
			return nil, ErrInvalidBasis
		}
		loc := block.Locator
		if loc.SourceHash != "" && loc.SourceHash != b.SourceSHA256 {
			return nil, ErrInvalidBasis
		}
		safe := types.SourceLocator{Type: loc.Type, Partial: loc.Partial, SourceHash: b.SourceSHA256}
		// Legacy v1 stripped native Partial. Unknown versions have not proven
		// this capability either. Do not silently upgrade historical evidence;
		// the original stored text/blocks remain untouched.
		if extracted && *b.ParserVersion != "career-private-docreader/v2" && *b.ParserVersion != careerparser.LocalOCRVersion {
			safe.Partial = true
		}
		switch loc.Type {
		case types.SourceLocatorPDF:
			if !extracted || loc.Page < 1 {
				return nil, ErrInvalidBasis
			}
			safe.Page = loc.Page
			if len(loc.BBox) != 0 {
				if len(loc.BBox) != 4 {
					return nil, ErrInvalidBasis
				}
				for _, v := range loc.BBox {
					if math.IsNaN(v) || math.IsInf(v, 0) || v < 0 || v > 1 {
						return nil, ErrInvalidBasis
					}
				}
				if loc.BBox[0] > loc.BBox[2] || loc.BBox[1] > loc.BBox[3] {
					return nil, ErrInvalidBasis
				}
				safe.BBox = append([]float64(nil), loc.BBox...)
			}
		case types.SourceLocatorDocx:
			if !extracted || loc.Block < 1 {
				return nil, ErrInvalidBasis
			}
			safe.Block = loc.Block
		case types.SourceLocatorText:
			if extracted || b.DocumentKind != "job" || loc.Start < 0 || loc.End <= loc.Start || loc.End > len(s.runes) {
				return nil, ErrInvalidBasis
			}
			safe.Start = loc.Start
			safe.End = loc.End
		default:
			return nil, ErrInvalidBasis
		}
		// Quotes, titles, IDs and mapping assertions from parsers are not authority.
		s.blocks = append(s.blocks, types.SourceBlock{Start: block.Start, End: block.End, Locator: safe})
	}
	sort.Slice(s.blocks, func(i, j int) bool {
		if s.blocks[i].Start == s.blocks[j].Start {
			return s.blocks[i].End < s.blocks[j].End
		}
		return s.blocks[i].Start < s.blocks[j].Start
	})
	return s, nil
}

// LocateEvidence reuses structured review's original-rune and native-locator
// validation. It does not authorize a source or verify any claim in its text.
func LocateEvidence(b types.CareerStructureBasis, text string, blocks []types.SourceBlock, ranges []types.CareerStructureEvidenceInput) ([]types.CareerStructureEvidence, error) {
	if len(ranges) > 20 {
		return nil, ErrLimit
	}
	s, e := prepare(b, text, blocks)
	if e != nil {
		return nil, e
	}
	result := make([]types.CareerStructureEvidence, 0, len(ranges))
	for _, r := range ranges {
		evidence, e := s.evidence(r)
		if e != nil {
			return nil, e
		}
		result = append(result, evidence)
	}
	return result, nil
}

func (s *source) evidence(r types.CareerStructureEvidenceInput) (types.CareerStructureEvidence, error) {
	e := types.CareerStructureEvidence{Start: r.Start, End: r.End, Locators: []types.SourceLocator{}, Coverage: "unknown"}
	if r.Start < 0 || r.End <= r.Start || r.End > len(s.runes) {
		return e, ErrInvalidInput
	}
	if r.End-r.Start > types.CareerStructureMaxValueRunes {
		return e, ErrLimit
	}
	e.Quote = string(s.runes[r.Start:r.End])
	e.QuoteSHA256 = SHA256(e.Quote)
	covered := r.Start
	partial := false
	found := false
	for _, b := range s.blocks {
		if b.End <= r.Start {
			continue
		}
		if b.Start >= r.End {
			break
		}
		lo, hi := max(r.Start, b.Start), min(r.End, b.End)
		if hi <= lo {
			continue
		}
		found = true
		if lo > covered {
			partial = true
		}
		covered = max(covered, hi)
		partial = partial || b.Locator.Partial
		loc := b.Locator
		loc.BBox = append([]float64(nil), loc.BBox...)
		if loc.Type == types.SourceLocatorText {
			loc.Start = lo
			loc.End = hi
		}
		// Reuse native position folding, but never native cleaned/merged Quote.
		e.Locators = sourceloc.AppendLocator(e.Locators, loc)
	}
	if found {
		e.Coverage = "full"
		if partial || covered < r.End {
			e.Coverage = "partial"
		}
	}
	return e, nil
}

// Match the native TextBlocks paragraph boundary rules without allocating an
// unbounded derived block slice first. JD source may contain many tiny paragraphs.
func textBlockLimitExceeded(text string) bool {
	count, inParagraph, lineHasText := 0, false, false
	for _, r := range text {
		switch r {
		case '\n':
			if !lineHasText {
				inParagraph = false
			}
			lineHasText = false
		case ' ', '\t', '\r':
		default:
			if !inParagraph {
				count++
				if count > maxBlocks {
					return true
				}
				inParagraph = true
			}
			lineHasText = true
		}
	}
	return false
}
