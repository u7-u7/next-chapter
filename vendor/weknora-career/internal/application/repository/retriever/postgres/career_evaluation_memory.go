package postgres

import (
	"math"
	"reflect"
	"strings"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// Internal SQL adapter inputs, not transferable source authorization. Only the
// owned evaluation repository may reconstruct these from canonical snapshots.
type CareerEvaluationMemoryUnit struct {
	EvidenceID, MemoryID, Content, ContentSHA256 string `json:"-"`
	Revision                                     int64  `json:"-"`
}

func (CareerEvaluationMemoryUnit) String() string { return "private evaluation memory unit [redacted]" }
func (CareerEvaluationMemoryUnit) GoString() string {
	return "private evaluation memory unit [redacted]"
}

type CareerEvaluationMemoryQuery struct {
	CaseID, Text string `json:"-"`
}

func (CareerEvaluationMemoryQuery) String() string   { return "private evaluation query [redacted]" }
func (CareerEvaluationMemoryQuery) GoString() string { return "private evaluation query [redacted]" }

const evaluationMemorySchemaPrefix = "career_eval_native_"

type evaluationMemoryIndex struct {
	schema    string
	SchemaOID uint32 `gorm:"column:schema_oid"`
	TableOID  uint32 `gorm:"column:table_oid"`
	IndexOID  uint32 `gorm:"column:index_oid"`
	Filenode  uint32 `gorm:"column:filenode"`
}

func evaluationMemoryID(id string) bool {
	v, e := uuid.Parse(id)
	return e == nil && v != uuid.Nil && v.String() == id
}
func evaluationMemoryInputs(units []CareerEvaluationMemoryUnit, queries []CareerEvaluationMemoryQuery, k int) bool {
	if len(units) < 1 || len(units) > 5 || len(queries) < 1 || len(queries) > 50 || k < 1 || k > len(units) {
		return false
	}
	seenEvidence, seenMemory, seenCase := map[string]bool{}, map[string]bool{}, map[string]bool{}
	for _, u := range units {
		if !evaluationMemoryID(u.EvidenceID) || !evaluationMemoryID(u.MemoryID) || seenEvidence[u.EvidenceID] || seenMemory[u.MemoryID] || u.Revision < 2 || u.Revision > types.CareerMemoryMaxRevisions || !types.InterviewTextValid(u.Content, types.CareerMemoryMaxContentRunes, false) || privateTextDigest(u.Content) != u.ContentSHA256 {
			return false
		}
		seenEvidence[u.EvidenceID], seenMemory[u.MemoryID] = true, true
	}
	for _, q := range queries {
		if !evaluationMemoryID(q.CaseID) || seenCase[q.CaseID] || len(q.Text) > 4096 || !types.InterviewTextValid(q.Text, 1000, false) {
			return false
		}
		seenCase[q.CaseID] = true
	}
	return true
}

// No table/text can commit: caller must roll back its entire transaction on any
// error. Every successful batch explicitly removes its private physical objects
// before returning; no long-lived registry, publication, or cleanup system exists.
func SearchCareerEvaluationMemoryBatch(tx *gorm.DB, units []CareerEvaluationMemoryUnit, queries []CareerEvaluationMemoryQuery, k int, check func() error) (*types.CareerEvaluationNativeBatch, error) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil || tx.Dialector == nil || tx.Dialector.Name() != "postgres" {
		return nil, ErrPrivateKeywordUnavailable
	}
	if _, ok := tx.Statement.ConnPool.(gorm.TxCommitter); !ok {
		return nil, ErrPrivateKeywordUnavailable
	}
	if check == nil || !evaluationMemoryInputs(units, queries, k) {
		return nil, ErrPrivateKeywordInput
	}
	db := privateDB(tx.Statement.Context, tx)
	if e := check(); e != nil {
		return nil, e
	}
	score, operator, e := evaluationMemoryDialect(db)
	if e != nil {
		return nil, e
	}
	started := time.Now()
	index, e := evaluationMemoryBuild(db, units)
	if e != nil {
		return nil, e
	}
	out := &types.CareerEvaluationNativeBatch{EngineVersion: types.CareerEvaluationNativeEngine, Algorithm: types.CareerEvaluationNativeAlgorithm, IndexBuildMS: float64(time.Since(started)) / float64(time.Millisecond), Cases: []types.CareerEvaluationNativeCase{}}
	for _, q := range queries {
		if e = check(); e != nil {
			return nil, e
		}
		if e = evaluationMemoryCatalog(db, index); e != nil {
			return nil, e
		}
		started = time.Now()
		hits, e := evaluationMemorySearch(db, index, units, q.Text, k, score, operator)
		if e != nil {
			return nil, e
		}
		out.Cases = append(out.Cases, types.CareerEvaluationNativeCase{CaseID: q.CaseID, Hits: hits, QueryElapsedMS: float64(time.Since(started)) / float64(time.Millisecond)})
	}
	if e = check(); e != nil {
		return nil, e
	}
	if e = evaluationMemoryDrop(db, index); e != nil {
		return nil, e
	}
	return out, db.Statement.Context.Err()
}

