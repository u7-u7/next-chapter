package service

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"time"

	model "github.com/Tencent/WeKnora/internal/application/careerdiagnosismodel"
	"github.com/Tencent/WeKnora/internal/types"
	"github.com/hibiken/asynq"
)

func (s *CareerDiagnosisService) enqueue(ctx context.Context, id string) error {
	if !validTaskUUID(id) || s.queue == nil {
		return types.ErrCareerDiagnosisUnavailable
	}
	payload, _ := json.Marshal(struct {
		CallID string `json:"call_id"`
	}{id})
	// Failed unclaimed dispatches stay archived in Asynq. Give recovery a
	// fresh queue ID; the locked database Claim/Consume fences own send-once.
	_, e := s.queue.Enqueue(asynq.NewTask(types.TypeCareerDiagnosis, payload), asynq.Queue(types.QueueDefault), asynq.MaxRetry(0), asynq.Timeout(time.Minute), asynq.Retention(0))
	if e != nil {
		return types.ErrCareerDiagnosisUnavailable
	}
	return nil
}
func (s *CareerDiagnosisService) Handle(ctx context.Context, task *asynq.Task) (err error) {
	defer func() {
		if recover() != nil {
			err = types.ErrCareerDiagnosisUnavailable
		}
		if err != nil {
			err = types.ErrCareerDiagnosisUnavailable
		}
	}()
	if task == nil || task.Type() != types.TypeCareerDiagnosis || !generationWorkerContext(ctx) || len(task.Payload()) > 64 {
		return types.ErrCareerDiagnosisInvalid
	}
	var input struct {
		CallID string `json:"call_id"`
	}
	if json.Unmarshal(task.Payload(), &input) != nil || !validTaskUUID(input.CallID) {
		return types.ErrCareerDiagnosisInvalid
	}
	canonical, _ := json.Marshal(input)
	if string(canonical) != string(task.Payload()) {
		return types.ErrCareerDiagnosisInvalid
	}
	return s.handle(ctx, input.CallID)
}
func (s *CareerDiagnosisService) handle(ctx context.Context, id string) (err error) {
	if !s.config.Enabled {
		return types.ErrCareerDiagnosisUnavailable
	}
	s.mu.Lock()
	if s.closing {
		s.mu.Unlock()
		return types.ErrCareerDiagnosisUnavailable
	}
	select {
	case s.slots <- struct{}{}:
		s.active.Add(1)
	default:
		s.mu.Unlock()
		return types.ErrCareerDiagnosisUnavailable
	}
	s.mu.Unlock()
	defer func() { <-s.slots; s.active.Done() }()
	lease, e := s.repo.Claim(ctx, id)
	if e != nil || lease == nil {
		return e
	}
	var result *types.CareerDiagnosisResult
	code := "model_unavailable"
	defer func() {
		if recover() != nil {
			result = nil
			code = "delivery_unknown"
		}
		finish, stop := context.WithTimeout(context.WithoutCancel(ctx), 5*time.Second)
		defer stop()
		if e := s.repo.Complete(finish, id, lease.Token, result, code); e != nil {
			err = types.ErrCareerDiagnosisUnavailable
		}
	}()
	call, cancel := context.WithDeadline(ctx, *lease.Call.DeadlineAt)
	defer cancel()
	stop := context.AfterFunc(s.ctx, cancel)
	defer stop()
	owner, e := generationOwnerContext(call, &types.CareerGenerationRun{TenantID: lease.Report.TenantID, SubjectID: lease.Report.SubjectID})
	if e != nil {
		return nil
	}
	selected, e := model.Select(owner, s.models, s.config, lease.Report.ModelID)
	if e != nil || selected.Digest != lease.Report.ModelDigest || !reflect.DeepEqual(selected.Choice, lease.Report.Model) {
		return nil
	}
	if e = model.Fits(lease.Call.Input, lease.Report.Model.Profile); e != nil {
		return nil
	}
	digest, e := generationDigest(lease.Call.Input)
	if e != nil {
		return nil
	}
	protocol, e := model.ProtocolDigest(lease.Call.Input)
	if e != nil {
		return nil
	}
	consumed, e := s.repo.Consume(ctx, id, lease.Token, selected.Digest, digest, protocol)
	if e != nil {
		return e
	}
	if !consumed {
		return nil
	}
	code = "delivery_unknown"
	if e = s.repo.Check(ctx, id, lease.Token); e != nil {
		return nil
	}
	watchDone := make(chan struct{})
	go watchCareerSend(call, func(check context.Context) error { return s.repo.Check(check, id, lease.Token) }, cancel, watchDone)
	scope, e := types.CareerScopeFromContext(owner)
	if e != nil {
		cancel()
		<-watchDone
		return nil
	}
	permit := model.TrustedPermitForDigest(scope, selected.Model, lease.Call.Input, selected.Digest, protocol, true)
	generated, e := s.generator.Generate(owner, lease.Report.ModelID, lease.Call.Input, lease.Source, permit)
	cancel()
	<-watchDone
	if e != nil || generated == nil {
		if errors.Is(e, types.ErrCareerDiagnosisInvalid) {
			code = "invalid_output"
		}
		return nil
	}
	if !generated.Complete {
		code = "incomplete_output"
		return nil
	}
	if ctx.Err() != nil {
		return nil
	}
	lookup, stopLookup := context.WithTimeout(context.WithoutCancel(owner), time.Second)
	current, e := model.Select(lookup, s.models, s.config, lease.Report.ModelID)
	stopLookup()
	if e != nil || current.Digest != selected.Digest || !reflect.DeepEqual(current.Choice, selected.Choice) {
		code = "configuration_changed"
		return nil
	}
	result = generated
	code = ""
	return nil
}
