// Package testcaseassistant validates generated test case drafts and reviews.
package testcaseassistant

import (
	"errors"
	"strings"
)

type Snapshot struct {
	RequirementID string
	Version       int
	Text          string
}

type Citation struct {
	RequirementID string `json:"requirementId"`
	Version       int    `json:"version"`
	Start         int    `json:"start"`
	End           int    `json:"end"`
	Quote         string `json:"quote"`
}

func (c Citation) matches(s Snapshot) bool {
	if c.RequirementID != s.RequirementID || c.Version != s.Version || c.Start < 0 || c.End <= c.Start {
		return false
	}
	text := []rune(s.Text)
	return c.End <= len(text) && strings.TrimSpace(c.Quote) != "" && string(text[c.Start:c.End]) == c.Quote
}

type Status string

const (
	Supported           Status = "supported"
	Discrepancy         Status = "discrepancy"
	MissingEvidence     Status = "missing_evidence"
	ConflictingEvidence Status = "conflicting_evidence"
	UnknownCurrency     Status = "unknown_currency"
)

type Finding struct {
	Status                       Status     `json:"status"`
	FieldID                      string     `json:"fieldId"`
	FieldQuote                   string     `json:"fieldQuote"`
	OtherFieldID                 string     `json:"otherFieldId"`
	OtherFieldQuote              string     `json:"otherFieldQuote"`
	Role                         string     `json:"role"`
	State                        string     `json:"state"`
	Preconditions                string     `json:"preconditions"`
	Reason                       string     `json:"reason"`
	Proposal                     string     `json:"proposal"`
	Question                     string     `json:"question"`
	Citations                    []Citation `json:"citations"`
	QuestionKey, QuestionDetails string     `json:"-"`
}

type Report struct {
	Findings []Finding `json:"findings"`
}

type SourceRevision struct {
	RequirementID string `json:"requirementId"`
	Version       int    `json:"version"`
}

type CaseContext struct {
	Revision      int    `json:"revision"`
	Title         string `json:"title"`
	Role          string `json:"role"`
	State         string `json:"state"`
	Preconditions string `json:"preconditions"`
}

type Basis struct {
	Sources         []Snapshot        `json:"sources"`
	Fields          map[string]string `json:"fields"`
	Unresolved      []SourceRevision  `json:"unresolved"`
	Selected        *SourceRevision   `json:"selected"`
	Case            *CaseContext      `json:"case"`
	EffectiveEpochs map[string]int    `json:"-"`
}

var ErrInvalidReport = errors.New("invalid test case assistant report")

func Validate(report Report, basis Basis) error {
	for _, finding := range report.Findings {
		if !validField(basis.Fields, finding.FieldID, finding.FieldQuote) {
			return ErrInvalidReport
		}
		if finding.OtherFieldID != "" || finding.OtherFieldQuote != "" {
			if finding.OtherFieldID == finding.FieldID ||
				!validField(basis.Fields, finding.OtherFieldID, finding.OtherFieldQuote) {
				return ErrInvalidReport
			}
		}
		distinct := make(map[Citation]bool)
		for _, cite := range finding.Citations {
			if distinct[cite] || !hasCitation(basis.Sources, cite) {
				return ErrInvalidReport
			}
			distinct[cite] = true
		}
		if !validFinding(finding) {
			return ErrInvalidReport
		}
	}
	return nil
}

func validField(fields map[string]string, id, quote string) bool {
	text, exists := fields[id]
	return exists && strings.TrimSpace(quote) != "" && strings.Contains(text, quote)
}

func hasCitation(sources []Snapshot, cite Citation) bool {
	for _, source := range sources {
		if cite.matches(source) {
			return true
		}
	}
	return false
}

func validFinding(f Finding) bool {
	switch f.Status {
	case Supported:
		return len(f.Citations) > 0
	case Discrepancy:
		return len(f.Citations) > 0 && strings.TrimSpace(f.Proposal) != ""
	case MissingEvidence, UnknownCurrency:
		return len(f.Citations) == 0 && strings.TrimSpace(f.Question) != "" && strings.TrimSpace(f.Proposal) == ""
	case ConflictingEvidence:
		if len(f.Citations) < 2 || strings.TrimSpace(f.Question) == "" || strings.TrimSpace(f.Proposal) != "" {
			return false
		}
		for _, cite := range f.Citations[1:] {
			if cite.RequirementID != f.Citations[0].RequirementID {
				return true
			}
		}
	}
	return false
}
