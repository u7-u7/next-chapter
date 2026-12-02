package repository

import (
	"encoding/json"
	"fmt"
	"strings"
	"unicode/utf8"

	"github.com/Tencent/WeKnora/internal/infrastructure/careeranswer"
	"github.com/Tencent/WeKnora/internal/types"
	"gorm.io/gorm"
)

func evaluationReviewAnswer(tx *gorm.DB, s types.CareerScope, ref types.CareerEvaluationRetrievalRef, caseID, answerID string) (*types.CareerAnswerRecord, *evaluationAnswerPair, error) {
	row, e := answerFind(tx, s, answerID)
	if e != nil {
		return nil, nil, e
	}
	if row.RetrievalMode != "evaluation" || (row.Status != "succeeded" && row.Status != "no_evidence") {
		return nil, nil, types.ErrCareerConflict
	}
	var link evaluationAnswerLink
	if e = documentScope(tx, s).Take(&link, "answer_id=?", row.ID).Error; e != nil {
		return nil, nil, structureNotFound(e)
	}
	var pair evaluationAnswerPair
	if e = documentScope(tx, s).Take(&pair, "id=?", link.PairID).Error; e != nil {
		return nil, nil, structureNotFound(e)
	}
	if pair.RunID != ref.RunID || pair.CaseID != caseID || link.Arm != ref.Arm ||
		pair.ModelID != row.ModelID || pair.ModelDigest != row.ModelDigest {
		return nil, nil, types.ErrCareerConflict
	}
	return row, &pair, nil
}

func evaluationReviewContent(c *types.CareerEvaluationCaseObservation, row *types.CareerAnswerRecord, pair *evaluationAnswerPair, p *careeranswer.Prepared, choices []string) error {
	a, e := p.Parse(row.OutputJSON)
	if e != nil {
		return types.ErrCareerConflict
	}
	var pins []careeranswer.MemoryCandidate
	if json.Unmarshal(row.EvidenceJSON, &pins) != nil || pins == nil {
		return types.ErrCareerConflict
	}
	ids := make(map[string]string, len(pins))
	for i, pin := range pins {
		ids[fmt.Sprintf("c%d", i+1)] = pin.EvidenceID
	}
	parts := make([]string, 0, len(a.Claims))
	cites := []types.CareerEvaluationCitation{}
	offset := 0
	for _, claim := range a.Claims {
		end := offset + utf8.RuneCountInString(claim.Text)
		for _, ref := range claim.Citations {
			if len(cites) >= len(choices) || ids[ref.CandidateID] == "" {
				return types.ErrCareerEvaluationInvalid
			}
			cites = append(cites, types.CareerEvaluationCitation{
				AnswerStart: offset, AnswerEnd: end, EvidenceID: ids[ref.CandidateID], Support: choices[len(cites)],
				Source: &types.CareerEvaluationGeneratedSpan{Start: ref.Start, End: ref.End, Quote: ref.Quote},
			})
		}
		parts = append(parts, claim.Text)
		offset = end + 1
	}
	if len(choices) != len(cites) {
		return types.ErrCareerEvaluationInvalid
	}
	c.Answer, c.Citations = strings.Join(parts, "\n"), cites
	c.GeneratedReview = nil
	c.GeneratedAnswer = &types.CareerEvaluationGeneratedAnswer{AnswerID: row.ID, PairID: pair.ID, ModelID: row.ModelID,
		ModelName: row.ModelName, OutputDigest: structureDigest(string(row.OutputJSON)), Status: row.Status}
	return nil
}

func materializeGeneratedReviews(tx *gorm.DB, s types.CareerScope, in types.CareerEvaluationObservationCreate) (types.CareerEvaluationObservationContent, error) {
	content := in.Content
	content.Cases = append([]types.CareerEvaluationCaseObservation{}, content.Cases...)
	for i := range content.Cases {
		c := &content.Cases[i]
		if c.GeneratedAnswer != nil {
			return content, types.ErrCareerEvaluationInvalid
		}
		review := c.GeneratedReview
		if review == nil {
			continue
		}
		if in.RetrievalRef == nil || c.State != "observed" || c.Answer != "" || len(c.Citations) != 0 ||
			c.ReportedLatencyMS != nil || review.Support == nil || len(review.Support) > types.CareerEvaluationMaxCitations {
			return content, types.ErrCareerEvaluationInvalid
		}
		row, pair, e := evaluationReviewAnswer(tx, s, *in.RetrievalRef, c.CaseID, review.AnswerID)
		if e != nil {
			return content, e
		}
		prepared, e := evaluationPrepared(tx, s, row, false)
		if e != nil {
			return content, e
		}
		if e = evaluationReviewContent(c, row, pair, prepared, review.Support); e != nil {
			return content, e
		}
		c.GeneratedAnswer.TokenUsage, e = readAnswerTokenUsage(tx, s, row)
		if e != nil {
			return content, e
		}
		if c.GeneratedAnswer.TokenUsage != nil {
			rate, err := readAnswerRate(tx, s, row.ID)
			if err != nil {
				return content, err
			}
			c.GeneratedAnswer.EstimatedCost = rate.Estimate(c.GeneratedAnswer.TokenUsage)
		}
	}
	return content, nil
}

func verifyEvaluationGeneratedReviews(tx *gorm.DB, s types.CareerScope, v *types.CareerEvaluationObservation) error {
	for _, c := range v.Cases {
		a := c.GeneratedAnswer
		if a == nil {
			continue
		}
		if v.Retrieval == nil {
			return types.ErrCareerConflict
		}
		row, pair, e := evaluationReviewAnswer(tx, s, v.Retrieval.CareerEvaluationRetrievalRef, c.CaseID, a.AnswerID)
		if e != nil {
			return e
		}
		if a.PairID != pair.ID || a.ModelID != row.ModelID || a.ModelName != row.ModelName ||
			a.Status != row.Status || a.OutputDigest != structureDigest(string(row.OutputJSON)) {
			return types.ErrCareerConflict
		}
		if a.TokenUsage != nil {
			counts, err := readAnswerTokenUsage(tx, s, row)
			if err != nil {
				return err
			}
			if counts == nil || *counts != *a.TokenUsage {
				return types.ErrCareerConflict
			}
		}
		if a.EstimatedCost != nil {
			rate, err := readAnswerRate(tx, s, row.ID)
			if err != nil {
				return err
			}
			cost := rate.Estimate(a.TokenUsage)
			if cost == nil || *cost != *a.EstimatedCost {
				return types.ErrCareerConflict
			}
		}
	}
	return nil
}
