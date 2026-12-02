package repository

// All helpers require the canonical owner transaction. They neither create an
// authorization from a public DTO nor call an external provider.
import (
	"encoding/json"
	"errors"
	"reflect"
	"sort"
	"time"

	domain "github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

type careerContextDisclosure struct {
	IntentID  string `gorm:"type:uuid;primaryKey"`
	SessionID string
	TenantID  uint64
	SubjectID string
	Content   types.CareerInterviewDisclosureSnapshot `gorm:"serializer:json;type:jsonb"`
	ByteSize  int64
	CreatedAt time.Time
}

func (careerContextDisclosure) TableName() string { return "career_interview_intent_disclosures" }

type careerContextLink struct {
	IntentID       string `gorm:"-"`
	RunID          string `gorm:"-"`
	SessionID      string
	TenantID       uint64
	SubjectID      string
	MemoryID       string
	MemoryRevision int64
	Selected       bool
}
type careerPublishedMemory struct {
	SessionID      string
	TenantID       uint64
	SubjectID      string
	MemoryID       string
	MemoryRevision int64
	RunID          string
	MessageID      *string
	CreatedAt      time.Time
}

func (careerPublishedMemory) TableName() string { return "career_interview_session_memory_links" }

func careerInterviewMemoryContext(tx *gorm.DB, s types.CareerScope, sessionID string, selected []types.CareerInterviewMemorySelection) (*types.CareerInterviewMemoryContext, error) {
	return careerInterviewMemoryContextMode(tx, s, sessionID, selected, true)
}
func careerInterviewMemoryContextMode(tx *gorm.DB, s types.CareerScope, sessionID string, selected []types.CareerInterviewMemorySelection, fresh bool) (*types.CareerInterviewMemoryContext, error) {
	if e := careerContextPostgres(tx); e != nil {
		return nil, e
	}

	if len(selected) > types.CareerMemoryContextMaxSelected {
		return nil, types.ErrCareerMemoryContextLimit
	}
	session, e := interviewFind(tx, s, sessionID)
	if e != nil {
		return nil, e
	}
	if _, e = interviewSources(tx, s, session.Basis); e != nil {
		return nil, e
	}
	var links []careerPublishedMemory
	if e = documentScope(tx, s).Where("session_id=?", sessionID).Order("memory_id,memory_revision,run_id").Limit(1025).Find(&links).Error; e != nil {
		return nil, e
	}
	if len(links) > types.CareerMemoryContextMaxGraphEdges {
		return nil, types.ErrCareerMemoryContextLimit
	}
	if len(selected) == 0 && len(links) == 0 {
		return nil, nil
	}
	out := &types.CareerInterviewMemoryContext{ProtocolVersion: types.CareerMemoryContextProtocolVersion, Selected: []types.CareerInterviewSelectedMemory{}, Historical: []types.CareerInterviewHistoricalMemory{}}
	sels := append([]types.CareerInterviewMemorySelection(nil), selected...)
	sort.Slice(sels, func(i, j int) bool { return sels[i].MemoryID < sels[j].MemoryID })
	seen := map[string]bool{}
	for _, v := range sels {
		if seen[v.MemoryID] || v.ExpectedRevision < 1 {
			return nil, types.ErrCareerMemoryContextChanged
		}
		seen[v.MemoryID] = true
		row, e := memoryFind(tx, s, v.MemoryID)
		if e != nil {
			return nil, e
		}
		m, e := memoryRead(tx, s, row, v.ExpectedRevision)
		if e != nil {
			return nil, e
		}
		if row.CurrentRevision != v.ExpectedRevision || m.Status != types.CareerMemoryConfirmed || m.ConfirmedRevision == nil || *m.ConfirmedRevision != v.ExpectedRevision || m.SourceState.Changed || m.SourceState.CheckinRevoked {
			return nil, types.ErrCareerMemoryContextChanged
		}
		now, e := projectionNow(tx)
		if e != nil {
			return nil, e
		}
		if e = domain.CanUse(&m.CareerMemorySnapshot, "interview_practice", now); e != nil {
			return nil, e
		}
		grant, e := interviewRecallSelection(tx, s, v, fresh)
		if e != nil {
			return nil, e
		}
		out.Selected = append(out.Selected, types.CareerInterviewSelectedMemory{MemoryID: row.ID, Revision: v.ExpectedRevision, Kind: m.Kind, Content: m.Content, SourceEvidence: m.SourceEvidence, Recall: grant, UsagePolicy: m.UsagePolicy})
	}
	by := map[string]int{}
	for _, l := range links {
		key := l.MemoryID + "/" + stringRevision(l.MemoryRevision)
		n, ok := by[key]
		if !ok {
			row, e := memoryFind(tx, s, l.MemoryID)
			if e != nil {
				return nil, e
			}
			old, e := memoryRead(tx, s, row, l.MemoryRevision)
			if e != nil {
				return nil, e
			}
			current, e := memoryRead(tx, s, row, 0)
			if e != nil {
				return nil, e
			}
			if old.Status != types.CareerMemoryConfirmed || old.ConfirmedRevision == nil || *old.ConfirmedRevision != l.MemoryRevision {
				return nil, types.ErrCareerConflict
			}
			now, e := projectionNow(tx)
			if e != nil {
				return nil, e
			}
			if row.CurrentRevision != l.MemoryRevision || current.SourceState.Changed || current.SourceState.CheckinRevoked {
				return nil, types.ErrCareerMemoryContextChanged
			}
			if e = domain.CanUse(&old.CareerMemorySnapshot, "interview_practice", now); e != nil {
				return nil, e
			}
			n = len(out.Historical)
			by[key] = n
			out.Historical = append(out.Historical, types.CareerInterviewHistoricalMemory{MemoryID: l.MemoryID, PinnedRevision: l.MemoryRevision, CurrentRevision: row.CurrentRevision, CurrentStatus: current.Status, Changed: row.CurrentRevision != l.MemoryRevision || current.SourceState.Changed || current.Status != types.CareerMemoryConfirmed, SourceState: current.SourceState, SourceEvidence: old.SourceEvidence, PublishedRunIDs: []string{}, MessageIDs: []string{}, UsagePolicy: old.UsagePolicy})
		}
		h := &out.Historical[n]
		h.PublishedRunIDs = appendUnique(h.PublishedRunIDs, l.RunID)
		if l.MessageID != nil {
			h.MessageIDs = appendUnique(h.MessageIDs, *l.MessageID)
		}
	}
	if e = interviewRecallHistory(tx, s, sessionID, out); e != nil {
		return nil, e
	}
	if len(out.Historical) > types.CareerMemoryContextMaxHistoryItems {
		return nil, types.ErrCareerMemoryContextLimit
	}
	b, e := json.Marshal(out)
	if e != nil || len(b) > types.CareerMemoryContextMaxDisclosureBytes {
		return nil, types.ErrCareerMemoryContextLimit
	}
	return out, nil
}
func appendUnique(v []string, x string) []string {
	for _, y := range v {
		if y == x {
			return v
		}
	}
	v = append(v, x)
	sort.Strings(v)
	return v
}
func contextSelections(c *types.CareerInterviewMemoryContext) []types.CareerInterviewMemorySelection {
	v := []types.CareerInterviewMemorySelection{}
	if c != nil {
		for _, m := range c.Selected {
			selection := types.CareerInterviewMemorySelection{MemoryID: m.MemoryID, ExpectedRevision: m.Revision}
			if m.Recall != nil {
				selection.Recall = &types.CareerInterviewRecallSelection{QueryID: m.Recall.QueryID, ProjectionID: m.Recall.ProjectionID}
			}
			v = append(v, selection)
		}
	}
	return v
}
func contextPins(c *types.CareerInterviewMemoryContext) []careerContextLink {
	out := []careerContextLink{}
	if c == nil {
		return out
	}
	add := func(id string, rev int64, selected bool) {
		for n := range out {
			if out[n].MemoryID == id && out[n].MemoryRevision == rev {
				out[n].Selected = out[n].Selected || selected
				return
			}
		}
		out = append(out, careerContextLink{MemoryID: id, MemoryRevision: rev, Selected: selected})
	}
	for _, m := range c.Selected {
		add(m.MemoryID, m.Revision, true)
	}
	for _, m := range c.Historical {
		add(m.MemoryID, m.PinnedRevision, false)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].MemoryID == out[j].MemoryID {
			return out[i].MemoryRevision < out[j].MemoryRevision
		}
		return out[i].MemoryID < out[j].MemoryID
	})
	return out
}
func careerStoreInterviewDisclosure(tx *gorm.DB, s types.CareerScope, intentID, sessionID string, snapshot types.CareerInterviewDisclosureSnapshot) error {
	if e := careerContextPostgres(tx); e != nil {
		return e
	}

	var intent types.CareerInterviewIntentRecord
	if e := documentScope(tx, s).Where("id=? AND session_id=?", intentID, sessionID).Take(&intent).Error; e != nil {
		return structureNotFound(e)
	}
	if intent.ContextErasedAt != nil {
		return types.ErrCareerContextDeleted
	}
	if snapshot.ProtocolVersion != types.CareerMemoryContextProtocolVersion || snapshot.ModelInput.MemoryContext == nil || snapshot.CreatedAt.IsZero() {
		return types.ErrCareerConflict
	}
	payload, e := json.Marshal(snapshot.ModelInput)
	if e != nil || structureDigest(string(payload)) != intent.PayloadDigest || snapshot.ModelInput.Operation != intent.Operation || snapshot.ModelInput.SessionRevision != intent.SessionRevision || snapshot.ModelInput.ExpectedNextSequence != intent.ExpectedNextSequence {
		return types.ErrCareerConflict
	}
	if len(snapshot.Messages) != 2 || snapshot.Messages[0].Role != "system" || snapshot.Messages[1].Role != "user" || snapshot.Messages[0].Content == "" || snapshot.Messages[1].Content == "" {
		return types.ErrCareerConflict
	}
	current, e := careerInterviewMemoryContext(tx, s, sessionID, contextSelections(snapshot.ModelInput.MemoryContext))
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(current, snapshot.ModelInput.MemoryContext) {
		return types.ErrCareerMemoryContextChanged
	}
	if e = careerCheckPublishedMemoryCycle(tx, s, sessionID, contextSelections(current)); e != nil {
		return e
	}
	data, e := json.Marshal(snapshot)
	if e != nil || len(data) > types.CareerMemoryContextMaxDisclosureBytes {
		return types.ErrCareerMemoryContextLimit
	}
	var used int64
	if e = documentScope(tx, s).Model(&careerContextDisclosure{}).Select("COALESCE(SUM(byte_size),0)").Scan(&used).Error; e != nil {
		return e
	}
	if used+int64(len(data)) > types.CareerMemoryContextMaxOwnerDisclosureBytes {
		return types.ErrCareerMemoryContextLimit
	}
	if e = documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Where("id=? AND context_erased_at IS NULL AND context_protocol=''", intentID).Update("context_protocol", types.CareerMemoryContextProtocolVersion).Error; e != nil {
		return e
	}
	if e = tx.Create(&careerContextDisclosure{IntentID: intentID, SessionID: sessionID, TenantID: s.TenantID, SubjectID: s.SubjectID, Content: snapshot, ByteSize: int64(len(data)), CreatedAt: snapshot.CreatedAt}).Error; e != nil {
		return e
	}
	for _, p := range contextPins(current) {
		if e = tx.Exec("INSERT INTO career_interview_intent_memory_links(intent_id,session_id,tenant_id,subject_id,memory_id,memory_revision,selected) VALUES(?,?,?,?,?,?,?)", intentID, sessionID, s.TenantID, s.SubjectID, p.MemoryID, p.MemoryRevision, p.Selected).Error; e != nil {
			return e
		}
	}
	return storeInterviewProjectionPins(tx, s, intentID, sessionID, current)
}
func careerLoadInterviewDisclosure(tx *gorm.DB, s types.CareerScope, intentID string) (*types.CareerInterviewDisclosureSnapshot, error) {
	if e := careerContextPostgres(tx); e != nil {
		return nil, e
	}

	if _, e := careerActiveMembership(tx, s, true); e != nil {
		return nil, e
	}
	var intent types.CareerInterviewIntentRecord
	if e := documentScope(tx, s).Where("id=?", intentID).Take(&intent).Error; e != nil {
		return nil, structureNotFound(e)
	}
	if intent.ContextErasedAt != nil {
		return nil, types.ErrCareerContextDeleted
	}
	session, e := interviewFind(tx, s, intent.SessionID)
	if e != nil {
		return nil, e
	}
	if _, e = interviewSources(tx, s, session.Basis); e != nil {
		return nil, e
	}
	var protocol string
	if e = documentScope(tx, s).Model(&types.CareerInterviewIntentRecord{}).Where("id=?", intentID).Select("context_protocol").Scan(&protocol).Error; e != nil {
		return nil, e
	}
	if protocol != "" && protocol != types.CareerMemoryContextProtocolVersion {
		return nil, types.ErrCareerConflict
	}
	var d careerContextDisclosure
	if e = documentScope(tx, s).Where("intent_id=?", intentID).Take(&d).Error; e != nil {
		if errors.Is(e, gorm.ErrRecordNotFound) {
			if protocol == "" {
				return nil, nil
			}
			return nil, types.ErrCareerContextDeleted
		}
		return nil, e
	}
	if protocol != types.CareerMemoryContextProtocolVersion {
		return nil, types.ErrCareerConflict
	}
	pins := contextPins(d.Content.ModelInput.MemoryContext)
	var stored []careerContextLink
	if e = documentScope(tx, s).Table("career_interview_intent_memory_links").Where("intent_id=?", intentID).Order("memory_id,memory_revision").Find(&stored).Error; e != nil {
		return nil, e
	}
	if len(stored) != len(pins) || len(pins) == 0 {
		return nil, types.ErrCareerConflict
	}
	for n, p := range pins {
		if p.MemoryID != stored[n].MemoryID || p.MemoryRevision != stored[n].MemoryRevision || p.Selected != stored[n].Selected {
			return nil, types.ErrCareerConflict
		}
		row, e := memoryFind(tx, s, p.MemoryID)
		if e != nil {
			return nil, e
		}
		if _, e = memoryRead(tx, s, row, p.MemoryRevision); e != nil {
			return nil, e
		}
	}
	if e = interviewProjectionPinsMatch(tx, s, "intent", intentID, d.Content.ModelInput.MemoryContext); e != nil {
		return nil, e
	}
	return &d.Content, nil
}
func careerAttachInterviewRunContext(tx *gorm.DB, s types.CareerScope, intentID, runID string) error {
	if e := careerContextPostgres(tx); e != nil {
		return e
	}

	d, e := careerLoadInterviewDisclosure(tx, s, intentID)
	if e != nil {
		return e
	}
	if d == nil {
		return nil
	}
	var r types.CareerInterviewRunRecord
	if e = documentScope(tx, s).Where("id=? AND intent_id=?", runID, intentID).Take(&r).Error; e != nil {
		return structureNotFound(e)
	}
	if r.ContextErasedAt != nil {
		return types.ErrCareerContextDeleted
	}
	if e = documentScope(tx, s).Model(&types.CareerInterviewRunRecord{}).Where("id=?", runID).Update("context_protocol", types.CareerMemoryContextProtocolVersion).Error; e != nil {
		return e
	}
	if e = tx.Exec("INSERT INTO career_interview_run_memory_links(run_id,session_id,tenant_id,subject_id,memory_id,memory_revision,selected) SELECT ?,session_id,tenant_id,subject_id,memory_id,memory_revision,selected FROM career_interview_intent_memory_links WHERE intent_id=? AND tenant_id=? AND subject_id=?", runID, intentID, s.TenantID, s.SubjectID).Error; e != nil {
		return e
	}
	return copyInterviewProjectionPins(tx, s, intentID, runID, d.ModelInput.MemoryContext)
}
func careerPublishInterviewMemoryLineage(tx *gorm.DB, s types.CareerScope, runID, sessionID string, messageID *string) error {
	if e := careerContextPostgres(tx); e != nil {
		return e
	}

	var r types.CareerInterviewRunRecord
	if e := documentScope(tx, s).Where("id=? AND session_id=?", runID, sessionID).Take(&r).Error; e != nil {
		return structureNotFound(e)
	}
	if r.ContextErasedAt != nil {
		return types.ErrCareerContextDeleted
	}
	d, e := careerLoadInterviewDisclosure(tx, s, r.IntentID)
	if e != nil {
		return e
	}
	if d == nil {
		return nil
	}
	selected := contextSelections(d.ModelInput.MemoryContext)
	current, e := careerInterviewMemoryContextMode(tx, s, sessionID, selected, false)
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(current, d.ModelInput.MemoryContext) {
		return types.ErrCareerMemoryContextChanged
	}
	if e = careerCheckPublishedMemoryCycle(tx, s, sessionID, selected); e != nil {
		return e
	}
	if r.SendConsumedAt == nil || r.Status != "running" || r.LeaseToken == "" {
		return types.ErrCareerConflict
	}
	var published types.CareerInterviewGenerationOutput
	if e = documentScope(tx, s).Where("run_id=? AND session_id=?", runID, sessionID).Take(&published).Error; e != nil {
		return structureNotFound(e)
	}
	if published.SessionRevision != r.SessionRevision || !reflect.DeepEqual(published.MessageID, messageID) {
		return types.ErrCareerConflict
	}
	if r.Operation == types.CareerInterviewReviewOperation {
		if messageID != nil || published.Review == nil || published.Question != nil {
			return types.ErrCareerConflict
		}
	} else {
		if messageID == nil || published.Question == nil || published.Review != nil {
			return types.ErrCareerConflict
		}
	}
	var links []careerContextLink
	if e = documentScope(tx, s).Table("career_interview_run_memory_links").Where("run_id=?", runID).Order("memory_id,memory_revision").Find(&links).Error; e != nil {
		return e
	}
	pins := contextPins(current)
	if len(links) != len(pins) {
		return types.ErrCareerConflict
	}
	for n, p := range pins {
		if p.MemoryID != links[n].MemoryID || p.MemoryRevision != links[n].MemoryRevision || p.Selected != links[n].Selected || links[n].SessionID != sessionID {
			return types.ErrCareerConflict
		}
	}
	if e = tx.Exec("INSERT INTO career_interview_session_memory_links(session_id,tenant_id,subject_id,memory_id,memory_revision,run_id,message_id,created_at) SELECT session_id,tenant_id,subject_id,memory_id,memory_revision,run_id,?,? FROM career_interview_run_memory_links WHERE run_id=? AND tenant_id=? AND subject_id=?", messageID, time.Now().UTC(), runID, s.TenantID, s.SubjectID).Error; e != nil {
		return e
	}
	return publishInterviewProjectionPins(tx, s, runID, current)
}

