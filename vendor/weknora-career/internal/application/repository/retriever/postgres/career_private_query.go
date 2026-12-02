package postgres

import (
	"crypto/sha256"
	"encoding/hex"
	"fmt"
	"github.com/Tencent/WeKnora/internal/types"
	"math"
	"strings"
	"unicode/utf8"
)

type privateKeywordRow struct {
	ID                                             int64
	TenantID                                       uint64
	SubjectID, PolicyID                            string
	PolicyGeneration                               int64
	SourceSHA256, TextSHA256, Content, ChunkSHA256 string
	SpanStart, SpanEnd                             int64
	Score                                          float64
}
type PrivateKeywordMatch struct {
	PolicyID              string  `json:"-"`
	Generation            int64   `json:"-"`
	DocumentID, VersionID string  `json:"-"`
	Start, End            int64   `json:"-"`
	Quote                 string  `json:"-"`
	Score                 float64 `json:"-"`
}

func (PrivateKeywordMatch) String() string   { return "private native keyword match [redacted]" }
func (PrivateKeywordMatch) GoString() string { return "private native keyword match [redacted]" }
func privateTextDigest(text string) string {
	sum := sha256.Sum256([]byte(text))
	return hex.EncodeToString(sum[:])
}
func optionalStringEqual(a, b *string) bool {
	if a == nil || b == nil {
		return a == nil && b == nil
	}
	return *a == *b
}
func authorizedSourceMap(scope types.CareerScope, sources []types.CareerNativeAuthorizedSource) (map[string]types.CareerNativeAuthorizedSource, error) {
	if scope.TenantID == 0 || scope.SubjectID == "" || len(sources) == 0 || len(sources) > types.CareerNativePrivateMaxSelection {
		return nil, ErrPrivateKeywordInput
	}
	out := make(map[string]types.CareerNativeAuthorizedSource, len(sources))
	for _, v := range sources {
		p, b, s := v.Policy, v.Binding, v.Source
		if p.ID == "" || p.Scope != types.CareerNativePrivateScope || p.Status != "active" || p.Generation != 1 || p.TenantID != scope.TenantID || p.SubjectID != scope.SubjectID ||
			b.PolicyID != p.ID || b.Generation != p.Generation || b.TenantID != p.TenantID || b.SubjectID != p.SubjectID ||
			b.DocumentID != s.Basis.DocumentID || b.VersionID != s.Basis.VersionID || b.DocumentKind != s.Basis.DocumentKind || b.SourceProvenance != s.Basis.SourceProvenance || !optionalStringEqual(b.ExtractionRunID, s.Basis.ExtractionRunID) || !optionalStringEqual(b.ParserVersion, s.Basis.ParserVersion) ||
			b.SourceSHA256 != s.Basis.SourceSHA256 || b.TextSHA256 != s.Basis.TextSHA256 || !utf8.ValidString(s.Text) || privateTextDigest(s.Text) != b.TextSHA256 {
			return nil, ErrPrivateKeywordInput
		}
		if _, exists := out[p.ID]; exists {
			return nil, ErrPrivateKeywordInput
		}
		out[p.ID] = v
	}
	return out, nil
}

// Fixed namespace and metadata identifiers. All scope/source/query values bind;
// no table/index name or SQL fragment comes from the request or authorized view.
func privateKeywordQuery(scope types.CareerScope, sources []types.CareerNativeAuthorizedSource, query string, topK int, scoreFunction, operatorSchema string) (string, []interface{}, error) {
	if _, err := authorizedSourceMap(scope, sources); err != nil {
		return "", nil, err
	}
	if topK < 1 || topK > 20 || query == "" || len(query) > 4096 || !utf8.ValidString(query) {
		return "", nil, ErrPrivateKeywordInput
	}
	if operatorSchema != "public" && operatorSchema != "paradedb" && operatorSchema != "pgsearch" {
		return "", nil, ErrPrivateKeywordUnavailable
	}
	return privateKeywordRelationQuery(scope, sources, query, topK, scoreFunction, operatorSchema, "career_private.source_chunks", "")
}