func evaluationMemoryDialect(tx *gorm.DB) (string, string, error) {
	var info struct{ Encoding, Version string }
	if e := tx.Raw("SELECT current_setting('server_encoding') AS encoding,(SELECT extversion FROM pg_catalog.pg_extension WHERE extname='pg_search') AS version").Scan(&info).Error; e != nil {
		return "", "", e
	}
	if info.Encoding != "UTF8" || info.Version != "0.25.11" {
		return "", "", ErrPrivateKeywordUnavailable
	}
	score, e := (&pgRepository{db: tx}).resolveKeywordScoreFunction(tx.Statement.Context)
	if e != nil {
		return "", "", ErrPrivateKeywordUnavailable
	}
	var owned bool
	if e = tx.Raw(privateScoreOwnershipSQL, score).Scan(&owned).Error; e != nil {
		return "", "", e
	}
	if !owned {
		return "", "", ErrPrivateKeywordUnavailable
	}
	// v0.25.11 also installs its polymorphic operator in pg_catalog.
	var operator string
	e = tx.Raw(`SELECT n.nspname FROM pg_catalog.pg_operator o JOIN pg_catalog.pg_namespace n ON n.oid=o.oprnamespace
 JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e'
 JOIN pg_catalog.pg_extension x ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=x.oid
 WHERE x.extname='pg_search' AND x.extversion='0.25.11' AND o.oprname='|||'
 AND n.nspname IN('pg_catalog','public','paradedb','pgsearch') AND o.oprleft IN('pg_catalog.text'::regtype,'pg_catalog.anyelement'::regtype)
 AND o.oprright='pg_catalog.text'::regtype AND o.oprresult='pg_catalog.bool'::regtype
 ORDER BY CASE n.nspname WHEN 'pg_catalog' THEN 0 WHEN 'paradedb' THEN 1 WHEN 'pgsearch' THEN 2 ELSE 3 END LIMIT 1`).Scan(&operator).Error
	if e != nil {
		return "", "", e
	}
	if operator != "pg_catalog" && operator != "public" && operator != "paradedb" && operator != "pgsearch" {
		return "", "", ErrPrivateKeywordUnavailable
	}
	return score, operator, nil
}

