package postgres

import (
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/google/uuid"
	"gorm.io/gorm"
)

// SearchCareerOwnerKeywords is a SQL adapter, not an authorization boundary.
// Only use inside the dedicated repository's source-locked transaction after
// verifying the owner corpus, current publication receipts and catalog identity.
// It shares native score/query/hydration code; ordinary and legacy gates stay put.
func SearchCareerOwnerKeywords(tx *gorm.DB, scope types.CareerScope, sources []types.CareerNativeAuthorizedSource, corpusID, query string, topK int) ([]PrivateKeywordMatch, error) {
	if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
		return nil, ErrPrivateKeywordUnavailable
	}
	if _, e := authorizedSourceMap(scope, sources); e != nil {
		return nil, e
	}
	id, e := uuid.Parse(corpusID)
	if e != nil || id == uuid.Nil || id.String() != corpusID || strings.TrimSpace(query) == "" || !utf8.ValidString(query) || strings.ContainsRune(query, 0) || len(query) > 4096 || topK < 1 || topK > 20 {
		return nil, ErrPrivateKeywordInput
	}
	db := privateDB(tx.Statement.Context, tx)
	score, e := (&pgRepository{db: db}).resolveKeywordScoreFunction(tx.Statement.Context)
	if e != nil {
		return nil, ErrPrivateKeywordUnavailable
	}
	var owned bool
	if db.Raw(privateScoreOwnershipSQL, score).Scan(&owned).Error != nil || !owned {
		return nil, ErrPrivateKeywordUnavailable
	}
	// 0.25.11 installs its ANYELEMENT ||| TEXT operator in pg_catalog. Resolve
	// extension ownership instead of trusting an identically named custom operator.
	var schema string
	e = db.Raw(`SELECT n.nspname FROM pg_catalog.pg_operator o
 JOIN pg_catalog.pg_namespace n ON n.oid=o.oprnamespace
 JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e'
 JOIN pg_catalog.pg_extension ext ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=ext.oid
 WHERE ext.extname='pg_search' AND ext.extversion='0.25.11' AND o.oprname='|||'
 AND n.nspname IN('pg_catalog','paradedb','pgsearch','public') AND o.oprleft IN('pg_catalog.text'::regtype,'pg_catalog.anyelement'::regtype)
 AND o.oprright='pg_catalog.text'::regtype AND o.oprresult='pg_catalog.bool'::regtype
 ORDER BY CASE n.nspname WHEN 'pg_catalog' THEN 0 WHEN 'paradedb' THEN 1 WHEN 'pgsearch' THEN 2 ELSE 3 END LIMIT 1`).Scan(&schema).Error
	if e != nil || (schema != "pg_catalog" && schema != "paradedb" && schema != "pgsearch" && schema != "public") {
		return nil, ErrPrivateKeywordUnavailable
	}
	relation := "career_private.source_" + strings.ReplaceAll(corpusID, "-", "")
	sql, args, e := privateKeywordRelationQuery(scope, sources, query, topK, score, schema, relation, corpusID)
	if e != nil {
		return nil, e
	}
	var rows []privateKeywordRow
	if db.Raw(sql, args...).Scan(&rows).Error != nil {
		return nil, ErrPrivateKeywordUnavailable
	}
	return hydratePrivateKeywords(scope, sources, rows)
}
