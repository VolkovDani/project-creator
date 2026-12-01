package testcaseimpact

import (
	"cmp"
	"math"
	"slices"
)

type Candidate struct {
	CaseID  string
	Linked  bool
	Vectors [][]float32
}

// RankedCandidates returns every directly linked case and a bounded set of
// semantic candidates. Scoring uses both versions of the rule so that a match
// on wording removed from the effective version still qualifies.
func RankedCandidates(cases []Candidate, previous, effective [][]float32, threshold float64, limit int) (ids []string, incomplete bool) {
	type hit struct {
		id    string
		score float64
	}
	var ranked []hit
	for _, c := range cases {
		if c.Linked {
			ids = append(ids, c.CaseID)
			continue
		}
		score := -1.0
		found := false
		for _, field := range c.Vectors {
			for _, revision := range [][][]float32{previous, effective} {
				for _, rule := range revision {
					similarity, valid := cosine(field, rule)
					if !valid {
						incomplete = true
						continue
					}
					found = true
					score = max(score, similarity)
				}
			}
		}
		if !found {
			incomplete = true
		} else if score >= threshold {
			ranked = append(ranked, hit{c.CaseID, score})
		}
	}
	slices.Sort(ids)
	slices.SortFunc(ranked, func(a, b hit) int {
		if order := cmp.Compare(b.score, a.score); order != 0 {
			return order
		}
		return cmp.Compare(a.id, b.id)
	})
	if len(ranked) > limit {
		ranked = ranked[:limit]
		incomplete = true
	}
	for _, h := range ranked {
		ids = append(ids, h.id)
	}
	return ids, incomplete
}

func cosine(a, b []float32) (float64, bool) {
	if len(a) != len(b) || len(a) == 0 {
		return 0, false
	}
	var dot, aa, bb float64
	for i, value := range a {
		x, y := float64(value), float64(b[i])
		dot += x * y
		aa += x * x
		bb += y * y
	}
	if aa == 0 || bb == 0 {
		return 0, false
	}
	value := dot / math.Sqrt(aa*bb)
	return value, !math.IsInf(value, 0) && !math.IsNaN(value)
}
