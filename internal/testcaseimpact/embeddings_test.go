package testcaseimpact

import (
	"context"
	"errors"
	"maps"
	"net/http/httptest"
	"slices"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/infermeta"
	"github.com/VolkovDani/project-creator/internal/rag"
)

type fakeImpactEmbedder struct {
	profile      string
	checkContext func(context.Context)
	scope        Scope
	calls        [][]string
	failBatch    int
	dimensions   map[string]int
}

func (f *fakeImpactEmbedder) ScopedEmbeddingProfile(_ context.Context, workspace, project string) (string, error) {
	if f.scope != (Scope{}) && f.scope != (Scope{workspace, project}) {
		return "", rag.ErrNotFound
	}
	return f.profile, nil
}

func (f *fakeImpactEmbedder) EmbedProject(ctx context.Context, workspace, project, profile string, texts []string) ([][]float32, error) {
	if (f.scope != (Scope{}) && f.scope != (Scope{workspace, project})) || profile != f.profile {
		return nil, rag.ErrNotFound
	}
	if f.checkContext != nil {
		f.checkContext(ctx)
	}
	f.calls = append(f.calls, slices.Clone(texts))
	if len(f.calls) == f.failBatch {
		return nil, errors.New("fixture failure")
	}
	vectors := make([][]float32, len(texts))
	for i, text := range texts {
		vector := make([]float32, rag.Dimensions)
		switch {
		case f.dimensions != nil:
			vector[f.dimensions[text]] = 1
		case strings.Contains(text, "obsolete"):
			vector[0] = 1
		case strings.Contains(text, "current"):
			vector[1] = 1
		default:
			vector[2] = 1
		}
		vectors[i] = vector
	}
	return vectors, nil
}

type memoryEmbeddingCache struct {
	entries map[Scope]map[string]map[string][]float32
}

func (c *memoryEmbeddingCache) read(_ context.Context, scope Scope, profile string, keys []string) (map[string][]float32, error) {
	result := make(map[string][]float32)
	for _, key := range keys {
		if vector := c.entries[scope][profile][key]; vector != nil {
			result[key] = vector
		}
	}
	return result, nil
}

func (c *memoryEmbeddingCache) save(_ context.Context, scope Scope, profile string, vectors map[string][]float32) error {
	if c.entries == nil {
		c.entries = make(map[Scope]map[string]map[string][]float32)
	}
	if c.entries[scope] == nil {
		c.entries[scope] = make(map[string]map[string][]float32)
	}
	if c.entries[scope][profile] == nil {
		c.entries[scope][profile] = make(map[string][]float32)
	}
	maps.Copy(c.entries[scope][profile], vectors)
	return nil
}

func TestImpactEmbeddingsRankBothVersionsAndCacheByScopeAndProfile(t *testing.T) {
	provider := &fakeImpactEmbedder{profile: "embedding-v1"}
	cache := &memoryEmbeddingCache{}
	scope := Scope{"workspace", "project"}
	cases := []CaseForEmbedding{
		{CaseID: "linked", Linked: true, Fields: []string{"linked case must not be sent"}},
		{CaseID: "older-match", Fields: []string{"obsolete paraphrase"}},
		{CaseID: "newer-match", Fields: []string{"current paraphrase"}},
		{CaseID: "unrelated", Fields: []string{"other activity"}},
	}
	check := func(search *EmbeddingSearch, scope Scope) {
		t.Helper()
		ids, partial, err := search.Rank(t.Context(), scope, "obsolete requirement", "current requirement", cases, 0.6, 12)
		if !slices.Equal(ids, []string{"linked", "newer-match", "older-match"}) || partial || err != nil {
			t.Fatalf("got %v (partial=%v, error=%v)", ids, partial, err)
		}
	}
	check(newEmbeddingSearch(provider, cache), scope)
	if len(provider.calls) != 1 || len(provider.calls[0]) != 5 || slices.Contains(provider.calls[0], cases[0].Fields[0]) {
		t.Fatalf("unexpected model requests: %v", provider.calls)
	}
	check(newEmbeddingSearch(provider, cache), scope)
	if len(provider.calls) != 1 {
		t.Fatal("validated saved vectors were not reused")
	}
	check(newEmbeddingSearch(provider, cache), Scope{"workspace", "other"})
	check(newEmbeddingSearch(provider, cache), Scope{"another-workspace", "project"})
	provider.profile = "embedding-v2"
	check(newEmbeddingSearch(provider, cache), scope)
	if len(provider.calls) != 4 {
		t.Fatalf("cache crossed project, workspace or profile boundary: %v", provider.calls)
	}
}

