package testcaseimpact

import (
	"context"
	"crypto/sha256"
	"database/sql"
	"encoding/hex"
	"errors"
	"math"
	"strings"
	"time"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/infermeta"
	"github.com/VolkovDani/project-creator/internal/rag"
)

const impactEmbeddingBatchSize = 32
const maxImpactEmbeddingChunks = 2048
const maxImpactRulePassages = 64

type CaseForEmbedding struct {
	CaseID string
	Linked bool
	Fields []string
}

type scopedImpactEmbedder interface {
	ScopedEmbeddingProfile(context.Context, string, string) (string, error)
	EmbedProject(context.Context, string, string, string, []string) ([][]float32, error)
}

type impactEmbeddingCache interface {
	read(context.Context, Scope, string, []string) (map[string][]float32, error)
	save(context.Context, Scope, string, map[string][]float32) error
}

type EmbeddingSearch struct {
	embedder scopedImpactEmbedder
	cache    impactEmbeddingCache
	fillGate chan struct{}
}

func NewEmbeddingSearch(db *sql.DB, provider *rag.Service, ttl time.Duration) *EmbeddingSearch {
	if provider == nil {
		provider = rag.New(db, nil)
	}
	return newEmbeddingSearch(provider, &sqlEmbeddingCache{db: db, ttl: embeddingCacheInterval(ttl)})
}

func newEmbeddingSearch(provider scopedImpactEmbedder, cache impactEmbeddingCache) *EmbeddingSearch {
	return &EmbeddingSearch{embedder: provider, cache: cache, fillGate: make(chan struct{}, 1)}
}

// Profile identifies the currently usable model for scoped cache keys and
// report provenance. An empty profile means semantic retrieval is unavailable.
func (s *EmbeddingSearch) Profile(ctx context.Context, scope Scope) (string, error) {
	if scope.Workspace == "" || scope.ProjectID == "" {
		return "", ErrUnavailable
	}
	profile, err := s.embedder.ScopedEmbeddingProfile(ctx, scope.Workspace, scope.ProjectID)
	if errors.Is(err, rag.ErrNotConfigured) || errors.Is(err, rag.ErrInactiveProfile) {
		return "", nil
	}
	return profile, err
}

// Rank uses the old and new rule snapshots so a case still using superseded
// wording can qualify. Directly linked cases remain eligible during outages.
func (s *EmbeddingSearch) Rank(ctx context.Context, scope Scope, previous, effective string, cases []CaseForEmbedding, threshold float64, limit int) ([]string, bool, error) {
	if scope.Workspace == "" || scope.ProjectID == "" || threshold < -1 || threshold > 1 || math.IsNaN(threshold) || limit < 0 {
		return nil, false, ErrUnavailable
	}
	profile, err := s.Profile(ctx, scope)
	if err != nil {
		return nil, false, err
	}
	candidates := make([]Candidate, len(cases))
	unlinked := false
	for i, entry := range cases {
		candidates[i] = Candidate{CaseID: entry.CaseID, Linked: entry.Linked}
		unlinked = unlinked || !entry.Linked
	}
	if !unlinked || profile == "" {
		ids, partial := RankedCandidates(candidates, nil, nil, threshold, limit)
		return ids, partial, nil
	}
	inputs := embeddingInputs{byKey: make(map[string]string)}
	beforeKeys := inputs.add(previous)
	afterKeys := inputs.add(effective)
	beforeKeys = append(beforeKeys, inputs.addRulePassages(previous)...)
	afterKeys = append(afterKeys, inputs.addRulePassages(effective)...)
	caseKeys := make([][]string, len(cases))
	for i, entry := range cases {
		if entry.Linked {
			continue
		}
		for _, field := range entry.Fields {
			caseKeys[i] = append(caseKeys[i], inputs.add(field)...)
		}
	}
	vectors, partial, err := s.fill(ctx, scope, profile, inputs)
	if err != nil {
		return nil, false, err
	}
	for i, keys := range caseKeys {
		candidates[i].Vectors = selectEmbeddingVectors(keys, vectors)
	}
	before := selectEmbeddingVectors(beforeKeys, vectors)
	after := selectEmbeddingVectors(afterKeys, vectors)
	ids, rankedPartial := RankedCandidates(candidates, before, after, threshold, limit)
	return ids, partial || rankedPartial || inputs.partial || len(before) == 0 || len(after) == 0, nil
}

