package unitalias

import (
	"math"
	"sort"
)

// Status values for scored proposals.
const (
	StatusIgnore   = "ignore"
	StatusSuggest  = "suggest"
	StatusConfirm  = "confirm"
	StatusConflict = "conflict"
)

// Evidence is one weighted (rid, label) observation from a call.
type Evidence struct {
	RID    int64
	Label  string
	Weight float64
	CallID int64
}

// Proposal is an aggregated (rid, label) score ready for review / storage.
type Proposal struct {
	UnitID         int64
	Label          string
	N              int
	W              float64
	Share          float64
	NAlt           int
	Confidence     float64
	Status         string
	ExampleCallIDs []int64
}

type pairKey struct {
	rid   int64
	label string
}

type pairAgg struct {
	n        int
	w        float64
	calls    map[int64]struct{}
	examples []int64
}

// Score aggregates evidence into proposals using the unit-alias pipeline formula.
func Score(events []Evidence, exclude map[int64]struct{}) []Proposal {
	if exclude == nil {
		exclude = DefaultExcludeRIDs
	}

	byPair := map[pairKey]*pairAgg{}
	labelsByRID := map[int64]map[string]struct{}{}

	for _, e := range events {
		if e.Weight <= 0 || e.RID == 0 || e.Label == "" {
			continue
		}
		if _, skip := exclude[e.RID]; skip {
			continue
		}
		key := pairKey{rid: e.RID, label: e.Label}
		agg, ok := byPair[key]
		if !ok {
			agg = &pairAgg{calls: map[int64]struct{}{}}
			byPair[key] = agg
		}
		if _, seen := agg.calls[e.CallID]; !seen {
			agg.calls[e.CallID] = struct{}{}
			agg.n++
			agg.w += e.Weight
			if len(agg.examples) < 3 {
				agg.examples = append(agg.examples, e.CallID)
			}
		}
		if labelsByRID[e.RID] == nil {
			labelsByRID[e.RID] = map[string]struct{}{}
		}
		labelsByRID[e.RID][e.Label] = struct{}{}
	}

	// Anti-console: RIDs with many distinct labels never get import scores.
	console := map[int64]struct{}{}
	for rid, labels := range labelsByRID {
		if len(labels) >= 8 {
			console[rid] = struct{}{}
		}
	}

	nRid := map[int64]int{}
	for key, agg := range byPair {
		if _, skip := console[key.rid]; skip {
			continue
		}
		nRid[key.rid] += agg.n
	}

	type scored struct {
		p Proposal
	}
	var rows []scored
	for key, agg := range byPair {
		if _, skip := console[key.rid]; skip {
			continue
		}
		nAlt := len(labelsByRID[key.rid])
		share := 0.0
		if total := nRid[key.rid]; total > 0 {
			share = float64(agg.n) / float64(total)
		}
		support := 1 - math.Exp(-agg.w/2.0)
		conflict := 1.0 / float64(max(nAlt, 1))
		confidence := round2(support * share * conflict)

		p := Proposal{
			UnitID:         key.rid,
			Label:          key.label,
			N:              agg.n,
			W:              round2(agg.w),
			Share:          round2(share),
			NAlt:           nAlt,
			Confidence:     confidence,
			ExampleCallIDs: append([]int64(nil), agg.examples...),
		}
		p.Status = classify(p)
		rows = append(rows, scored{p: p})
	}

	// Mark conflicts: two labels for one RID both meet suggest, or a second meets confirm.
	byRID := map[int64][]int{}
	for i, r := range rows {
		byRID[r.p.UnitID] = append(byRID[r.p.UnitID], i)
	}
	for _, idxs := range byRID {
		suggestish := 0
		confirmish := 0
		for _, i := range idxs {
			switch rows[i].p.Status {
			case StatusSuggest:
				suggestish++
			case StatusConfirm:
				confirmish++
			}
		}
		if suggestish >= 2 || confirmish >= 2 || (confirmish >= 1 && suggestish >= 1) {
			for _, i := range idxs {
				if rows[i].p.Status == StatusSuggest || rows[i].p.Status == StatusConfirm {
					rows[i].p.Status = StatusConflict
				}
			}
		}
	}

	out := make([]Proposal, 0, len(rows))
	for _, r := range rows {
		if r.p.Status == StatusIgnore {
			continue
		}
		out = append(out, r.p)
	}
	sort.Slice(out, func(i, j int) bool {
		if out[i].Confidence != out[j].Confidence {
			return out[i].Confidence > out[j].Confidence
		}
		if out[i].N != out[j].N {
			return out[i].N > out[j].N
		}
		if out[i].UnitID != out[j].UnitID {
			return out[i].UnitID < out[j].UnitID
		}
		return out[i].Label < out[j].Label
	})
	return out
}

func classify(p Proposal) string {
	if p.N < 2 || p.NAlt >= 8 {
		return StatusIgnore
	}
	// confirm also requires top label for RID — Score marks multi-label
	// conflicts separately after classify.
	if p.N >= 3 && p.Confidence >= 0.75 && p.Share >= 0.70 && p.NAlt <= 3 {
		return StatusConfirm
	}
	if p.N >= 2 && p.Confidence >= 0.55 && p.Share >= 0.60 && p.NAlt <= 3 {
		return StatusSuggest
	}
	return StatusIgnore
}

func round2(v float64) float64 {
	return math.Round(v*100) / 100
}

func max(a, b int) int {
	if a > b {
		return a
	}
	return b
}
