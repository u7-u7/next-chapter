package repository

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"reflect"
	"sort"
	"time"
	"unicode/utf8"

	model "github.com/Tencent/WeKnora/internal/application/careeragentmodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerstructure"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/Tencent/WeKnora/internal/types/interfaces"
	"github.com/google/uuid"
	"gorm.io/gorm"
	"gorm.io/gorm/clause"
)

type careerAgentRepository struct{ db *gorm.DB }

func NewCareerAgentRepository(db *gorm.DB) interfaces.CareerAgentRepository {
	return &careerAgentRepository{db}
}
func (r *careerAgentRepository) owned(ctx context.Context, f func(*gorm.DB, types.CareerScope) error) error {
	return (&careerEmbeddingRepository{r.db}).owned(ctx, f)
}
func (r *careerAgentRepository) Available(ctx context.Context) error {
	return r.owned(ctx, func(tx *gorm.DB, _ types.CareerScope) error {
		var ok bool
		e := tx.Raw("SELECT to_regclass('career_agent_sessions') IS NOT NULL AND to_regclass('career_agent_steps') IS NOT NULL AND to_regclass('career_agent_sources') IS NOT NULL AND to_regclass('career_agent_receipts') IS NOT NULL").Scan(&ok).Error
		if e != nil {
			return e
		}
		if !ok {
			return types.ErrCareerNativeIndexUnavailable
		}
		return nil
	})
}
func agentSessionFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerAgentSessionRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerAgentSessionRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func agentStepFind(tx *gorm.DB, s types.CareerScope, id string) (*types.CareerAgentStepRecord, error) {
	if !structureID(id) {
		return nil, types.ErrCareerNotFound
	}
	var row types.CareerAgentStepRecord
	e := documentScope(tx, s).Clauses(clause.Locking{Strength: "UPDATE"}).Take(&row, "id=?", id).Error
	if e != nil {
		return nil, structureNotFound(e)
	}
	return &row, nil
}
func agentQuota(tx *gorm.DB, s types.CareerScope, extra int) error {
	var size int64
	e := tx.Raw(`SELECT coalesce((SELECT sum(octet_length(base_state_json)+octet_length(state_json)) FROM career_agent_sessions WHERE tenant_id=? AND subject_id=?),0)+coalesce((SELECT sum(octet_length(snapshot_json)+octet_length(messages_json)+coalesce(octet_length(output_json),0)+coalesce(octet_length(observed_json),0)) FROM career_agent_steps WHERE tenant_id=? AND subject_id=?),0)`, s.TenantID, s.SubjectID, s.TenantID, s.SubjectID).Scan(&size).Error
	if e != nil {
		return e
	}
	if size+int64(extra) > 32*1024*1024 {
		return types.ErrCareerNativeLimit
	}
	return nil
}

