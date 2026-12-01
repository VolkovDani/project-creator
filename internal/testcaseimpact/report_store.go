package testcaseimpact

import (
	"context"
	"crypto/rand"
	"database/sql"
	"encoding/hex"
	"encoding/json"
	"errors"
	"strings"
	"time"

	"github.com/VolkovDani/project-creator/internal/testcase"
)

type CaseSummary struct {
	ID, Title string
}

type Citation struct {
	RequirementID       string
	Version, Start, End int
	Quote               string
}

type Edit struct {
	ID string
	Proposal
	CaseTitle, Role, State, Preconditions, Reason string
	Decision                                      Decision
}

type Report struct {
	ID string
	Activation
	Incomplete                                        bool
	Examined, Candidates                              []CaseSummary
	Edits                                             []Edit
	GeneratorProfile, EmbeddingProfile, PromptVersion string
	CacheKey                                          string `json:"-"`
}

var ErrInvalidReport = errors.New("invalid test case impact report")
var ErrStaleReport = errors.New("test case impact report basis changed")

func (s *Store) GetReport(ctx context.Context, scope Scope, id string) (*Report, error) {
	return s.readReport(ctx, scope, id, "")
}

func (s *Store) LookupReport(ctx context.Context, scope Scope, key string, ttl time.Duration) (*Report, error) {
	if key == "" {
		return nil, nil
	}
	if ttl > 0 {
		// Expiration only removes reuse eligibility. Reports with decisions stay
		// available through their original IDs for later review.
		_, err := s.db.ExecContext(ctx, `UPDATE test_case_impact_reports SET cache_key=NULL
			WHERE workspace=$1 AND project_id=$2 AND cache_key=$3 AND created_at<=clock_timestamp()-$4*interval '1 microsecond'`,
			scope.Workspace, scope.ProjectID, key, ttl.Microseconds())
		if err != nil {
			return nil, err
		}
	}
	return s.readReport(ctx, scope, "", key)
}

func (s *Store) readReport(ctx context.Context, scope Scope, id, key string) (*Report, error) {
	tx, err := s.db.BeginTx(ctx, &sql.TxOptions{Isolation: sql.LevelRepeatableRead, ReadOnly: true})
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	report, err := loadReport(ctx, tx, scope, id, key)
	if err != nil {
		return nil, err
	}
	return report, tx.Commit()
}

func loadReport(ctx context.Context, tx *sql.Tx, scope Scope, id, key string) (*Report, error) {
	var summary []byte
	err := tx.QueryRowContext(ctx, `
		SELECT id,summary FROM test_case_impact_reports WHERE workspace=$1 AND project_id=$2
			AND (($3<>'' AND id=$3) OR ($3='' AND cache_key=$4))`, scope.Workspace, scope.ProjectID, id, key).Scan(&id, &summary)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil
	}
	if err != nil {
		return nil, err
	}
	var report Report
	if err := json.Unmarshal(summary, &report); err != nil {
		return nil, err
	}
	report.ID = id
	rows, err := tx.QueryContext(ctx, `
		SELECT id,proposal,coalesce(decision,'') FROM test_case_impact_edits
		WHERE workspace=$1 AND project_id=$2 AND report_id=$3 ORDER BY position`, scope.Workspace, scope.ProjectID, id)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	for rows.Next() {
		var edit Edit
		var editID string
		var raw []byte
		var decision Decision
		if err = rows.Scan(&editID, &raw, &decision); err != nil {
			return nil, err
		}
		if err = json.Unmarshal(raw, &edit); err != nil {
			return nil, err
		}
		edit.ID, edit.Decision = editID, decision
		report.Edits = append(report.Edits, edit)
	}
	return &report, rows.Err()
}

