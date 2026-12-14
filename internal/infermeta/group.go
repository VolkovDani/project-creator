// Package infermeta carries scheduling metadata independently of user content,
// cache keys, persisted run IDs and authorization.
package infermeta

import (
	"context"
	"crypto/rand"
	"encoding/hex"
	"errors"
	"net/http"
	"sync"
)

type Category string

const (
	ClassificationExplanation    Category = "classification_explanation"
	RequirementSummary           Category = "requirement_summary"
	RequirementAnalysis          Category = "requirement_analysis"
	ProcessGraph                 Category = "process_graph"
	GlossaryDefinition           Category = "glossary_definition"
	TestCaseGeneration           Category = "test_case_generation"
	TestCaseImpact               Category = "test_case_impact"
	Assistant                    Category = "assistant"
	RequirementIndexing          Category = "requirement_indexing"
	SemanticSearch               Category = "semantic_search"
	Reindexing                   Category = "reindexing"
	TestCaseSearch               Category = "test_case_search"
	SemanticClassification       Category = "semantic_classification"
	RepresentationClassification Category = "representation_classification"
)

// Group can be reattached to fresh request contexts without retaining a
// previous caller's cancellation or credentials. Its zero value is ready to use.
type Group struct {
	once        sync.Once
	id, profile string
}

type key struct{}
type metadata struct {
	group    *Group
	category Category
}

func (g *Group) Context(ctx context.Context, category Category) context.Context {
	return context.WithValue(ctx, key{}, metadata{g, category})
}

// With reuses a group inside one operation, starting a separate group when
// the role changes. Only explicit Group.Context calls can share across categories.
func With(ctx context.Context, category Category) context.Context {
	if m, ok := ctx.Value(key{}).(metadata); ok && m.category == category {
		return ctx
	}
	return new(Group).Context(ctx, category)
}

// Apply is for managed endpoints only. Reject a changed model or deployment
// before sending any data. The manager owns the category-to-priority mapping.
func Apply(req *http.Request, profile string) error {
	m, ok := req.Context().Value(key{}).(metadata)
	if !ok {
		return nil
	}
	g := m.group
	g.once.Do(func() {
		var nonce [16]byte
		rand.Read(nonce[:])
		g.id = hex.EncodeToString(nonce[:])
		g.profile = profile
	})
	if profile != g.profile {
		return errors.New("inference group profile changed")
	}
	req.Header.Set("X-Request-Source", "project-creator")
	req.Header.Set("X-Request-Category", string(m.category))
	req.Header.Set("X-Request-Group", g.id)
	return nil
}

// Default supplies a category for standalone calls to a shared adapter.
func Default(ctx context.Context, category Category) context.Context {
	if _, ok := ctx.Value(key{}).(metadata); ok {
		return ctx
	}
	return With(ctx, category)
}
