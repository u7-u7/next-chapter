package repository

import (
	"context"
	"errors"
	"fmt"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

const nativeIndexDialect = "pg-search-0.25.11-chinese-lindera-v1"
const nativeIndexFormat = "original-runes-v1"
const nativeIndexChunkRunes = 512
const nativeIndexChunkOverlap = 64

type careerNativeIndexRepository struct{ db *gorm.DB }

func NewCareerNativeIndexRepository(db *gorm.DB) interfaces.CareerNativeIndexRepository {
	return &careerNativeIndexRepository{db: db}
}

type nativeIndexCorpus struct {
	ID, SubjectID, OwnerKey, DialectVersion, RelationName, IndexName string
	TenantID                                                         uint64
	Generation                                                       int64
	RelationOID                                                      uint32 `gorm:"column:relation_oid"`
	IndexOID                                                         uint32 `gorm:"column:index_oid"`
	IndexFilenode                                                    uint32 `gorm:"column:index_filenode"`
	CreatedAt, UpdatedAt                                             time.Time
}

func (nativeIndexCorpus) TableName() string { return "career_native_index_corpora" }

type nativeIndexPublication struct {
	PolicyID, SubjectID, CorpusID, FormatVersion, SourceSHA256, TextSHA256 string
	TenantID                                                               uint64
	PolicyGeneration, CorpusGeneration                                     int64
	ChunkCount                                                             int
	CreatedAt                                                              time.Time
	RetiredAt                                                              *time.Time
}

func (nativeIndexPublication) TableName() string { return "career_native_index_publications" }

type nativeIndexChunk struct {
	CorpusID, SubjectID, PolicyID, SourceSHA256, TextSHA256, Content, ChunkSHA256 string `json:"-"`
	TenantID                                                                      uint64 `json:"-"`
	PolicyGeneration                                                              int64  `json:"-"`
	SpanStart, SpanEnd                                                            int    `json:"-"`
}

func (nativeIndexChunk) TableName() string { return "career_private.corpus_chunks" }
func (nativeIndexChunk) String() string    { return "private original index chunk [redacted]" }
func (nativeIndexChunk) GoString() string  { return "private original index chunk [redacted]" }

// Publish has its own fixed transaction, rather than accepting a transferable
// source view or arbitrary engine callback. All text is reconstructed twice.
func (r *careerNativeIndexRepository) Publish(ctx context.Context, in types.CareerNativeIndexPublish) (*types.CareerNativeIndexPublication, error) {
	if !in.ExplicitConfirm || !structureID(in.PolicyID) || in.Generation != 1 {
		return nil, types.ErrCareerNativeInvalid
	}
	bounded, cancel := context.WithTimeout(ctx, 30*time.Second)
	defer cancel()
	var out *types.CareerNativeIndexPublication
	err := (&careerNativePrivateRepository{db: r.db}).owned(bounded, func(tx *gorm.DB, s types.CareerScope) error {
		// A context cancellation must interrupt lock/DDL waits, not just be
		// checked after a possibly unbounded server-side operation.
		if e := tx.Exec("SET LOCAL statement_timeout='25s'; SET LOCAL lock_timeout='5s'").Error; e != nil {
			return e
		}
		v, e := nativeIndexAuthorized(tx, s, in)
		if e != nil {
			return e
		}
		out, e = nativeIndexPublishSource(tx, s, v)
		if e != nil {
			return e
		}
		_, e = nativeIndexAuthorized(tx, s, in)
		if e != nil {
			return e
		}
		return bounded.Err()
	})
	if err != nil {
		return nil, nativeIndexSafeError(bounded, err)
	}
	return out, nil
}

func nativeIndexAuthorized(tx *gorm.DB, s types.CareerScope, in types.CareerNativeIndexPublish) (*types.CareerNativeAuthorizedSource, error) {
	p, e := nativePolicyFind(tx, s, in.PolicyID)
	if e != nil {
		return nil, e
	}
	if p.Generation != in.Generation {
		return nil, types.ErrCareerConflict
	}
	return nativePolicySource(tx, s, p)
}

func nativeIndexSafeError(ctx context.Context, err error) error {
	if ctx.Err() != nil {
		return ctx.Err()
	}
	for _, safe := range []error{context.Canceled, context.DeadlineExceeded, types.ErrCareerUnauthorized, types.ErrCareerNativeInvalid, types.ErrCareerNativeLimit, types.ErrCareerNotFound, types.ErrCareerForbidden, types.ErrCareerConflict, types.ErrCareerNativeIndexUnavailable} {
		if errors.Is(err, safe) {
			return safe
		}
	}
	// Driver errors may interpolate private constraint values. Neither those
	// details nor dynamic relation names belong in an HTTP error or audit log.
	return types.ErrCareerNativeIndexUnavailable
}

func nativeIndexPublishSource(tx *gorm.DB, s types.CareerScope, v *types.CareerNativeAuthorizedSource) (*types.CareerNativeIndexPublication, error) {
	chunks, e := nativeIndexOriginalChunks(*v)
	if e != nil {
		return nil, e
	}
	var prior nativeIndexPublication
	e = documentScope(tx, s).Where("policy_id=?", v.Policy.ID).Take(&prior).Error
	if e == nil {
		return nativeIndexReplay(tx, s, v, prior, chunks)
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, e
	}
	c, e := nativeIndexOwnerCorpus(tx, s)
	if e != nil {
		return nil, e
	}
	if e = nativeIndexCapacity(tx, c, chunks); e != nil {
		return nil, e
	}
	for i := range chunks {
		chunks[i].CorpusID = c.ID
	}
	if len(chunks) > 0 {
		if e = tx.CreateInBatches(chunks, 100).Error; e != nil {
			return nil, e
		}
	}
	// Trigger validation proves that this same physical index still has the
	// expected native dialect, columns, partition boundary and file identity.
	// Publication and cleanup share a monotonic database timestamp even when
	// the application clock or a previously stored timestamp leads the server.
	updated := tx.Model(&nativeIndexCorpus{}).Where("id=? AND generation=?", c.ID, c.Generation).Updates(map[string]any{"generation": c.Generation + 1, "updated_at": gorm.Expr("GREATEST(clock_timestamp(), updated_at)")})
	if updated.Error != nil {
		return nil, updated.Error
	}
	if updated.RowsAffected != 1 {
		return nil, types.ErrCareerConflict
	}
	p := nativeIndexPublication{PolicyID: v.Policy.ID, PolicyGeneration: v.Policy.Generation, TenantID: s.TenantID, SubjectID: s.SubjectID, CorpusID: c.ID, CorpusGeneration: c.Generation + 1, FormatVersion: nativeIndexFormat, SourceSHA256: v.Binding.SourceSHA256, TextSHA256: v.Binding.TextSHA256, ChunkCount: len(chunks), CreatedAt: time.Now().UTC().Truncate(time.Microsecond)}
	if e = tx.Create(&p).Error; e != nil {
		return nil, e
	}
	return &types.CareerNativeIndexPublication{PolicyID: p.PolicyID, Generation: p.PolicyGeneration, ChunkCount: p.ChunkCount}, nil
}

func nativeIndexOriginalChunks(v types.CareerNativeAuthorizedSource) ([]nativeIndexChunk, error) {
	text := v.Source.Text
	if len(text) > types.CareerNativeIndexMaxSourceBytes {
		return nil, types.ErrCareerNativeLimit
	}
	if !utf8.ValidString(text) || strings.ContainsRune(text, 0) || structureDigest(text) != v.Binding.TextSHA256 || v.Source.Basis.SourceSHA256 != v.Binding.SourceSHA256 {
		return nil, types.ErrCareerConflict
	}
	runes := []rune(text)
	chunks := make([]nativeIndexChunk, 0, (len(runes)+nativeIndexChunkRunes-1)/nativeIndexChunkRunes)
	for start := 0; start < len(runes); start += nativeIndexChunkRunes - nativeIndexChunkOverlap {
		end := min(start+nativeIndexChunkRunes, len(runes))
		content := string(runes[start:end])
		chunks = append(chunks, nativeIndexChunk{TenantID: v.Policy.TenantID, SubjectID: v.Policy.SubjectID, PolicyID: v.Policy.ID, PolicyGeneration: v.Policy.Generation, SourceSHA256: v.Binding.SourceSHA256, TextSHA256: v.Binding.TextSHA256, SpanStart: start, SpanEnd: end, Content: content, ChunkSHA256: structureDigest(content)})
		if len(chunks) > types.CareerNativeIndexMaxChunks {
			return nil, types.ErrCareerNativeLimit
		}
		if end == len(runes) {
			break
		}
	}
	return chunks, nil
}

func nativeIndexOwnerCorpus(tx *gorm.DB, s types.CareerScope) (*nativeIndexCorpus, error) {
	var c nativeIndexCorpus
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&c).Error
	if e == nil {
		if e = nativeIndexCheckCatalog(tx, c); e != nil {
			return nil, e
		}
		return &c, nil
	}
	if !errors.Is(e, gorm.ErrRecordNotFound) {
		return nil, e
	}
	// Serialize only new physical corpus allocations. Existing owners keep
	// independent locks; retired-but-not-removed objects also consume capacity.
	if e = tx.Exec("SELECT pg_advisory_xact_lock(1667330657,1)").Error; e != nil {
		return nil, e
	}
	var n int64
	if e = tx.Raw("SELECT (SELECT count(*) FROM career_native_index_corpora)+(SELECT count(*) FROM career_native_index_cleanup WHERE state<>'verified_online')").Scan(&n).Error; e != nil {
		return nil, e
	}
	if n >= types.CareerNativeIndexMaxCorpora {
		return nil, types.ErrCareerNativeLimit
	}
	var version string
	if e = tx.Raw("SELECT extversion FROM pg_catalog.pg_extension WHERE extname='pg_search'").Scan(&version).Error; e != nil {
		return nil, e
	}
	if version != "0.25.11" {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	return nativeIndexCreateCorpus(tx, s)
}

func nativeIndexCreateCorpus(tx *gorm.DB, s types.CareerScope) (*nativeIndexCorpus, error) {
	id := uuid.NewString()
	suffix := strings.ReplaceAll(id, "-", "")
	now := time.Now().UTC().Truncate(time.Microsecond)
	c := nativeIndexCorpus{ID: id, TenantID: s.TenantID, SubjectID: s.SubjectID, OwnerKey: structureDigest(fmt.Sprintf("%d\n%s", s.TenantID, s.SubjectID)), Generation: 1, DialectVersion: nativeIndexDialect, RelationName: "source_" + suffix, IndexName: "search_" + suffix, CreatedAt: now, UpdatedAt: now}
	if e := tx.Exec(fmt.Sprintf("CREATE TABLE career_private.%s PARTITION OF career_private.corpus_chunks FOR VALUES IN ('%s')", c.RelationName, c.ID)).Error; e != nil {
		return nil, e
	}
	if e := tx.Exec(fmt.Sprintf(`CREATE INDEX %s ON career_private.%s USING bm25(id,tenant_id,subject_id,policy_id,policy_generation,source_sha256,text_sha256,content) WITH(key_field='id',text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`, c.IndexName, c.RelationName)).Error; e != nil {
		return nil, e
	}
	var catalog struct {
		RelationOID   uint32 `gorm:"column:relation_oid"`
		IndexOID      uint32 `gorm:"column:index_oid"`
		IndexFilenode uint32 `gorm:"column:index_filenode"`
	}
	if e := tx.Raw("SELECT ?::regclass::oid AS relation_oid,?::regclass::oid AS index_oid,pg_relation_filenode(?::regclass) AS index_filenode", "career_private."+c.RelationName, "career_private."+c.IndexName, "career_private."+c.IndexName).Scan(&catalog).Error; e != nil {
		return nil, e
	}
	c.RelationOID, c.IndexOID, c.IndexFilenode = catalog.RelationOID, catalog.IndexOID, catalog.IndexFilenode
	if e := tx.Create(&c).Error; e != nil {
		return nil, e
	}
	return &c, nil
}

func nativeIndexCapacity(tx *gorm.DB, c *nativeIndexCorpus, chunks []nativeIndexChunk) error {
	var used struct{ Count, Bytes int64 }
	if e := tx.Raw("SELECT count(*) AS count,coalesce(sum(octet_length(content)),0) AS bytes FROM career_private.corpus_chunks WHERE corpus_id=?", c.ID).Scan(&used).Error; e != nil {
		return e
	}
	for _, chunk := range chunks {
		used.Bytes += int64(len(chunk.Content))
	}
	if used.Count+int64(len(chunks)) > types.CareerNativeIndexMaxChunks || used.Bytes > types.CareerNativeIndexMaxCorpusBytes {
		return types.ErrCareerNativeLimit
	}
	return nil
}

func nativeIndexReplay(tx *gorm.DB, s types.CareerScope, v *types.CareerNativeAuthorizedSource, p nativeIndexPublication, want []nativeIndexChunk) (*types.CareerNativeIndexPublication, error) {
	if p.RetiredAt != nil || p.PolicyGeneration != v.Policy.Generation || p.FormatVersion != nativeIndexFormat || p.SourceSHA256 != v.Binding.SourceSHA256 || p.TextSHA256 != v.Binding.TextSHA256 || p.ChunkCount != len(want) {
		return nil, types.ErrCareerConflict
	}
	var c nativeIndexCorpus
	if e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&c, "id=?", p.CorpusID).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if c.Generation < p.CorpusGeneration {
		return nil, types.ErrCareerConflict
	}
	if e := nativeIndexCheckCatalog(tx, c); e != nil {
		return nil, e
	}
	var stored []nativeIndexChunk
	if e := documentScope(tx, s).Where("corpus_id=? AND policy_id=?", c.ID, p.PolicyID).Order("span_start,span_end").Find(&stored).Error; e != nil {
		return nil, e
	}
	if len(stored) != len(want) {
		return nil, types.ErrCareerConflict
	}
	for i := range want {
		want[i].CorpusID = c.ID
		if stored[i] != want[i] {
			return nil, types.ErrCareerConflict
		}
	}
	return &types.CareerNativeIndexPublication{PolicyID: p.PolicyID, Generation: p.PolicyGeneration, ChunkCount: p.ChunkCount, Replayed: true}, nil
}