func agentOriginalSources(tx *gorm.DB, s types.CareerScope, pins []careeragent.Source) (map[string]*types.CareerNativeAuthorizedSource, error) {
	ordered := append([]careeragent.Source(nil), pins...)
	sort.Slice(ordered, func(i, j int) bool { return ordered[i].PolicyID < ordered[j].PolicyID })
	sources := map[string]*types.CareerNativeAuthorizedSource{}
	for _, pin := range ordered {
		v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: pin.PolicyID, Generation: pin.Generation})
		if e != nil {
			return nil, e
		}
		if !reflect.DeepEqual(v.Source.Basis, pin.Basis) || utf8.RuneCountInString(v.Source.Text) != pin.Runes {
			return nil, types.ErrCareerConflict
		}
		sources[pin.PolicyID] = v
	}
	return sources, nil
}
func agentOriginalHits(sources map[string]*types.CareerNativeAuthorizedSource, hits []careeragent.Hit) ([]careeragent.Hit, error) {
	out := make([]careeragent.Hit, 0, len(hits))
	for _, h := range hits {
		v := sources[h.Citation.PolicyID]
		if v == nil || h.Citation.Generation != 1 || !reflect.DeepEqual(v.Source.Basis, h.Citation.Source) {
			return nil, types.ErrCareerConflict
		}
		e := h.Citation.Evidence
		located, err := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: e.Start, End: e.End}})
		if err != nil || len(located) != 1 || located[0].Quote != e.Quote || located[0].QuoteSHA256 != e.QuoteSHA256 {
			return nil, types.ErrCareerConflict
		}
		h.Citation.Evidence = located[0]
		out = append(out, h)
	}
	return out, nil
}
func agentRebuild(tx *gorm.DB, s types.CareerScope, state careeragent.State) (*careeragent.Prepared, map[string]*types.CareerNativeAuthorizedSource, error) {
	if _, e := careeragent.Prepare(state); e != nil {
		return nil, nil, types.ErrCareerConflict
	}
	sources, e := agentOriginalSources(tx, s, state.Sources)
	if e != nil {
		return nil, nil, e
	}
	for i := range state.Observations {
		hits, e := agentOriginalHits(sources, state.Observations[i].Hits)
		if e != nil {
			return nil, nil, e
		}
		state.Observations[i].Hits = hits
	}
	p, e := careeragent.Prepare(state)
	if e != nil {
		return nil, nil, types.ErrCareerConflict
	}
	return p, sources, nil
}
func agentCurrent(tx *gorm.DB, s types.CareerScope, row *types.CareerAgentSessionRecord) (*careeragent.Prepared, map[string]*types.CareerNativeAuthorizedSource, error) {
	base, e := careeragent.ParseState(row.BaseStateJSON)
	if e != nil || len(base.State().Observations) != 0 {
		return nil, nil, types.ErrCareerConflict
	}
	current, e := careeragent.ParseState(row.StateJSON)
	if e != nil {
		return nil, nil, types.ErrCareerConflict
	}
	a, b := base.State(), current.State()
	if a.Question != row.Question || b.Question != a.Question || !reflect.DeepEqual(a.Sources, b.Sources) || !reflect.DeepEqual(a.QueryIDs, b.QueryIDs) || row.SourceCount != len(a.Sources) {
		return nil, nil, types.ErrCareerConflict
	}
	var deps []types.CareerAgentSessionSource
	if e = documentScope(tx, s).Where("session_id=?", row.ID).Find(&deps).Error; e != nil {
		return nil, nil, e
	}
	if len(deps) != len(a.Sources) {
		return nil, nil, types.ErrCareerConflict
	}
	for _, dep := range deps {
		found := false
		for _, pin := range a.Sources {
			if pin.PolicyID == dep.PolicyID && pin.Generation == dep.Generation {
				found = true
				break
			}
		}
		if !found {
			return nil, nil, types.ErrCareerConflict
		}
	}
	return agentRebuild(tx, s, b)
}
func agentWire(d *model.Disclosure) []byte {
	messages := make([]types.CareerAnswerWireMessage, 0, len(d.Messages))
	for _, m := range d.Messages {
		messages = append(messages, types.CareerAnswerWireMessage{Role: m.Role, Content: m.Content})
	}
	raw, _ := json.Marshal(messages)
	return raw
}

func agentArgumentsEqual(a, b json.RawMessage) bool {
	// Marshaling the validated transcript compacts RawMessage whitespace.
	// Compare that representation without modifying the saved model response.
	x, e := json.Marshal(a)
	y, other := json.Marshal(b)
	return e == nil && other == nil && bytes.Equal(x, y)
}
func agentStepPrepared(tx *gorm.DB, s types.CareerScope, session *types.CareerAgentSessionRecord, step *types.CareerAgentStepRecord, currentProtocol bool) (*careeragent.Prepared, error) {
	parsed, e := careeragent.ParseState(step.SnapshotJSON)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	p, _, e := agentRebuild(tx, s, parsed.State())
	if e != nil {
		return nil, e
	}
	current, e := careeragent.ParseState(session.StateJSON)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	a, b := p.State(), current.State()
	if step.SessionID != session.ID || step.ModelID != session.ModelID || a.Question != b.Question || !reflect.DeepEqual(a.Sources, b.Sources) || !reflect.DeepEqual(a.QueryIDs, b.QueryIDs) || step.Number != len(a.Observations)+1 || len(a.Observations) > len(b.Observations) || !reflect.DeepEqual(a.Observations, b.Observations[:len(a.Observations)]) {
		return nil, types.ErrCareerConflict
	}
	d, e := model.BuildDisclosure(p)
	if e != nil || d.PayloadDigest != step.PayloadDigest || d.EvidenceDigest != step.EvidenceDigest {
		return nil, types.ErrCareerConflict
	}
	if currentProtocol && (d.ProtocolDigest != step.ProtocolDigest || !reflect.DeepEqual(agentWire(d), step.MessagesJSON)) {
		return nil, types.ErrCareerConflict
	}
	return p, nil
}