func evaluationMemoryBuild(tx *gorm.DB, units []CareerEvaluationMemoryUnit) (*evaluationMemoryIndex, error) {
	index := &evaluationMemoryIndex{schema: evaluationMemorySchemaPrefix + strings.ReplaceAll(uuid.NewString(), "-", "")}
	if e := tx.Exec("CREATE SCHEMA " + index.schema).Error; e != nil {
		return nil, e
	}
	if e := tx.Exec("CREATE TABLE " + index.schema + `.memory_units(id BIGINT PRIMARY KEY,evidence_id UUID NOT NULL UNIQUE,memory_id UUID NOT NULL UNIQUE,revision BIGINT NOT NULL CHECK(revision BETWEEN 2 AND 100),content TEXT NOT NULL CHECK(char_length(content) BETWEEN 1 AND 300),content_sha256 TEXT NOT NULL CHECK(content_sha256=encode(sha256(convert_to(content,'UTF8')),'hex')))`).Error; e != nil {
		return nil, e
	}
	for i, u := range units {
		if e := tx.Exec("INSERT INTO "+index.schema+".memory_units VALUES(?,?,?,?,?,?)", i+1, u.EvidenceID, u.MemoryID, u.Revision, u.Content, u.ContentSHA256).Error; e != nil {
			return nil, e
		}
	}
	if e := tx.Exec("CREATE INDEX memory_units_bm25 ON " + index.schema + `.memory_units USING bm25(id,content) WITH(key_field='id',text_fields='{"content":{"tokenizer":{"type":"chinese_lindera"}}}')`).Error; e != nil {
		return nil, e
	}
	// Gorm Scan initializes the whole destination. Keep the generated private
	// schema outside that destination so scanning OIDs cannot erase its identity.
	var catalog struct {
		SchemaOID uint32 `gorm:"column:schema_oid"`
		TableOID  uint32 `gorm:"column:table_oid"`
		IndexOID  uint32 `gorm:"column:index_oid"`
		Filenode  uint32 `gorm:"column:filenode"`
	}
	if e := tx.Raw("SELECT ?::regnamespace::oid AS schema_oid,?::regclass::oid AS table_oid,?::regclass::oid AS index_oid,pg_catalog.pg_relation_filenode(?::regclass) AS filenode", index.schema, index.schema+".memory_units", index.schema+".memory_units_bm25", index.schema+".memory_units_bm25").Scan(&catalog).Error; e != nil {
		return nil, e
	}
	index.SchemaOID, index.TableOID, index.IndexOID, index.Filenode = catalog.SchemaOID, catalog.TableOID, catalog.IndexOID, catalog.Filenode
	if e := evaluationMemoryCatalog(tx, index); e != nil {
		return nil, e
	}
	var stored []CareerEvaluationMemoryUnit
	if e := tx.Table(index.schema + ".memory_units").Order("id").Find(&stored).Error; e != nil {
		return nil, e
	}
	if !reflect.DeepEqual(units, stored) {
		return nil, ErrPrivateKeywordUnavailable
	}
	return index, nil
}

func evaluationMemorySchema(name string) bool {
	if !strings.HasPrefix(name, evaluationMemorySchemaPrefix) {
		return false
	}
	suffix := strings.TrimPrefix(name, evaluationMemorySchemaPrefix)
	if len(suffix) != 32 {
		return false
	}
	id, e := uuid.Parse(suffix)
	return e == nil && id != uuid.Nil && strings.ReplaceAll(id.String(), "-", "") == suffix
}