// The 157 write trigger validates allocation and generation changes. Reads and
// idempotent replays additionally check the current catalog, so renamed/replaced
// or detached relations cannot be trusted just because a registry row survived.
func nativeIndexCheckCatalog(tx *gorm.DB, c nativeIndexCorpus) error {
	if !structureID(c.ID) || c.RelationName != "source_"+strings.ReplaceAll(c.ID, "-", "") || c.IndexName != "search_"+strings.ReplaceAll(c.ID, "-", "") || c.DialectVersion != nativeIndexDialect || c.OwnerKey != structureDigest(fmt.Sprintf("%d\n%s", c.TenantID, c.SubjectID)) {
		return types.ErrCareerNativeIndexUnavailable
	}
	var valid bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class t
 JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
 JOIN pg_catalog.pg_inherits h ON h.inhrelid=t.oid
 JOIN pg_catalog.pg_index i ON i.indrelid=t.oid AND i.indexrelid=?::oid
 JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid
 JOIN pg_catalog.pg_am a ON a.oid=x.relam
 WHERE t.oid=?::oid AND t.relname=? AND n.nspname='career_private'
 AND h.inhparent='career_private.corpus_chunks'::regclass AND t.relispartition
 AND pg_catalog.pg_get_expr(t.relpartbound,t.oid)=format('FOR VALUES IN (%L)',?::text)
 AND x.relname=? AND x.relnamespace=t.relnamespace AND a.amname='bm25'
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_depend dep JOIN pg_catalog.pg_extension ext ON dep.refclassid='pg_catalog.pg_extension'::regclass AND dep.refobjid=ext.oid WHERE dep.classid='pg_catalog.pg_am'::regclass AND dep.objid=a.oid AND dep.deptype='e' AND ext.extname='pg_search' AND ext.extversion='0.25.11')
 AND i.indisvalid AND i.indisready AND i.indislive AND i.indpred IS NULL
 AND i.indexprs IS NULL AND i.indnkeyatts=8 AND i.indnatts=8
 AND (SELECT array_agg(att.attname::text ORDER BY k.ord) FROM unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord) JOIN pg_catalog.pg_attribute att ON att.attrelid=t.oid AND att.attnum=k.attnum)=ARRAY['id','tenant_id','subject_id','policy_id','policy_generation','source_sha256','text_sha256','content']::text[]
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) opt WHERE opt.option_name='key_field' AND opt.option_value='id')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) opt WHERE opt.option_name='text_fields' AND opt.option_value::jsonb#>>'{content,tokenizer,type}'='chinese_lindera')
 AND pg_catalog.pg_relation_filenode(x.oid)=?::oid)`, c.IndexOID, c.RelationOID, c.RelationName, c.ID, c.IndexName, c.IndexFilenode).Scan(&valid).Error
	if e != nil {
		return e
	}
	if !valid {
		return types.ErrCareerNativeIndexUnavailable
	}
	return nil
}
