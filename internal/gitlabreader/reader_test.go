package gitlabreader

import (
	"errors"
	"fmt"
	"net/http"
	"net/http/httptest"
	"reflect"
	"strings"
	"sync/atomic"
	"testing"
)

const (
	testToken = "synthetic-token"
	issuePath = "/team/sub/project/-/issues/7"
	issueJSON = `[{"project_id":5,"id":42,"iid":7,"confidential":false,"title":"Title","description":"Description","labels":["draft","review"],"updated_at":"2026-01-02T03:04:05Z","references":{"full":"team/sub/project#7"},"web_url":"https://HOST/team/sub/project/-/issues/7"}]`
	noteJSON  = `{"project_id":5,"noteable_id":42,"noteable_type":"Issue","id":9,"body":"Comment","system":false,"internal":false}`
)

func fixture(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	return testClient(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != "GET" {
			t.Error("unexpected write request")
		}
		handler(w, r)
	})
}

func testClient(t *testing.T, handler http.HandlerFunc) *Client {
	t.Helper()
	server := httptest.NewTLSServer(http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Header.Get("Private-Token") != testToken || strings.Contains(r.RequestURI, testToken) {
			t.Error("unsafe request")
		}
		handler(w, r)
	}))
	t.Cleanup(server.Close)
	client, err := New(server.URL+"/", testToken)
	if err != nil {
		t.Fatal(err)
	}
	client.http.Transport = server.Client().Transport
	return client
}

func TestList(t *testing.T) {
	for source, path := range map[string]string{"5": "/api/v4/projects/5/issues", "epic:20:3": "/api/v4/groups/20/epics/3/issues"} {
		t.Run(source, func(t *testing.T) {
			var requests atomic.Int32
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				requests.Add(1)
				if r.URL.Query().Get("per_page") == "" {
					t.Error("missing page size")
				}
				switch r.URL.Path + "?" + r.URL.Query().Get("page") {
				case path + "?1":
					w.Header().Set("X-Next-Page", "2")
					w.Header().Set("Link", `<https://elsewhere.invalid/>; rel="next"`)
					fmt.Fprint(w, `[{"confidential":true,"title":"Secret"}]`)
				case path + "?2":
					fmt.Fprint(w, strings.ReplaceAll(issueJSON, "HOST", r.Host))
				case "/api/v4/projects/5/issues/7/discussions?1":
					w.Header().Set("X-Next-Page", "2")
					fmt.Fprint(w, `[{"notes":[{"internal":true}]},{"notes":[{"system":true}]},{"notes":[{"confidential":true}]}]`)
				case "/api/v4/projects/5/issues/7/discussions?2":
					reply := strings.NewReplacer(`"project_id":5,`, "", `"internal":false`, `"confidential":false`, `"id":9`, `"id":10`, "Comment", "Reply").Replace(noteJSON)
					fmt.Fprintf(w, `[{"notes":[%s,%s]}]`, noteJSON, reply)
				default:
					t.Error("unexpected request", r.URL)
					w.WriteHeader(404)
				}
			})
			var got []Issue
			err := client.List(t.Context(), source, func(issue Issue) error { got = append(got, issue); return nil })
			if err != nil {
				t.Fatal(err)
			}
			link := client.baseURL + issuePath
			want := []Issue{{
				ProjectID: 5, IID: 7, Title: "Title", Description: "Description", Labels: []string{"draft", "review"},
				UpdatedAt: "2026-01-02T03:04:05Z", URL: link,
				Notes: []Note{
					{ID: 9, Body: "Comment", URL: link + "#note_9"},
					{ID: 10, Body: "Reply", URL: link + "#note_10"},
				},
			}}
			if requests.Load() != 4 || !reflect.DeepEqual(got, want) {
				t.Errorf("requests=%d got %#v", requests.Load(), got)
			}
		})
	}
}

func TestInvalidConfigAndSource(t *testing.T) {
	for _, base := range []string{"", "http://host", "https://", "https://:8080", "https://user:pass@host", "https://host/foo", "https://host?x", "https://host#x", "https://host:99999"} {
		if _, err := New(base, testToken); err == nil {
			t.Errorf("accepted %q", base)
		}
	}
	for _, token := range []string{"", "  ", "key\nvalue"} {
		if _, err := New("https://gitlab.example", token); err == nil {
			t.Error("accepted invalid token")
		}
	}
	client := fixture(t, func(http.ResponseWriter, *http.Request) { t.Error("unexpected request") })
	for _, source := range []string{"", "0", "01", "-5", "+5", " 5", "5/../3", "https://attacker", "5?x", "epic:2:0", "epic:a:2", "epic:2:2:4", "9223372036854775808"} {
		if err := client.List(t.Context(), source, func(Issue) error { return nil }); err == nil {
			t.Errorf("accepted %q", source)
		}
	}
}

