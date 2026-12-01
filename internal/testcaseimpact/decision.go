// Package testcaseimpact tracks evidence-backed proposed edits to test cases.
package testcaseimpact

type Decision string
type Outcome string

const (
	Approve Decision = "approve"
	Reject  Decision = "reject"

	Applied         Outcome = "applied"
	Rejected        Outcome = "rejected"
	AlreadyDecided  Outcome = "already_decided"
	StaleCase       Outcome = "stale_case"
	StaleSource     Outcome = "stale_source"
	InvalidDecision Outcome = "invalid_decision"
)

type Activation struct {
	RequirementID                               string
	PreviousVersion, EffectiveVersion, Revision int
}

type Proposal struct {
	CaseID                 string
	CaseRevision           int
	FieldID, Before, After string
	Activation             Activation
	Citations              []Citation
}

type Snapshot struct {
	CaseID        string
	CaseRevision  int
	FieldID, Text string
	Activation    Activation
}

// EvaluateDecision must run under the same transaction that writes the edited
// field and decision. The caller checks scope before reading either record.
func EvaluateDecision(proposal Proposal, previous, requested Decision, current Snapshot) Outcome {
	if requested != Approve && requested != Reject {
		return InvalidDecision
	}
	if previous != "" && previous != requested {
		return AlreadyDecided
	}
	if requested == Reject {
		return Rejected
	}
	if previous == Approve {
		return Applied
	}
	if current.Activation != proposal.Activation {
		return StaleSource
	}
	if current.CaseID != proposal.CaseID || current.CaseRevision != proposal.CaseRevision ||
		current.FieldID != proposal.FieldID || current.Text != proposal.Before {
		return StaleCase
	}
	return Applied
}
