package testcase

import (
	"context"
	"database/sql"
	"encoding/json"
	"errors"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

var ErrImpactFieldUnavailable = errors.New("test case field unavailable")
var ErrImpactReplacementInvalid = errors.New("invalid test case field replacement")

type impactField struct {
	column, jsonKey string
	index           int
	text            string
}

func findImpactField(item *Case, fieldID string) (impactField, bool) {
	kind, id, valid := strings.Cut(fieldID, ":")
	if !valid || id == "" || item == nil {
		return impactField{}, false
	}
	switch kind {
	case "action", "expectation":
		for i, step := range item.Steps {
			if step.ID != id {
				continue
			}
			if kind == "action" {
				return impactField{"steps", "Action", i, step.Action}, true
			}
			return impactField{"steps", "ExpectedOutcome", i, step.ExpectedOutcome}, true
		}
	case "criterion":
		for i, criterion := range item.PassCriteria {
			if criterion.ID == id {
				return impactField{"pass_criteria", "Text", i, criterion.Text}, true
			}
		}
	}
	return impactField{}, false
}

// ValidImpactReplacement checks an edit against the same field contract as
// manual authoring before a proposal is stored or applied.
func ValidImpactReplacement(fieldID, text string) bool {
	kind, id, valid := strings.Cut(fieldID, ":")
	if !valid || id == "" {
		return false
	}
	switch kind {
	case "expectation":
		kind = "expectedOutcome"
	case "action", "criterion":
	default:
		return false
	}
	rule := rules.Fields[kind]
	return utf8.ValidString(text) && !strings.ContainsRune(text, 0) && strings.Trim(text, " \t\r\n") == text &&
		(!rule.Required || text != "") && utf8.RuneCountInString(text) <= rule.MaxLength
}

func ReadImpactField(ctx context.Context, tx *sql.Tx, scope Scope, caseID, fieldID string) (int, string, error) {
	item, err := load(ctx, tx, scope, caseID, true)
	if err != nil {
		return 0, "", err
	}
	field, ok := findImpactField(item, fieldID)
	if !ok {
		return 0, "", ErrImpactFieldUnavailable
	}
	return int(item.Revision), field.text, nil
}

func ApplyImpactField(ctx context.Context, tx *sql.Tx, scope Scope, caseID, fieldID string, revision int, before, after, sourceID string, evidence []Evidence) error {
	item, err := load(ctx, tx, scope, caseID, true)
	if err != nil {
		return err
	}
	field, ok := findImpactField(item, fieldID)
	if !ok || int(item.Revision) != revision || field.text != before {
		return ErrImpactFieldUnavailable
	}
	if !ValidImpactReplacement(fieldID, after) {
		return ErrImpactReplacementInvalid
	}
	args := []any{scope.Workspace, scope.Project, caseID, revision, strconv.Itoa(field.index), field.jsonKey, after, before}
	patch := "jsonb_set(" + field.column + ",ARRAY[$5::text,$6::text],to_jsonb($7::text),false)"
	if field.jsonKey == "ExpectedOutcome" {
		copy := *item
		copy.Steps = slices.Clone(item.Steps)
		step := &copy.Steps[field.index]
		step.Evidence = make([]Evidence, 0, len(item.Steps[field.index].Evidence)+len(evidence))
		for _, ref := range item.Steps[field.index].Evidence {
			if ref.RequirementID != sourceID {
				step.Evidence = append(step.Evidence, ref)
			}
		}
		for _, ref := range evidence {
			if !slices.Contains(step.Evidence, ref) {
				step.Evidence = append(step.Evidence, ref)
			}
		}
		if len(step.Evidence) > rules.Limits["evidence"] {
			return ErrImpactReplacementInvalid
		}
		invalid, err := validateReferences(ctx, tx, scope, copy, item)
		if err != nil {
			return err
		}
		if len(invalid) > 0 {
			return ErrImpactReplacementInvalid
		}
		encoded, err := json.Marshal(step.Evidence)
		if err != nil {
			return err
		}
		patch = "jsonb_set(" + patch + ",ARRAY[$5::text,'Evidence'],$9::jsonb,true)"
		args = append(args, encoded)
	}
	// The column and property are fixed by findImpactField. Other JSON fields
	// are preserved, including unaffected branches and their historical evidence.
	result, err := tx.ExecContext(ctx, `UPDATE test_cases SET revision=revision+1,`+field.column+"="+patch+
		` WHERE workspace=$1 AND project_id=$2 AND id=$3 AND revision=$4 AND `+field.column+
		`#>>ARRAY[$5::text,$6::text]=$8`, args...)
	if err != nil {
		return err
	}
	changed, err := result.RowsAffected()
	if err != nil {
		return err
	}
	if changed != 1 {
		return ErrImpactFieldUnavailable
	}
	return nil
}