// Callers validate the fixed/derived relation and extension-owned dialect. All
// owner, source, corpus and query values remain parameters before score/limit.
func privateKeywordRelationQuery(scope types.CareerScope, sources []types.CareerNativeAuthorizedSource, query string, topK int, scoreFunction, operatorSchema, relation, corpusID string) (string, []interface{}, error) {
	score, err := keywordScoreSelect(scoreFunction, "c.id")
	if err != nil {
		return "", nil, ErrPrivateKeywordUnavailable
	}
	// Same native ||| expression/parameter semantics, explicitly qualify the
	// extension-owned operator found by Inspect instead of changing search_path.
	match := keywordMatch(query)
	match.SQL = strings.Replace(match.SQL, "content |||", "c.content OPERATOR("+operatorSchema+".|||)", 1)
	clauses := make([]string, 0, len(sources))
	args := []interface{}{scope.TenantID, scope.SubjectID}
	for _, v := range sources {
		clauses = append(clauses, "(c.policy_id = ? AND c.policy_generation = ? AND c.source_sha256 = ? AND c.text_sha256 = ?)")
		args = append(args, v.Policy.ID, v.Policy.Generation, v.Binding.SourceSHA256, v.Binding.TextSHA256)
	}
	args = append(args, match.Vars...)
	corpusFilter := ""
	if corpusID != "" {
		corpusFilter = " AND c.corpus_id=?"
		args = append(args, corpusID)
	}
	args = append(args, topK)
	sql := `SELECT ` + score + `, c.id,c.tenant_id,c.subject_id,c.policy_id,c.policy_generation,c.source_sha256,c.text_sha256,c.span_start,c.span_end,c.content,c.chunk_sha256
 FROM ` + relation + ` AS c
 JOIN career_native_source_policies AS p ON p.id=c.policy_id AND p.generation=c.policy_generation AND p.tenant_id=c.tenant_id AND p.subject_id=c.subject_id
 JOIN career_native_source_bindings AS b ON b.policy_id=c.policy_id AND b.generation=c.policy_generation AND b.tenant_id=c.tenant_id AND b.subject_id=c.subject_id
 WHERE c.tenant_id = ? AND c.subject_id = ? AND p.scope='career_private' AND p.status='active'
 AND b.source_sha256=c.source_sha256 AND b.text_sha256=c.text_sha256
 AND (` + strings.Join(clauses, " OR ") + `) AND ` + match.SQL + corpusFilter + `
 ORDER BY score DESC,c.id ASC LIMIT ?`
	return sql, args, nil
}
func hydratePrivateKeywords(scope types.CareerScope, sources []types.CareerNativeAuthorizedSource, rows []privateKeywordRow) ([]PrivateKeywordMatch, error) {
	allowed, err := authorizedSourceMap(scope, sources)
	if err != nil {
		return nil, err
	}
	out := make([]PrivateKeywordMatch, 0, len(rows))
	seen := map[int64]bool{}
	for _, row := range rows {
		v, ok := allowed[row.PolicyID]
		if !ok || row.ID <= 0 || seen[row.ID] || row.TenantID != scope.TenantID || row.SubjectID != scope.SubjectID || row.PolicyGeneration != v.Policy.Generation || row.SourceSHA256 != v.Binding.SourceSHA256 || row.TextSHA256 != v.Binding.TextSHA256 || !utf8.ValidString(row.Content) || math.IsNaN(row.Score) || math.IsInf(row.Score, 0) {
			return nil, ErrPrivateKeywordUnavailable
		}
		runes := []rune(v.Source.Text)
		if row.SpanStart < 0 || row.SpanEnd <= row.SpanStart || row.SpanEnd > int64(len(runes)) || row.SpanEnd-row.SpanStart > 64000 || string(runes[row.SpanStart:row.SpanEnd]) != row.Content || privateTextDigest(row.Content) != row.ChunkSHA256 {
			return nil, ErrPrivateKeywordUnavailable
		}
		seen[row.ID] = true
		out = append(out, PrivateKeywordMatch{PolicyID: row.PolicyID, Generation: row.PolicyGeneration, DocumentID: v.Binding.DocumentID, VersionID: v.Binding.VersionID, Start: row.SpanStart, End: row.SpanEnd, Quote: row.Content, Score: row.Score})
	}
	return out, nil
}

// Retain a compile-time formatting contract without exposing source text.
var _ fmt.Stringer = PrivateKeywordMatch{}
