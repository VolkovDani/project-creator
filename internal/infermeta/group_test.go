package infermeta

import (
	"net/http"
	"net/http/httptest"
	"regexp"
	"sync"
	"testing"
)

func TestGroupBindsExactlyOneProfile(t *testing.T) {
	ctx := With(t.Context(), ProcessGraph)
	var workers sync.WaitGroup
	accepted := make(chan *http.Request, 4)
	for _, identity := range []string{"a", "b", "a", "b"} {
		workers.Go(func() {
			req := httptest.NewRequestWithContext(ctx, "POST", "/", nil)
			if Apply(req, identity) == nil {
				accepted <- req
			}
		})
	}
	workers.Wait()
	close(accepted)
	if len(accepted) != 2 {
		t.Fatalf("accepted %d requests across two profiles", len(accepted))
	}
	var id string
	for req := range accepted {
		got := req.Header.Get("X-Request-Group")
		if !regexp.MustCompile("^[0-9a-f]{32}$").MatchString(got) || id != "" && id != got {
			t.Fatal("invalid group ID")
		}
		id = got
	}
}
