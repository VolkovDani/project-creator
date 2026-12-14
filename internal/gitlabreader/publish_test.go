package gitlabreader

import (
	"encoding/json"
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	targetPath = "/api/v4/projects/5/issues/7"
	marker     = "<!-- project-creator-gitlab:123 -->"
	review     = "Review\n\n" + marker
	ownNote    = `{"project_id":5,"noteable_iid":7,"noteable_id":42,"noteable_type":"Issue","id":9,"author":{"id":12},"body":"Review\n\n<!-- project-creator-gitlab:123 -->","system":false,"internal":false}`
)

func noteFixture(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	return testClient(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "GET /api/v4/user":
			fmt.Fprint(w, `{"id":12}`)
		case "GET " + targetPath:
			fmt.Fprint(w, strings.Replace(strings.Trim(issueJSON, "[]"), "HOST", r.Host, 1))
		default:
			handler(w, r)
		}
	})
}

func TestPublish(t *testing.T) {
	for _, test := range []struct {
		id           int64
		method, path string
		status       int
	}{
		{0, "POST", targetPath + "/notes", 201},
		{9, "PUT", targetPath + "/notes/9", 200},
	} {
		t.Run(test.method, func(t *testing.T) {
			var checked atomic.Bool
			var writes atomic.Int32
			client := noteFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != test.path || r.URL.RawQuery != "" {
					t.Error(r.URL)
					w.WriteHeader(404)
					return
				}
				if test.id != 0 && r.Method == "GET" {
					checked.Store(true)
					fmt.Fprint(w, strings.Replace(ownNote, "Review", "Old review", 1))
					return
				}
				if r.Method != test.method || checked.Load() != (test.id != 0) || r.Header.Get("Content-Type") != "application/json" {
					t.Error("unexpected or unverified write", r.Method)
				}
				var fields map[string]string
				if json.NewDecoder(r.Body).Decode(&fields) != nil || len(fields) != 1 || fields["body"] != review {
					t.Error("wrong request body", fields)
				}
				writes.Add(1)
				w.WriteHeader(test.status)
				fmt.Fprint(w, ownNote)
			})
			id, err := client.Publish(t.Context(), 5, 7, test.id, review)
			if id != 9 || err != nil || writes.Load() != 1 {
				t.Fatal(id, err, writes.Load())
			}
		})
	}
}

func TestPublishRejectsUnsafeInputBeforeRequest(t *testing.T) {
	client := testClient(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, test := range []struct {
		p, iid, n int64
		body      string
	}{
		{0, 7, 0, review}, {5, -1, 0, review}, {5, 7, -1, review}, {5, 7, 0, "   "}, {5, 7, 0, testToken},
		{5, 7, 0, "/close"}, {5, 7, 9, "A review\r\n /assign me"}, {5, 7, 0, "A review\r/unassign"}, {5, 7, 0, "text\n\t/label ~secret"},
		{5, 7, 0, "a\x00b"}, {5, 7, 0, "a\xffb"},
	} {
		if id, err := client.Publish(t.Context(), test.p, test.iid, test.n, test.body); id != 0 || !errors.Is(err, ErrPublishRejected) {
			t.Error(test, id, err)
		}
	}
	if _, err := client.FindPublished(t.Context(), 5, 7, ""); err == nil {
		t.Error("accepted empty marker")
	}
}

func TestPublishRejectsInvalidTarget(t *testing.T) {
	for _, test := range []struct{ user, issue string }{
		{"{}", issueJSON},
		{`{"id":12}`, strings.Replace(issueJSON, `"confidential":false`, `"confidential":true`, 1)},
		{`{"id":12}`, strings.Replace(issueJSON, `"project_id":5`, `"project_id":6`, 1)},
		{`{"id":12}`, strings.Replace(issueJSON, `"iid":7`, `"iid":8`, 1)},
	} {
		client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v4/user":
				fmt.Fprint(w, test.user)
			case targetPath:
				fmt.Fprint(w, strings.Replace(strings.Trim(test.issue, "[]"), "HOST", r.Host, 1))
			default:
				t.Error("unexpected request")
			}
		})
		if _, err := client.Publish(t.Context(), 5, 7, 0, review); !errors.Is(err, ErrPublishRejected) {
			t.Error(err, test)
		}
	}
}

