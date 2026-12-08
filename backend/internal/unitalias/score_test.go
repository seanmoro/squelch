package unitalias

import "testing"

func TestScore_SuggestConfirmIgnore(t *testing.T) {
	// Tier-A only: W=n, share=1, n_alt=1 → confidence = 1-exp(-n/2)
	events := []Evidence{}
	add := func(rid int64, label string, n int, startCall int64) {
		for i := 0; i < n; i++ {
			events = append(events, Evidence{RID: rid, Label: label, Weight: 1, CallID: startCall + int64(i)})
		}
	}
	add(1, "Engine 213", 1, 100) // ignore
	add(2, "Engine 201", 2, 200) // suggest ~0.63
	add(3, "Ladder 259", 3, 300) // confirm ~0.78

	got := Score(events, map[int64]struct{}{})
	byRID := map[int64]Proposal{}
	for _, p := range got {
		byRID[p.UnitID] = p
	}
	if _, ok := byRID[1]; ok {
		t.Fatalf("n=1 should be dropped as ignore, got %+v", byRID[1])
	}
	if byRID[2].Status != StatusSuggest || byRID[2].Confidence < 0.60 {
		t.Fatalf("n=2 suggest: %+v", byRID[2])
	}
	if byRID[3].Status != StatusConfirm || byRID[3].Confidence < 0.75 {
		t.Fatalf("n=3 confirm: %+v", byRID[3])
	}
}

func TestScore_ExcludeAndConsole(t *testing.T) {
	events := []Evidence{
		{RID: 30027, Label: "Engine 1", Weight: 1, CallID: 1},
		{RID: 30027, Label: "Engine 1", Weight: 1, CallID: 2},
		{RID: 30027, Label: "Engine 1", Weight: 1, CallID: 3},
	}
	if got := Score(events, DefaultExcludeRIDs); len(got) != 0 {
		t.Fatalf("excluded RID should yield no proposals: %v", got)
	}
}

func TestScore_ConflictFactor(t *testing.T) {
	events := []Evidence{}
	for i := 0; i < 5; i++ {
		events = append(events, Evidence{RID: 10, Label: "Engine 220", Weight: 1, CallID: int64(i + 1)})
	}
	events = append(events, Evidence{RID: 10, Label: "Medic 220", Weight: 1, CallID: 99})
	got := Score(events, map[int64]struct{}{})
	if len(got) != 0 {
		t.Fatalf("competing label should drop below suggest (ignore path), got %+v", got)
	}
}
