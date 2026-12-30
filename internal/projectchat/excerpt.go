package projectchat

import (
	"net/url"
	"strconv"
	"strings"
	"unicode/utf8"

	"github.com/VolkovDani/project-creator/internal/rag"
)

type Ref struct {
	Kind, ProjectID, ID string
	Version             int
	URL                 string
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
	link := "/projects/" + url.PathEscape(projectID) + "/requirements?requirement=" +
		url.QueryEscape(hit.RequirementID) + "&version=" + strconv.Itoa(hit.Version) +
		"&start=" + strconv.Itoa(hit.Start) + "&end=" + strconv.Itoa(hit.End) +
		"#requirement-" + strings.ReplaceAll(url.QueryEscape(hit.RequirementID), "+", "%20")
	return Excerpt{
		Ref:   Ref{Kind: "requirement", ProjectID: projectID, ID: hit.RequirementID, Version: hit.Version, URL: link},
		Quote: quote, Start: hit.Start, End: hit.End,
	}, true
}

func toExcerptDTO(excerpt Excerpt) ExcerptDTO {
	return ExcerptDTO{
		RequirementID: excerpt.Ref.ID, Version: excerpt.Ref.Version,
		Start: excerpt.Start, End: excerpt.End, Text: excerpt.Quote,
	}
}
