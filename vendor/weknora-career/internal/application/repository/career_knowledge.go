package repository

import (
	"context"
	"errors"
	"time"

	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"gorm.io/gorm"
)

type careerKnowledgeRepository struct{ db *gorm.DB }

func NewCareerKnowledgeRepository(db *gorm.DB) interfaces.CareerKnowledgeRepository {
	return &careerKnowledgeRepository{db}
}

func (r *careerKnowledgeRepository) Inspect(ctx context.Context) (*types.CareerKnowledgeCapabilities, error) {
	ctx, cancel := context.WithTimeout(ctx, 5*time.Second)
	defer cancel()
	out := &types.CareerKnowledgeCapabilities{Reason: "schema_unavailable"}
	e := (&careerNativePrivateRepository{r.db}).owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error {
		var schema bool
		if e := tx.Raw(`SELECT to_regclass('career_native_index_corpora') IS NOT NULL
 AND to_regclass('career_native_index_publications') IS NOT NULL AND to_regclass('career_native_index_cleanup') IS NOT NULL
 AND to_regclass('career_native_index_purge_receipts') IS NOT NULL AND to_regclass('career_private.corpus_chunks') IS NOT NULL
 AND to_regclass('career_native_index_heap_states') IS NOT NULL
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid=to_regclass('career_native_index_corpora') AND tgname='career_native_index_heap_created' AND tgenabled<>'D')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid=to_regclass('career_native_index_corpora') AND tgname='career_native_index_rebuilt_receipts' AND tgenabled<>'D')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid=to_regclass('career_native_purge_intents') AND tgname='career_native_index_purge_state_guard' AND tgenabled<>'D')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_trigger WHERE tgrelid=to_regclass('career_native_index_cleanup') AND tgname='career_native_index_cleanup_guard' AND tgenabled<>'D')`).Scan(&schema).Error; e != nil {
			return e
		}
		if !schema {
			return nil
		}
		out.Reason = "engine_unavailable"
		var engine bool
		if e := tx.Raw(`SELECT current_setting('server_encoding')='UTF8' AND EXISTS(SELECT 1 FROM pg_catalog.pg_extension WHERE extname='pg_search' AND extversion='0.25.11')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_am a JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_am'::regclass AND d.objid=a.oid AND d.deptype='e' JOIN pg_catalog.pg_extension e ON d.refobjid=e.oid AND d.refclassid='pg_catalog.pg_extension'::regclass WHERE a.amname='bm25' AND e.extname='pg_search')
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_operator o JOIN pg_catalog.pg_namespace n ON n.oid=o.oprnamespace JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_operator'::regclass AND d.objid=o.oid AND d.deptype='e' JOIN pg_catalog.pg_extension e ON d.refobjid=e.oid AND d.refclassid='pg_catalog.pg_extension'::regclass WHERE e.extname='pg_search' AND n.nspname IN('pg_catalog','paradedb','pgsearch','public') AND o.oprname='|||' AND o.oprright='pg_catalog.text'::regtype AND o.oprleft IN('pg_catalog.text'::regtype,'pg_catalog.anyelement'::regtype))
 AND EXISTS(SELECT 1 FROM pg_catalog.pg_proc p JOIN pg_catalog.pg_namespace n ON n.oid=p.pronamespace JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_proc'::regclass AND d.objid=p.oid AND d.deptype='e' JOIN pg_catalog.pg_extension e ON d.refobjid=e.oid AND d.refclassid='pg_catalog.pg_extension'::regclass WHERE e.extname='pg_search' AND n.nspname IN('paradedb','pgsearch') AND p.proname='score' AND p.pronargs=1 AND p.proargtypes[0]='pg_catalog.anyelement'::regtype AND p.prorettype='pg_catalog.float4'::regtype)`).Scan(&engine).Error; e != nil {
			return e
		}
		if engine {
			out.Available = true
			out.Keyword = true
			out.Reason = "ready"
		}
		return nil
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return out, nil
}

func (r *careerKnowledgeRepository) Sources(ctx context.Context, limit, offset int) ([]types.CareerKnowledgeSource, int64, error) {
	ctx, cancel := context.WithTimeout(ctx, 15*time.Second)
	defer cancel()
	if limit < 1 || limit > 20 || offset < 0 || offset > 10000 {
		return nil, 0, types.ErrCareerNativeInvalid
	}
	result := []types.CareerKnowledgeSource{}
	var total int64
	e := (&careerNativePrivateRepository{r.db}).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		q := documentScope(tx, s).Model(&types.CareerNativePolicy{})
		if e := q.Count(&total).Error; e != nil {
			return e
		}
		var policies []types.CareerNativePolicy
		if e := q.Order("created_at DESC,id DESC").Limit(limit).Offset(offset).Find(&policies).Error; e != nil {
			return e
		}
		for _, p := range policies {
			v, e := knowledgeSourceView(tx, s, &p)
			if e != nil {
				return e
			}
			result = append(result, *v)
		}
		return nil
	})
	if e != nil {
		return nil, 0, nativeIndexSafeError(ctx, e)
	}
	return result, total, nil
}

