package testcaseimpact

import (
	"encoding/json"
	"net"
	"net/url"
	"os"
	"slices"
	"testing"

	"github.com/VolkovDani/project-creator/internal/rag"
)

// Opt in with only the checked-in synthetic fixtures and a loopback Ollama.
func TestImpactEmbeddingsLocalEvaluation(t *testing.T) {
	base := os.Getenv("TEST_CASE_IMPACT_EMBED_SMOKE_URL")
	if base == "" {
		t.Skip("set TEST_CASE_IMPACT_EMBED_SMOKE_URL, _MODEL and _DIGEST to evaluate impact retrieval")
	}
	address, err := url.Parse(base)
	if err != nil || address.Hostname() != "localhost" && !net.ParseIP(address.Hostname()).IsLoopback() {
		t.Fatal("impact embedding evaluation requires a loopback Ollama endpoint")
	}
	name, digest := os.Getenv("TEST_CASE_IMPACT_EMBED_SMOKE_MODEL"), os.Getenv("TEST_CASE_IMPACT_EMBED_SMOKE_DIGEST")
	provider, err := rag.NewOllama(base, name, digest)
	if err != nil {
		t.Fatal(err)
	}
	db := impactEmbeddingDB(t)
	var input struct {
		PreviousSource struct {
			RequirementID string
			Version       int
		}
		EffectiveSource struct {
			RequirementID string
			Version       int
		}
		Cases []struct {
			ID, Before, Status string
			Linked             bool
		}
	}
	testImpactFixture(t, "testdata/release-impact.json", &input)
	var documents struct {
		Sources []struct {
			ID      string
			Version int
			Text    string
		}
	}
	testImpactFixture(t, "../testcaseassistant/testdata/release-rules.json", &documents)
	var previous, effective string
	for _, source := range documents.Sources {
		if source.ID == input.PreviousSource.RequirementID && source.Version == input.PreviousSource.Version {
			previous = source.Text
		}
		if source.ID == input.EffectiveSource.RequirementID && source.Version == input.EffectiveSource.Version {
			effective = source.Text
		}
	}
	if previous == "" || effective == "" {
		t.Fatal("missing source snapshots in fixture")
	}
	cases := make([]CaseForEmbedding, 0, len(input.Cases)+1)
	for _, entry := range input.Cases {
		cases = append(cases, CaseForEmbedding{CaseID: entry.ID, Linked: entry.Linked, Fields: []string{entry.Before}})
	}
	cases = append(cases, CaseForEmbedding{CaseID: "unrelated-backup", Fields: []string{"Rotate weekly backup media. Verify the archive checksum is valid."}})
	const threshold = 0.56
	search := NewEmbeddingSearch(db, rag.New(db, provider), 0)
	scope := Scope{"ws", "p"}
	ranked, incomplete, err := search.Rank(t.Context(), scope, previous, effective, cases, threshold, 12)
	t.Logf("Ollama embedding model=%s digest=%s profile=%s threshold=%.2f candidates=%v incomplete=%v",
		name, digest, provider.Profile(), threshold, ranked, incomplete)
	if err != nil || incomplete {
		t.Fatalf("retrieval was incomplete: %v", err)
	}
	for _, entry := range input.Cases {
		if (entry.Linked || entry.Status == "affected") && !slices.Contains(ranked, entry.ID) {
			t.Errorf("missed affected or linked candidate %q", entry.ID)
		}
	}
	if slices.Contains(ranked, "unrelated-backup") {
		t.Error("unrelated backup case was retrieved")
	}
}

func testImpactFixture(t *testing.T, path string, out any) {
	t.Helper()
	data, err := os.ReadFile(path)
	if err != nil {
		t.Fatal(err)
	}
	if err := json.Unmarshal(data, out); err != nil {
		t.Fatal(err)
	}
}
