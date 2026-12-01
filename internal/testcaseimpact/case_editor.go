package testcaseimpact

import (
	"context"
	"database/sql"
	"errors"
	"math"

	"github.com/VolkovDani/project-creator/internal/testcase"
)

type StoredCaseEditor struct{}

func (StoredCaseEditor) ReadField(ctx context.Context, tx *sql.Tx, scope Scope, caseID, fieldID string) (int, string, error) {
	scoped := testcase.Scope{Workspace: scope.Workspace, Project: scope.ProjectID}
	revision, value, err := testcase.ReadImpactField(ctx, tx, scoped, caseID, fieldID)
	if errors.Is(err, testcase.ErrImpactFieldUnavailable) {
		return 0, "", nil
	}
	return revision, value, err
}

func (StoredCaseEditor) WriteField(ctx context.Context, tx *sql.Tx, scope Scope, proposal Proposal) error {
	scoped := testcase.Scope{Workspace: scope.Workspace, Project: scope.ProjectID}
	var evidence []testcase.Evidence
	for _, ref := range proposal.Citations {
		if ref.Version == proposal.Activation.EffectiveVersion {
			if ref.Version > math.MaxInt32 || ref.Start < 0 || ref.End <= ref.Start || ref.End > math.MaxInt32 {
				return ErrInvalidReport
			}
			evidence = append(evidence, testcase.Evidence{
				RequirementID: ref.RequirementID, Version: int32(ref.Version), Start: int32(ref.Start), End: int32(ref.End),
			})
		}
	}
	return testcase.ApplyImpactField(ctx, tx, scoped, proposal.CaseID, proposal.FieldID, proposal.CaseRevision,
		proposal.Before, proposal.After, proposal.Activation.RequirementID, evidence)
}
