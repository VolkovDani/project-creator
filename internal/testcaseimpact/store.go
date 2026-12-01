package testcaseimpact

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"strings"
)

type Scope struct {
	Workspace, ProjectID string
}

type CaseEditor interface {
	ReadField(context.Context, *sql.Tx, Scope, string, string) (int, string, error)
	WriteField(context.Context, *sql.Tx, Scope, Proposal) error
}

type Store struct {
	db    *sql.DB
	cases CaseEditor
}

var ErrUnavailable = errors.New("test case impact report unavailable")

func NewStore(db *sql.DB, cases CaseEditor) *Store {
	return &Store{db: db, cases: cases}
}

func (s *Store) Decide(ctx context.Context, scope Scope, reportID, editID string, decision Decision) (Outcome, error) {
	if decision != Approve && decision != Reject {
		return InvalidDecision, nil
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return "", err
	}
	defer tx.Rollback()
	// Different edits in a report can be decided independently, including on the
	// same case. Serialize these operations before locking edit or case rows.
	if _, err = tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(hashtext($1),hashtext($2))`, scope.Workspace, scope.ProjectID); err != nil {
		return "", err
	}
	proposal, previous, err := lockedEdit(ctx, tx, scope, reportID, editID)
	if err != nil {
		return "", err
	}
	var current Snapshot
	if decision == Approve && previous == "" {
		current.Activation, err = lockedActivation(ctx, tx, scope, proposal.Activation.RequirementID)
		if err != nil {
			return "", err
		}
		if current.Activation != proposal.Activation {
			return StaleSource, nil
		}
		current.CaseID, current.FieldID = proposal.CaseID, proposal.FieldID
		current.CaseRevision, current.Text, err = s.cases.ReadField(ctx, tx, scope, proposal.CaseID, proposal.FieldID)
		if err != nil {
			return "", err
		}
	}
	outcome := EvaluateDecision(proposal, previous, decision, current)
	if previous != "" || (outcome != Applied && outcome != Rejected) {
		return outcome, nil
	}
	if outcome == Applied {
		// Its pointer and the case row are locked. After serializing with the
		// source change event, re-read visibility before committing the patch.
		if err = lockImpactEvents(ctx, tx); err != nil {
			return "", err
		}
		active, err := lockedActivation(ctx, tx, scope, proposal.Activation.RequirementID)
		if err != nil {
			return "", err
		}
		if active != proposal.Activation {
			return StaleSource, nil
		}
		if err = s.cases.WriteField(ctx, tx, scope, proposal); err != nil {
			return "", err
		}
		if _, err = tx.ExecContext(ctx, `UPDATE test_case_impact_edits
			SET pending_case_revision=pending_case_revision+1
			WHERE workspace=$1 AND project_id=$2 AND report_id=$3 AND case_id=$4 AND id<>$5 AND decision IS NULL AND pending_case_revision=$6`,
			scope.Workspace, scope.ProjectID, reportID, proposal.CaseID, editID, proposal.CaseRevision); err != nil {
			return "", err
		}
	}
	if _, err = tx.ExecContext(ctx, `UPDATE test_case_impact_edits SET decision=$5, decided_at=clock_timestamp()
		WHERE workspace=$1 AND project_id=$2 AND report_id=$3 AND id=$4`, scope.Workspace, scope.ProjectID, reportID, editID, decision); err != nil {
		return "", err
	}
	if err := impactEvent(ctx, tx, scope); err != nil {
		return "", err
	}
	return outcome, tx.Commit()
}

func lockedEdit(ctx context.Context, tx *sql.Tx, scope Scope, reportID, editID string) (Proposal, Decision, error) {
	var raw []byte
	var pendingRevision int
	var previous string
	err := tx.QueryRowContext(ctx, `SELECT proposal,pending_case_revision,coalesce(decision,'') FROM test_case_impact_edits
		WHERE workspace=$1 AND project_id=$2 AND report_id=$3 AND id=$4 FOR UPDATE`,
		scope.Workspace, scope.ProjectID, reportID, editID).Scan(&raw, &pendingRevision, &previous)
	if errors.Is(err, sql.ErrNoRows) {
		return Proposal{}, "", ErrUnavailable
	}
	if err != nil {
		return Proposal{}, "", err
	}
	var proposal Proposal
	if err = json.Unmarshal(raw, &proposal); err != nil {
		return Proposal{}, "", err
	}
	proposal.CaseRevision = pendingRevision
	return proposal, Decision(previous), nil
}

func lockedActivation(ctx context.Context, tx *sql.Tx, scope Scope, requirementID string) (Activation, error) {
	current := Activation{RequirementID: requirementID}
	err := tx.QueryRowContext(ctx, `SELECT e.version,e.activation_revision,h.previous_version
		FROM requirements r JOIN requirement_effective_revisions e ON e.workspace=r.workspace AND e.project_id=r.project_id AND e.requirement_id=r.id
		JOIN requirement_effective_revision_history h ON h.workspace=e.workspace AND h.project_id=e.project_id
			AND h.requirement_id=e.requirement_id AND h.activation_revision=e.activation_revision
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3 AND r.archived_at IS NULL AND h.previous_version IS NOT NULL
		FOR UPDATE OF e`, scope.Workspace, scope.ProjectID, requirementID).
		Scan(&current.EffectiveVersion, &current.Revision, &current.PreviousVersion)
	if errors.Is(err, sql.ErrNoRows) {
		return Activation{}, nil
	}
	return current, err
}

func lockImpactEvents(ctx context.Context, tx *sql.Tx) error {
	_, err := tx.ExecContext(ctx, `SELECT pg_advisory_xact_lock(724183092)`)
	return err
}

func impactEvent(ctx context.Context, tx *sql.Tx, scope Scope) error {
	if err := lockImpactEvents(ctx, tx); err != nil {
		return err
	}
	tag := "project:" + scope.ProjectID + ":test-case-impact"
	if strings.TrimSpace(scope.Workspace) == "" {
		return ErrUnavailable
	}
	if _, err := tx.ExecContext(ctx, `INSERT INTO cache_events(id,workspace,keys) VALUES(md5(random()::text||clock_timestamp()::text),$1,ARRAY[$2])`, scope.Workspace, tag); err != nil {
		return err
	}
	_, err := tx.ExecContext(ctx, `DELETE FROM cache_events WHERE seq < (SELECT seq FROM cache_events ORDER BY seq DESC OFFSET 999 LIMIT 1)`)
	return err
}
