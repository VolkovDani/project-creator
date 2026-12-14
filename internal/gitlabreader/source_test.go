package gitlabreader

import (
	"errors"
	"fmt"
	"net/http"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	projectJSON = `{"id":5,"name_with_namespace":"Team / App","path_with_namespace":"team/sub/app","web_url":"https://HOST/team/sub/app"}`
	epicJSON    = `{"id":30,"group_id":20,"iid":3,"title":"Review","web_url":"https://HOST/groups/team/sub/-/epics/3"}`
)

func TestResolve(t *testing.T) {
	for _, test := range []struct {
		ref, lookup, path, metadata string
		want                        Source
	}{
		{"5", "/projects/5", "/projects/5/issues", projectJSON, Source{"5", "Team / App", "/team/sub/app"}},
		{"/team/sub/app", "/projects/team%2Fsub%2Fapp", "/projects/5/issues", strings.Replace(projectJSON, `"name_with_namespace":"Team / App",`, "", 1), Source{"5", "team/sub/app", "/team/sub/app"}},
		{"/team/sub/app/", "/projects/team%2Fsub%2Fapp", "/projects/5/issues", projectJSON, Source{"5", "Team / App", "/team/sub/app"}},
		{"epic:20:3", "/groups/20/epics/3", "/groups/20/epics/3/issues", epicJSON, Source{"epic:20:3", "Review", "/groups/team/sub/-/epics/3"}},
		{"/groups/team/sub/-/epics/3", "/groups/team%2Fsub/epics/3", "/groups/20/epics/3/issues", epicJSON, Source{"epic:20:3", "Review", "/groups/team/sub/-/epics/3"}},
		{"/groups/team/-/work_items/3", "/groups/team/epics/3", "/groups/20/epics/3/issues", strings.Replace(epicJSON, "team/sub", "team", 1), Source{"epic:20:3", "Review", "/groups/team/-/epics/3"}},
	} {
		t.Run(test.ref, func(t *testing.T) {
			var checked atomic.Bool
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch r.URL.EscapedPath() {
				case "/api/v4" + test.lookup:
					fmt.Fprint(w, strings.Replace(test.metadata, "HOST", r.Host, 1))
				case "/api/v4" + test.path:
					checked.Store(true)
					if r.URL.Query().Get("per_page") != "1" {
						t.Error("expected a bounded issue access check")
					}
					fmt.Fprint(w, "[]")
				default:
					t.Error("unexpected request", r.URL)
					w.WriteHeader(404)
				}
			})
			ref := test.ref
			if strings.HasPrefix(ref, "/") {
				ref = client.baseURL + ref
			}
			want := test.want
			want.URL = client.baseURL + want.URL
			got, err := client.Resolve(t.Context(), ref)
			if err != nil || got != want || !checked.Load() {
				t.Fatal(got, err, checked.Load())
			}
		})
	}
}

func TestResolveRejectsUntrustedReferencesBeforeRequest(t *testing.T) {
	client := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, path := range []string{
		"", ".evil/team/app", "@elsewhere/team/app", "/team", "/groups/team", "/api/v4/projects/5",
		"/team%2Fother/app", "/team/../other", "/team//app", "/team/app?access_token=X", "/team/app#fragment",
		"/team/app/-/issues/7", "/groups/team/-/epics/01", "/groups/../-/epics/2", "/groups/team/-/epics/2/anything",
		"/team/" + testToken,
	} {
		if _, err := client.Resolve(t.Context(), client.baseURL+path); err == nil {
			t.Errorf("accepted %q", path)
		}
	}
	for _, ref := range []string{"http://host/team/app", "https://foreign/team/app", "team/app", "epic:2:0", "3/../5", "05"} {
		if _, err := client.Resolve(t.Context(), ref); err == nil {
			t.Errorf("accepted %q", ref)
		}
	}
}

