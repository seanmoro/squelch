package calls_test

import (
	"context"
	"database/sql"
	"encoding/json"
	"net/http"
	"net/http/httptest"
	"testing"
	"time"

	"github.com/revtex/squelch/internal/db"
)

func TestGetCalls_UnitIDsFilter(t *testing.T) {
	engine, q := engineV1(t)
	ctx := context.Background()
	_ = q.UpsertSetting(ctx, db.UpsertSettingParams{Key: "publicAccess", Value: "true"})

	sysID, err := q.CreateSystem(ctx, db.CreateSystemParams{SystemID: 2, Label: "TOPAZ"})
	if err != nil {
		t.Fatalf("CreateSystem: %v", err)
	}
	now := time.Now().Unix()
	makeCall := func(source int64, sources string) {
		t.Helper()
		p := db.CreateCallParams{
			AudioPath: "a.wav", AudioName: "a.wav", AudioType: "audio/wav",
			DateTime: now, SystemID: sysID,
			Source: sql.NullInt64{Int64: source, Valid: source != 0},
		}
		if sources != "" {
			p.SourcesJson = sql.NullString{String: sources, Valid: true}
		}
		if _, err := q.CreateCall(ctx, p); err != nil {
			t.Fatalf("CreateCall: %v", err)
		}
	}
	makeCall(3228192, `[{"src":3228192}]`)
	makeCall(3903673, `[{"src":3903673}]`)
	makeCall(0, `[{"src":111},{"src":3228192}]`) // multi-RID including target

	req := httptest.NewRequest(http.MethodGet, "/api/v1/calls?unit_ids=3228192&limit=50", nil)
	w := httptest.NewRecorder()
	engine.ServeHTTP(w, req)
	if w.Code != http.StatusOK {
		t.Fatalf("status=%d body=%s", w.Code, w.Body.String())
	}
	var env struct {
		Calls []map[string]any `json:"calls"`
		Total int64            `json:"total"`
	}
	if err := json.Unmarshal(w.Body.Bytes(), &env); err != nil {
		t.Fatalf("decode: %v", err)
	}
	if env.Total != 2 {
		t.Fatalf("total=%d want 2 (source + sources_json match); body=%s", env.Total, w.Body.String())
	}
	if len(env.Calls) != 2 {
		t.Fatalf("len(calls)=%d want 2", len(env.Calls))
	}
}
