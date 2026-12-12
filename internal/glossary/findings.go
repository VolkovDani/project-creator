package glossary

import (
	"context"
	"crypto/sha256"
	"encoding/json"
	"fmt"
	"slices"
	"strings"
)

// Positions refer to the unmodified source, in Unicode code points.
type Position struct {
	SourceID                  string
	SourceVersion, Start, End int
}
type Occurrence struct {
	Position
	Text, Before, After             string
	BeforeTruncated, AfterTruncated bool
}
type Finding struct {
	ID, Kind, Status, Name, Spelling, Base, Rule, TermID string
	TermVersion, Count                                   int
	Occurrences                                          []Occurrence
	last                                                 Position
}

// A term's details include its automatic forms and past decisions. The project
// review queue contains unresolved forms and unknown abbreviations.
type FindingFilter struct {
	TermID, ID    string
	IncludeReview bool
	After         Position
	Limit         int
	// Review of an ambiguous word must match exactly the selected span.
	exact Position
	// Search and mentions need only the IDs. Never retain their excerpts.
	linked func(Finding, Position)
}

func digest(fields ...any) string {
	data, _ := json.Marshal(fields)
	return fmt.Sprintf("%x", sha256.Sum256(data))
}

func normalized(text string) string {
	return strings.ToLower(strings.Join(strings.Fields(text), " "))
}

// Key excludes source, position and number of hits. Splitting by status allows
// a single homonym to be resolved while its other occurrences stay in review.
func (f Finding) key() string {
	return digest(f.Kind, f.Status, f.TermID, normalized(f.Name), f.Spelling, f.Rule)
}

func (f Finding) decisionKey(pos Position) string {
	spelling := f.Spelling
	if f.Rule == "suffix" {
		spelling = normalized(SuffixBase(f.Base))
	}
	if f.Rule != "ambiguous" {
		pos = Position{}
	}
	return digest(f.TermID, normalized(f.Base), f.Rule, spelling, pos)
}

type collector struct {
	filter FindingFilter
	groups map[string]*Finding
}

func (c collector) add(f Finding, o Occurrence) {
	f.ID = f.key()
	if c.filter.ID != "" && f.ID != c.filter.ID {
		return
	}
	group := c.groups[f.ID]
	if group == nil {
		group = &f
		c.groups[f.ID] = group
	}
	// Inputs are ordered by source and span. Duplicate aliases for one target
	// must not double-count the same source revision and range.
	if group.last == o.Position {
		return
	}
	group.last = o.Position
	after := c.filter.After
	if o.SourceID < after.SourceID || o.SourceID == after.SourceID && o.Start <= after.Start {
		return
	}
	group.Count++
	if c.filter.Limit == 0 || len(group.Occurrences) < c.filter.Limit {
		group.Occurrences = append(group.Occurrences, o)
	}
}

func (c collector) sorted() []Finding {
	result := make([]Finding, 0, len(c.groups))
	for _, g := range c.groups {
		if g.Count > 0 {
			result = append(result, *g)
		}
	}
	slices.SortFunc(result, func(a, b Finding) int {
		if d := strings.Compare(a.Spelling, b.Spelling); d != 0 {
			return d
		}
		return strings.Compare(a.ID, b.ID)
	})
	return result
}

func knownCandidate(c Candidate, terms []Term) bool {
	for _, t := range terms {
		if c.Name == "" && strings.EqualFold(t.Name, c.Abbreviation) {
			return true
		}
		if c.Name == "" || strings.EqualFold(t.Name, c.Name) {
			for _, v := range t.Variants {
				if strings.EqualFold(v.Text, c.Abbreviation) {
					return true
				}
			}
		}
	}
	return false
}

func (c collector) abbreviations(source, id string, version int, terms []Term) {
	for _, a := range Candidates(source) {
		if knownCandidate(a, terms) {
			continue
		}
		kind := "abbreviation"
		if a.Name != "" {
			kind = "expansion"
		}
		f := Finding{Kind: kind, Status: "review", Name: a.Name, Spelling: a.Abbreviation}
		c.add(f, Occurrence{Position{id, version, a.Start, a.End}, a.Abbreviation, a.Before, a.After, a.BeforeTruncated, a.AfterTruncated})
	}
}

func SourceFindings(source, id string, version int, terms []Term) []Finding {
	c := collector{groups: map[string]*Finding{}}
	c.abbreviations(source, id, version, terms)
	return c.sorted()
}

func formFinding(m FormMatch, t Term) Finding {
	f := Finding{Kind: "form", Status: "automatic", Name: t.Name, Spelling: normalized(m.Text), TermID: t.ID, TermVersion: t.Version, Base: m.Base, Rule: m.Rule}
	if m.Review {
		f.Status = "review"
	}
	return f
}

// A more specific decision remains in force when editing another term
// removes a collision. Preserve its occurrence scope for a later reset.
func (f Finding) withDecision(pos Position, decisions map[string]string) Finding {
	if len(decisions) == 0 {
		return f
	}
	specific := f
	specific.Rule = "ambiguous"
	if status := decisions[specific.decisionKey(pos)]; status != "" {
		specific.Status = status
		return specific
	}
	if f.Rule != "ambiguous" {
		if status := decisions[f.decisionKey(pos)]; status != "" {
			f.Status = status
		}
	}
	return f
}