func TestResolveRejectsInvalidMetadataAndUnavailableIssues(t *testing.T) {
	for _, test := range []struct{ ref, metadata string }{
		{"5", strings.Replace(projectJSON, `"id":5`, `"id":6`, 1)},
		{"5", strings.Replace(projectJSON, "HOST", "HOST.evil", 1)},
		{"5", strings.Replace(projectJSON, "Team", testToken, 1)},
		{"5", strings.Replace(projectJSON, "{", `{"issues_enabled":false,`, 1)},
		{"5", strings.Replace(projectJSON, "{", `{"issues_access_level":"disabled",`, 1)},
		{"/other/app", projectJSON},
		{"epic:20:3", strings.Replace(epicJSON, `"group_id":20`, `"group_id":21`, 1)},
		{"epic:20:3", strings.Replace(epicJSON, `"iid":3`, `"iid":4`, 1)},
		{"epic:20:3", strings.Replace(epicJSON, "{", `{"confidential":true,`, 1)},
		{"/groups/team/-/epics/3", epicJSON},
		{"5", "denied"}, {"5", "null"}, {"5", "redirect"}, {"5", "mismatched project"},
	} {
		client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			switch {
			case !strings.HasSuffix(r.URL.Path, "/issues"):
				body := test.metadata
				if !strings.HasPrefix(body, "{") {
					body = projectJSON
				}
				fmt.Fprint(w, strings.Replace(body, "HOST", r.Host, 1))
			case test.metadata == "denied":
				http.Error(w, testToken, http.StatusForbidden)
			case test.metadata == "redirect":
				http.Redirect(w, r, "/other", http.StatusFound)
			case test.metadata == "mismatched project":
				fmt.Fprint(w, strings.NewReplacer("HOST", r.Host, `"project_id":5`, `"project_id":6`).Replace(issueJSON))
			case test.metadata == "null":
				fmt.Fprint(w, "null")
			default:
				t.Error("checked issues after invalid metadata", test.metadata)
				fmt.Fprint(w, "[]")
			}
		})
		ref := test.ref
		if strings.HasPrefix(ref, "/") {
			ref = client.baseURL + ref
		}
		if got, err := client.Resolve(t.Context(), ref); err == nil || got != (Source{}) || strings.Contains(err.Error(), testToken) {
			t.Errorf("accepted or exposed %q %s", test.ref, test.metadata)
		}
	}
}

func TestBrowse(t *testing.T) {
	for source, path := range map[string]string{"5": "/api/v4/projects/5/issues", "epic:20:3": "/api/v4/groups/20/epics/3/issues"} {
		t.Run(source, func(t *testing.T) {
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				if r.URL.Path != path {
					t.Error("unexpected detail request", r.URL)
					w.WriteHeader(404)
					return
				}
				w.Header().Set("X-Next-Page", "2")
				switch r.URL.Query().Get("page") {
				case "1":
					fmt.Fprint(w, `[{"confidential":true}]`)
				case "2":
					w.Header().Set("X-Next-Page", "3")
					fmt.Fprint(w, strings.Replace(issueJSON, "HOST", r.Host, 1))
				default:
					t.Error("kept paging after visitor error")
					w.WriteHeader(404)
				}
			})
			stop := errors.New("stop")
			err := client.Browse(t.Context(), source, func(issue Issue) error {
				if issue.IID != 7 || issue.ProjectID != 5 || issue.Title != "Title" ||
					issue.URL != client.baseURL+issuePath || issue.Notes != nil || issue.Description != "" {
					t.Error(issue)
				}
				return stop
			})
			if err != stop {
				t.Fatal(err)
			}
		})
	}
}

func TestBrowseRejectsInvalidHeaders(t *testing.T) {
	for _, change := range [][2]string{{"HOST", "HOST.evil"}, {"Title", testToken}, {`"project_id":5`, `"project_id":6`}, {`"confidential":false`, `"confidential":null`}} {
		client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			fmt.Fprint(w, strings.ReplaceAll(strings.Replace(issueJSON, change[0], change[1], 1), "HOST", r.Host))
		})
		if err := client.Browse(t.Context(), "5", func(Issue) error { t.Error("unsafe data reached visitor"); return nil }); err == nil {
			t.Error("missing error", change)
		}
	}
}
