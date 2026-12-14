package explanation

import (
	"context"
	"testing"
	"time"
)

type blockedGenerator struct {
	started chan struct{}
	stopped chan struct{}
	finish  chan struct{}
}

func (*blockedGenerator) ExplanationProfile() string { return "test" }
func (g *blockedGenerator) ExplainClassificationAxes(ctx context.Context, _ Source, _ Target, axes []Axis) (map[Axis]AxisResult, error) {
	close(g.started)
	defer close(g.stopped)
	select {
	case <-ctx.Done():
		return nil, ctx.Err()
	case <-g.finish:
		return map[Axis]AxisResult{MeaningAxis: {Assessment: Assessment{Verdict: "fits"}}, FormAxis: {Assessment: Assessment{Verdict: "fits"}}}, nil
	}
}

func TestBackgroundAssessment(t *testing.T) {
	for _, action := range []string{"complete", "cancel", "archive", "restart"} {
		t.Run(action, func(t *testing.T) {
			db, req := classifiedRequirement(t)
			g := &blockedGenerator{make(chan struct{}), make(chan struct{}), make(chan struct{})}
			s := New(db, g)
			s.Start([]string{"a"})
			defer func() { s.Close() }()
			check := func(w string, req Request, cancel bool, want string) {
				t.Helper()
				ctx, stop := context.WithTimeout(t.Context(), time.Second)
				defer stop()
				result, status, _, err := s.Submit(ctx, w, req, "job", cancel)
				if err != nil || status != want || (result != nil) != (want == "ready") {
					t.Fatalf("want %s, got %+v %q %v", want, result, status, err)
				}
			}
			check("a", req, false, "pending")
			select {
			case <-g.started:
			case <-time.After(2 * time.Second):
				t.Fatal("not started")
			}
			check("b", req, true, "stale")
			check("a", req, false, "pending")
			other := req
			other.Target.Locale = "en"
			check("a", other, false, "stale")
			switch action {
			case "complete":
				close(g.finish)
			case "cancel":
				check("a", req, true, "cancelled")
				check("a", req, false, "cancelled")
			case "archive":
				if _, err := db.Exec("UPDATE requirements SET archived_at=clock_timestamp() WHERE id='r'"); err != nil {
					t.Fatal(err)
				}
				close(g.finish)
				check("a", req, false, "stale")
			case "restart":
				s.Close()
				s = New(db, &generatorStub{profile: "test"})
				s.Start([]string{"a"})
			}
			select {
			case <-g.stopped:
			case <-time.After(2 * time.Second):
				t.Fatal("not stopped")
			}
			if action == "complete" || action == "restart" {
				deadline := time.Now().Add(3 * time.Second)
				for {
					result, status, _, err := s.Submit(t.Context(), "a", req, "job", false)
					if err == nil && status == "ready" && result != nil {
						break
					}
					if err != nil || status != "pending" || time.Now().After(deadline) {
						t.Fatalf("result %v %q %v", result, status, err)
					}
					time.Sleep(10 * time.Millisecond)
				}
			} else {
				s.Close()
				var n int
				if err := db.QueryRow("SELECT count(*) FROM classification_explanation_cache").Scan(&n); err != nil || n != 0 {
					t.Fatal(n, err)
				}
			}
		})
	}
}

func TestBackgroundFailureNeedsExplicitRetry(t *testing.T) {
	db, req := classifiedRequirement(t)
	g := &generatorStub{profile: "test", err: ErrInvalidOutput, failAxis: FormAxis}
	s := New(db, g)
	submit := func(id string, cancel bool, want string) {
		t.Helper()
		result, status, _, err := s.Submit(t.Context(), "a", req, id, cancel)
		if err != nil || status != want || (result != nil) != (want == "ready") {
			t.Fatalf("want %s, got %+v %q %v", want, result, status, err)
		}
	}
	run := func(want bool) {
		t.Helper()
		if got := s.runNext(t.Context(), []string{"a"}); got != want {
			t.Fatalf("worker ran=%v want %v", got, want)
		}
	}
	submit("cancel-first", true, "cancelled")
	submit("cancel-first", false, "cancelled")
	run(false)
	submit("first", false, "pending")
	if s.runNext(t.Context(), []string{"b"}) {
		t.Fatal("worker claimed another workspace")
	}
	if _, err := db.Exec(`UPDATE classification_explanation_jobs SET lease_until=now()-interval '1 second' WHERE request_id='first'`); err != nil {
		t.Fatal(err)
	}
	run(true)
	submit("first", false, "invalid_output")
	submit("first", false, "invalid_output")
	run(false)
	g.err = nil
	submit("retry", false, "pending")
	run(true)
	submit("retry", false, "ready")
	submit("hit", false, "ready")
	run(false)
	if g.calls != 2 || len(g.requested) != 1 || g.requested[0] != FormAxis {
		t.Fatalf("calls=%d last axes=%v", g.calls, g.requested)
	}
}

func TestBackgroundPublishesStatusAndCacheTogether(t *testing.T) {
	db, req := classifiedRequirement(t)
	s := New(db, &generatorStub{profile: "test"})
	if _, status, _, err := s.Submit(t.Context(), "a", req, "job", false); err != nil || status != "pending" {
		t.Fatal(status, err)
	}
	// Simulate process loss after the provider result has been stored, before
	// runNext can perform its fallback finalization.
	j := job{workspace: "a", id: "job", request: req}
	if err := db.QueryRow(`UPDATE classification_explanation_jobs SET lease_until=now()+interval '200 seconds' RETURNING fingerprint,lease_until`).Scan(&j.fingerprint, &j.lease); err != nil {
		t.Fatal(err)
	}
	if status := s.execute(t.Context(), j); status != "ready" {
		t.Fatal(status)
	}
	if result, status, _, err := s.Submit(t.Context(), "a", req, "job", false); err != nil || status != "ready" || result == nil {
		t.Fatalf("after publication: %v %q %v", result, status, err)
	}
}
