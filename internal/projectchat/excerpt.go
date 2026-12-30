package projectchat

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/rag"
)

type Ref struct {
	Kind      string `json:"kind"`
	ProjectID string `json:"-"`
	ID        string `json:"id"`
	Version   int    `json:"version"`
	URL       string `json:"url"`
}

type Excerpt struct {
	Ref        Ref
	Quote      string
	Start, End int
}

type ExcerptDTO struct {
	RequirementID string `json:"requirementId"`
	Version       int    `json:"version"`
	Start         int    `json:"start"`
	End           int    `json:"end"`
	Text          string `json:"text"`
}

// checkedExcerpt verifies literal correspondence only. The caller must enforce
// access and check the source version before using the result.
func checkedExcerpt(projectID string, hit rag.Hit) (Excerpt, bool) {
	if projectID == "" || hit.ProjectID != projectID || hit.RequirementID == "" || hit.Version < 1 ||
		!utf8.ValidString(hit.SourceText) || !utf8.ValidString(hit.Text) {
		return Excerpt{}, false
	}
	source := []rune(hit.SourceText)
	if hit.Start < 0 || hit.Start >= hit.End || hit.End > len(source) {
		return Excerpt{}, false
	}
	quote := string(source[hit.Start:hit.End])
	if quote != hit.Text || strings.TrimSpace(quote) == "" {
		return Excerpt{}, false
	}
	ref := requirementRef(projectID, hit.RequirementID, hit.Version, &[2]int{hit.Start, hit.End})
	return Excerpt{Ref: ref, Quote: quote, Start: hit.Start, End: hit.End}, true
}

// requirementRef builds links only from server-owned identifiers and offsets.
func requirementRef(projectID, id string, version int, span *[2]int) Ref {
	link := "/projects/" + url.PathEscape(projectID) + "/requirements?requirement=" +
		url.QueryEscape(id) + "&version=" + strconv.Itoa(version)
	if span != nil {
		link += "&start=" + strconv.Itoa(span[0]) + "&end=" + strconv.Itoa(span[1])
	}
	link += "#requirement-" + strings.ReplaceAll(url.QueryEscape(id), "+", "%20")
	return Ref{Kind: "requirement", ProjectID: projectID, ID: id, Version: version, URL: link}
}

func toExcerptDTO(excerpt Excerpt) ExcerptDTO {
	return ExcerptDTO{
		RequirementID: excerpt.Ref.ID, Version: excerpt.Ref.Version,
		Start: excerpt.Start, End: excerpt.End, Text: excerpt.Quote,
	}
}
