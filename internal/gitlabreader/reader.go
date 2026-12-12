// Package gitlabreader reads issues and publishes review notes on one trusted GitLab origin.
package gitlabreader

import (
	"context"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"time"
)

type Issue struct {
	ProjectID, IID                     int64
	Title, Description, URL, UpdatedAt string
	Labels                             []string
	Notes                              []Note
}

type Note struct {
	ID        int64
	Body, URL string
}

type Client struct {
	baseURL, token string
	http           http.Client
}

var (
	errInvalid = errors.New("invalid GitLab response")
	errDenied  = errors.New("GitLab issue unavailable")
	errSource  = errors.New("invalid GitLab source")
)

// New accepts an HTTPS origin configured by the operator. Response links are
// never used to construct requests, including during pagination.
func New(baseURL, token string) (*Client, error) {
	origin := strings.TrimSuffix(baseURL, "/")
	u, err := url.Parse(origin)
	if err != nil || u.Hostname() == "" || origin != "https://"+u.Host || strings.HasSuffix(origin, ":") {
		return nil, errors.New("invalid GitLab HTTPS origin")
	}
	if p := u.Port(); p != "" && (positiveID(p) == 0 || positiveID(p) > 65535) {
		return nil, errors.New("invalid GitLab HTTPS port")
	}
	if token == "" || strings.IndexFunc(token, func(ch rune) bool { return ch < 33 || ch > 126 }) != -1 {
		return nil, errors.New("invalid GitLab credential")
	}
	return &Client{baseURL: origin, token: token, http: http.Client{
		Timeout:   30 * time.Second,
		Transport: &http.Transport{IdleConnTimeout: 30 * time.Second},
		// PRIVATE-TOKEN is a custom header. Following redirects could forward
		// credentials even across origins.
		CheckRedirect: func(*http.Request, []*http.Request) error { return http.ErrUseLastResponse },
	}}, nil
}

func positiveID(value string) int64 {
	id, err := strconv.ParseInt(value, 10, 64)
	if err != nil || id <= 0 || strconv.FormatInt(id, 10) != value {
		return 0
	}
	return id
}

// ValidSource accepts a positive project ID or epic:<group ID>:<epic IID>.
func ValidSource(source string) bool {
	_, _, err := sourcePath(source)
	return err == nil
}

func sourcePath(source string) (path string, projectID int64, err error) {
	if id := positiveID(source); id > 0 {
		return fmt.Sprintf("/projects/%d/issues", id), id, nil
	}
	parts := strings.Split(source, ":")
	if len(parts) == 3 && parts[0] == "epic" && positiveID(parts[1]) > 0 && positiveID(parts[2]) > 0 {
		return "/groups/" + parts[1] + "/epics/" + parts[2] + "/issues", 0, nil
	}
	return "", 0, errSource
}

type apiIssue struct {
	ID, IID            int64
	ProjectID          int64 `json:"project_id"`
	Title, Description string
	URL                string `json:"web_url"`
	UpdatedAt          string `json:"updated_at"`
	Labels             []string
	Confidential       *bool
	References         struct{ Full string }
}

type discussion struct {
	Notes []apiNote
}

type apiNote struct {
	Author                         struct{ ID int64 }
	ID                             int64
	Body                           string
	ProjectID                      *int64 `json:"project_id"`
	IssueIID                       *int64 `json:"noteable_iid"`
	IssueID                        int64  `json:"noteable_id"`
	IssueType                      string `json:"noteable_type"`
	System, Internal, Confidential *bool
}

func (n apiNote) restricted() bool {
	return (n.Internal != nil && *n.Internal) || (n.Confidential != nil && *n.Confidential) || (n.System != nil && *n.System)
}

func (c *Client) validNote(n apiNote, item apiIssue) bool {
	return n.ID > 0 && n.System != nil && (n.Internal != nil || n.Confidential != nil) && !n.restricted() &&
		n.IssueID == item.ID && n.IssueType == "Issue" &&
		(n.ProjectID == nil || *n.ProjectID == item.ProjectID) && (n.IssueIID == nil || *n.IssueIID == item.IID) &&
		!strings.Contains(n.Body, c.token)
}

