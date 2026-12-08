package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"testing"
	"time"

	"github.com/revtex/squelch/internal/db"
	"github.com/revtex/squelch/internal/unitalias"
)

func TestUnitAliasRescanAcceptIgnore(t *testing.T) {
	ops, q := newTestOperations(t, "")
	ctx := context.Background()
	sysID := createSystem(t, ops, 2, "TOPAZ")

	tgID, err := q.CreateTalkgroup(ctx, db.CreateTalkgroupParams{
		SystemID:    sysID,
		TalkgroupID: 41301,
		Label:       sql.NullString{String: "MG FD", Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateTalkgroup: %v", err)
	}

	now := time.Now().Unix()
	for i := 0; i < 3; i++ {
		seedCallWithTranscript(t, q, sysID, tgID, 3228192, now-int64(i*60), "Engine 213 on scene.")
	}

	res, err := ops.UnitAliasProposalsRescan(ctx, mustJSON(map[string]any{
		"systemId":     sysID,
		"lookbackDays": 7,
		"limit":        100,
	}), 1)
	if err != nil {
		t.Fatalf("rescan: %v", err)
	}
	m := res.(map[string]any)
	if m["proposals"].(int) < 1 {
		t.Fatalf("expected proposals, got %#v", m)
	}

	list, err := ops.UnitAliasProposalsList(ctx, mustJSON(map[string]any{"systemId": sysID}), 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	rows := list.([]map[string]any)
	if len(rows) != 1 {
		t.Fatalf("want 1 proposal, got %d (%v)", len(rows), rows)
	}
	if rows[0]["status"] != unitalias.StatusConfirm {
		t.Fatalf("status = %v", rows[0]["status"])
	}
	id := rows[0]["id"].(int64)

	accepted, err := ops.UnitAliasProposalsAccept(ctx, mustJSON(map[string]any{"id": id}), 1)
	if err != nil {
		t.Fatalf("accept: %v", err)
	}
	acc := accepted.(map[string]any)
	prop := acc["proposal"].(map[string]any)
	if prop["status"] != unitAliasStatusAccepted {
		t.Fatalf("accepted status = %v", prop["status"])
	}
	u, err := q.GetUnitBySystemAndUnitID(ctx, db.GetUnitBySystemAndUnitIDParams{SystemID: sysID, UnitID: 3228192})
	if err != nil || u.Label.String != "Engine 213" {
		t.Fatalf("unit label = %+v err=%v", u, err)
	}

	for i := 0; i < 2; i++ {
		seedCallWithTranscript(t, q, sysID, tgID, 3903673, now-int64(i*60)-10, "Ladder 259 responding.")
	}
	res2, err := ops.UnitAliasProposalsRescan(ctx, mustJSON(map[string]any{"systemId": sysID, "lookbackDays": 7, "limit": 100}), 1)
	if err != nil {
		t.Fatalf("rescan2: %v", err)
	}
	m2 := res2.(map[string]any)
	if m2["skippedLabeled"].(int) < 1 {
		t.Fatalf("expected skippedLabeled after accept, got %#v", m2)
	}
	list, err = ops.UnitAliasProposalsList(ctx, mustJSON(map[string]any{"systemId": sysID}), 1)
	if err != nil {
		t.Fatalf("list2: %v", err)
	}
	var suggestID int64
	for _, r := range list.([]map[string]any) {
		if r["unitId"].(int64) == 3228192 {
			t.Fatalf("already-labeled RID should not stay in open inbox: %v", r)
		}
		if r["unitId"].(int64) == 3903673 {
			suggestID = r["id"].(int64)
		}
	}
	if suggestID == 0 {
		t.Fatalf("missing suggest proposal for unlabeled RID: %v", list)
	}
	if _, err := ops.UnitAliasProposalsIgnore(ctx, mustJSON(map[string]any{"id": suggestID}), 1); err != nil {
		t.Fatalf("ignore: %v", err)
	}
	list, err = ops.UnitAliasProposalsList(ctx, mustJSON(map[string]any{"systemId": sysID}), 1)
	if err != nil {
		t.Fatalf("list3: %v", err)
	}
	for _, r := range list.([]map[string]any) {
		if r["id"].(int64) == suggestID {
			t.Fatalf("ignored proposal still listed by default")
		}
	}
}

func TestUnitAliasRescan_SingleRIDBudgetNotBurnedByMultiRID(t *testing.T) {
	ops, q := newTestOperations(t, "")
	ctx := context.Background()
	sysID := createSystem(t, ops, 2, "TOPAZ")
	tgID, err := q.CreateTalkgroup(ctx, db.CreateTalkgroupParams{
		SystemID: sysID, TalkgroupID: 41301, Label: sql.NullString{String: "MG FD", Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateTalkgroup: %v", err)
	}
	now := time.Now().Unix()
	// Flood newest slots with multi-RID calls that the scorer would skip.
	for i := 0; i < 20; i++ {
		seedMultiRIDCall(t, q, sysID, tgID, now-int64(i), "Engine 999 and Medic 998.")
	}
	// Older single-RID evidence that must still be scanned under a small LIMIT.
	for i := 0; i < 3; i++ {
		seedCallWithTranscript(t, q, sysID, tgID, 3501100, now-1000-int64(i*60), "Engine 215 on scene.")
	}
	res, err := ops.UnitAliasProposalsRescan(ctx, mustJSON(map[string]any{
		"systemId": sysID, "lookbackDays": 7, "limit": 5,
	}), 1)
	if err != nil {
		t.Fatalf("rescan: %v", err)
	}
	m := res.(map[string]any)
	if m["inbox"].(int) < 1 {
		t.Fatalf("single-RID evidence should still reach inbox under tight limit: %#v", m)
	}
	list, err := ops.UnitAliasProposalsList(ctx, mustJSON(map[string]any{"systemId": sysID}), 1)
	if err != nil {
		t.Fatalf("list: %v", err)
	}
	found := false
	for _, r := range list.([]map[string]any) {
		if r["unitId"].(int64) == 3501100 && r["label"] == "Engine 215" {
			found = true
		}
	}
	if !found {
		t.Fatalf("want Engine 215 proposal, got %v", list)
	}
}

func seedMultiRIDCall(t *testing.T, q *db.Queries, sysID, tgID, at int64, transcript string) {
	t.Helper()
	ctx := context.Background()
	sources, _ := json.Marshal([]map[string]any{{"src": 111}, {"src": 222}})
	sj := string(sources)
	callID, err := q.CreateCall(ctx, db.CreateCallParams{
		AudioPath: "a.wav", AudioName: "a.wav", AudioType: "audio/wav",
		DateTime: at, Source: sql.NullInt64{Int64: 111, Valid: true},
		SourcesJson: sql.NullString{String: sj, Valid: true},
		SystemID:    sysID, TalkgroupID: sql.NullInt64{Int64: tgID, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateCall: %v", err)
	}
	if _, err := q.CreateTranscription(ctx, db.CreateTranscriptionParams{
		CallID: callID, Text: transcript, CreatedAt: at,
	}); err != nil {
		t.Fatalf("CreateTranscription: %v", err)
	}
}

func seedCallWithTranscript(t *testing.T, q *db.Queries, sysID, tgID, source, at int64, transcript string) {
	t.Helper()
	ctx := context.Background()
	sources, _ := json.Marshal([]map[string]any{{"src": source}})
	sj := string(sources)
	callID, err := q.CreateCall(ctx, db.CreateCallParams{
		AudioPath:   "a.wav",
		AudioName:   "a.wav",
		AudioType:   "audio/wav",
		DateTime:    at,
		Source:      sql.NullInt64{Int64: source, Valid: true},
		SourcesJson: sql.NullString{String: sj, Valid: true},
		SystemID:    sysID,
		TalkgroupID: sql.NullInt64{Int64: tgID, Valid: true},
	})
	if err != nil {
		t.Fatalf("CreateCall: %v", err)
	}
	if _, err := q.CreateTranscription(ctx, db.CreateTranscriptionParams{
		CallID:    callID,
		Text:      transcript,
		CreatedAt: at,
	}); err != nil {
		t.Fatalf("CreateTranscription: %v", err)
	}
}

func mustJSON(v any) json.RawMessage {
	b, err := json.Marshal(v)
	if err != nil {
		panic(err)
	}
	return b
}
