package service

import (
	"encoding/json"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeragent"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerjson"
	"github.com/Tencent/WeKnora/internal/types"
)

func agentSummary(row *types.CareerAgentSessionRecord) types.CareerAgentSummary {
	return types.CareerAgentSummary{ID: row.ID, Question: row.Question, ModelID: row.ModelID, Status: row.Status, Revision: row.Revision, HeadStepID: row.HeadStepID, CreatedAt: row.CreatedAt, UpdatedAt: row.UpdatedAt}
}
func agentStepSummary(row *types.CareerAgentStepRecord) types.CareerAgentStepSummary {
	return types.CareerAgentStepSummary{ID: row.ID, Number: row.Number, SessionRevision: row.SessionRevision, Status: row.Status, ErrorCode: row.ErrorCode, Outcome: row.Outcome, DeliveryMayHaveOccurred: row.SendConsumedAt != nil, CreatedAt: row.CreatedAt, ExpiresAt: row.ExpiresAt, CompletedAt: row.CompletedAt, Output: append(json.RawMessage(nil), row.OutputJSON...), Observed: append(json.RawMessage(nil), row.ObservedJSON...)}
}
func agentStepView(row *types.CareerAgentStepRecord) (*types.CareerAgentStepView, error) {
	var messages []types.CareerAnswerWireMessage
	if careerjson.Decode(row.MessagesJSON, 1024*1024, &messages) != nil || len(messages) != 2 || messages[0].Role != "system" || messages[1].Role != "user" {
		return nil, types.ErrCareerConflict
	}
	return &types.CareerAgentStepView{CareerAgentStepSummary: agentStepSummary(row), ModelID: row.ModelID, Provider: row.Provider, ModelName: row.ModelName, Destination: row.Destination, Messages: messages, PayloadDigest: row.PayloadDigest, EvidenceDigest: row.EvidenceDigest, ProtocolDigest: row.ProtocolDigest}, nil
}
func agentStepIn(bundle *types.CareerAgentBundle, id string) (*types.CareerAgentStepRecord, error) {
	for i := range bundle.Steps {
		if bundle.Steps[i].ID == id {
			return &bundle.Steps[i], nil
		}
	}
	return nil, types.ErrCareerNotFound
}
func agentView(bundle *types.CareerAgentBundle) (*types.CareerAgentView, error) {
	p, e := careeragent.ParseState(bundle.Session.StateJSON)
	if e != nil {
		return nil, types.ErrCareerConflict
	}
	state := p.State()
	v := &types.CareerAgentView{CareerAgentSummary: agentSummary(bundle.Session), Selections: []types.CareerKnowledgeSearchSelection{}, QueryIDs: append([]string{}, state.QueryIDs...), Steps: []types.CareerAgentStepSummary{}, Citations: bundle.Citations}
	for _, pin := range state.Sources {
		v.Selections = append(v.Selections, types.CareerKnowledgeSearchSelection{PolicyID: pin.PolicyID, Generation: pin.Generation})
	}
	for i := range bundle.Steps {
		row := &bundle.Steps[i]
		v.Steps = append(v.Steps, agentStepSummary(row))
		if bundle.Session.HeadStepID != nil && *bundle.Session.HeadStepID == row.ID {
			v.Head, e = agentStepView(row)
			if e != nil {
				return nil, e
			}
		}
	}
	return v, nil
}
