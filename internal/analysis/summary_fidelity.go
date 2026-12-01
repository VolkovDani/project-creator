package analysis

import (
	"regexp"
	"strings"
)

// Track explicit English and Russian qualifiers through the end of their clause.
// Exact wording is conservative: a faithful paraphrase can trigger source reuse.
var summaryQualifier = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])((?:relative to|with respect to|within|except for|unless|относительно|в течение|за исключением|кроме) [^.,;:!?\n]+)`)

// Match the adjacent actor, obligation and action together so a preview cannot
// silently move the same action to another actor or weaken its modality.
var summaryObligation = regexp.MustCompile(`(?:^|[^\p{L}\p{N}_])([\p{L}-]+ (?:must|shall|обязан(?:а|ы|о)?|долж(?:ен|на|ны|но)) (?:not |never |не )?[\p{L}-]+)`)
var summaryListMarker = regexp.MustCompile(`(?m)^[\t ]*([0-9]+[.)])(?:[\t ]+|$)`)

func missingSummaryQualifier(source, preview string) bool {
	normalize := func(text string) string { return strings.ToLower(strings.Join(strings.Fields(text), " ")) }
	preview = normalize(preview)
	source = normalize(source)
	for _, condition := range []*regexp.Regexp{summaryQualifier, summaryObligation} {
		for _, match := range condition.FindAllStringSubmatch(source, -1) {
			if !strings.Contains(preview, strings.TrimSpace(match[1])) {
				return true
			}
		}
	}
	return false
}

func inventedSummaryNumbering(source, preview string) bool {
	available := map[string]int{}
	for _, match := range summaryListMarker.FindAllStringSubmatch(source, -1) {
		available[match[1]]++
	}
	for _, match := range summaryListMarker.FindAllStringSubmatch(preview, -1) {
		if available[match[1]] == 0 {
			return true
		}
		available[match[1]]--
	}
	return false
}
