package postgres

import (
	"context"
	"errors"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
	gormlog "gorm.io/gorm/logger"
	"time"
	"unicode/utf8"
)

var ErrPrivateKeywordUnavailable = errors.New("private native keyword retrieval unavailable")
var ErrPrivateKeywordInput = errors.New("invalid private keyword request")

// This is a partial private adapter, NOT an ordinary RetrieveEngineRepository.
// It has no Save/Move/Index/embedding/public KB API and is never auto-registered.
type CareerPrivateKeywordProvider struct {
	db        *gorm.DB
	authority interfaces.CareerNativePrivateRepository
	enabled   bool
}
type CareerPrivateKeywordConfig struct{ Enabled bool }

func NewCareerPrivateKeywordProvider(db *gorm.DB, authority interfaces.CareerNativePrivateRepository, c CareerPrivateKeywordConfig) *CareerPrivateKeywordProvider {
	return &CareerPrivateKeywordProvider{db: db, authority: authority, enabled: c.Enabled}
}

type PrivateKeywordInspection struct {
	Available                     bool   `json:"available"`
	Reason                        string `json:"reason"`
	NativeVector                  bool   `json:"native_vector"`
	Hybrid                        bool   `json:"hybrid"`
	IndexPublication              bool   `json:"index_publication"`
	scoreFunction, operatorSchema string
}

const privateEncodingSQL = `SELECT current_setting('server_encoding') AS encoding`
const privateExtensionSQL = `SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_extension WHERE extname='pg_search') AS present`
const privateScoreOwnershipSQL = `SELECT EXISTS(
 SELECT 1 FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace
 JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e'
 JOIN pg_catalog.pg_extension e ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=e.oid
 WHERE e.extname='pg_search' AND n.nspname||'.score'=? AND p.proname='score' AND p.prokind='f'
 AND p.pronargs=1 AND p.proargtypes[0]='pg_catalog.anyelement'::regtype AND p.prorettype='pg_catalog.float4'::regtype) AS present`
const privateOperatorSQL = `SELECT n.nspname AS schema_name FROM pg_catalog.pg_operator o
 JOIN pg_catalog.pg_namespace n ON n.oid=o.oprnamespace
 JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e'
 JOIN pg_catalog.pg_extension e ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=e.oid
 WHERE e.extname='pg_search' AND o.oprname='|||' AND n.nspname IN('public','paradedb','pgsearch')
 AND o.oprleft IN('pg_catalog.text'::regtype,'pg_catalog.anyelement'::regtype)
 AND o.oprright='pg_catalog.text'::regtype AND o.oprresult='pg_catalog.bool'::regtype
 ORDER BY CASE n.nspname WHEN 'paradedb' THEN 0 WHEN 'pgsearch' THEN 1 ELSE 2 END LIMIT 1`
const privateIndexSQL = `SELECT EXISTS(
 SELECT 1 FROM pg_catalog.pg_index i
 JOIN pg_catalog.pg_class t ON t.oid=i.indrelid JOIN pg_catalog.pg_namespace n ON n.oid=t.relnamespace
 JOIN pg_catalog.pg_class x ON x.oid=i.indexrelid JOIN pg_catalog.pg_am a ON a.oid=x.relam
 WHERE n.nspname='career_private' AND t.relname='source_chunks' AND a.amname='bm25'
 AND i.indisvalid AND i.indisready AND i.indislive) AS present`

