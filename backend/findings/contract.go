package findings

import (
	"fmt"
	"slices"
	"strings"
)

// Contract is what one review level shows and what it double-checks (AI-022, REVIEW-042).
//
// The single source for both halves of a level: the directive the model reads is filled from it
// and the bar applied to the model's answer is read from it. They used to be two copies — numbers
// written into a prompt file and the same numbers written into a switch — and nothing but a
// reader's attention kept them equal.
type Contract struct {
	// Bars is the least confidence a finding of each severity needs to be shown. A severity with
	// no bar is not reported at this level at all.
	Bars map[string]int
	// Verified are the severities whose findings get a second, adversarial look before they are
	// shown (REVIEW-042). Empty means the level verifies nothing.
	Verified []string
}

var contracts = map[Level]Contract{
	LevelBasico: {
		Bars: map[string]int{"Blocker": 50, "Crítico": 75},
	},
	LevelCompleto: {
		Bars:     map[string]int{"Blocker": 50, "Crítico": 60, "Mayor": 60, "Menor": 60},
		Verified: []string{"Blocker", "Crítico"},
	},
	LevelUltra: {
		Bars:     map[string]int{"Blocker": 50, "Crítico": 50, "Mayor": 50, "Menor": 50, "Info": 50},
		Verified: []string{"Blocker", "Crítico", "Mayor"},
	},
}

// Contract is the level's contract. LevelAll has none: an analysis of local changes has no depth
// selector, so it shows everything and verifies nothing.
func (l Level) Contract() (Contract, bool) {
	contract, ok := contracts[l]
	return contract, ok
}

// keeps reports whether a finding clears the level's bar (AI-022).
func (l Level) keeps(f Finding) bool {
	contract, bounded := l.Contract()
	if !bounded {
		return true
	}
	bar, reported := contract.Bars[f.Severity]
	return reported && f.Confidence >= bar
}

// Reported is the bar in the words a directive uses: the severities grouped by the confidence each
// needs, worst first — "`Blocker` with confidence ≥ 50; `Crítico` and `Mayor` with confidence ≥ 60".
func (c Contract) Reported() string {
	groups := make([]string, 0, 2)
	for i := 0; i < len(Severities); {
		bar, reported := c.Bars[Severities[i]]
		if !reported {
			i++
			continue
		}
		// Consecutive severities sharing a bar read as one clause.
		same := []string{Severities[i]}
		j := i + 1
		for ; j < len(Severities); j++ {
			if next, ok := c.Bars[Severities[j]]; !ok || next != bar {
				break
			}
			same = append(same, Severities[j])
		}
		groups = append(groups, fmt.Sprintf("%s with confidence ≥ %d", quotedList(same), bar))
		i = j
	}
	return strings.Join(groups, "; ")
}

// Ignored names the severities this level does not report, or "" when it reports all five.
func (c Contract) Ignored() string {
	ignored := make([]string, 0, len(Severities))
	for _, severity := range Severities {
		if _, reported := c.Bars[severity]; !reported {
			ignored = append(ignored, severity)
		}
	}
	return quotedList(ignored)
}

// verifies reports whether a finding of this severity gets the second look.
func (c Contract) verifies(severity string) bool {
	return slices.Contains(c.Verified, severity)
}

// quotedList writes "`a`", "`a` and `b`" or "`a`, `b` and `c`".
func quotedList(items []string) string {
	quoted := make([]string, 0, len(items))
	for _, item := range items {
		quoted = append(quoted, "`"+item+"`")
	}
	switch len(quoted) {
	case 0:
		return ""
	case 1:
		return quoted[0]
	default:
		return strings.Join(quoted[:len(quoted)-1], ", ") + " and " + quoted[len(quoted)-1]
	}
}
