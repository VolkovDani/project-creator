package projectchat

import (
	"context"
	"encoding/json"
	"errors"
	"reflect"
	"strings"
	"testing"

	"github.com/VolkovDani/project-creator/internal/projectaccess"
	"github.com/VolkovDani/project-creator/internal/rag"
)

type fakeSearch struct {
	hits                      []rag.Hit
	progress                  rag.Progress
	profile                   string
	err                       error
	calls                     int
	workspace, project, query string
	limit                     int
	during                    func()
}

func (f *fakeSearch) ScopedEmbeddingProfile(context.Context, string, string) (string, error) {
	return f.profile, nil
}
func (f *fakeSearch) Search(_ context.Context, w, p, q string, n int) ([]rag.Hit, error) {
	f.calls++
	f.workspace, f.project, f.query, f.limit = w, p, q, n
	if f.during != nil {
		f.during()
	}
	return f.hits, f.err
}
func (f *fakeSearch) Summary(context.Context, string, string) (rag.Progress, error) {
	return f.progress, nil
}

type fakeAccess struct {
	err     error
	current map[string]rag.Hit
}

func (f *fakeAccess) authorize(context.Context, Scope) error { return f.err }
func (f *fakeAccess) verify(_ context.Context, _ Scope, _ string, hits []rag.Hit) ([]bool, error) {
	if f.err != nil {
		return nil, f.err
	}
	out := make([]bool, len(hits))
	for i, h := range hits {
		c, ok := f.current[h.RequirementID]
		out[i] = ok && c.Version == h.Version && c.SourceText == h.SourceText
	}
	return out, nil
}
func searchFixture() (*Sources, *fakeSearch, *fakeAccess, Scope) {
	a := rag.Hit{ProjectID: "p", RequirementID: "a", Version: 4, SourceText: "Я 📦 заказ", Text: "📦", Start: 2, End: 3}
	b := rag.Hit{ProjectID: "p", RequirementID: "b", Version: 2, SourceText: "Оплата картой", Text: "картой", Start: 7, End: 13}
	r := &fakeSearch{profile: "v1", progress: rag.Progress{Configured: true, Profile: "v1", Ready: 2, Total: 3, Queued: 1}, hits: []rag.Hit{a, b}}
	access := &fakeAccess{current: map[string]rag.Hit{"a": a, "b": b}}
	return &Sources{access: access, rag: r}, r, access, Scope{Workspace: "w", ProjectID: "p", ActorID: "alice", RightsRevision: 7}
}

func TestSemanticSearchVerifiedPage(t *testing.T) {
	s, r, _, scope := searchFixture()
	bad := r.hits[0]
	bad.Text = "wrong"
	r.hits = []rag.Hit{r.hits[0], bad, r.hits[1]}
	page, err := s.SemanticSearch(t.Context(), scope, "  оплата 📦 ", 5)
	if err != nil {
		t.Fatal(err)
	}
	if !page.Partial || page.NextCursor != nil || len(page.Items) != 2 || page.Items[0].Ref.ID != "a" || page.Items[1].Ref.ID != "b" {
		t.Fatalf("page %+v", page)
	}
	if r.workspace != "w" || r.project != "p" || r.query != "  оплата 📦 " || r.limit != 5 {
		t.Fatalf("search args %+v", r)
	}
	data, err := json.Marshal(page)
	if err != nil {
		t.Fatal(err)
	}
	var wire map[string]any
	if err = json.Unmarshal(data, &wire); err != nil {
		t.Fatal(err)
	}
	want := map[string]any{"items": []any{
		map[string]any{"requirementId": "a", "version": float64(4), "start": float64(2), "end": float64(3), "text": "📦"},
		map[string]any{"requirementId": "b", "version": float64(2), "start": float64(7), "end": float64(13), "text": "картой"},
	}, "nextCursor": nil, "partial": true}
	if !reflect.DeepEqual(wire, want) {
		t.Fatalf("wire %s", data)
	}
}