func (r *careerKnowledgeRepository) Source(ctx context.Context, id string) (*types.CareerKnowledgeSource, error) {
	ctx, cancel := context.WithTimeout(ctx, 10*time.Second)
	defer cancel()
	var result *types.CareerKnowledgeSource
	e := (&careerNativePrivateRepository{r.db}).owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		p, e := nativePolicyFind(tx, s, id)
		if e != nil {
			return e
		}
		result, e = knowledgeSourceView(tx, s, p)
		return e
	})
	if e != nil {
		return nil, nativeIndexSafeError(ctx, e)
	}
	return result, nil
}

func knowledgeSourceView(tx *gorm.DB, s types.CareerScope, p *types.CareerNativePolicy) (*types.CareerKnowledgeSource, error) {
	v := &types.CareerKnowledgeSource{PolicyID: p.ID, Generation: p.Generation, Status: p.Status, Authority: "revoked", IndexState: "cleanup_pending", CreatedAt: p.CreatedAt}
	if p.Status != "active" {
		var intent types.CareerNativePurgeIntent
		if e := documentScope(tx, s).Take(&intent, "policy_id=?", p.ID).Error; e == nil {
			v.IndexState = intent.State
			if intent.State == "pending" {
				v.IndexState = "cleanup_pending"
			}
		} else if !errors.Is(e, gorm.ErrRecordNotFound) {
			return nil, e
		}
		return v, nil
	}
	authorized, e := nativePolicySource(tx, s, p)
	if e != nil {
		if errors.Is(e, types.ErrCareerForbidden) || errors.Is(e, types.ErrCareerNotFound) || errors.Is(e, types.ErrCareerConflict) {
			v.Authority = "expired"
			v.IndexState = "unavailable"
			return v, nil
		}
		return nil, e
	}
	v.Authority = "authorized"
	v.Source = &authorized.Source.Basis
	v.IndexState = "not_published"
	if e := documentScope(tx, s).Table("career_document_versions").Select("title").Where("id=?", v.Source.VersionID).Scan(&v.Title).Error; e != nil {
		return nil, e
	}
	var publication nativeIndexPublication
	e = documentScope(tx, s).Take(&publication, "policy_id=?", p.ID).Error
	if errors.Is(e, gorm.ErrRecordNotFound) {
		return v, nil
	}
	if e != nil {
		return nil, e
	}
	v.IndexState = "unavailable"
	chunks, e := nativeIndexOriginalChunks(*authorized)
	if e != nil {
		return v, nil
	}
	if _, e = nativeIndexReplay(tx, s, authorized, publication, chunks); e != nil {
		if errors.Is(e, types.ErrCareerConflict) || errors.Is(e, types.ErrCareerNotFound) || errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
			return v, nil
		}
		return nil, e
	}
	v.IndexState = "published"
	v.ChunkCount = publication.ChunkCount
	var heapInstalled bool
	if e := tx.Raw("SELECT to_regclass('career_native_index_heap_states') IS NOT NULL").Scan(&heapInstalled).Error; e != nil {
		return nil, e
	}
	if !heapInstalled {
		v.SearchBlocked = true
		return v, nil
	}
	if e := nativeIndexHeapReady(tx, nativeIndexCorpus{ID: publication.CorpusID, TenantID: s.TenantID, SubjectID: s.SubjectID}); e != nil {
		if errors.Is(e, types.ErrCareerNativeIndexUnavailable) {
			v.SearchBlocked = true
			return v, nil
		}
		return nil, e
	}
	if e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_native_purge_intents d JOIN career_native_index_publications p ON p.policy_id=d.policy_id WHERE p.corpus_id=? AND d.state='pending')`, publication.CorpusID).Scan(&v.SearchBlocked).Error; e != nil {
		return nil, e
	}
	return v, nil
}
