package unitalias

import (
	"testing"
)

func TestEvidenceFromCall_TierA(t *testing.T) {
	src := int64(3228192)
	sj := `[{"src":3228192,"time":1,"pos":0,"len":0}]`
	got := EvidenceFromCall(CallInput{
		ID:          10,
		Source:      &src,
		SourcesJSON: &sj,
		Transcript:  "Engine 213 on scene.",
	}, nil)
	if len(got) != 1 || got[0].Label != "Engine 213" || got[0].Weight != 1 {
		t.Fatalf("got %+v", got)
	}
}

func TestEvidenceFromCall_MultiRIDSkipped(t *testing.T) {
	sj := `[{"src":1},{"src":2}]`
	got := EvidenceFromCall(CallInput{ID: 1, SourcesJSON: &sj, Transcript: "Engine 1"}, nil)
	if len(got) != 0 {
		t.Fatalf("expected skip, got %+v", got)
	}
}