func (r *careerAgentRepository) Create(ctx context.Context, in types.CareerAgentCreate) (*types.CareerAgentSessionRecord, error) {
	if !intentText(in.ModelID, 256) || len(in.Selections) < 1 || len(in.Selections) > 20 || in.QueryIDs == nil || len(in.QueryIDs) > 20 {
		return nil, types.ErrCareerNativeInvalid
	}
	var out *types.CareerAgentSessionRecord
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		state := careeragent.State{Question: in.Question, Sources: []careeragent.Source{}, QueryIDs: append([]string{}, in.QueryIDs...), Observations: []careeragent.Observation{}}
		seen := map[string]bool{}
		for _, selected := range in.Selections {
			if selected.Generation != 1 || seen[selected.PolicyID] {
				return types.ErrCareerNativeInvalid
			}
			seen[selected.PolicyID] = true
			v, e := nativeIndexAuthorized(tx, s, types.CareerNativeIndexPublish{PolicyID: selected.PolicyID, Generation: 1})
			if e != nil {
				return e
			}
			state.Sources = append(state.Sources, careeragent.Source{PolicyID: selected.PolicyID, Generation: 1, Basis: v.Source.Basis, Runes: utf8.RuneCountInString(v.Source.Text)})
		}
		for _, id := range state.QueryIDs {
			q, e := vectorQueryFind(tx, s, id)
			if e != nil {
				return e
			}
			if q.Status != "succeeded" {
				return types.ErrCareerConflict
			}
			views, e := vectorQuerySources(tx, s, q, false)
			if e != nil {
				return e
			}
			for _, v := range views {
				if !seen[v.Policy.ID] {
					return types.ErrCareerConflict
				}
			}
		}
		p, e := careeragent.Prepare(state)
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		raw, e := json.Marshal(p.State())
		if e != nil {
			return types.ErrCareerNativeInvalid
		}
		var count int64
		if e = documentScope(tx, s).Model(&types.CareerAgentSessionRecord{}).Count(&count).Error; e != nil {
			return e
		}
		if count >= 200 {
			return types.ErrCareerNativeLimit
		}
		if e = agentQuota(tx, s, 2*len(raw)); e != nil {
			return e
		}
		now, e := careerPreferenceTime(tx, time.Time{})
		if e != nil {
			return e
		}
		row := types.CareerAgentSessionRecord{ID: uuid.NewString(), TenantID: s.TenantID, SubjectID: s.SubjectID, Question: in.Question, ModelID: in.ModelID, SourceCount: len(state.Sources), Revision: 1, Status: "open", BaseStateJSON: raw, StateJSON: append([]byte(nil), raw...), CreatedAt: now, UpdatedAt: now}
		if e = tx.Create(&row).Error; e != nil {
			return e
		}
		for _, pin := range state.Sources {
			dep := types.CareerAgentSessionSource{SessionID: row.ID, PolicyID: pin.PolicyID, TenantID: s.TenantID, SubjectID: s.SubjectID, Generation: 1}
			if e = tx.Create(&dep).Error; e != nil {
				return e
			}
		}
		if _, _, e = agentCurrent(tx, s, &row); e != nil {
			return e
		}
		out = &row
		return nil
	})
	return out, e
}
func agentSessionUpdate(tx *gorm.DB, row *types.CareerAgentSessionRecord, values map[string]any) error {
	values["updated_at"] = gorm.Expr("clock_timestamp()")
	if e := tx.Model(row).Updates(values).Error; e != nil {
		return e
	}
	// Reload gives the exact persisted revision, head and state for final checks.
	return tx.Take(row, "id=?", row.ID).Error
}
func agentTerminal(tx *gorm.DB, session *types.CareerAgentSessionRecord, step *types.CareerAgentStepRecord, status, code string) error {
	if step.Status != "sending" && step.Status != "tool_pending" {
		return nil
	}
	if e := tx.Model(step).Updates(map[string]any{"status": status, "error_code": code, "completed_at": gorm.Expr("clock_timestamp()")}).Error; e != nil {
		return e
	}
	return agentSessionUpdate(tx, session, map[string]any{"status": status, "revision": session.Revision + 1})
}
func agentExpire(tx *gorm.DB, s types.CareerScope, session *types.CareerAgentSessionRecord) error {
	if session.HeadStepID == nil || session.Status != "sending" && session.Status != "tool_pending" {
		return nil
	}
	step, e := agentStepFind(tx, s, *session.HeadStepID)
	if e != nil {
		return e
	}
	now, e := careerPreferenceTime(tx, time.Time{})
	if e != nil {
		return e
	}
	if step.DeadlineAt == nil || !now.Before(*step.DeadlineAt) {
		return agentTerminal(tx, session, step, "unknown", "expired")
	}
	return nil
}
func agentBundle(tx *gorm.DB, s types.CareerScope, session *types.CareerAgentSessionRecord) (*types.CareerAgentBundle, error) {
	p, sources, e := agentCurrent(tx, s, session)
	if e != nil {
		return nil, e
	}
	out := &types.CareerAgentBundle{Session: session, Steps: []types.CareerAgentStepRecord{}, Citations: []types.CareerNativeIndexHit{}}
	if e = documentScope(tx, s).Where("session_id=?", session.ID).Order("created_at,id").Find(&out.Steps).Error; e != nil {
		return nil, e
	}
	observed := 0
	var head *types.CareerAgentStepRecord
	for i := range out.Steps {
		step := &out.Steps[i]
		if session.HeadStepID != nil && step.ID == *session.HeadStepID {
			head = step
		}
		prepared, e := agentStepPrepared(tx, s, session, step, false)
		if e != nil {
			return nil, e
		}
		if len(step.OutputJSON) == 0 {
			continue
		}
		a, e := prepared.Parse(step.OutputJSON)
		if e != nil {
			return nil, types.ErrCareerConflict
		}
		if step.Status == "succeeded" && step.Outcome == "" && a.Answer == nil {
			return nil, types.ErrCareerConflict
		}
		if step.Outcome != "" {
			var hits []careeragent.Hit
			if careerjson.Decode(step.ObservedJSON, 1024*1024, &hits) != nil || hits == nil || step.Number > len(p.State().Observations) {
				return nil, types.ErrCareerConflict
			}
			rebuilt, e := agentOriginalHits(sources, hits)
			if e != nil {
				return nil, e
			}
			obs := p.State().Observations[step.Number-1]
			if a.Tool != obs.Tool || !agentArgumentsEqual(a.Arguments, obs.Arguments) || obs.Outcome != step.Outcome || !reflect.DeepEqual(obs.Hits, rebuilt) {
				return nil, types.ErrCareerConflict
			}
			observed++
		}
		if session.HeadStepID != nil && step.ID == *session.HeadStepID && step.Status == "succeeded" && a.Answer != nil {
			if session.Status != a.Answer.Status && !(session.Status == "answered" && a.Answer.Status == "answered") {
				return nil, types.ErrCareerConflict
			}
			for _, claim := range a.Answer.Claims {
				for _, ref := range claim.Citations {
					var n int
					if _, e := fmt.Sscanf(ref.CandidateID, "c%d", &n); e != nil || n < 1 || n > len(a.Evidence) {
						return nil, types.ErrCareerConflict
					}
					h := a.Evidence[n-1]
					v := sources[h.PolicyID]
					located, e := careerstructure.LocateEvidence(v.Source.Basis, v.Source.Text, v.Source.Blocks, []types.CareerStructureEvidenceInput{{Start: ref.Start, End: ref.End}})
					if e != nil || len(located) != 1 || located[0].Quote != ref.Quote {
						return nil, types.ErrCareerConflict
					}
					h.Evidence = located[0]
					out.Citations = append(out.Citations, h)
				}
			}
		}
	}
	if observed != len(p.State().Observations) {
		return nil, types.ErrCareerConflict
	}
	// Stored row labels are not sufficient proof of an executable head or a
	// completed answer. Reconcile them against the append-only transcript.
	if session.HeadStepID == nil {
		if len(out.Steps) != 0 || len(p.State().Observations) != 0 || session.Status != "open" && session.Status != "cancelled" {
			return nil, types.ErrCareerConflict
		}
	} else {
		if head == nil {
			return nil, types.ErrCareerConflict
		}
		switch session.Status {
		case "open":
			if !(head.Status == "awaiting_consent" && agentHead(session, head)) && !(head.Status == "succeeded" && head.Outcome != "") {
				return nil, types.ErrCareerConflict
			}
		case "sending", "tool_pending":
			if head.Status != session.Status || !agentHead(session, head) {
				return nil, types.ErrCareerConflict
			}
		case "answered", "insufficient_evidence":
			if head.Status != "succeeded" || head.Outcome != "" || len(head.OutputJSON) == 0 || session.Revision != head.SessionRevision+1 {
				return nil, types.ErrCareerConflict
			}
		case "unknown":
			if head.Status != "unknown" {
				return nil, types.ErrCareerConflict
			}
		case "cancelled":
			if head.Status != "cancelled" && !(head.Status == "succeeded" && head.Outcome != "") {
				return nil, types.ErrCareerConflict
			}
		default:
			return nil, types.ErrCareerConflict
		}
	}
	return out, nil
}
func (r *careerAgentRepository) Get(ctx context.Context, id string) (*types.CareerAgentBundle, error) {
	var out *types.CareerAgentBundle
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		row, e := agentSessionFind(tx, s, id)
		if e != nil {
			return e
		}
		if e = agentExpire(tx, s, row); e != nil {
			return e
		}
		out, e = agentBundle(tx, s, row)
		return e
	})
	return out, e
}
func (r *careerAgentRepository) Recent(ctx context.Context) ([]types.CareerAgentSessionRecord, error) {
	out := []types.CareerAgentSessionRecord{}
	e := r.owned(ctx, func(tx *gorm.DB, s types.CareerScope) error {
		var rows []types.CareerAgentSessionRecord
		if e := documentScope(tx, s).Order("created_at DESC,id").Limit(20).Find(&rows).Error; e != nil {
			return e
		}
		for i := range rows {
			row := &rows[i]
			if e := agentExpire(tx, s, row); e != nil {
				return e
			}
			if _, e := agentBundle(tx, s, row); e != nil {
				return e
			}
			out = append(out, *row)
		}
		return nil
	})
	return out, e
}
