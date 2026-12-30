package projectchat

import (
	"errors"
	"strings"
	"unicode/utf8"
)

var (
	ErrInvalidAnswer   = errors.New("invalid_answer")
	ErrInvalidCitation = errors.New("invalid_citation")
)

const ProposalStatus = "proposal"

type EvidenceStatus string

const (
	EvidenceCurrent     EvidenceStatus = "current"
	EvidenceUnavailable EvidenceStatus = "unavailable"
	EvidenceStale       EvidenceStatus = "stale"
)

// Answer keeps interpretations separate from claims backed by observations.
type Answer struct {
	Facts       []Fact
	Conclusions []string
	Status      string
}

func validEvidence(e Evidence) bool {
	if e.Status != EvidenceCurrent || e.Ref.Kind != "requirement" || e.Ref.ProjectID == "" ||
		e.Ref.ID == "" || e.Ref.Version < 1 || !utf8.ValidString(e.Quote) || strings.TrimSpace(e.Quote) == "" {
		return false
	}
	var span *[2]int
	if e.Start != nil || e.End != nil {
		if e.Start == nil || e.End == nil || *e.Start < 0 || *e.End <= *e.Start ||
			*e.End-*e.Start != utf8.RuneCountInString(e.Quote) {
			return false
		}
		span = &[2]int{*e.Start, *e.End}
	}
	return e.Ref.URL == requirementRef(e.Ref.ProjectID, e.Ref.ID, e.Ref.Version, span).URL
}

// ValidateAnswer resolves exact IDs against the current run's authorized
// observations. A citation establishes provenance, not semantic entailment.
func ValidateAnswer(answer Answer, evidence map[string]Evidence) (Answer, error) {
	if len(answer.Facts) > 20 || len(answer.Conclusions) > 20 || len(answer.Facts)+len(answer.Conclusions) == 0 {
		return Answer{}, ErrInvalidAnswer
	}
	out := Answer{Status: ProposalStatus, Facts: []Fact{}, Conclusions: []string{}}
	for _, fact := range answer.Facts {
		if !nonblank(fact.Text, 4000) {
			return Answer{}, ErrInvalidAnswer
		}
		if len(fact.EvidenceIDs) == 0 || len(fact.EvidenceIDs) > 16 {
			return Answer{}, ErrInvalidCitation
		}
		resolved := Fact{Text: fact.Text, EvidenceIDs: append([]string(nil), fact.EvidenceIDs...)}
		for _, id := range fact.EvidenceIDs {
			e, ok := evidence[id]
			if !nonblank(id, 128) || !ok || !validEvidence(e) {
				return Answer{}, ErrInvalidCitation
			}
			resolved.Evidence = append(resolved.Evidence, cloneEvidence(e))
		}
		out.Facts = append(out.Facts, resolved)
	}
	for _, c := range answer.Conclusions {
		if !nonblank(c, 4000) {
			return Answer{}, ErrInvalidAnswer
		}
		out.Conclusions = append(out.Conclusions, c)
	}
	return out, nil
}
