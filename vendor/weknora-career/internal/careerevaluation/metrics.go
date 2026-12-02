package careerevaluation

import (
	"github.com/Tencent/WeKnora/internal/types"
	"math/big"
)

func ratio(n, d int64) *types.CareerEvaluationRatio {
	if d == 0 {
		return nil
	}
	v, _ := new(big.Rat).SetFrac64(n, d).Float64()
	return &types.CareerEvaluationRatio{Numerator: n, Denominator: d, Value: v}
}
func citationRatios(c *types.CareerEvaluationCitationMetrics) {
	c.SupportPrecision = ratio(int64(c.Supported), int64(c.Supported+c.Unsupported))
	c.JudgmentCoverage = ratio(int64(c.Supported+c.Unsupported), int64(c.Total))
}
func mean(sum *big.Rat, n int) *float64 {
	if n == 0 {
		return nil
	}
	v, _ := new(big.Rat).Quo(sum, new(big.Rat).SetInt64(int64(n))).Float64()
	return &v
}
func add(sum *big.Rat, r *types.CareerEvaluationRatio) {
	sum.Add(sum, new(big.Rat).SetFrac64(r.Numerator, r.Denominator))
}

// Compute preserves the whole imported ranking, measures only its first k slots,
// and never infers an observation. Returned metrics own all data and contain no
// aliases into the input dataset/observation. This function grants no access.
func Compute(s *types.CareerEvaluationDatasetSnapshot, in types.CareerEvaluationObservationContent) (*types.CareerEvaluationReport, error) {
	return ComputeV1(s, in)
}

// ComputeV1 pins historical live-run protocols to their original formulas. A
// future default algorithm must use another entry point rather than silently
// changing the interpretation of retained rankings and annotation snapshots.
func ComputeV1(s *types.CareerEvaluationDatasetSnapshot, in types.CareerEvaluationObservationContent) (*types.CareerEvaluationReport, error) {
	if e := ValidateSnapshot(s); e != nil {
		return nil, e
	}
	if e := validateObservation(s, in); e != nil {
		return nil, e
	}
	out := &types.CareerEvaluationReport{AlgorithmVersion: types.CareerEvaluationAlgorithmV1, K: in.K, TotalCases: len(s.Cases), Cases: []types.CareerEvaluationCaseMetrics{}, Latency: types.CareerEvaluationLatencySummary{Provenance: "reported_unverified"}}
	observations := map[string]types.CareerEvaluationCaseObservation{}
	for _, o := range in.Cases {
		observations[o.CaseID] = o
	}
	pSum, rSum, rrSum := new(big.Rat), new(big.Rat), new(big.Rat)
	var latencyTotal int64
	for _, c := range s.Cases {
		o := observations[c.ID]
		m := types.CareerEvaluationCaseMetrics{CaseID: c.ID, ReturnedCount: len(o.RetrievedEvidenceIDs), EvaluatedCount: min(in.K, len(o.RetrievedEvidenceIDs)), GoldenCount: len(c.RelevantEvidenceIDs)}
		if c.AnnotationState == "unlabeled" {
			out.UnlabeledCases++
		} else if len(c.RelevantEvidenceIDs) == 0 {
			out.ConfirmedEmptyCases++
		}
		if o.State == "not_observed" {
			out.NotObservedCases++
			m.IneligibleReason = "not_observed"
		} else {
			out.ObservedCases++
			if c.AnnotationState == "unlabeled" {
				m.IneligibleReason = "unlabeled"
			} else if len(c.RelevantEvidenceIDs) == 0 {
				m.IneligibleReason = "no_relevant_gold"
			} else {
				m.Eligible = true
			}
		}
		if m.Eligible {
			golden := map[string]bool{}
			for _, v := range c.RelevantEvidenceIDs {
				golden[v] = true
			}
			first := 0
			for i, v := range o.RetrievedEvidenceIDs[:m.EvaluatedCount] {
				if golden[v] {
					m.HitCount++
					if first == 0 {
						first = i + 1
					}
				}
			}
			m.PrecisionAtK = ratio(int64(m.HitCount), int64(in.K))
			m.RecallAtK = ratio(int64(m.HitCount), int64(len(golden)))
			m.ReciprocalRankAtK = ratio(0, 1)
			if first > 0 {
				m.ReciprocalRankAtK = ratio(1, int64(first))
			}
			add(pSum, m.PrecisionAtK)
			add(rSum, m.RecallAtK)
			add(rrSum, m.ReciprocalRankAtK)
			out.Macro.EligibleCases++
		}
		m.Citations.Total = len(o.Citations)
		m.Citations.Resolved = len(o.Citations)
		for _, v := range o.Citations {
			switch v.Support {
			case "supported":
				m.Citations.Supported++
			case "unsupported":
				m.Citations.Unsupported++
			case "unreviewed":
				m.Citations.Unreviewed++
			}
		}
		citationRatios(&m.Citations)
		out.PooledCitations.Total += m.Citations.Total
		out.PooledCitations.Resolved += m.Citations.Resolved
		out.PooledCitations.Supported += m.Citations.Supported
		out.PooledCitations.Unsupported += m.Citations.Unsupported
		out.PooledCitations.Unreviewed += m.Citations.Unreviewed
		if o.ReportedLatencyMS != nil {
			v := *o.ReportedLatencyMS
			latencyTotal += v
			out.Latency.Count++
			if out.Latency.MinMS == nil || v < *out.Latency.MinMS {
				copy := v
				out.Latency.MinMS = &copy
			}
			if out.Latency.MaxMS == nil || v > *out.Latency.MaxMS {
				copy := v
				out.Latency.MaxMS = &copy
			}
		}
		out.Cases = append(out.Cases, m)
	}
	out.Macro.PrecisionAtK = mean(pSum, out.Macro.EligibleCases)
	out.Macro.RecallAtK = mean(rSum, out.Macro.EligibleCases)
	out.Macro.MRRAtK = mean(rrSum, out.Macro.EligibleCases)
	citationRatios(&out.PooledCitations)
	if out.Latency.Count > 0 {
		v, _ := new(big.Rat).SetFrac64(latencyTotal, int64(out.Latency.Count)).Float64()
		out.Latency.MeanMS = &v
	}
	return out, nil
}