type embeddingInputs struct {
	byKey   map[string]string
	keys    []string
	partial bool
}

func (in *embeddingInputs) add(text string) []string {
	if !utf8.ValidString(text) {
		in.partial = true
		return nil
	}
	chunks := rag.Split(text)
	keys := make([]string, 0, len(chunks))
	for _, chunk := range chunks {
		// Isolate the persistent key from future preprocessing changes.
		sum := sha256.Sum256([]byte("test-case-impact-chunk-v1\x00" + chunk.Text))
		key := hex.EncodeToString(sum[:])
		if _, exists := in.byKey[key]; !exists {
			if len(in.keys) == maxImpactEmbeddingChunks {
				in.partial = true
				continue
			}
			in.byKey[key] = chunk.Text
			in.keys = append(in.keys, key)
		}
		keys = append(keys, key)
	}
	return keys
}

// Compare against the complete rules and their separately written passages.
// A short obsolete behavior can otherwise be diluted by neighboring rules.
func (in *embeddingInputs) addRulePassages(text string) []string {
	if !strings.ContainsRune(text, '\n') {
		return nil
	}
	var keys []string
	count := 0
	for line := range strings.SplitSeq(text, "\n") {
		if strings.TrimSpace(line) == "" {
			continue
		}
		if count == maxImpactRulePassages {
			in.partial = true
			break
		}
		keys = append(keys, in.add(line)...)
		count++
	}
	return keys
}

func selectEmbeddingVectors(keys []string, values map[string][]float32) [][]float32 {
	vectors := make([][]float32, 0, len(keys))
	for _, key := range keys {
		vectors = append(vectors, values[key])
	}
	return vectors
}

func (s *EmbeddingSearch) fill(ctx context.Context, scope Scope, profile string, inputs embeddingInputs) (map[string][]float32, bool, error) {
	// Serialize read-through fills within the process so concurrent scans can
	// reuse one another's validated embeddings. Database upserts also cover
	// independent backend instances.
	select {
	case s.fillGate <- struct{}{}:
		defer func() { <-s.fillGate }()
	case <-ctx.Done():
		return nil, false, ctx.Err()
	}
	cached, err := s.cache.read(ctx, scope, profile, inputs.keys)
	if err != nil {
		return nil, true, ctx.Err()
	}
	if cached == nil {
		cached = make(map[string][]float32)
	}
	missing := make([]string, 0, len(inputs.keys))
	for _, key := range inputs.keys {
		if !validImpactEmbedding(cached[key]) {
			delete(cached, key)
			missing = append(missing, key)
		}
	}
	ctx = infermeta.With(ctx, infermeta.TestCaseSearch)
	for start := 0; start < len(missing); start += impactEmbeddingBatchSize {
		keys := missing[start:min(start+impactEmbeddingBatchSize, len(missing))]
		texts := make([]string, len(keys))
		for i, key := range keys {
			texts[i] = inputs.byKey[key]
		}
		vectors, err := s.embedder.EmbedProject(ctx, scope.Workspace, scope.ProjectID, profile, texts)
		if errors.Is(err, rag.ErrNotFound) {
			return nil, false, err
		}
		if err != nil || len(vectors) != len(keys) {
			return cached, true, ctx.Err()
		}
		values := make(map[string][]float32, len(keys))
		for i, key := range keys {
			if !validImpactEmbedding(vectors[i]) {
				return cached, true, nil
			}
			values[key] = vectors[i]
		}
		if err := s.cache.save(ctx, scope, profile, values); err != nil {
			return cached, true, ctx.Err()
		}
		for key, vector := range values {
			cached[key] = vector
		}
	}
	return cached, false, ctx.Err()
}

func validImpactEmbedding(vector []float32) bool {
	if len(vector) != rag.Dimensions {
		return false
	}
	nonzero := false
	for _, value := range vector {
		if math.IsNaN(float64(value)) || math.IsInf(float64(value), 0) {
			return false
		}
		nonzero = nonzero || value != 0
	}
	return nonzero
}
