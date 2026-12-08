package unitalias

import (
	"reflect"
	"testing"
)

func TestExtractLabels(t *testing.T) {
	got := ExtractLabels("Engine 213, American 213. Ladder 2.1 on scene. BC 5.")
	want := []string{"Engine 213", "Ladder 21", "Battalion 5"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}

	got = ExtractLabels("Haz Mat 1 and UTV 12. Unit 303 ignored.")
	want = []string{"Haz Mat 1", "UTV 12"}
	if !reflect.DeepEqual(got, want) {
		t.Fatalf("got %v want %v", got, want)
	}
}

func TestNormalizeNumberSplits(t *testing.T) {
	if got := normalizeNumber("2 1"); got != "21" {
		t.Fatalf("got %q", got)
	}
	if got := normalizeNumber("2205"); got != "2205" {
		t.Fatalf("got %q", got)
	}
}