func (c *Client) issuePages(ctx context.Context, source string, visit func(apiIssue) error) error {
	path, projectID, err := sourcePath(source)
	if err != nil {
		return err
	}
	return pages(ctx, c, path, func(item apiIssue) error {
		if item.Confidential != nil && *item.Confidential {
			return nil
		}
		if projectID != 0 && item.ProjectID != projectID {
			return errInvalid
		}
		return visit(item)
	})
}

// Browse visits validated issue headers without loading discussions.
func (c *Client) Browse(ctx context.Context, source string, visit func(Issue) error) error {
	return c.issuePages(ctx, source, func(item apiIssue) error {
		issue, err := c.issueHeader(item)
		if err != nil {
			return err
		}
		return visit(issue)
	})
}

// List visits non-confidential issues of any state, including closed issues.
func (c *Client) List(ctx context.Context, source string, visit func(Issue) error) error {
	var partial error
	err := c.issuePages(ctx, source, func(item apiIssue) error {
		issue, err := c.readIssue(ctx, item)
		if errors.Is(err, errInvalid) || errors.Is(err, errDenied) {
			partial = err
			return nil
		}
		if err != nil {
			return err
		}
		return visit(issue)
	})
	if err != nil {
		return err
	}
	return partial
}

// Get verifies current membership in source before reading discussions.
func (c *Client) Get(ctx context.Context, source string, projectID, iid int64) (Issue, error) {
	path, scope, err := sourcePath(source)
	if err != nil || projectID <= 0 || iid <= 0 || (scope != 0 && scope != projectID) {
		return Issue{}, errSource
	}
	var item apiIssue
	if scope != 0 {
		_, err = c.get(ctx, fmt.Sprintf("%s/%d", path, iid), &item)
	} else {
		found := errors.New("found")
		err = pages(ctx, c, path, func(candidate apiIssue) error {
			if candidate.ProjectID != projectID || candidate.IID != iid {
				return nil
			}
			item = candidate
			return found
		})
		if err == found {
			err = nil
		}
	}
	if err != nil {
		return Issue{}, err
	}
	if item.ProjectID != projectID || item.IID != iid {
		return Issue{}, errDenied
	}
	return c.readIssue(ctx, item)
}

const pathSegment = `[a-zA-Z0-9_][a-zA-Z0-9_.-]*`

var projectPath = regexp.MustCompile(`^(/` + pathSegment + `){2,}$`)

func (c *Client) validLink(item apiIssue) bool {
	path, ok := strings.CutPrefix(item.URL, c.baseURL)
	if !ok {
		return false
	}
	iid := strconv.FormatInt(item.IID, 10)
	for _, prefix := range []string{"/-/issues/", "/-/work_items/", "/issues/"} {
		if project, ok := strings.CutSuffix(path, prefix+iid); ok && projectPath.MatchString(project) {
			return item.References.Full == "" || item.References.Full == strings.TrimPrefix(project, "/")+"#"+iid
		}
	}
	return false
}

func (c *Client) issueHeader(item apiIssue) (Issue, error) {
	if item.Confidential == nil || *item.Confidential {
		return Issue{}, errDenied
	}
	if item.ProjectID <= 0 || item.IID <= 0 || item.ID <= 0 || !c.validLink(item) {
		return Issue{}, errInvalid
	}
	issue := Issue{
		ProjectID: item.ProjectID, IID: item.IID, URL: item.URL, UpdatedAt: item.UpdatedAt,
		Title: item.Title, Labels: item.Labels,
	}
	for _, field := range append([]string{item.Title, item.Description, item.URL, item.UpdatedAt}, item.Labels...) {
		if strings.Contains(field, c.token) {
			return Issue{}, errInvalid
		}
	}
	return issue, nil
}

