package graph

import (
	"testing"

	graphql "github.com/graph-gophers/graphql-go"
)

func TestThinkingBudgetGraphQLContract(t *testing.T) {
	schema, err := graphql.ParseSchema(Schema, &Resolver{}, graphql.UseFieldResolvers())
	if err != nil {
		t.Fatal(err)
	}
	for _, query := range []string{
		`{chatModelLimits(projectId:"p"){models{supportsThinkingBudget maxThinkingTokenBudget defaultThinkingTokenBudget thinkingTokenBudget}}}`,
		`mutation{setChatModelLimit(projectId:"p",modelId:"m",input:{thinkingTokenBudget:null}){model{thinkingTokenBudget}}}`,
	} {
		if errs := schema.Validate(query); len(errs) != 0 {
			t.Errorf("invalid thinking budget operation: %v", errs)
		}
	}
}
