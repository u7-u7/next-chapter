package repository

import (
	"context"
	"errors"
	"fmt"
	"math"
	"sort"
	"time"

	"github.com/Tencent/WeKnora/internal/application/repository/retriever/postgres"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type vectorSourceRow struct {
	SpanStart, SpanEnd int
	ChunkSHA256        string
}

func vectorSourceChunks(tx *gorm.DB, s types.CareerScope, views []types.CareerNativeAuthorizedSource, digest string, dimension int) (map[string][]nativeIndexChunk, error) {
	all := map[string][]nativeIndexChunk{}
	for _, v := range views {
		_, expected, e := embeddingSource(tx, s, v.Policy.ID, v.Policy.Generation)
		if e != nil {
			return nil, e
		}
		var rows []vectorSourceRow
		e = tx.Raw(`SELECT v.span_start,v.span_end,v.chunk_sha256 FROM career_private.embedding_vectors v JOIN career_embedding_runs r ON r.intent_id=v.intent_id AND r.tenant_id=v.tenant_id AND r.subject_id=v.subject_id
 WHERE v.tenant_id=? AND v.subject_id=? AND v.policy_id=? AND v.generation=? AND v.model_digest=? AND v.dimensions=? AND r.status='succeeded' ORDER BY v.span_start`, s.TenantID, s.SubjectID, v.Policy.ID, v.Policy.Generation, digest, dimension).Scan(&rows).Error
		if e != nil {
			return nil, e
		}
		if len(rows) != len(expected) {
			return nil, types.ErrCareerConflict
		}
		for i, row := range rows {
			c := expected[i]
			if row.SpanStart != c.SpanStart || row.SpanEnd != c.SpanEnd || row.ChunkSHA256 != c.ChunkSHA256 {
				return nil, types.ErrCareerConflict
			}
		}
		all[v.Policy.ID] = expected
	}
	return all, nil
}

type privateVectorCandidate struct {
	PolicyID           string
	SpanStart, SpanEnd int
	ChunkSHA256        string
	Distance           float64
}

func vectorCandidates(tx *gorm.DB, s types.CareerScope, row *types.CareerVectorQuery, views []types.CareerNativeAuthorizedSource) ([]postgres.PrivateKeywordMatch, error) {
	var count int64
	if e := tx.Table("career_private.query_vectors").Where("query_id=? AND tenant_id=? AND subject_id=? AND model_digest=? AND dimensions=?", row.ID, s.TenantID, s.SubjectID, row.ModelDigest, row.Dimensions).Count(&count).Error; e != nil {
		return nil, e
	}
	if count != 1 {
		return nil, types.ErrCareerNativeIndexUnavailable
	}
	ids := make([]string, len(views))
	for i, v := range views {
		ids[i] = v.Policy.ID
	}
	// Exact scan: materialize only this owner's selected, complete model space
	// before distance/order/limit. No shared ANN candidate set or corpus statistics.
	var candidates []privateVectorCandidate
	e := tx.Raw(`WITH selected AS MATERIALIZED (
 SELECT v.* FROM career_private.embedding_vectors v JOIN career_embedding_runs r ON r.intent_id=v.intent_id AND r.tenant_id=v.tenant_id AND r.subject_id=v.subject_id
 WHERE v.tenant_id=? AND v.subject_id=? AND v.policy_id IN ? AND v.generation=1 AND v.model_digest=? AND v.dimensions=? AND r.status='succeeded')
 SELECT v.policy_id,v.span_start,v.span_end,v.chunk_sha256,v.embedding OPERATOR(public.<=>) q.embedding AS distance FROM selected v
 CROSS JOIN career_private.query_vectors q WHERE q.query_id=? AND q.tenant_id=? AND q.subject_id=? AND q.model_digest=? AND q.dimensions=?
 ORDER BY distance,v.policy_id,v.span_start,v.span_end LIMIT 20`, s.TenantID, s.SubjectID, ids, row.ModelDigest, row.Dimensions, row.ID, s.TenantID, s.SubjectID, row.ModelDigest, row.Dimensions).Scan(&candidates).Error
	if e != nil {
		return nil, e
	}
	quotes := map[string]string{}
	for _, v := range views {
		chunks, e := nativeIndexOriginalChunks(v)
		if e != nil {
			return nil, e
		}
		for _, c := range chunks {
			quotes[vectorRangeKey(c.PolicyID, c.SpanStart, c.SpanEnd)] = c.Content
		}
	}
	out := make([]postgres.PrivateKeywordMatch, 0, len(candidates))
	for _, c := range candidates {
		quote, ok := quotes[vectorRangeKey(c.PolicyID, c.SpanStart, c.SpanEnd)]
		if !ok || structureDigest(quote) != c.ChunkSHA256 || math.IsNaN(c.Distance) || math.IsInf(c.Distance, 0) || c.Distance < -0.000001 || c.Distance > 2.000001 {
			return nil, types.ErrCareerNativeIndexUnavailable
		}
		out = append(out, postgres.PrivateKeywordMatch{PolicyID: c.PolicyID, Generation: 1, Start: int64(c.SpanStart), End: int64(c.SpanEnd), Quote: quote, Score: 1 - math.Max(0, math.Min(2, c.Distance))})
	}
	return out, nil
}
func vectorRangeKey(policy string, start, end int) string {
	return fmt.Sprintf("%s:%d:%d", policy, start, end)
}

type vectorRanked struct {
	match  postgres.PrivateKeywordMatch
	vr, kr *int
	vs, ks *float64
	score  float64
}

func vectorFuse(vectors, keywords []postgres.PrivateKeywordMatch, hybrid bool, topK int) []vectorRanked {
	rows := map[string]*vectorRanked{}
	add := func(matches []postgres.PrivateKeywordMatch, vector bool) {
		for i, m := range matches {
			key := vectorRangeKey(m.PolicyID, int(m.Start), int(m.End))
			r := rows[key]
			if r == nil {
				r = &vectorRanked{match: m}
				rows[key] = r
			}
			rank, score := i+1, m.Score
			if vector {
				r.vr = &rank
				r.vs = &score
			} else {
				r.kr = &rank
				r.ks = &score
			}
			if hybrid {
				r.score += 1 / float64(60+rank)
			} else {
				r.score = score
			}
		}
	}
	add(vectors, true)
	if hybrid {
		add(keywords, false)
	}
	out := make([]vectorRanked, 0, len(rows))
	for _, r := range rows {
		r.match.Score = r.score
		out = append(out, *r)
	}
	sort.Slice(out, func(i, j int) bool {
		a, b := out[i], out[j]
		if a.score != b.score {
			return a.score > b.score
		}
		if a.match.PolicyID != b.match.PolicyID {
			return a.match.PolicyID < b.match.PolicyID
		}
		if a.match.Start != b.match.Start {
			return a.match.Start < b.match.Start
		}
		return a.match.End < b.match.End
	})
	return out[:min(topK, len(out))]
}
func (r *careerVectorQueryRepository) Result(ctx context.Context, id, digest string) (*types.CareerVectorQueryResult, error) {
	var out *types.CareerVectorQueryResult
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := vectorQueryFind(tx, s, id)
		if e != nil {
			return e
		}
		v, e := vectorQueryView(tx, s, row)
		if e != nil {
			return e
		}
		out = &types.CareerVectorQueryResult{Query: *v, Reason: row.Status, CandidateLimit: 20, Ranking: "vector_cosine_v1", Hits: []types.CareerVectorHit{}}
		if row.Mode == "hybrid" {
			out.Ranking = "hybrid_rrf_60_v1"
		}
		if row.Status != "succeeded" {
			return nil
		}
		if row.ModelDigest != digest {
			out.Reason = "model_changed"
			return nil
		}
		views, e := vectorQuerySources(tx, s, row, true)
		if e != nil {
			return e
		}
		vectors, e := vectorCandidates(tx, s, row, views)
		if e != nil {
			return e
		}
		var keywords []postgres.PrivateKeywordMatch
		if row.Mode == "hybrid" {
			c, e := nativeIndexSearchCorpus(tx, s, views)
			if e != nil {
				return e
			}
			keywords, e = postgres.SearchCareerOwnerKeywords(tx, s, views, c.ID, row.QueryText, 20)
			if e != nil {
				return types.ErrCareerNativeIndexUnavailable
			}
		}
		ranked := vectorFuse(vectors, keywords, row.Mode == "hybrid", row.TopK)
		matches := make([]postgres.PrivateKeywordMatch, len(ranked))
		for i, v := range ranked {
			matches[i] = v.match
		}
		citations, e := nativeIndexCitations(views, matches)
		if e != nil {
			return e
		}
		for i, c := range citations {
			v := ranked[i]
			out.Hits = append(out.Hits, types.CareerVectorHit{Citation: c, VectorRank: v.vr, CosineSimilarity: v.vs, KeywordRank: v.kr, KeywordScore: v.ks})
		}
		if _, e = vectorQuerySources(tx, s, row, true); e != nil {
			return e
		}
		out.Available = true
		out.Reason = "ready"
		return nil
	})
	if e != nil && out != nil && (errors.Is(e, types.ErrCareerNativeIndexUnavailable) || errors.Is(e, types.ErrCareerConflict)) {
		out.Available = false
		out.Reason = "retrieval_unavailable"
		out.Hits = []types.CareerVectorHit{}
		return out, nil
	}
	return out, e
}
func (r *careerVectorQueryRepository) Progress(ctx context.Context, policy, model, digest string, batchSize int) (*types.CareerEmbeddingProgress, error) {
	if !structureID(policy) || (digest != "" && !validExtractionDigest(digest)) || (model != "" && !intentText(model, 256)) || batchSize < 1 || batchSize > 20 {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerEmbeddingProgress
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		if e := embeddingAvailable(tx); e != nil {
			return e
		}
		_, chunks, e := embeddingSource(tx, s, policy, 1)
		if e != nil {
			return e
		}
		var stored []vectorSourceRow
		if e = tx.Table("career_private.embedding_vectors").Select("span_start,span_end,chunk_sha256").Where("tenant_id=? AND subject_id=? AND policy_id=? AND generation=1 AND model_digest=?", s.TenantID, s.SubjectID, policy, digest).Find(&stored).Error; e != nil {
			return e
		}
		seen := map[int]vectorSourceRow{}
		for _, v := range stored {
			seen[v.SpanStart] = v
		}
		out = &types.CareerEmbeddingProgress{Available: digest != "", Reason: "ready", PolicyID: policy, ModelID: model, BatchSize: batchSize, TotalChunks: len(chunks), Runs: []types.CareerEmbeddingRunView{}}
		if digest == "" {
			out.Reason = "model_unavailable"
		}
		for i, c := range chunks {
			v, ok := seen[c.SpanStart]
			if ok && v.SpanEnd == c.SpanEnd && v.ChunkSHA256 == c.ChunkSHA256 {
				out.IndexedChunks++
			} else if digest != "" && out.NextOffset == nil {
				n := (i / batchSize) * batchSize
				out.NextOffset = &n
			}
		}
		var runs []types.CareerEmbeddingRun
		history := tx.Model(&types.CareerEmbeddingRun{}).Joins("JOIN career_embedding_intents i ON i.id=career_embedding_runs.intent_id AND i.tenant_id=career_embedding_runs.tenant_id AND i.subject_id=career_embedding_runs.subject_id").Where("career_embedding_runs.tenant_id=? AND career_embedding_runs.subject_id=? AND i.policy_id=?", s.TenantID, s.SubjectID, policy)
		if model != "" {
			history = history.Where("i.model_id=?", model)
		}
		if e = history.Order("career_embedding_runs.send_consumed_at DESC,career_embedding_runs.id").Limit(20).Find(&runs).Error; e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		for i := range runs {
			if runs[i].Status == "sending" && !now.Before(runs[i].DeadlineAt) {
				if e = embeddingUnknown(tx, &runs[i], "expired"); e != nil {
					return e
				}
			}
			v, e := embeddingRunView(tx, s, &runs[i])
			if e != nil {
				return e
			}
			out.Runs = append(out.Runs, *v)
		}
		return nil
	})
	return out, e
}
