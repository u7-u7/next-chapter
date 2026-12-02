package careermatch

import (
	"errors"
	"reflect"
	"testing"
)

func TestCareerMatchWeightedCoverageAndUnknownBounds(t *testing.T) {
	requirements := []Requirement{{"r1", 3}, {"r2", 2}, {"r3", 1}, {"r4", 4}}
	decisions := []Assessment{{"r1", Supported, []string{"claim-a"}}, {"r2", Partial, []string{"claim-b"}}, {"r3", Gap, nil}}
	result, err := Evaluate(requirements, decisions)
	if err != nil {
		t.Fatal(err)
	}
	if result.RubricVersion != RubricVersion || result.TotalWeight != 10 || result.UnknownWeight != 4 || result.EarnedHalfUnits != 8 || result.PossibleHalfUnits != 20 {
		t.Fatalf("wrong transparent totals: %+v", result)
	}
	if result.ScoreBasisPoints == nil || *result.ScoreBasisPoints != 4000 || result.LowerBasisPoints != 4000 || result.UpperBasisPoints != 8000 || result.AssessedBasisPoints != 6000 || result.AssessedCount != 3 {
		t.Fatalf("wrong rubric bounds: %+v", result)
	}
	if result.Breakdown[3].Status != Unknown {
		t.Fatal("missing input must remain unknown, not gap")
	}
	for i, row := range result.Breakdown {
		if row.RequirementID != requirements[i].ID {
			t.Fatal("order changed")
		}
	}
	repeat, err := Evaluate(requirements, decisions)
	if err != nil || !reflect.DeepEqual(result, repeat) {
		t.Fatal("same input must have exactly reproducible output")
	}
	decisions[0].EvidenceIDs[0] = "modified"
	if result.Breakdown[0].EvidenceIDs[0] != "claim-a" {
		t.Fatal("result aliases caller-owned slice")
	}
}

func TestCareerMatchUnknownIsNotZeroFitOrKnownGap(t *testing.T) {
	unknown, err := Evaluate([]Requirement{{"r1", 1}}, nil)
	if err != nil {
		t.Fatal(err)
	}
	if unknown.ScoreBasisPoints != nil || unknown.LowerBasisPoints != 0 || unknown.UpperBasisPoints != 10000 || unknown.AssessedBasisPoints != 0 {
		t.Fatalf("unknown falsely scored: %+v", unknown)
	}
	gap, err := Evaluate([]Requirement{{"r1", 1}}, []Assessment{{"r1", Gap, nil}})
	if err != nil {
		t.Fatal(err)
	}
	if gap.ScoreBasisPoints == nil || *gap.ScoreBasisPoints != 0 || gap.UnknownWeight != 0 || gap.UpperBasisPoints != 0 || gap.AssessedBasisPoints != 10000 {
		t.Fatalf("known gap confused with unknown: %+v", gap)
	}
}

func TestCareerMatchIntegerRoundingAndConservation(t *testing.T) {
	for support := 0; support <= 5; support++ {
		for partial := 0; partial <= 5; partial++ {
			requirements := []Requirement{{"a", 5}, {"b", 3}, {"c", 2}}
			statuses := []string{Unknown, Gap, Partial, Supported, Unknown, Supported}
			decision := func(id, status string) Assessment {
				v := Assessment{RequirementID: id, Status: status}
				if status == Supported || status == Partial {
					v.EvidenceIDs = []string{"owned-confirmed-claim"}
				}
				return v
			}
			result, err := Evaluate(requirements, []Assessment{decision("a", statuses[support]), decision("b", statuses[partial])})
			if err != nil {
				t.Fatal(err)
			}
			earned, possible := 0, 0
			for _, row := range result.Breakdown {
				earned += row.EarnedHalfUnits
				possible += row.PossibleHalfUnits
			}
			if earned != result.EarnedHalfUnits || possible != result.PossibleHalfUnits || result.LowerBasisPoints > result.UpperBasisPoints || result.UpperBasisPoints > 10000 {
				t.Fatalf("nonconserving result: %+v", result)
			}
		}
	}
	result, err := Evaluate([]Requirement{{"a", 1}, {"b", 2}}, []Assessment{{"a", Supported, []string{"c"}}, {"b", Gap, nil}})
	if err != nil || result.LowerBasisPoints != 3333 {
		t.Fatalf("unexpected rounding: %+v %v", result, err)
	}
}

func TestCareerMatchRejectsMalformedOrUnsupportedDecisions(t *testing.T) {
	cases := []struct {
		requirements []Requirement
		decisions    []Assessment
	}{
		{nil, nil}, {[]Requirement{{"", 1}}, nil}, {[]Requirement{{"a", 0}}, nil}, {[]Requirement{{"a", 6}}, nil}, {[]Requirement{{"a", 1}, {"a", 1}}, nil},
		{[]Requirement{{"a", 1}}, []Assessment{{"other", Gap, nil}}}, {[]Requirement{{"a", 1}, {"b", 1}}, []Assessment{{"a", Gap, nil}, {"a", Gap, nil}}},
		{[]Requirement{{"a", 1}}, []Assessment{{"a", Supported, nil}}}, {[]Requirement{{"a", 1}}, []Assessment{{"a", Partial, nil}}},
		{[]Requirement{{"a", 1}}, []Assessment{{"a", Unknown, []string{"c"}}}}, {[]Requirement{{"a", 1}}, []Assessment{{"a", Gap, []string{"c"}}}},
		{[]Requirement{{"a", 1}}, []Assessment{{"a", "looks-qualified", []string{"c"}}}}, {[]Requirement{{"a", 1}}, []Assessment{{"a", Supported, []string{"c", "c"}}}},
		{[]Requirement{{"a", 1}}, []Assessment{{"a", Supported, []string{""}}}},
	}
	for i, tc := range cases {
		if _, err := Evaluate(tc.requirements, tc.decisions); !errors.Is(err, ErrInvalidInput) {
			t.Fatalf("case%d accepted: %v", i, err)
		}
	}
}

func TestCareerMatchBoundsRoundOutwardWithoutInventingUncertainty(t *testing.T) {
	result, err := Evaluate([]Requirement{{"a", 1}, {"b", 2}}, []Assessment{{"a", Partial, []string{"claim"}}, {"b", Gap, nil}})
	if err != nil {
		t.Fatal(err)
	}
	// Exact score is 1/6, so floor must not exceed it and ceiling must not
	// understate it. Score is a rounded display value, not a strict bound.
	if result.LowerBasisPoints != 1666 || result.UpperBasisPoints != 1667 || result.ScoreBasisPoints == nil || *result.ScoreBasisPoints != 1667 || result.UnknownWeight != 0 {
		t.Fatalf("rounding violates exact 1/6 bound or invents unknown weight: %+v", result)
	}
}
