package glossary

import (
	"slices"
	"strings"
	"unicode"
)

// FormMatch records an observed spelling and its confirmed base. Offsets are
// Unicode code points in the source, with an exclusive end.
type FormMatch struct {
	Start, End               int
	Text, TermID, Base, Rule string
	Review                   bool
}

type formNode struct {
	next    map[string]*formNode
	known   bool
	targets []FormMatch
}

func (n *formNode) entry(spelling string) *formNode {
	text := []rune(strings.ToLower(spelling))
	for i := 0; i < len(text); {
		w, end := formToken(text, i)
		i = end
		if n.next == nil {
			n.next = map[string]*formNode{}
		}
		if n.next[w] == nil {
			n.next[w] = &formNode{}
		}
		n = n.next[w]
	}
	return n
}

// FindForms compiles the project's confirmed vocabulary once. Known labels
// participate in longest-match selection so their parts cannot be learned as
// independent spellings. The exact matcher for confirmed terms is unchanged.
func FindForms(terms []Term) func(text string) []FormMatch {
	root := &formNode{}
	ordered := slices.Clone(terms)
	slices.SortFunc(ordered, func(a, b Term) int { return strings.Compare(a.ID, b.ID) })
	for _, term := range ordered {
		root.entry(term.Name).known = true
		for _, v := range term.Variants {
			root.entry(v.Text).known = true
		}
		for spelling, match := range termForms(term) {
			node := root.entry(spelling)
			if len(node.targets) > 0 {
				node.targets[0].Rule, node.targets[0].Review = "ambiguous", true
				match.Rule, match.Review = "ambiguous", true
			}
			node.targets = append(node.targets, match)
		}
	}
	return func(text string) []FormMatch {
		if len(root.next) == 0 {
			return nil
		}
		original := []rune(text)
		lower := []rune(strings.ToLower(text))
		var matches []FormMatch
		for i := 0; i < len(lower); {
			start := i
			node, end := root.longest(lower, start)
			i = end
			if node == nil || node.known {
				continue
			}
			for _, m := range node.targets {
				m.Start, m.End, m.Text = start, end, string(original[start:end])
				matches = append(matches, m)
			}
		}
		return matches
	}
}

// Advance by one token if no complete label matches at this position.
func (n *formNode) longest(text []rune, start int) (*formNode, int) {
	var best *formNode
	var stop int
	for start < len(text) && n.next != nil {
		key, end := formToken(text, start)
		if stop == 0 {
			stop = end
		}
		n = n.next[key]
		if n == nil {
			break
		}
		if n.known || len(n.targets) > 0 {
			best, stop = n, end
		}
		start = end
	}
	return best, stop
}

// Keep punctuation and line breaks as literal tokens. Only confirmed labels
// containing them can cross them. Horizontal spacing may vary in a phrase.
func formToken(text []rune, start int) (string, int) {
	end := start + 1
	if formSpace(text[start]) {
		for end < len(text) && formSpace(text[end]) {
			end++
		}
		return " ", end
	}
	if formWord(text[start]) {
		for end < len(text) && formWord(text[end]) {
			end++
		}
	}
	return string(text[start:end]), end
}

func formSpace(r rune) bool {
	return r == ' ' || r == '\t' || unicode.Is(unicode.Zs, r)
}

func formWord(r rune) bool {
	return word(r) || r == '-' || r == '‐' || r == '‑'
}

func termForms(term Term) map[string]FormMatch {
	bases := []Variant{{Text: term.Name}}
	for _, v := range term.Variants {
		if v.Kind == "synonym" || v.Kind == "spelling" {
			bases = append(bases, v)
		}
	}
	// Try the name first, then shorter aliases before possible derivatives.
	slices.SortFunc(bases[1:], func(a, b Variant) int {
		if len(a.Text) != len(b.Text) {
			return len(a.Text) - len(b.Text)
		}
		return strings.Compare(a.Text, b.Text)
	})
	forms := map[string]FormMatch{}
	for _, base := range bases {
		// Avoid declining a case ending a second time. An explicitly confirmed
		// role synonym can supply its own declension instead of a suffix guess.
		if prior, derived := forms[strings.ToLower(base.Text)]; derived {
			if base.Kind != "synonym" || prior.Rule != "suffix" || !strings.EqualFold(base.Text, SuffixBase(prior.Base)) {
				continue
			}
		}
		russianForms(base.Text, func(spelling, rule string) {
			if prev, found := forms[spelling]; !found || (base.Kind == "synonym" && prev.Rule == "suffix" && rule == "declension") {
				forms[spelling] = FormMatch{
					TermID: term.ID, Base: base.Text, Rule: rule,
					Review: rule == "suffix" || rule == "ambiguous",
				}
			}
		})
	}
	return forms
}
