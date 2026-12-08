package unitalias

import (
	"encoding/json"
	"strings"
)

// CallInput is one transcribed call for evidence extraction.
type CallInput struct {
	ID          int64
	Source      *int64
	SourcesJSON *string
	Transcript  string
}

type srcRow struct {
	Src int64 `json:"src"`
}

// RIDsFromCall returns the set of radio IDs on a call (sources_json, else source).
func RIDsFromCall(source *int64, sourcesJSON *string) []int64 {
	if sourcesJSON != nil && strings.TrimSpace(*sourcesJSON) != "" {
		var rows []srcRow
		if err := json.Unmarshal([]byte(*sourcesJSON), &rows); err == nil && len(rows) > 0 {
			out := make([]int64, 0, len(rows))
			seen := map[int64]struct{}{}
			for _, r := range rows {
				if r.Src == 0 {
					continue
				}
				if _, ok := seen[r.Src]; ok {
					continue
				}
				seen[r.Src] = struct{}{}
				out = append(out, r.Src)
			}
			if len(out) > 0 {
				return out
			}
		}
	}
	if source != nil && *source != 0 {
		return []int64{*source}
	}
	return nil
}

// EvidenceFromCall emits zero or one weighted evidence event for the call.
// MVP: single-RID calls only (tier A / soft B). Multi-RID is skipped.
func EvidenceFromCall(c CallInput, exclude map[int64]struct{}) []Evidence {
	if exclude == nil {
		exclude = DefaultExcludeRIDs
	}
	rids := RIDsFromCall(c.Source, c.SourcesJSON)
	if len(rids) != 1 {
		return nil
	}
	rid := rids[0]
	if _, skip := exclude[rid]; skip {
		return nil
	}

	counts := ExtractLabelCounts(c.Transcript)
	if len(counts) == 0 {
		return nil
	}

	total := 0
	for _, n := range counts {
		total += n
	}
	if total == 0 {
		return nil
	}

	// Dominant label for soft tier.
	var topLabel string
	topN := 0
	for label, n := range counts {
		if n > topN || (n == topN && (topLabel == "" || label < topLabel)) {
			topLabel, topN = label, n
		}
	}

	var w float64
	switch {
	case len(counts) == 1:
		w = 1.0 // tier A
	case float64(topN)/float64(total) >= 0.70:
		w = 0.4 // tier B
	default:
		return nil
	}

	// Dispatch-dump heuristic: classic "Engine X and Medic Y" opener with deck mention.
	lower := strings.ToLower(c.Transcript)
	if len(counts) >= 2 && strings.Contains(lower, "deck") {
		return nil
	}

	return []Evidence{{
		RID:    rid,
		Label:  topLabel,
		Weight: w,
		CallID: c.ID,
	}}
}
