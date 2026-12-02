package careerinterview_test

import (
	"testing"

	"github.com/Tencent/WeKnora/internal/infrastructure/careerinterview"
)

// Consumers can construct an exported zero value without calling Prepare. That
// must never validate output or yield an apparently prepared model payload.
func TestInterviewPublicZeroPreparedCannotValidate(t *testing.T) {
	question := []byte(`{"text":"arbitrary ungrounded question","source_references":[],"answer_references":[]}`)
	review := []byte(`{"rubric_version":"interview-subjective-evidence-v1","assessment_kind":"model_subjective","dimensions":[]}`)
	for _, p := range []*careerinterview.Prepared{nil, {}, new(careerinterview.Prepared)} {
		if _, err := p.ParseQuestion(question); err == nil {
			t.Fatal("unprepared value accepted an ungrounded question")
		}
		if _, err := p.ParseReview(review); err == nil {
			t.Fatal("unprepared value accepted a review")
		}
		input := p.ModelInput()
		if input.Operation != "" || input.Sources != nil || input.Transcript != nil || input.SessionRevision != 0 {
			t.Fatal("unprepared value yielded selected model input")
		}
	}
}