func TestRejectRedirectsAndUnsafeResponses(t *testing.T) {
	foreign := httptest.NewTLSServer(http.HandlerFunc(func(http.ResponseWriter, *http.Request) { t.Error("followed redirect") }))
	defer foreign.Close()
	for name, change := range map[string][2]string{
		"redirect": {}, "denied": {}, "malformed": {}, "pagination": {},
		"project":            {`"project_id":5`, `"project_id":6`},
		"confidentiality":    {`"confidential":false`, `"confidential":null`},
		"foreign link":       {"https://HOST", "https://HOST.evil"},
		"userinfo":           {"https://HOST", "https://user@HOST"},
		"traversal":          {"/team/", "/../"},
		"wrong iid":          {"/issues/7", "/issues/8"},
		"query":              {"/issues/7", "/issues/7?key=x"},
		"echo":               {"Title", `synthetic-\u0074oken`},
		"note ownership":     {`"noteable_id":42`, `"noteable_id":43`},
		"note project":       {`"project_id":5`, `"project_id":6`},
		"note iid":           {`"project_id":5`, `"project_id":5,"noteable_iid":8`},
		"note visibility":    {`"internal":false`, `"internal":null`},
		"note system":        {`"system":false`, `"system":null`},
		"note duplicate":     {noteJSON, noteJSON + "," + noteJSON},
		"other project link": {"/team/sub/", "/team/other/"},
		"note echo":          {"Comment", testToken},
	} {
		t.Run(name, func(t *testing.T) {
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				switch name {
				case "redirect":
					http.Redirect(w, r, foreign.URL, http.StatusFound)
					return
				case "denied":
					http.Error(w, testToken, http.StatusForbidden)
					return
				case "malformed":
					fmt.Fprint(w, testToken)
					return
				case "pagination":
					w.Header().Set("X-Next-Page", "1")
				}
				body := issueJSON
				if strings.HasSuffix(r.URL.Path, "/discussions") {
					body = `[{"notes":[` + noteJSON + `]}]`
				}
				if strings.HasPrefix(name, "note ") == strings.HasSuffix(r.URL.Path, "/discussions") {
					body = strings.ReplaceAll(body, change[0], change[1])
				}
				fmt.Fprint(w, strings.ReplaceAll(body, "HOST", r.Host))
			})
			err := client.List(t.Context(), "5", func(Issue) error { t.Error("unsafe data reached visitor"); return errors.New("stop") })
			if err == nil || strings.Contains(err.Error(), testToken) {
				t.Fatal("missing or unsafe error")
			}
		})
	}
}

func TestGet(t *testing.T) {
	for _, source := range []string{"5", "epic:20:3"} {
		t.Run(source, func(t *testing.T) {
			client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
				body := strings.ReplaceAll(issueJSON, "HOST", r.Host)
				switch r.URL.Path {
				case "/api/v4/projects/5/issues/7":
					if source != "5" {
						t.Error("missing epic membership check")
					}
					fmt.Fprint(w, strings.Trim(body, "[]"))
				case "/api/v4/projects/5/issues/7/discussions":
					fmt.Fprint(w, "[]")
				case "/api/v4/groups/20/epics/3/issues":
					fmt.Fprint(w, body)
				default:
					t.Error("unexpected request")
				}
			})
			issue, err := client.Get(t.Context(), source, 5, 7)
			if err != nil || issue.IID != 7 || issue.ProjectID != 5 {
				t.Fatalf("Get: %#v %v", issue, err)
			}
			if _, err := client.Get(t.Context(), source, 6, 7); err == nil {
				t.Error("accepted foreign project")
			}
		})
	}
}

func TestGetDenied(t *testing.T) {
	for _, change := range [][2]string{{`"confidential":false`, `"confidential":true`}, {`"iid":7`, `"iid":8`}} {
		client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			if r.URL.Path != "/api/v4/projects/5/issues/7" {
				t.Error("unexpected request")
			}
			fmt.Fprint(w, strings.NewReplacer("HOST", r.Host, change[0], change[1]).Replace(strings.Trim(issueJSON, "[]")))
		})
		if issue, err := client.Get(t.Context(), "5", 5, 7); err == nil || issue.Title != "" {
			t.Error("exposed inaccessible content")
		}
	}
}

func TestValidSource(t *testing.T) {
	for source, want := range map[string]bool{"42": true, "epic:15:4": true, "": false, "project/42": false, "epic:15:-4": false, "01": false} {
		if ValidSource(source) != want {
			t.Errorf("wrong validity for %q", source)
		}
	}
}

func TestDiscussionVisibilityFallback(t *testing.T) {
	for _, internal := range []bool{false, true} {
		client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
			switch r.URL.Path {
			case "/api/v4/projects/5/issues/7":
				fmt.Fprint(w, strings.NewReplacer("HOST", r.Host).Replace(strings.Trim(issueJSON, "[]")))
			case "/api/v4/projects/5/issues/7/discussions":
				fmt.Fprint(w, `[{"notes":[`+strings.Replace(noteJSON, `,"internal":false`, "", 1)+`]}]`)
			case "/api/v4/projects/5/issues/7/notes/9":
				fmt.Fprint(w, strings.Replace(noteJSON, `"internal":false`, fmt.Sprintf(`"internal":%t`, internal), 1))
			default:
				t.Error(r.URL.Path)
			}
		})
		got, err := client.Get(t.Context(), "5", 5, 7)
		if err != nil || internal != (len(got.Notes) == 0) {
			t.Fatal(got, err)
		}
	}
}

func TestUnreadableDiscussionDoesNotBlockLaterIssues(t *testing.T) {
	client := fixture(t, func(w http.ResponseWriter, r *http.Request) {
		switch r.URL.Path {
		case "/api/v4/projects/5/issues":
			item := strings.ReplaceAll(strings.Trim(issueJSON, "[]"), "HOST", r.Host)
			fmt.Fprintf(w, "[%s,%s]", strings.Replace(item, `"id":42`, `"id":0`, 1), item)
		case "/api/v4/projects/5/issues/7/discussions":
			fmt.Fprint(w, "[]")
		default:
			t.Error(r.URL.Path)
		}
	})
	count := 0
	err := client.List(t.Context(), "5", func(Issue) error { count++; return nil })
	if err == nil || count != 1 {
		t.Fatal(err, count)
	}
}
