package glossary

import (
	"strings"
	"unicode/utf8"
)

// Each row is singular nominative, genitive, dative, accusative,
// instrumental, prepositional, then the same plural cases except accusative
// (identical to nominative or genitive). Pair rows by position, never by
// freely combining endings from different cases or numbers.
type paradigm [11]string

func (p paradigm) withStem(stem string) paradigm {
	for i := range p {
		p[i] = stem + p[i]
	}
	return p
}

func russianForms(base string, add func(spelling, rule string)) {
	words := strings.Fields(base)
	if len(words) == 0 || len(words) > 2 {
		return
	}
	for i, w := range words {
		words[i] = strings.ToLower(w)
		if !russianWord(w) {
			return
		}
	}
	if len(words) == 1 {
		forms, _, review := nounForms(words[0])
		rule := "declension"
		if review {
			rule = "ambiguous"
		}
		for _, form := range forms[1:] {
			if form != "" {
				add(form, rule)
			}
		}
		// A derived role can have a different meaning. Even a single
		// possible target always needs review, including oblique cases.
		if label := SuffixBase(base); label != "" {
			derived, _, _ := nounForms(strings.ToLower(label))
			for _, form := range derived {
				add(form, "suffix")
			}
		}
		return
	}
	noun, gender, review := nounForms(words[1])
	if adj, ok := adjectiveForms(words[0], gender); ok {
		rule := "agreement"
		if review {
			rule = "ambiguous"
		}
		for i := 1; i < len(noun); i++ {
			add(adj[i]+" "+noun[i], rule)
		}
		return
	}
	// A fixed genitive dependent (акт приёмки) must be present unchanged.
	if strings.HasSuffix(words[1], "ки") || strings.HasSuffix(words[1], "ции") || strings.HasSuffix(words[1], "ния") {
		head, gender, review := nounForms(words[0])
		if gender != "" && !review {
			for _, form := range head[1:] {
				add(form+" "+words[1], "declension")
			}
		}
	}
}

func nounForms(w string) (paradigm, string, bool) {
	last, size := utf8.DecodeLastRuneInString(w)
	stem := w[:len(w)-size]
	prev, _ := utf8.DecodeLastRuneInString(stem)
	switch {
	case strings.HasSuffix(w, "анин"):
		return paradigm{"ин", "ина", "ину", "ина", "ином", "ине", "е", "", "ам", "ами", "ах"}.withStem(strings.TrimSuffix(w, "ин")), "m", false
	case strings.HasSuffix(w, "тель"):
		return paradigm{"ь", "я", "ю", "я", "ем", "е", "и", "ей", "ям", "ями", "ях"}.withStem(stem), "m", false
	case last == 'ь':
		// A soft sign alone does not establish a declension or meaning
		// (стали can also be a verb).
		return paradigm{"ь", "и", "и", "ь", "ью", "и", "и", "ей", "ям", "ями", "ях"}.withStem(stem), "f", !strings.HasSuffix(w, "ость")
	case strings.HasSuffix(w, "ия"):
		return paradigm{"я", "и", "и", "ю", "ей", "и", "и", "й", "ям", "ями", "ях"}.withStem(stem), "f", false
	case strings.HasSuffix(w, "ие"):
		return paradigm{"е", "я", "ю", "е", "ем", "и", "я", "й", "ям", "ями", "ях"}.withStem(stem), "n", false
	case last == 'а':
		p := paradigm{"а", "ы", "е", "у", "ой", "е", "ы", "", "ам", "ами", "ах"}
		if strings.ContainsRune("гкхжчшщ", prev) {
			p[1], p[6] = "и", "и"
		}
		if strings.HasSuffix(w, "ица") {
			p[4] = "ей"
		}
		p = p.withStem(stem)
		if strings.HasSuffix(w, "вка") {
			p[7] = strings.TrimSuffix(stem, "к") + "ок"
		}
		return p, "f", false
	case strings.ContainsRune("бвгдзклмнпрстфх", last):
		p := paradigm{"", "а", "у", "а", "ом", "е", "ы", "ов", "ам", "ами", "ах"}
		if strings.ContainsRune("гкх", last) {
			p[6] = "и"
		}
		return p.withStem(w), "m", false
	default:
		return paradigm{}, "", false
	}
}

func adjectiveForms(w, gender string) (paradigm, bool) {
	stem := w[:len(w)-len("ый")]
	ending := w[len(stem):]
	last, _ := utf8.DecodeLastRuneInString(stem)
	velar := strings.ContainsRune("гкх", last)
	var p paradigm
	switch {
	case gender == "m" && (ending == "ый" || ending == "ой" || ending == "ий" && velar):
		p = paradigm{ending, "ого", "ому", "ого", "ым", "ом", "ые", "ых", "ым", "ыми", "ых"}
	case gender == "f" && ending == "ая":
		if strings.ContainsRune("жчшщ", last) {
			return paradigm{"ая", "ей", "ей", "ую", "ей", "ей", "ие", "их", "им", "ими", "их"}.withStem(stem), true
		}
		p = paradigm{"ая", "ой", "ой", "ую", "ой", "ой", "ые", "ых", "ым", "ыми", "ых"}
	case gender == "n" && ending == "ое":
		p = paradigm{"ое", "ого", "ому", "ое", "ым", "ом", "ые", "ых", "ым", "ыми", "ых"}
	default:
		return paradigm{}, false
	}
	if velar {
		if gender != "f" {
			p[4] = "им"
		}
		copy(p[6:], []string{"ие", "их", "им", "ими", "их"})
	}
	return p.withStem(stem), true
}

func russianWord(w string) bool {
	lower := strings.ToLower(w)
	_, first := utf8.DecodeRuneInString(w)
	return utf8.RuneCountInString(w) >= 3 && strings.ToLower(w[first:]) == w[first:] &&
		strings.ContainsAny(lower, "аеёиоуыэюя") &&
		strings.IndexFunc(lower, func(r rune) bool { return (r < 'а' || r > 'я') && r != 'ё' }) < 0
}

// SuffixBase identifies the derived label proposed for a role, preserving
// the capitalization of its confirmed name. This link always needs review.
func SuffixBase(base string) string {
	if russianWord(base) && (strings.HasSuffix(base, "атель") || strings.HasSuffix(base, "итель") || strings.HasSuffix(base, "етель") || strings.HasSuffix(base, "ятель")) {
		return base + "ница"
	}
	return ""
}
