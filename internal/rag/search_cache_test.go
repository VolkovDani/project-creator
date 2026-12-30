package rag

import (
	"testing"
	"time"
)

func TestSearchReusesOnlyScopedQueryVector(t *testing.T) {
	db := ragDB(t)
	ctx := t.Context()
	fake := &fakeEmbedder{profile: "v1"}
	search := func(s *Service, project, query string, wantHits, wantCalls int) {
		t.Helper()
		hits, err := s.Search(ctx, "a", project, query, 3)
		if err != nil || len(hits) != wantHits || fake.calls != wantCalls {
			t.Fatalf("%s/%s hits=%v calls=%d want %d err=%v", project, query, hits, fake.calls, wantCalls, err)
		}
	}
	s := New(db, fake)
	search(s, "p", "query", 0, 1)
	if _, err := s.Index(ctx, "a", "p", "r"); err != nil {
		t.Fatal(err)
	}
	search(New(db, fake), "p", "query", 1, 2)
	if _, err := db.Exec("DELETE FROM requirements WHERE id='r'"); err != nil {
		t.Fatal(err)
	}
	search(s, "p", "query", 0, 2)
	search(s, "other", "query", 0, 3)
	search(s, "p", "query 2", 0, 4)
	fake.profile = "v2"
	search(s, "p", "query", 0, 5)
	fake.fail = true
	if _, err := s.Search(ctx, "a", "p", "failure", 3); err == nil {
		t.Fatal("expected inference error")
	}
	fake.fail = false
	search(s, "p", "failure", 0, 7)
	if _, err := db.Exec("UPDATE search_embedding_cache SET created_at=now()-interval '2 days'"); err != nil {
		t.Fatal(err)
	}
	search(s, "p", "query", 0, 7)
	expiring := NewWithCacheTTL(db, fake, time.Hour)
	search(expiring, "p", "query", 0, 8)
	search(expiring, "p", "query", 0, 8)
}
