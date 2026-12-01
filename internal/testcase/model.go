package testcase

import (
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/contracts"
	"github.com/VolkovDani/project-creator/internal/project"
)

type Scope struct {
	Workspace, Project string
}

type Case struct {
	ID, Title, ProductRole, InitialState, Preconditions string
	Revision                                            int32
	Steps                                               []Step
	PassCriteria                                        []Criterion
	Coverage                                            []Coverage
}

type Item struct {
	ID, Title string
	Revision  int32
}

type Step struct {
	ID, Action, ExpectedOutcome string
	Evidence                    []Evidence
}

type Criterion struct {
	ID, Text string
}

type Evidence struct {
	RequirementID       string
	Version, Start, End int32
}

type Coverage struct {
	RequirementID       string
	Version, Start, End *int32
}

type Source struct {
	RequirementID       string
	CurrentVersion      int32
	ActivationRevision  int32
	Archived            bool
	Effective, Revision *Revision
}

type Revision struct {
	Version                          int32
	Text                             string
	ClassificationRevision           *int32
	SemanticType, RepresentationType *string
}

type SourceItem struct {
	RequirementID string
	Revision      Revision
}

type Purpose string

const (
	CoverageSource Purpose = "COVERAGE"
	EvidenceSource Purpose = "EVIDENCE"
)

var rules = contracts.TestCaseRules()

func fieldError(code, key string, path ...string) project.FieldError {
	return project.FieldError{Path: append([]string{"input"}, path...), Code: code, MessageKey: key}
}

func conflict(path string) []project.FieldError {
	return []project.FieldError{fieldError("CONFLICT", "testCases.conflict", path)}
}

func invalidSource(path ...string) project.FieldError {
	return fieldError("INVALID_SOURCE", "testCases.invalidSource", path...)
}

func invalidRange(path ...string) project.FieldError {
	return fieldError("INVALID_RANGE", "testCases.invalidRange", path...)
}

func validate(c *Case) []project.FieldError {
	var errs []project.FieldError
	field := func(value *string, key string, path ...string) {
		*value = strings.Trim(*value, " \t\n\r")
		rule := rules.Fields[key]
		switch {
		case !utf8.ValidString(*value) || strings.ContainsRune(*value, 0):
			errs = append(errs, fieldError("INVALID_ENCODING", "validation.invalidEncoding", path...))
		case rule.Required && *value == "":
			errs = append(errs, fieldError("REQUIRED", "validation.required", path...))
		case utf8.RuneCountInString(*value) > rule.MaxLength:
			e := fieldError("MAX_LENGTH", "validation.maxLength", path...)
			e.Params = map[string]int{"max": rule.MaxLength}
			errs = append(errs, e)
		}
	}
	list := func(key string, length int, required bool, path ...string) bool {
		if max := rules.Limits[key]; length > max {
			e := fieldError("MAX_ITEMS", "testCases.maxItems", path...)
			e.Params = map[string]int{"max": max}
			errs = append(errs, e)
			return false
		}
		if required && length == 0 {
			errs = append(errs, fieldError("REQUIRED", "validation.required", path...))
		}
		return true
	}
	field(&c.Title, "title", "title")
	field(&c.ProductRole, "productRole", "productRole")
	field(&c.InitialState, "initialState", "initialState")
	field(&c.Preconditions, "preconditions", "preconditions")
	ids := map[string]bool{}
	checkID := func(id *string, list, index string) {
		field(id, "fieldId", list, index, "id")
		if ids[*id] {
			errs = append(errs, fieldError("DUPLICATE", "testCases.duplicate", list, index, "id"))
		}
		ids[*id] = true
	}
	if list("steps", len(c.Steps), true, "steps") {
		for i := range c.Steps {
			step := &c.Steps[i]
			index := strconv.Itoa(i)
			checkID(&step.ID, "steps", index)
			field(&step.Action, "action", "steps", index, "action")
			field(&step.ExpectedOutcome, "expectedOutcome", "steps", index, "expectedOutcome")
			if list("evidence", len(step.Evidence), false, "steps", index, "evidence") {
				for j, ref := range step.Evidence {
					if slices.Contains(step.Evidence[:j], ref) {
						errs = append(errs, fieldError("DUPLICATE", "testCases.duplicate", "steps", index, "evidence", strconv.Itoa(j)))
					}
				}
			}
		}
	}
	if list("passCriteria", len(c.PassCriteria), true, "passCriteria") {
		for i := range c.PassCriteria {
			criterion := &c.PassCriteria[i]
			index := strconv.Itoa(i)
			checkID(&criterion.ID, "passCriteria", index)
			field(&criterion.Text, "criterion", "passCriteria", index, "text")
		}
	}
	if list("coverage", len(c.Coverage), false, "coverage") {
		seen := map[string]bool{}
		for i, ref := range c.Coverage {
			if seen[ref.RequirementID] {
				errs = append(errs, fieldError("DUPLICATE", "testCases.duplicate", "coverage", strconv.Itoa(i)))
			}
			seen[ref.RequirementID] = true
		}
	}
	return errs
}

func sameCoverage(a, b Coverage) bool {
	return a.RequirementID == b.RequirementID && equalNumber(a.Version, b.Version) &&
		equalNumber(a.Start, b.Start) && equalNumber(a.End, b.End)
}

func equalNumber(a, b *int32) bool {
	return a == nil && b == nil || a != nil && b != nil && *a == *b
}