func (s *Store) SaveReport(ctx context.Context, scope Scope, report Report) (*Report, error) {
	if scope.Workspace == "" || scope.ProjectID == "" || report.RequirementID == "" {
		return nil, ErrInvalidReport
	}
	tx, err := s.db.BeginTx(ctx, nil)
	if err != nil {
		return nil, err
	}
	defer tx.Rollback()
	current, err := lockedActivation(ctx, tx, scope, report.RequirementID)
	if err != nil {
		return nil, err
	}
	if current != report.Activation {
		return nil, ErrStaleReport
	}
	if err = lockImpactEvents(ctx, tx); err != nil {
		return nil, err
	}
	current, err = lockedActivation(ctx, tx, scope, report.RequirementID)
	if err != nil {
		return nil, err
	}
	if current != report.Activation {
		return nil, ErrStaleReport
	}
	if len(report.Edits) > 0 {
		previous, active, err := activationTexts(ctx, tx, scope, current)
		if err != nil {
			return nil, err
		}
		if err = validateReportEdits(report.Edits, current, previous, active); err != nil {
			return nil, err
		}
	}
	report.ID, err = newReportToken()
	if err != nil {
		return nil, err
	}
	summary := report
	summary.Edits = nil
	encoded, err := json.Marshal(summary)
	if err != nil {
		return nil, err
	}
	key := report.CacheKey
	if report.Incomplete {
		key = ""
	}
	var savedID string
	err = tx.QueryRowContext(ctx, `
		INSERT INTO test_case_impact_reports(workspace,project_id,id,requirement_id,activation_revision,summary,cache_key)
		VALUES($1,$2,$3,$4,$5,$6,nullif($7,'')) ON CONFLICT(workspace,project_id,cache_key) DO NOTHING RETURNING id`,
		scope.Workspace, scope.ProjectID, report.ID, current.RequirementID, current.Revision, encoded, key).Scan(&savedID)
	if errors.Is(err, sql.ErrNoRows) {
		result, err := loadReport(ctx, tx, scope, "", key)
		if err != nil {
			return nil, err
		}
		if result == nil {
			return nil, ErrUnavailable
		}
		return result, tx.Commit()
	}
	if err != nil {
		return nil, err
	}
	report.Edits = append([]Edit(nil), report.Edits...)
	for i := range report.Edits {
		edit := &report.Edits[i]
		edit.ID, err = newReportToken()
		if err != nil {
			return nil, err
		}
		raw, err := json.Marshal(edit)
		if err != nil {
			return nil, err
		}
		_, err = tx.ExecContext(ctx, `
			INSERT INTO test_case_impact_edits(workspace,project_id,report_id,id,case_id,pending_case_revision,field_id,position,proposal)
			VALUES($1,$2,$3,$4,$5,$6,$7,$8,$9)`, scope.Workspace, scope.ProjectID, report.ID, edit.ID, edit.CaseID,
			edit.CaseRevision, edit.FieldID, i, raw)
		if err != nil {
			return nil, err
		}
	}
	if err = impactEvent(ctx, tx, scope); err != nil {
		return nil, err
	}
	return &report, tx.Commit()
}

func activationTexts(ctx context.Context, tx *sql.Tx, scope Scope, activation Activation) ([]rune, []rune, error) {
	var previous, active string
	err := tx.QueryRowContext(ctx, `
		SELECT old.text,active.text FROM active_requirements r
		JOIN requirement_text_revisions old ON old.requirement_id=r.id AND old.version=$4
		JOIN requirement_text_revisions active ON active.requirement_id=r.id AND active.version=$5
		WHERE r.workspace=$1 AND r.project_id=$2 AND r.id=$3`,
		scope.Workspace, scope.ProjectID, activation.RequirementID, activation.PreviousVersion, activation.EffectiveVersion).Scan(&previous, &active)
	if errors.Is(err, sql.ErrNoRows) {
		return nil, nil, ErrStaleReport
	}
	if err != nil {
		return nil, nil, err
	}
	return []rune(previous), []rune(active), nil
}

func validateReportEdits(edits []Edit, activation Activation, previous, active []rune) error {
	type target struct{ caseID, fieldID string }
	seen := map[target]bool{}
	for _, edit := range edits {
		target := target{edit.CaseID, edit.FieldID}
		if edit.Activation != activation || edit.CaseID == "" || edit.CaseRevision < 1 ||
			edit.After == edit.Before || !testcase.ValidImpactReplacement(edit.FieldID, edit.After) ||
			strings.TrimSpace(edit.Reason) == "" || edit.Decision != "" || seen[target] {
			return ErrInvalidReport
		}
		seen[target] = true
		hasPrevious, hasActive := false, false
		for _, ref := range edit.Citations {
			if ref.RequirementID != activation.RequirementID || ref.Start < 0 || ref.End <= ref.Start {
				return ErrInvalidReport
			}
			var original []rune
			switch ref.Version {
			case activation.PreviousVersion:
				original, hasPrevious = previous, true
			case activation.EffectiveVersion:
				original, hasActive = active, true
			default:
				return ErrInvalidReport
			}
			if ref.End > len(original) || string(original[ref.Start:ref.End]) != ref.Quote {
				return ErrInvalidReport
			}
		}
		if !hasPrevious || !hasActive {
			return ErrInvalidReport
		}
	}
	return nil
}

func newReportToken() (string, error) {
	id := make([]byte, 16)
	if _, err := rand.Read(id); err != nil {
		return "", err
	}
	return hex.EncodeToString(id), nil
}
