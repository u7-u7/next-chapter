// Package careermatch implements only the transparent arithmetic of an explicit
// evidence-coverage rubric. It is not a semantic matcher, qualification verifier,
// hiring predictor or authorization boundary. The domain layer must validate
// owned immutable JD/resume snapshots and confirmed evidence before invoking it.
package careermatch

import "errors"

const RubricVersion = "reviewed-evidence-coverage-v1"

const (
	Supported = "supported"
	Partial   = "partial"
	Gap       = "gap"
	Unknown   = "unknown"
)

var ErrInvalidInput = errors.New("invalid evidence coverage input")

// Requirement supplies only an opaque ID and explicit 1..5 importance, not a
// model-inferred hiring coefficient. Policy on what that ID represents belongs
// to the domain layer; this arithmetic cannot enforce semantic exclusions.
type Requirement struct {
	ID     string
	Weight int
}

// Assessment is an explicit review decision. EvidenceIDs are opaque references
// that the caller must resolve to confirmed, owned, version-bound claims first.
// Their presence here is not proof of support; this package checks consistency,
// never guesses semantic entailment from keywords or an LLM score.
type Assessment struct {
	RequirementID string
	Status        string
	EvidenceIDs   []string
}

type Breakdown struct {
	RequirementID     string
	Weight            int
	Status            string
	EvidenceIDs       []string
	EarnedHalfUnits   int
	PossibleHalfUnits int
}

type Result struct {
	RubricVersion     string
	RequirementCount  int
	AssessedCount     int
	TotalWeight       int
	UnknownWeight     int
	EarnedHalfUnits   int
	PossibleHalfUnits int
	// ScoreBasisPoints is nil if nothing has been assessed. Otherwise it is the
	// rounded evidence-backed coverage, with unknowns visible separately. Strict
	// display bounds use outward rounding and may differ by one basis point.
	// 10,000 basis points means 100% under this stated rubric, not a probability.
	ScoreBasisPoints    *int
	LowerBasisPoints    int
	UpperBasisPoints    int
	AssessedBasisPoints int
	Breakdown           []Breakdown
}

// Evaluate preserves requirement order and performs deterministic integer
// arithmetic. Unknown information remains unknown, never automatically a gap.
// Supported=1, partial=1/2, gap=0; unknown spans [0,1]. Upper/lower are rubric
// bounds for unresolved requirements, NOT statistical confidence intervals.
func Evaluate(requirements []Requirement, assessments []Assessment) (*Result, error) {
	if len(requirements) == 0 || len(requirements) > 200 || len(assessments) > len(requirements) {
		return nil, ErrInvalidInput
	}
	known := make(map[string]bool, len(requirements))
	for _, requirement := range requirements {
		if requirement.ID == "" || len(requirement.ID) > 128 || known[requirement.ID] || requirement.Weight < 1 || requirement.Weight > 5 {
			return nil, ErrInvalidInput
		}
		known[requirement.ID] = true
	}
	decisions := make(map[string]Assessment, len(assessments))
	for _, assessment := range assessments {
		if !known[assessment.RequirementID] || len(assessment.EvidenceIDs) > 10 {
			return nil, ErrInvalidInput
		}
		if _, duplicate := decisions[assessment.RequirementID]; duplicate {
			return nil, ErrInvalidInput
		}
		switch assessment.Status {
		case Supported, Partial:
			if len(assessment.EvidenceIDs) == 0 {
				return nil, ErrInvalidInput
			}
		case Gap, Unknown:
			// These decisions do not claim supporting evidence. Context/reasons
			// belong separately in the future domain/API record.
			if len(assessment.EvidenceIDs) != 0 {
				return nil, ErrInvalidInput
			}
		default:
			return nil, ErrInvalidInput
		}
		seen := map[string]bool{}
		for _, id := range assessment.EvidenceIDs {
			if id == "" || len(id) > 128 || seen[id] {
				return nil, ErrInvalidInput
			}
			seen[id] = true
		}
		decisions[assessment.RequirementID] = assessment
	}
	result := &Result{RubricVersion: RubricVersion, RequirementCount: len(requirements), Breakdown: make([]Breakdown, 0, len(requirements))}
	for _, requirement := range requirements {
		decision, exists := decisions[requirement.ID]
		if !exists {
			decision = Assessment{Status: Unknown}
		}
		row := Breakdown{RequirementID: requirement.ID, Weight: requirement.Weight, Status: decision.Status,
			EvidenceIDs: append([]string{}, decision.EvidenceIDs...), PossibleHalfUnits: 2 * requirement.Weight}
		switch decision.Status {
		case Supported:
			row.EarnedHalfUnits = row.PossibleHalfUnits
			result.AssessedCount++
		case Partial:
			row.EarnedHalfUnits = requirement.Weight
			result.AssessedCount++
		case Gap:
			result.AssessedCount++
		case Unknown:
			result.UnknownWeight += requirement.Weight
		}
		result.TotalWeight += requirement.Weight
		result.EarnedHalfUnits += row.EarnedHalfUnits
		result.PossibleHalfUnits += row.PossibleHalfUnits
		result.Breakdown = append(result.Breakdown, row)
	}
	result.LowerBasisPoints = result.EarnedHalfUnits * 10000 / result.PossibleHalfUnits
	upperNumerator := (result.EarnedHalfUnits + 2*result.UnknownWeight) * 10000
	result.UpperBasisPoints = (upperNumerator + result.PossibleHalfUnits - 1) / result.PossibleHalfUnits
	result.AssessedBasisPoints = roundedRatio(result.TotalWeight-result.UnknownWeight, result.TotalWeight)
	if result.AssessedCount > 0 {
		score := roundedRatio(result.EarnedHalfUnits, result.PossibleHalfUnits)
		result.ScoreBasisPoints = &score
	}
	return result, nil
}

func roundedRatio(numerator, denominator int) int {
	return (numerator*10000 + denominator/2) / denominator
}