func (c *Client) readIssue(ctx context.Context, item apiIssue) (Issue, error) {
	issue, err := c.issueHeader(item)
	if err != nil {
		return Issue{}, err
	}
	issue.Description = item.Description
	path := fmt.Sprintf("/projects/%d/issues/%d/discussions", item.ProjectID, item.IID)
	seen := make(map[int64]bool)
	err = pages(ctx, c, path, func(d discussion) error {
		if len(d.Notes) == 0 {
			return errInvalid
		}
		for _, n := range d.Notes {
			if n.restricted() {
				continue
			}
			// Some GitLab versions omit visibility on discussion items.
			// Verify the exact note before allowing its text into a prompt.
			if n.ID > 0 && n.Internal == nil && n.Confidential == nil {
				var detail apiNote
				path := fmt.Sprintf("/projects/%d/issues/%d/notes/%d", item.ProjectID, item.IID, n.ID)
				if _, err := c.get(ctx, path, &detail); err != nil {
					return err
				}
				if detail.ID != n.ID {
					return errInvalid
				}
				if detail.restricted() {
					continue
				}
				n = detail
			}
			if seen[n.ID] || !c.validNote(n, item) {
				return errInvalid
			}
			seen[n.ID] = true
			issue.Notes = append(issue.Notes, Note{ID: n.ID, Body: n.Body, URL: fmt.Sprintf("%s#note_%d", item.URL, n.ID)})
		}
		return nil
	})
	if err != nil {
		return Issue{}, err
	}
	return issue, nil
}

func pages[T any](ctx context.Context, c *Client, path string, visit func(T) error) error {
	const perPage = 50
	for page := 1; ; page++ {
		var items []T
		next, err := c.get(ctx, fmt.Sprintf("%s?per_page=%d&page=%d", path, perPage, page), &items)
		if err != nil {
			return err
		}
		if items == nil || (next != "" && (len(items) == 0 || next != strconv.Itoa(page+1))) {
			return errInvalid
		}
		for _, item := range items {
			if err := visit(item); err != nil {
				return err
			}
		}
		if next == "" && len(items) < perPage {
			return nil
		}
	}
}

func (c *Client) get(ctx context.Context, path string, target any) (string, error) {
	return c.request(ctx, http.MethodGet, path, nil, target)
}

func (c *Client) request(ctx context.Context, method, path string, payload io.Reader, target any) (string, error) {
	req, err := http.NewRequestWithContext(ctx, method, c.baseURL+"/api/v4"+path, payload)
	if err != nil {
		return "", errSource
	}
	if payload != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Private-Token", c.token)
	resp, err := c.http.Do(req)
	if err != nil {
		if ctx.Err() != nil {
			return "", ctx.Err()
		}
		return "", errors.New("GitLab request failed")
	}
	defer resp.Body.Close()
	expected := http.StatusOK
	if method == http.MethodPost {
		expected = http.StatusCreated
	}
	if method != http.MethodGet {
		switch resp.StatusCode {
		case http.StatusBadRequest, http.StatusUnauthorized, http.StatusForbidden, http.StatusNotFound,
			http.StatusMethodNotAllowed, http.StatusConflict, http.StatusRequestEntityTooLarge,
			http.StatusUnprocessableEntity, http.StatusTooManyRequests:
			return "", ErrPublishRejected
		}
	}
	if resp.StatusCode == http.StatusForbidden || resp.StatusCode == http.StatusNotFound {
		return "", errDenied
	}
	if resp.StatusCode != expected {
		return "", fmt.Errorf("GitLab returned HTTP %d", resp.StatusCode)
	}
	const limit = 16 << 20
	body, err := io.ReadAll(io.LimitReader(resp.Body, limit+1))
	if err != nil || len(body) > limit || json.Unmarshal(body, target) != nil {
		return "", errInvalid
	}
	return resp.Header.Get("X-Next-Page"), nil
}