func TestSemanticSearchRacesAndCoverage(t *testing.T) {
	for _, mode := range []string{"superseded", "foreign", "changed text", "profile", "revoked", "empty", "unconfigured", "search failure"} {
		t.Run(mode, func(t *testing.T) {
			s, r, a, scope := searchFixture()
			r.progress.Ready = 3
			r.progress.Queued = 0
			switch mode {
			case "superseded":
				c := a.current["a"]
				c.Version++
				a.current["a"] = c
			case "foreign":
				r.hits[0].ProjectID = "other"
			case "changed text":
				c := a.current["a"]
				c.SourceText = "changed"
				a.current["a"] = c
			case "profile":
				r.during = func() { r.profile = "v2" }
			case "revoked":
				r.during = func() { a.err = projectaccess.ErrUnavailable }
			case "empty":
				r.hits = nil
			case "unconfigured":
				r.progress.Configured = false
			case "search failure":
				r.err = rag.ErrBusy
			}
			page, err := s.SemanticSearch(t.Context(), scope, "query", 2)
			switch mode {
			case "profile", "revoked", "search failure":
				if err == nil || len(page.Items) != 0 {
					t.Fatalf("unsafe page %+v %v", page, err)
				}
				if mode == "search failure" && !errors.Is(err, rag.ErrBusy) {
					t.Fatal(err)
				}
			case "empty":
				if err != nil || page.Partial || page.Items == nil || len(page.Items) != 0 {
					t.Fatalf("empty %+v %v", page, err)
				}
			case "unconfigured":
				if err != nil || !page.Partial {
					t.Fatalf("coverage %+v %v", page, err)
				}
			default:
				if err != nil || !page.Partial || len(page.Items) != 1 || page.Items[0].Ref.ID != "b" {
					t.Fatalf("stale %+v %v", page, err)
				}
			}
		})
	}
}

func TestSemanticSearchRejectsBeforeEmbedding(t *testing.T) {
	for _, tc := range []struct {
		query  string
		limit  int
		denied bool
	}{
		{"q", 0, false}, {"q", 21, false}, {" ", 1, false}, {"\xff", 1, false}, {"q", 1, true},
	} {
		s, r, a, scope := searchFixture()
		if tc.denied {
			a.err = projectaccess.ErrUnavailable
		}
		if _, err := s.SemanticSearch(t.Context(), scope, tc.query, tc.limit); err == nil || r.calls != 0 {
			t.Fatalf("invalid or denied search ran: %+v %v", tc, err)
		}
	}
}

func TestSemanticSearchInputRejectsExtraArguments(t *testing.T) {
	for _, raw := range []string{
		`{"query":"a","limit":0,"limit":1}`,
		`{"QUERY":"a","limit":1}`,
		`{"query":"a","query":"b","limit":1}`,
		`{"query":"q","limit":1,"workspace":"other"}`,
		`{"query":"q","limit":1,"project":"other"}`,
		`{"query":"q","limit":1,"profile":"other"}`,
		`{"query":"q","limit":1,"archived":true}`,
		`{"query":"q","limit":1} {}`,
	} {
		if _, err := ParseSemanticSearchInput([]byte(raw)); !errors.Is(err, rag.ErrInvalid) {
			t.Fatalf("accepted extra arguments %s: %v", raw, err)
		}
	}
	in, err := ParseSemanticSearchInput([]byte(`{"query":"q","limit":1}`))
	if err != nil || in.Query != "q" || in.Limit != 1 {
		t.Fatalf("valid input %+v %v", in, err)
	}
}

func TestSemanticSearchUnicodeLimitAndAdapterBound(t *testing.T) {
	s, r, _, scope := searchFixture()
	r.hits = nil
	if _, err := s.SemanticSearch(t.Context(), scope, strings.Repeat("📦", 2000), 1); err != nil {
		t.Fatal(err)
	}
	before := r.calls
	if _, err := s.SemanticSearch(t.Context(), scope, strings.Repeat("📦", 2001), 1); !errors.Is(err, rag.ErrInvalid) || r.calls != before {
		t.Fatalf("oversized query: %v calls=%d", err, r.calls)
	}
	s, r, _, scope = searchFixture()
	page, err := s.SemanticSearch(t.Context(), scope, "q", 1)
	if err == nil || len(page.Items) != 0 {
		t.Fatalf("excess adapter results: %+v %v", page, err)
	}
}
