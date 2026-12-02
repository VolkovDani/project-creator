package api

import (
	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/vektah/gqlparser/v2/ast"
)

// authorizeViewer checks the selected operation before any resolver can read
// project data, call a provider, or mutate state.
func authorizeViewer(doc *ast.QueryDocument, operationName string, variables map[string]any, principal projectaccess.Principal) bool {
	operation := doc.Operations.ForName(operationName)
	if operation == nil || operation.Operation != ast.Query {
		return false
	}
	resolved := make(map[string]any, len(operation.VariableDefinitions))
	for _, variable := range operation.VariableDefinitions {
		if value, ok := variables[variable.Variable]; ok {
			resolved[variable.Variable] = value
		} else if variable.DefaultValue != nil {
			value, err := variable.DefaultValue.Value(nil)
			if err != nil {
				return false
			}
			resolved[variable.Variable] = value
		}
	}
	return authorizeViewerSelections(doc, operation.SelectionSet, resolved, principal)
}

func authorizeViewerSelections(doc *ast.QueryDocument, selections ast.SelectionSet, variables map[string]any, principal projectaccess.Principal) bool {
	for _, selection := range selections {
		switch selection := selection.(type) {
		case *ast.Field:
			switch selection.Name {
			case "projects", "projectsConnection", "analysisDefaultThreshold", "analysisDeletionRetentionDays", "__typename":
				continue
			}
			argumentName := "projectId"
			if selection.Name == "project" {
				argumentName = "id"
			}
			argument := selection.Arguments.ForName(argumentName)
			if argument == nil {
				return false
			}
			id, err := argument.Value.Value(variables)
			projectID, ok := id.(string)
			if err != nil || !ok || !principal.Allows(projectID) {
				return false
			}
		case *ast.InlineFragment:
			if !authorizeViewerSelections(doc, selection.SelectionSet, variables, principal) {
				return false
			}
		case *ast.FragmentSpread:
			fragment := doc.Fragments.ForName(selection.Name)
			if fragment == nil || !authorizeViewerSelections(doc, fragment.SelectionSet, variables, principal) {
				return false
			}
		}
	}
	return true
}