func TestImpactEmbeddingsPreserveLinkedCoverageAndValidateScope(t *testing.T) {
	supported := Scope{"workspace", "project"}
	provider := &fakeImpactEmbedder{scope: supported, profile: "embedding-v1", failBatch: 1}
	search := newEmbeddingSearch(provider, &memoryEmbeddingCache{})
	cases := []CaseForEmbedding{{CaseID: "linked", Linked: true}, {CaseID: "other", Fields: []string{"obsolete wording"}}}
	if _, _, err := search.Rank(t.Context(), Scope{"other", "project"}, "obsolete wording", "current wording", cases, 0.5, 5); !errors.Is(err, rag.ErrNotFound) || len(provider.calls) != 0 {
		t.Fatalf("unauthorized request reached the provider: calls=%v err=%v", provider.calls, err)
	}
	ids, partial, err := search.Rank(t.Context(), supported, "obsolete wording", "current wording", cases, 0.5, 5)
	if err != nil || !partial || !slices.Equal(ids, []string{"linked"}) {
		t.Fatalf("failure removed linked coverage: %v partial=%v err=%v", ids, partial, err)
	}
	ids, partial, err = search.Rank(t.Context(), supported, "obsolete wording", "current wording", cases, 0.5, 5)
	if err != nil || partial || !slices.Equal(ids, []string{"linked", "other"}) || len(provider.calls) != 2 || len(provider.calls[1]) != 2 {
		t.Fatalf("failed inference was reused or duplicates were embedded: %v partial=%v err=%v calls=%v", ids, partial, err, provider.calls)
	}
}

func TestImpactEmbeddingsChunkAndBoundBatches(t *testing.T) {
	provider := &fakeImpactEmbedder{profile: "embedding-v1"}
	search := newEmbeddingSearch(provider, &memoryEmbeddingCache{})
	var group string
	provider.checkContext = func(ctx context.Context) {
		req := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
		if err := infermeta.Apply(req, provider.profile); err != nil {
			t.Error(err)
		}
		id := req.Header.Get("X-Request-Group")
		if len(id) != 32 || group != "" && group != id || req.Header.Get("X-Request-Category") != "test_case_search" {
			t.Error("search batches must share one test-case search group")
		}
		group = id
	}
	fields := make([]string, 40)
	for i := range fields {
		fields[i] = strings.Repeat(string(rune('А'+i)), 1001)
	}
	_, partial, err := search.Rank(t.Context(), Scope{"ws", "p"}, "obsolete rule", "current rule",
		[]CaseForEmbedding{{CaseID: "long", Fields: fields}}, 0.6, 5)
	if err != nil || partial || len(provider.calls) < 3 {
		t.Fatalf("long fields were not handled in bounded batches: calls=%d partial=%v err=%v", len(provider.calls), partial, err)
	}
	for _, batch := range provider.calls {
		if len(batch) > 32 {
			t.Fatalf("provider batch has %d entries", len(batch))
		}
		for _, chunk := range batch {
			if len([]rune(chunk)) > 1000 {
				t.Fatalf("too-large chunk: %d code points", len([]rune(chunk)))
			}
		}
	}
}

func TestImpactEmbeddingsUseIndividualRulePassagesForParaphrases(t *testing.T) {
	provider := &fakeImpactEmbedder{profile: "embedding-v1", dimensions: map[string]int{
		"Rules\nOld release policy.": 1,
		"Rules\nNew release policy.": 2,
		"Old release policy.":        3,
		"The recipient can see it.":  3,
	}}
	search := newEmbeddingSearch(provider, &memoryEmbeddingCache{})
	cases := []CaseForEmbedding{{CaseID: "paraphrase", Fields: []string{"The recipient can see it."}}}
	ids, partial, err := search.Rank(t.Context(), Scope{"ws", "p"}, "Rules\nOld release policy.", "Rules\nNew release policy.", cases, 0.6, 12)
	if err != nil || partial || !slices.Equal(ids, []string{"paraphrase"}) {
		t.Fatalf("the old rule passage should ground the retrieval: %v partial=%v err=%v", ids, partial, err)
	}
}