func (c collector) forms(source, id string, version int, matches []FormMatch, terms map[string]Term, decisions map[string]string) {
	if len(matches) == 0 {
		return
	}
	// Only an explicit decision can resolve a collision between concepts.
	chosen := map[Position]string{}
	for _, m := range matches {
		if m.Rule != "ambiguous" {
			continue
		}
		pos := Position{id, version, m.Start, m.End}
		f := formFinding(m, terms[m.TermID])
		if decisions[f.decisionKey(pos)] == "accepted" {
			chosen[pos] = m.TermID
		}
	}
	var chars []rune
	for _, m := range matches {
		term, ok := terms[m.TermID]
		if !ok || c.filter.TermID != "" && c.filter.TermID != term.ID {
			continue
		}
		pos := Position{id, version, m.Start, m.End}
		if c.filter.exact.SourceID != "" && c.filter.exact != pos {
			continue
		}
		if target := chosen[pos]; target != "" && target != term.ID {
			continue
		}
		f := formFinding(m, term).withDecision(pos, decisions)
		// A role decision covers its entire family. Present that evidence
		// together before review, then list each observed form on the term.
		if f.Rule == "suffix" && f.Status == "review" {
			f.Spelling = normalized(SuffixBase(f.Base))
		}
		if c.filter.linked != nil {
			if f.Status == "accepted" || f.Status == "automatic" {
				c.filter.linked(f, pos)
			}
			continue
		}
		if c.filter.ID == "" && !c.filter.IncludeReview && (c.filter.TermID == "") != (f.Status == "review") {
			continue
		}
		if chars == nil {
			chars = []rune(source)
		}
		if m.Start < 0 || m.End > len(chars) || m.End <= m.Start || string(chars[m.Start:m.End]) != m.Text {
			continue
		}
		left, right := max(0, m.Start-60), min(len(chars), m.End+60)
		c.add(f, Occurrence{pos, m.Text, string(chars[left:m.Start]), string(chars[m.End:right]), left > 0, right < len(chars)})
	}
}

// Findings is called in a consistent read snapshot or under the project write
// lock. Keep counts across all sources, but only the requested excerpt prefix.
func Findings(ctx context.Context, db Reader, w, p string, filter FindingFilter) ([]Finding, error) {
	terms, err := List(ctx, db, w, p)
	if err != nil {
		return nil, err
	}
	byID := map[string]Term{}
	for _, t := range terms {
		byID[t.ID] = t
	}
	if filter.TermID != "" && byID[filter.TermID].ID == "" {
		return nil, nil
	}
	decisions, err := readDecisions(ctx, db, w, p)
	if err != nil {
		return nil, err
	}
	rows, err := db.QueryContext(ctx, `SELECT r.id,r.version,CASE WHEN $4 OR s.matches IS NULL THEN r.text ELSE '' END,s.matches
 FROM active_requirements r LEFT JOIN glossary_form_sources s
 ON s.workspace=r.workspace AND s.project_id=r.project_id AND s.source_id=r.id AND s.source_version=r.version
 WHERE r.workspace=$1 AND r.project_id=$2 AND r.id COLLATE "C" >= $3
 AND ($5 OR s.matches IS NULL OR s.matches <> '[]'::jsonb)
 AND ($6='' OR r.id=$6)
 ORDER BY r.id COLLATE "C"`, w, p, filter.After.SourceID, filter.linked == nil, filter.TermID == "" && filter.linked == nil, filter.exact.SourceID)
	if err != nil {
		return nil, err
	}
	defer rows.Close()
	c := collector{filter: filter, groups: map[string]*Finding{}}
	var find func(string) []FormMatch
	for rows.Next() {
		var id, source string
		var version int
		var raw []byte
		if err := rows.Scan(&id, &version, &source, &raw); err != nil {
			return nil, err
		}
		if filter.TermID == "" && filter.linked == nil {
			c.abbreviations(source, id, version, terms)
		}
		if len(terms) == 0 {
			continue
		}
		var matches []FormMatch
		if raw == nil {
			// Existing projects predating the index work immediately, even for
			// readers. A later source or vocabulary edit materializes these hits.
			if find == nil {
				find = FindForms(terms)
			}
			matches = find(source)
		} else if err := json.Unmarshal(raw, &matches); err != nil {
			return nil, err
		}
		c.forms(source, id, version, matches, byID, decisions)
	}
	return c.sorted(), rows.Err()
}

// LinkedSources includes automatic and explicitly accepted forms only.
// Resolution stays local to glossary browsing, outside the inference matcher.
func LinkedSources(ctx context.Context, db Reader, w, p, termID string) (map[string]bool, error) {
	ids := map[string]bool{}
	_, err := Findings(ctx, db, w, p, FindingFilter{TermID: termID, linked: func(_ Finding, pos Position) { ids[pos.SourceID] = true }})
	return ids, err
}

func linkedTermIDs(ctx context.Context, db Reader, w, p, search string) ([]string, error) {
	search = normalized(search)
	if search == "" {
		return nil, nil
	}
	seen := map[string]bool{}
	var ids []string
	_, err := Findings(ctx, db, w, p, FindingFilter{linked: func(f Finding, _ Position) {
		if !seen[f.TermID] && strings.Contains(f.Spelling, search) {
			seen[f.TermID] = true
			ids = append(ids, f.TermID)
		}
	}})
	return ids, err
}