func TestPublishChecksNoteBeforeAndAfterWrite(t *testing.T) {
	for _, before := range []bool{true, false} {
		for _, change := range [][2]string{
			{`"author":{"id":12}`, `"author":{"id":13}`},
			{`"id":9`, `"id":99`},
			{`"noteable_id":42`, `"noteable_id":43`},
			{`"noteable_type":"Issue"`, `"noteable_type":"MergeRequest"`},
			{`"project_id":5`, `"project_id":6`},
			{`"noteable_iid":7`, `"noteable_iid":8`},
			{`"system":false`, `"system":true`},
			{`"internal":false`, `"internal":true`},
			{`"internal":false`, `"internal":null`},
			{`"internal":false`, `"confidential":true`},
			{"Review", testToken},
		} {
			client := noteFixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.Method == "GET" && !before {
					fmt.Fprint(w, ownNote)
					return
				}
				if r.Method != "GET" && before {
					t.Error("wrote to an unverified note", change)
				}
				fmt.Fprint(w, strings.Replace(ownNote, change[0], change[1], 1))
			})
			id, err := client.Publish(t.Context(), 5, 7, 9, review)
			if id != 0 || err == nil || strings.Contains(err.Error(), testToken) || errors.Is(err, ErrPublishRejected) != before {
				t.Error(before, change, id, err)
			}
		}
	}
}

func TestPublishDistinguishesRejectionFromUncertainCreation(t *testing.T) {
	for _, status := range []int{201, 302, 307, 400, 401, 403, 404, 409, 413, 422, 429, 500, 502, 504} {
		client := noteFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "POST" || r.URL.Path != targetPath+"/notes" {
				t.Error("followed redirect or unexpected write", r.URL)
			}
			w.Header().Set("Location", "/other")
			w.WriteHeader(status)
			fmt.Fprint(w, strings.Replace(ownNote, "Review", "Incomplete", 1))
		})
		id, err := client.Publish(t.Context(), 5, 7, 0, review)
		if id != 0 || err == nil || errors.Is(err, ErrPublishRejected) != (status/100 == 4) {
			t.Error(status, id, err)
		}
	}
}

func TestFindPublished(t *testing.T) {
	for _, test := range []struct {
		notes   string
		want    int64
		invalid bool
	}{
		{"", 0, false},
		{ownNote, 9, false},
		{strings.Replace(ownNote, `\n\n`, `\r\n\r\n`, 1), 9, false},
		{ownNote + "," + strings.Replace(ownNote, `"id":9`, `"id":10`, 1), 0, true},
		{strings.Replace(ownNote, `"noteable_id":42`, `"noteable_id":43`, 1), 0, true},
	} {
		client := noteFixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.Method != "GET" || r.URL.Path != targetPath+"/notes" {
				t.Error("unexpected request", r.URL)
			}
			switch r.URL.Query().Get("page") {
			case "1":
				w.Header().Set("X-Next-Page", "2")
				fmt.Fprintf(w, "[%s,%s,%s]", strings.Replace(ownNote, `"author":{"id":12}`, `"author":{"id":13}`, 1),
					strings.Replace(ownNote, marker, "Quoted "+marker, 1), strings.Replace(ownNote, `"internal":false`, `"internal":true`, 1))
			case "2":
				fmt.Fprintf(w, "[%s]", test.notes)
			default:
				t.Error("invalid pagination")
			}
		})
		id, err := client.FindPublished(t.Context(), 5, 7, marker)
		if id != test.want || (err != nil) != test.invalid {
			t.Error(test, id, err)
		}
	}
}

func TestFindPublishedAfterDroppedResponse(t *testing.T) {
	var writes atomic.Int32
	client := noteFixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.Method + " " + r.URL.Path {
		case "POST " + targetPath + "/notes":
			writes.Add(1)
			conn, _, err := http.NewResponseController(w).Hijack()
			if err != nil {
				t.Error(err)
				return
			}
			conn.Close()
		case "GET " + targetPath + "/notes":
			fmt.Fprint(w, "["+ownNote+"]")
		default:
			t.Error("unexpected request", r.URL)
		}
	})
	if id, err := client.Publish(t.Context(), 5, 7, 0, review); id != 0 || err == nil || errors.Is(err, ErrPublishRejected) {
		t.Fatal(id, err)
	}
	if id, err := client.FindPublished(t.Context(), 5, 7, marker); id != 9 || err != nil || writes.Load() != 1 {
		t.Fatal(id, err, writes.Load())
	}
}

func TestSafeNoteBody(t *testing.T) {
	client := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	if !ValidNoteBody(review) || !client.SafeNoteBody(review) || !ValidNoteBody(testToken) || client.SafeNoteBody(testToken) {
		t.Error("credential must only be rejected by the client holding it")
	}
	for _, body := range []string{"", "\x00", "\xff", "Text\n /close"} {
		if ValidNoteBody(body) || client.SafeNoteBody(body) {
			t.Error("accepted unsafe body")
		}
	}
}