func evaluationMemoryCatalog(tx *gorm.DB, index *evaluationMemoryIndex) error {
	if index == nil || !evaluationMemorySchema(index.schema) {
		return ErrPrivateKeywordUnavailable
	}
	var valid bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class t JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
 JOIN pg_catalog.pg_index i ON i.indrelid=t.oid JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid JOIN pg_catalog.pg_am a ON a.oid=x.relam
 WHERE n.oid=?::oid AND n.nspname=? AND t.oid=?::oid AND t.relname='memory_units' AND t.relkind='r' AND t.relpersistence='p' AND NOT t.relispartition
 AND x.oid=?::oid AND x.relname='memory_units_bm25' AND x.relnamespace=n.oid AND a.amname='bm25'
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_depend d JOIN pg_catalog.pg_extension e ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=e.oid
 WHERE d.classid='pg_catalog.pg_am'::regclass AND d.objid=a.oid AND d.deptype='e' AND e.extname='pg_search' AND e.extversion='0.25.11')
 AND i.indisvalid AND i.indisready AND i.indislive AND i.indpred IS NULL AND i.indexprs IS NULL AND i.indnkeyatts=2 AND i.indnatts=2
 AND (SELECT array_agg(att.attname::text ORDER BY k.ord) FROM unnest(i.indkey::smallint[]) WITH ORDINALITY AS k(attnum,ord)
 JOIN pg_catalog.pg_attribute att ON att.attrelid=t.oid AND att.attnum=k.attnum)=ARRAY['id','content']::text[]
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) o WHERE o.option_name='key_field' AND o.option_value='id')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_options_to_table(x.reloptions) o WHERE o.option_name='text_fields' AND o.option_value::jsonb#>>'{content,tokenizer,type}'='chinese_lindera')
 AND pg_catalog.pg_relation_filenode(x.oid)=?::oid)`, index.SchemaOID, index.schema, index.TableOID, index.IndexOID, index.Filenode).Scan(&valid).Error
	if e != nil {
		return e
	}
	if !valid {
		return ErrPrivateKeywordUnavailable
	}
	return nil
}

func evaluationMemorySearch(tx *gorm.DB, index *evaluationMemoryIndex, units []CareerEvaluationMemoryUnit, text string, k int, score, operator string) ([]types.CareerEvaluationRankedHit, error) {
	selectScore, e := keywordScoreSelect(score, "c.id")
	if e != nil {
		return nil, ErrPrivateKeywordUnavailable
	}
	match := keywordMatch(text)
	match.SQL = strings.Replace(match.SQL, "|||", "OPERATOR("+operator+".|||)", 1)
	args := append(match.Vars, k)
	var rows []struct {
		ID    int
		Score float64
	}
	e = tx.Raw("SELECT c.id,"+selectScore+" FROM "+index.schema+".memory_units c WHERE "+match.SQL+" ORDER BY score DESC,c.id ASC LIMIT ?", args...).Scan(&rows).Error
	if e != nil {
		return nil, e
	}
	if len(rows) > k {
		return nil, ErrPrivateKeywordUnavailable
	}
	out := []types.CareerEvaluationRankedHit{}
	seen := map[int]bool{}
	for _, r := range rows {
		if r.ID < 1 || r.ID > len(units) || seen[r.ID] || math.IsNaN(r.Score) || math.IsInf(r.Score, 0) {
			return nil, ErrPrivateKeywordUnavailable
		}
		seen[r.ID] = true
		out = append(out, types.CareerEvaluationRankedHit{EvidenceID: units[r.ID-1].EvidenceID, Score: r.Score})
	}
	return out, nil
}

func evaluationMemoryDrop(tx *gorm.DB, index *evaluationMemoryIndex) error {
	if e := evaluationMemoryCatalog(tx, index); e != nil {
		return e
	}
	if e := tx.Exec("DROP TABLE " + index.schema + ".memory_units RESTRICT").Error; e != nil {
		return e
	}
	if e := tx.Exec("DROP SCHEMA " + index.schema + " RESTRICT").Error; e != nil {
		return e
	}
	var present bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_class WHERE oid IN(?::oid,?::oid)) OR EXISTS(SELECT 1 FROM pg_catalog.pg_namespace WHERE oid=?::oid)
 OR to_regclass(?) IS NOT NULL OR to_regclass(?) IS NOT NULL OR to_regnamespace(?) IS NOT NULL`, index.TableOID, index.IndexOID, index.SchemaOID, index.schema+".memory_units", index.schema+".memory_units_bm25", index.schema).Scan(&present).Error
	if e != nil {
		return e
	}
	if present {
		return ErrPrivateKeywordUnavailable
	}
	return tx.Statement.Context.Err()
}
