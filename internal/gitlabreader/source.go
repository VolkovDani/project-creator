package gitlabreader

import (
	"cmp"
	"context"
	"fmt"
	"net/url"
	"regexp"
	"strconv"
	"strings"
)

// Source identifies a project or group epic by stable numeric IDs.
type Source struct {
	ID, Name, URL string
}

var epicPath = regexp.MustCompile(`^/groups/(` + pathSegment + `(?:/` + pathSegment + `)*)/-/(?:epics|work_items)/([0-9]+)$`)

// webSource converts only trusted project and group epic URLs into API paths.
// Namespace slashes must be encoded as part of a single GitLab path parameter.
func (c *Client) webSource(ref string) (string, error) {
	path, ok := strings.CutPrefix(strings.TrimSuffix(ref, "/"), c.baseURL)
	if !ok || strings.Contains(ref, c.token) {
		return "", errSource
	}
	if match := epicPath.FindStringSubmatch(path); match != nil && positiveID(match[2]) > 0 {
		return "/groups/" + url.PathEscape(match[1]) + "/epics/" + match[2], nil
	}
	if !projectPath.MatchString(path) || strings.HasPrefix(path, "/groups/") || strings.HasPrefix(path, "/api/") {
		return "", errSource
	}
	return "/projects/" + url.PathEscape(path[1:]), nil
}

// Resolve checks both source metadata and access to the issues endpoint before
// returning a canonical source. No credential is sent to a user-provided URL.
func (c *Client) Resolve(ctx context.Context, ref string) (Source, error) {
	path, _, err := sourcePath(ref)
	byID := err == nil
	if byID {
		path = strings.TrimSuffix(path, "/issues")
	} else if path, err = c.webSource(ref); err != nil {
		return Source{}, err
	}
	var item struct {
		ID, IID           int64
		GroupID           int64 `json:"group_id"`
		Name, Title       string
		NameWithNamespace string `json:"name_with_namespace"`
		PathWithNamespace string `json:"path_with_namespace"`
		URL               string `json:"web_url"`
		Confidential      bool
		IssuesEnabled     *bool  `json:"issues_enabled"`
		IssuesAccessLevel string `json:"issues_access_level"`
	}
	if _, err := c.get(ctx, path, &item); err != nil {
		return Source{}, err
	}
	if item.Confidential || (item.IssuesEnabled != nil && !*item.IssuesEnabled) || item.IssuesAccessLevel == "disabled" {
		return Source{}, errDenied
	}
	actual, err := c.webSource(item.URL)
	if err != nil || item.ID <= 0 || (!byID && actual != path) {
		return Source{}, errInvalid
	}
	source := Source{URL: item.URL}
	if strings.HasPrefix(path, "/groups/") {
		source.ID = fmt.Sprintf("epic:%d:%d", item.GroupID, item.IID)
		source.Name = item.Title
		if !strings.HasSuffix(actual, fmt.Sprintf("/epics/%d", item.IID)) {
			return Source{}, errInvalid
		}
	} else {
		if !strings.HasPrefix(actual, "/projects/") || (item.PathWithNamespace != "" && actual != "/projects/"+url.PathEscape(item.PathWithNamespace)) {
			return Source{}, errInvalid
		}
		source.ID = strconv.FormatInt(item.ID, 10)
		source.Name = cmp.Or(item.NameWithNamespace, item.Name, item.PathWithNamespace)
	}
	issues, projectID, err := sourcePath(source.ID)
	if err != nil || (byID && ref != source.ID) || strings.TrimSpace(source.Name) == "" || strings.Contains(source.Name, c.token) {
		return Source{}, errInvalid
	}
	var probe []apiIssue
	if _, err := c.get(ctx, issues+"?per_page=1", &probe); err != nil {
		return Source{}, err
	}
	if probe == nil || (len(probe) > 0 && projectID != 0 && probe[0].ProjectID != projectID) {
		return Source{}, errInvalid
	}
	return source, nil
}
