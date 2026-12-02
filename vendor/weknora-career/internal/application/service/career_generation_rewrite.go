package service

import (
	"context"

	"github.com/Tencent/WeKnora/internal/application/careercompositionmodel"
	"github.com/Tencent/WeKnora/internal/application/careerrewritemodel"
	"github.com/Tencent/WeKnora/internal/infrastructure/careercompose"
	"github.com/Tencent/WeKnora/internal/infrastructure/careerrewrite"
	"github.com/Tencent/WeKnora/internal/types"
)

type generationOperationPrepared struct {
	ordering *careercompose.Prepared
	rewrite  *careerrewrite.Prepared
	digest   string
}

func prepareGenerationOperation(lease *types.CareerGenerationLease) (*generationOperationPrepared, error) {
	if lease == nil || lease.Run == nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	if lease.Run.Operation == "" {
		p, e := generationPrepared(lease)
		if e != nil {
			return nil, e
		}
		digest, e := generationDigest(p.ModelInput())
		if e != nil {
			return nil, e
		}
		return &generationOperationPrepared{ordering: p, digest: digest}, nil
	}
	if lease.Run.Operation != types.CareerGenerationRewrite || lease.Sources == nil || lease.ResumeSource == nil {
		return nil, types.ErrCareerGenerationInvalid
	}
	p, e := careerrewrite.Prepare(lease.Sources.Resume, lease.Sources.Job, lease.BoundaryReview, lease.ResumeSource, lease.Run.RewriteTargetIDs, lease.BaseApproved, lease.Run.IncludeRewriteReason)
	if e != nil {
		return nil, e
	}
	digest, e := p.PayloadDigest()
	if e != nil {
		return nil, e
	}
	protocol, e := careerrewritemodel.ProtocolDigest(p)
	if e != nil || protocol != lease.Run.ProtocolDigest {
		return nil, types.ErrCareerConflict
	}
	return &generationOperationPrepared{rewrite: p, digest: digest}, nil
}

func (w *CareerGenerationWorker) operationEnabled(run *types.CareerGenerationRun) bool {
	if run == nil {
		return false
	}
	if run.Operation == "" {
		return w.orderingConfig.Enabled
	}
	if run.Operation != types.CareerGenerationRewrite || !w.rewriteConfig.Enabled {
		return false
	}
	for _, id := range w.rewriteConfig.AllowedModelIDs {
		if id == run.ModelID {
			return true
		}
	}
	return false
}

func (w *CareerGenerationWorker) generateOperation(ctx context.Context, lease *types.CareerGenerationLease, model *types.Model, scope types.CareerScope, p *generationOperationPrepared) ([]byte, error) {
	if p.rewrite != nil {
		permit := careerrewritemodel.TrustedPermitForDigest(scope, model, p.rewrite, true, lease.Run.ModelDigest, lease.Run.ProtocolDigest)
		proposal, e := w.rewriter.Generate(ctx, lease.Run.ModelID, p.rewrite, permit)
		if e != nil {
			return nil, e
		}
		if proposal == nil {
			return nil, careercompositionmodel.InvalidOutput
		}
		return proposal.ValidatedJSON(), nil
	}
	permit := careercompositionmodel.TrustedPermitForDigest(scope, model, p.ordering, true, lease.Run.ModelDigest)
	proposal, e := w.generator.Generate(ctx, lease.Run.ModelID, p.ordering, permit)
	if e != nil {
		return nil, e
	}
	if proposal == nil {
		return nil, nil
	}
	return proposal.ValidatedJSON(), nil
}
