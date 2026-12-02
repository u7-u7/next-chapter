package repository

import (
	"encoding/json"
	"math"
	"reflect"
	"time"

	evaluation "github.com/Tencent/WeKnora/internal/careerevaluation"
	memory "github.com/Tencent/WeKnora/internal/careermemory"
	"github.com/Tencent/WeKnora/internal/infrastructure/careeropenviking"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func erDigest(v any) string { raw, _ := json.Marshal(v); return structureDigest(string(raw)) }
func erRefs(d types.CareerEvaluationRunDisclosure) []careeropenviking.Ref {
	out := make([]careeropenviking.Ref, 0, len(d.Manifest))
	for _, m := range d.Manifest {
		out = append(out, careeropenviking.Ref{MemoryID: m.MemoryID, Revision: m.Revision, Generation: m.ProjectionID})
	}
	return out
}
func erNativeAvailable(tx *gorm.DB) (bool, error) {
	if tx.Dialector.Name() != "postgres" {
		return false, nil
	}
	var available bool
	e := tx.Raw(`SELECT EXISTS(SELECT 1 FROM pg_catalog.pg_am a JOIN pg_catalog.pg_depend d ON d.classid='pg_catalog.pg_am'::regclass AND d.objid=a.oid AND d.deptype='e' JOIN pg_catalog.pg_extension x ON d.refclassid='pg_catalog.pg_extension'::regclass AND d.refobjid=x.oid WHERE a.amname='bm25' AND x.extname='pg_search' AND x.extversion='0.25.11')`).Scan(&available).Error
	return available, e
}

// Historical dataset revisions are valid, but every member of that exact
// manifest must still be the current confirmed, purpose-authorized memory.
func erDisclosure(tx *gorm.DB, s types.CareerScope, in types.CareerEvaluationRunIssue) (*types.CareerEvaluationRunDisclosure, error) {
	if !structureID(in.DatasetID) || in.DatasetRevision < 1 || in.DatasetRevision > 100 || !projectionPurpose(in.Purpose) || !projectionRecipient(in.RecipientDigest, in.Destination) || len(in.ProjectionIDs) < 1 || len(in.ProjectionIDs) > 5 {
		return nil, types.ErrCareerEvaluationInvalid
	}
	row, e := evaluationFind(tx, s, in.DatasetID)
	if e != nil {
		return nil, e
	}
	snapshot, e := evaluationRead(tx, s, row, in.DatasetRevision)
	if e != nil {
		return nil, e
	}
	n := len(snapshot.Evidence)
	if n < 1 || n > 5 || in.K < 1 || in.K > n || len(in.ProjectionIDs) != n {
		return nil, types.ErrCareerEvaluationInvalid
	}
	seen := map[string]bool{}
	for _, id := range in.ProjectionIDs {
		if !structureID(id) || seen[id] {
			return nil, types.ErrCareerEvaluationInvalid
		}
		seen[id] = true
	}
	now, e := projectionNow(tx)
	if e != nil {
		return nil, e
	}
	selected, e := recallSelected(tx, s, in.ProjectionIDs, in.Purpose, in.RecipientDigest, now)
	if e != nil {
		return nil, e
	}
	byMemory := map[string]types.CareerRecallMemory{}
	for _, m := range selected {
		if _, ok := byMemory[m.MemoryID]; ok {
			return nil, types.ErrCareerEvaluationInvalid
		}
		byMemory[m.MemoryID] = m
	}
	out := &types.CareerEvaluationRunDisclosure{ProtocolVersion: types.CareerEvaluationRunProtocol, DatasetID: row.ID, DatasetRevision: in.DatasetRevision, Purpose: in.Purpose, K: in.K, NativeAlgorithm: types.CareerEvaluationNativeAlgorithm, NativeEngineVersion: types.CareerEvaluationNativeEngine, Destination: in.Destination, RecipientDigest: in.RecipientDigest, Manifest: []types.CareerEvaluationRunManifest{}, Cases: []types.CareerEvaluationRunQuery{}}
	for _, ev := range snapshot.Evidence {
		if ev.SourceKind != "memory" || ev.MemoryRef == nil || ev.MemoryBasis == nil {
			return nil, types.ErrCareerEvaluationInvalid
		}
		m, ok := byMemory[ev.MemoryRef.MemoryID]
		if !ok || m.MemoryRevision != ev.MemoryRef.Revision || structureDigest(m.Content) != ev.MemoryBasis.ContentSHA256 || m.UsagePolicy == nil {
			return nil, types.ErrCareerConflict
		}
		current, e := projectionMemory(tx, s, m.MemoryID, m.MemoryRevision, in.Purpose)
		if e != nil {
			return nil, e
		}
		if current.Content != ev.Quote || memory.CanUse(current, in.Purpose, now) != nil {
			return nil, types.ErrCareerConflict
		}
		out.Manifest = append(out.Manifest, types.CareerEvaluationRunManifest{EvidenceID: ev.ID, MemoryID: m.MemoryID, Revision: m.MemoryRevision, ContentSHA256: ev.MemoryBasis.ContentSHA256, ProjectionID: m.ProjectionID, UseUntil: m.UseUntil.UTC(), NativeUseUntil: m.UsagePolicy.UseUntil.UTC()})
	}
	for _, c := range snapshot.Cases {
		request, e := careeropenviking.DescribeSelected(s, erRefs(*out), c.Question, in.K)
		if e != nil {
			return nil, types.ErrCareerEvaluationInvalid
		}
		out.Cases = append(out.Cases, types.CareerEvaluationRunQuery{CaseID: c.ID, Query: c.Question, Request: *request})
	}
	if len(out.Cases) < 1 || len(out.Cases) > 50 {
		return nil, types.ErrCareerEvaluationInvalid
	}
	raw, e := json.Marshal(out)
	if e != nil || len(raw) > types.CareerEvaluationMaxSnapshotBytes {
		return nil, types.ErrCareerEvaluationLimit
	}
	return out, nil
}
func erFresh(tx *gorm.DB, s types.CareerScope, row *types.CareerEvaluationRunRecord, recipient string) error {
	if recipient != row.Disclosure.RecipientDigest {
		return types.ErrCareerConflict
	}
	if e := igMember(tx, s, row.MembershipID, row.MembershipUpdatedAt, row.UserUpdatedAt); e != nil {
		return e
	}
	ids := []string{}
	for _, m := range row.Disclosure.Manifest {
		ids = append(ids, m.ProjectionID)
	}
	d, e := erDisclosure(tx, s, types.CareerEvaluationRunIssue{DatasetID: row.DatasetID, CareerEvaluationRunIssueWrite: types.CareerEvaluationRunIssueWrite{DatasetRevision: row.DatasetRevision, Purpose: row.Disclosure.Purpose, K: row.Disclosure.K, ProjectionIDs: ids}, RecipientDigest: recipient, Destination: row.Disclosure.Destination})
	if e != nil {
		return e
	}
	if !reflect.DeepEqual(*d, row.Disclosure) || erDigest(*d) != row.PayloadDigest {
		return types.ErrCareerConflict
	}
	p, e := preferenceRow(tx, s)
	if e != nil {
		return e
	}
	if p.Revision == 0 || !p.AllowModelTransmission {
		return types.ErrCareerConflict
	}
	credential, e := credentialRow(tx, s, "openviking:"+recipient)
	if e != nil {
		return e
	}
	if credential.Mode == "blocked" {
		return types.ErrCareerConflict
	}
	return nil
}
func erDeadline(now time.Time, d types.CareerEvaluationRunDisclosure, cap time.Duration) time.Time {
	until := now.Add(cap)
	for _, m := range d.Manifest {
		if m.UseUntil.Before(until) {
			until = m.UseUntil
		}
		if m.NativeUseUntil.Before(until) {
			until = m.NativeUseUntil
		}
	}
	return until
}
func erValidHits(hits []types.CareerEvaluationRankedHit, d types.CareerEvaluationRunDisclosure) bool {
	if hits == nil || len(hits) > d.K {
		return false
	}
	allowed := map[string]bool{}
	for _, m := range d.Manifest {
		allowed[m.EvidenceID] = true
	}
	seen := map[string]bool{}
	for _, h := range hits {
		if !allowed[h.EvidenceID] || seen[h.EvidenceID] || math.IsNaN(h.Score) || math.IsInf(h.Score, 0) {
			return false
		}
		seen[h.EvidenceID] = true
	}
	return true
}
func erFiniteMS(v float64) bool { return !math.IsNaN(v) && !math.IsInf(v, 0) && v >= 0 && v <= 1800000 }
func erValidNative(batch *types.CareerEvaluationNativeBatch, d types.CareerEvaluationRunDisclosure) bool {
	if batch == nil || batch.EngineVersion != d.NativeEngineVersion || batch.Algorithm != d.NativeAlgorithm || !erFiniteMS(batch.IndexBuildMS) || len(batch.Cases) != len(d.Cases) {
		return false
	}
	for i, c := range batch.Cases {
		if c.CaseID != d.Cases[i].CaseID || !erFiniteMS(c.QueryElapsedMS) || !erValidHits(c.Hits, d) {
			return false
		}
	}
	return true
}
func erReport(snapshot *types.CareerEvaluationDatasetSnapshot, row *types.CareerEvaluationRunRecord, cases []types.CareerEvaluationRunCaseRecord, native bool) (*types.CareerEvaluationRunArm, error) {
	if row == nil {
		return nil, types.ErrCareerConflict
	}
	// Persisted protocol selects the immutable formula. A future default metric
	// implementation must never silently reinterpret an existing execution.
	var compute func(*types.CareerEvaluationDatasetSnapshot, types.CareerEvaluationObservationContent) (*types.CareerEvaluationReport, error)
	switch row.Disclosure.ProtocolVersion {
	case types.CareerEvaluationRunProtocolV1:
		compute = evaluation.ComputeV1
	default:
		return nil, types.ErrCareerConflict
	}
	in := types.CareerEvaluationObservationContent{DatasetRevision: row.DatasetRevision, K: row.Disclosure.K, ProviderLabel: "server executed retrieval", Cases: []types.CareerEvaluationCaseObservation{}}
	for i, c := range row.Disclosure.Cases {
		result := types.CareerEvaluationCaseObservation{CaseID: c.CaseID, State: "not_observed", Reason: "not_attempted", RetrievedEvidenceIDs: []string{}, Citations: []types.CareerEvaluationCitation{}}
		var hits []types.CareerEvaluationRankedHit
		if native && row.NativeStatus == "succeeded" && row.Native != nil {
			hits = row.Native.Cases[i].Hits
			result.State, result.Reason = "observed", ""
		} else if !native && cases[i].Status == "succeeded" {
			hits = cases[i].Hits
			result.State, result.Reason = "observed", ""
		} else if !native && cases[i].Status == "unknown" {
			result.Reason = "output_unavailable"
		}
		for _, h := range hits {
			result.RetrievedEvidenceIDs = append(result.RetrievedEvidenceIDs, h.EvidenceID)
		}
		in.Cases = append(in.Cases, result)
	}
	metrics, e := compute(snapshot, in)
	if e != nil {
		return nil, e
	}
	// Real monotonic measurements live in the independent execution result. Never
	// feed them through the manually-reported latency channel.
	metrics.Latency.Provenance = "measured_separately"
	out := &types.CareerEvaluationRunArm{Provenance: "server_execution_record", Metrics: metrics, Algorithm: "openviking-deployment-declared", EngineVersion: row.Disclosure.RecipientDigest}
	if native {
		out.Algorithm, out.EngineVersion = row.Disclosure.NativeAlgorithm, row.Disclosure.NativeEngineVersion
		if row.Native != nil {
			v := row.Native.IndexBuildMS
			out.IndexBuildMS = &v
		}
	}
	return out, nil
}
