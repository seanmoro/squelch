// Package unitalias scores RID → apparatus label proposals from call transcripts.
package unitalias

import (
	"regexp"
	"strconv"
	"strings"
)

// DefaultExcludeRIDs are known console / bot radios that must never get aliases.
var DefaultExcludeRIDs = map[int64]struct{}{
	30027: {}, // Robo-dispatch on Trunker TOPAZ
}

var apparatusRe = regexp.MustCompile(`(?i)\b(Engine|Ladder|Medic|Battalion|Brush|Tender|Rescue|Quint|Squad|Car|BC|UTV|Haz[\s-]?Mat)\s*(\d+(?:\.\d+)?|\d+\s+\d+)\b`)

// ExtractLabels returns normalized apparatus labels found in transcript text.
func ExtractLabels(text string) []string {
	if strings.TrimSpace(text) == "" {
		return nil
	}
	matches := apparatusRe.FindAllStringSubmatch(text, -1)
	if len(matches) == 0 {
		return nil
	}
	out := make([]string, 0, len(matches))
	seen := map[string]struct{}{}
	for _, m := range matches {
		label := normalizeLabel(m[1], m[2])
		if label == "" {
			continue
		}
		if _, ok := seen[label]; ok {
			continue
		}
		seen[label] = struct{}{}
		out = append(out, label)
	}
	return out
}

// ExtractLabelCounts returns how often each normalized label appears (for soft tier).
func ExtractLabelCounts(text string) map[string]int {
	counts := map[string]int{}
	if strings.TrimSpace(text) == "" {
		return counts
	}
	for _, m := range apparatusRe.FindAllStringSubmatch(text, -1) {
		label := normalizeLabel(m[1], m[2])
		if label == "" {
			continue
		}
		counts[label]++
	}
	return counts
}

func normalizeLabel(rawType, rawNum string) string {
	typ := normalizeType(rawType)
	num := normalizeNumber(rawNum)
	if typ == "" || num == "" {
		return ""
	}
	return typ + " " + num
}

func normalizeType(raw string) string {
	s := strings.TrimSpace(raw)
	lower := strings.ToLower(strings.ReplaceAll(strings.ReplaceAll(s, "-", ""), " ", ""))
	switch lower {
	case "bc":
		return "Battalion"
	case "hazmat":
		return "Haz Mat"
	case "utv":
		return "UTV"
	case "engine", "ladder", "medic", "battalion", "brush", "tender", "rescue", "quint", "squad", "car":
		return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
	default:
		// Already matched by regex; title-case fallback.
		if s == "" {
			return ""
		}
		return strings.ToUpper(s[:1]) + strings.ToLower(s[1:])
	}
}

func normalizeNumber(raw string) string {
	s := strings.TrimSpace(raw)
	s = strings.ReplaceAll(s, " ", "")
	s = strings.ReplaceAll(s, ".", "")
	if s == "" {
		return ""
	}
	if _, err := strconv.ParseInt(s, 10, 64); err != nil {
		return ""
	}
	return s
}