func careerContextPostgres(tx *gorm.DB) error {
	if tx == nil || tx.Dialector.Name() != "postgres" {
		return types.ErrCareerMemoryContextUnavailable
	}
	return nil
}
func careerMemoryContextUsage(tx *gorm.DB, s types.CareerScope, id string) (string, string, error) {
	if e := careerContextPostgres(tx); e != nil {
		return "", "", e
	}
	var linked, sent bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_interview_intent_memory_links WHERE tenant_id=? AND subject_id=? AND memory_id=?) OR EXISTS(SELECT 1 FROM career_interview_session_memory_links WHERE tenant_id=? AND subject_id=? AND memory_id=?)`, s.TenantID, s.SubjectID, id, s.TenantID, s.SubjectID, id).Scan(&linked).Error
	if e != nil {
		return "", "", e
	}
	e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_interview_run_memory_links l JOIN career_interview_generation_runs r ON r.id=l.run_id AND r.tenant_id=l.tenant_id AND r.subject_id=l.subject_id WHERE l.tenant_id=? AND l.subject_id=? AND l.memory_id=? AND r.send_consumed_at IS NOT NULL)`, s.TenantID, s.SubjectID, id).Scan(&sent).Error
	if e != nil {
		return "", "", e
	}
	// Projection send consumption remains a delivery fact even after revocation.
	var projectionSent bool
	if e = tx.Raw(`SELECT EXISTS(SELECT 1 FROM career_memory_projections WHERE tenant_id=? AND subject_id=? AND memory_id=? AND send_started_at IS NOT NULL)`, s.TenantID, s.SubjectID, id).Scan(&projectionSent).Error; e != nil {
		return "", "", e
	}
	sent = sent || projectionSent
	use, pub := "not_connected", "never_published"
	if linked {
		use = "explicit_interview_context"
	}
	if sent {
		pub = "delivery_may_have_occurred"
	}
	return use, pub, nil
}