func privateDB(ctx context.Context, db *gorm.DB) *gorm.DB {
	return db.Session(&gorm.Session{Logger: gormlog.Discard}).WithContext(ctx)
}
func (p *CareerPrivateKeywordProvider) Inspect(ctx context.Context) PrivateKeywordInspection {
	if p == nil || !p.enabled {
		return PrivateKeywordInspection{Reason: "disabled"}
	}
	if p.db == nil || p.authority == nil {
		return PrivateKeywordInspection{Reason: "database_unavailable"}
	}
	if ctx == nil {
		return PrivateKeywordInspection{Reason: "database_unavailable"}
	}
	bounded, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	return inspectPrivateKeyword(bounded, p.db)
}
func inspectPrivateKeyword(ctx context.Context, db *gorm.DB) PrivateKeywordInspection {
	result := PrivateKeywordInspection{Reason: "extension_unavailable"}
	if db == nil {
		return result
	}
	db = privateDB(ctx, db)
	var encoding struct{ Encoding string }
	if db.Raw(privateEncodingSQL).Scan(&encoding).Error != nil || encoding.Encoding != "UTF8" {
		result.Reason = "database_encoding_unavailable"
		return result
	}
	var row struct{ Present bool }
	if db.Raw(privateExtensionSQL).Scan(&row).Error != nil || !row.Present {
		return result
	}
	// Reuse native score compatibility resolution without its query-logging entrypoint.
	score, err := (&pgRepository{db: db}).resolveKeywordScoreFunction(ctx)
	if err != nil {
		result.Reason = "score_unavailable"
		return result
	}
	row.Present = false
	if db.Raw(privateScoreOwnershipSQL, score).Scan(&row).Error != nil || !row.Present {
		result.Reason = "score_unavailable"
		return result
	}
	var operator struct{ SchemaName string }
	if db.Raw(privateOperatorSQL).Scan(&operator).Error != nil || (operator.SchemaName != "public" && operator.SchemaName != "paradedb" && operator.SchemaName != "pgsearch") {
		result.Reason = "operator_unavailable"
		return result
	}
	row.Present = false
	if db.Raw(privateIndexSQL).Scan(&row).Error != nil || !row.Present {
		result.Reason = "private_index_unavailable"
		return result
	}
	// A shared BM25 index's corpus statistics can affect private result ranking.
	// Row filtering alone is NOT statistical isolation. No verified owner-isolated
	// index strategy exists in this slice, so no production branch can become ready.
	result.scoreFunction = score
	result.operatorSchema = operator.SchemaName
	result.Reason = "owner_statistics_isolation_unverified"
	return result
}
func (p *CareerPrivateKeywordProvider) Search(ctx context.Context, selections []types.CareerNativeSourceSelection, query string, topK int) ([]PrivateKeywordMatch, error) {
	if p == nil || !p.enabled || p.authority == nil || p.db == nil {
		return nil, ErrPrivateKeywordUnavailable
	}
	scope, scopeErr := types.CareerScopeFromContext(ctx)
	if scopeErr != nil {
		return nil, types.ErrCareerUnauthorized
	}
	if len(selections) == 0 || len(selections) > types.CareerNativePrivateMaxSelection || query == "" || !utf8.ValidString(query) || len(query) > 4096 || topK < 1 || topK > 20 {
		return nil, ErrPrivateKeywordInput
	}
	var result []PrivateKeywordMatch
	called := false
	err := p.authority.WithAuthorizedSources(ctx, selections, func(tx *gorm.DB, sources []types.CareerNativeAuthorizedSource) error {
		called = true
		if tx == nil || tx.Statement == nil || tx.Statement.Context == nil {
			return ErrPrivateKeywordUnavailable
		}
		callbackCtx := tx.Statement.Context
		if len(sources) != len(selections) {
			return ErrPrivateKeywordUnavailable
		}
		if _, e := authorizedSourceMap(scope, sources); e != nil {
			return e
		}
		selected := map[string]int64{}
		for _, s := range selections {
			selected[s.PolicyID] = s.Generation
		}
		for _, s := range sources {
			if selected[s.Policy.ID] != s.Policy.Generation {
				return ErrPrivateKeywordUnavailable
			}
		}
		capability := inspectPrivateKeyword(callbackCtx, tx)
		if !capability.Available {
			return ErrPrivateKeywordUnavailable
		}
		// This dormant pipeline may only be released after real extension and owner
		// statistics isolation validation. Arbitrary authorized views are not public API.
		sql, args, e := privateKeywordQuery(scope, sources, query, topK, capability.scoreFunction, capability.operatorSchema)
		if e != nil {
			return e
		}
		var rows []privateKeywordRow
		if privateDB(callbackCtx, tx).Raw(sql, args...).Scan(&rows).Error != nil {
			return ErrPrivateKeywordUnavailable
		}
		result, e = hydratePrivateKeywords(scope, sources, rows)
		return e
	})
	if err != nil {
		// Preserve only fixed public boundary errors, never driver/parser diagnostics.
		if errors.Is(err, types.ErrCareerUnauthorized) {
			return nil, types.ErrCareerUnauthorized
		}
		if errors.Is(err, types.ErrCareerForbidden) {
			return nil, types.ErrCareerForbidden
		}
		if errors.Is(err, types.ErrCareerNotFound) {
			return nil, types.ErrCareerNotFound
		}
		return nil, ErrPrivateKeywordUnavailable
	}
	if !called {
		return nil, ErrPrivateKeywordUnavailable
	}
	return result, nil
}
