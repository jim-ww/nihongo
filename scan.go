package main

import (
	"fmt"
	"sort"
	"strings"
)

const maxScanLength = 20

// ScanResult is a dictionary entry matching the beginning of a scanned text.
type ScanResult struct {
	Matched string   `json:"matched"`
	Length  int      `json:"length"`
	Term    string   `json:"term"`
	Reasons []string `json:"reasons,omitempty"`
	Entry   FtsDict  `json:"entry"`
}

// scan finds entries for the words the text starts with, longest match first,
// trying every prefix of up to maxScanLength characters and its deinflections.
func scan(st Store, text string, limit int) ([]ScanResult, error) {
	runes := []rune(strings.TrimSpace(text))
	if len(runes) > maxScanLength {
		runes = runes[:maxScanLength]
	}

	type candidate struct {
		length int
		d      Deinflection
	}
	byTerm := map[string][]candidate{}
	var terms []string
	for n := len(runes); n > 0; n-- {
		for _, d := range deinflect(string(runes[:n])) {
			if _, ok := byTerm[d.Term]; !ok {
				terms = append(terms, d.Term)
			}
			byTerm[d.Term] = append(byTerm[d.Term], candidate{n, d})
		}
	}

	entries, err := st.FindExact(terms)
	if err != nil {
		return nil, err
	}

	var results []ScanResult
	seen := map[int]bool{}
	for _, e := range entries {
		best := -1
		var match candidate
		for _, term := range []string{e.Expression, e.Reading} {
			for _, c := range byTerm[term] {
				if c.d.Rules != 0 && posRules(e)&c.d.Rules == 0 {
					continue
				}
				if c.length > best || c.length == best && len(c.d.Reasons) < len(match.d.Reasons) {
					best, match = c.length, c
				}
			}
		}
		if best < 0 || seen[e.RowID] {
			continue
		}
		seen[e.RowID] = true
		results = append(results, ScanResult{
			Matched: string(runes[:match.length]),
			Length:  match.length,
			Term:    match.d.Term,
			Reasons: match.d.Reasons,
			Entry:   e,
		})
	}

	sort.SliceStable(results, func(i, j int) bool {
		a, b := results[i], results[j]
		if a.Length != b.Length {
			return a.Length > b.Length
		}
		if len(a.Reasons) != len(b.Reasons) {
			return len(a.Reasons) < len(b.Reasons)
		}
		return a.Entry.Score > b.Entry.Score
	})
	if limit > 0 && len(results) > limit {
		results = results[:limit]
	}
	return results, nil
}

func formatScan(results []ScanResult) string {
	b := new(strings.Builder)
	for _, r := range results {
		fmt.Fprintf(b, "%s", r.Matched)
		if len(r.Reasons) > 0 {
			fmt.Fprintf(b, " ← %s (%s)", r.Term, strings.Join(r.Reasons, " → "))
		}
		fmt.Fprintf(b, "\n%s\n", formatEntry(r.Entry))
	}
	return b.String()
}
