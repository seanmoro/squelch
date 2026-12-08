package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"strings"
	"time"

	"github.com/revtex/squelch/internal/db"
	"github.com/revtex/squelch/internal/unitalias"
)

const (
	unitAliasStatusIgnored  = "ignored"
	unitAliasStatusAccepted = "accepted"

	// Wider defaults: Trunker-scale archives burn a short window on recent
	// multi-RID traffic; single-RID filtering (SQL) + 90d/20k keeps room for
	// more RIDs to reach suggest (n≥2) after earlier ones are accepted.
	defaultAliasLookbackDays = 90
	defaultAliasScanLimit    = 20000
	maxAliasLookbackDays     = 365
	maxAliasScanLimit        = 50000
)

// UnitAliasProposalsList returns scored proposals for a system.
func (o *Operations) UnitAliasProposalsList(ctx context.Context, params json.RawMessage, _ int64) (any, error) {
	var req struct {
		SystemID int64    `json:"systemId"`
		Statuses []string `json:"statuses"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, UserError("invalid request body")
	}
	if req.SystemID <= 0 {
		return nil, UserError("systemId is required")
	}
	if _, err := o.Queries.GetSystem(ctx, req.SystemID); err != nil {
		return nil, UserError("system not found")
	}

	rows, err := o.Queries.ListUnitAliasProposalsBySystem(ctx, req.SystemID)
	if err != nil {
		return nil, fmt.Errorf("list unit alias proposals: %w", err)
	}

	allow := map[string]struct{}{}
	if len(req.Statuses) == 0 {
		for _, s := range []string{unitalias.StatusConfirm, unitalias.StatusSuggest, unitalias.StatusConflict} {
			allow[s] = struct{}{}
		}
	} else {
		for _, s := range req.Statuses {
			allow[s] = struct{}{}
		}
	}

	out := make([]map[string]any, 0, len(rows))
	for _, r := range rows {
		if _, ok := allow[r.Status]; !ok {
			continue
		}
		out = append(out, mapUnitAliasProposal(r))
	}
	return out, nil
}

// UnitAliasProposalsIgnore marks a proposal ignored so rescans keep it out of the inbox.
func (o *Operations) UnitAliasProposalsIgnore(ctx context.Context, params json.RawMessage, callerID int64) (any, error) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, UserError("invalid request body")
	}
	if req.ID <= 0 {
		return nil, UserError("id is required")
	}
	row, err := o.Queries.GetUnitAliasProposal(ctx, req.ID)
	if err != nil {
		return nil, UserError("proposal not found")
	}
	if row.Status == unitAliasStatusAccepted {
		return nil, UserError("accepted proposals cannot be ignored")
	}
	now := time.Now().Unix()
	if err := o.Queries.UpdateUnitAliasProposalStatus(ctx, db.UpdateUnitAliasProposalStatusParams{
		ID:        req.ID,
		Status:    unitAliasStatusIgnored,
		DecidedAt: sql.NullInt64{Int64: now, Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("ignore proposal: %w", err)
	}
	o.audit(ctx, fmt.Sprintf("admin: unit alias proposal %d (%d → %q) ignored by %s",
		row.ID, row.UnitID, row.Label, o.callerName(ctx, callerID)))
	o.broadcastAdminEvent("unitAlias.updated", nil)
	updated, err := o.Queries.GetUnitAliasProposal(ctx, req.ID)
	if err != nil {
		return nil, fmt.Errorf("fetch ignored proposal: %w", err)
	}
	return mapUnitAliasProposal(updated), nil
}

// UnitAliasProposalsAccept applies the proposed label with units.import fill semantics.
func (o *Operations) UnitAliasProposalsAccept(ctx context.Context, params json.RawMessage, callerID int64) (any, error) {
	var req struct {
		ID int64 `json:"id"`
	}
	if err := json.Unmarshal(params, &req); err != nil {
		return nil, UserError("invalid request body")
	}
	if req.ID <= 0 {
		return nil, UserError("id is required")
	}
	row, err := o.Queries.GetUnitAliasProposal(ctx, req.ID)
	if err != nil {
		return nil, UserError("proposal not found")
	}
	if row.Status == unitAliasStatusIgnored {
		return nil, UserError("ignored proposals cannot be accepted; clear ignore first")
	}
	if row.Status == unitalias.StatusConflict {
		return nil, UserError("conflict proposals cannot be accepted until resolved")
	}

	label := row.Label
	importParams, _ := json.Marshal(map[string]any{
		"systemId": row.SystemID,
		"mode":     "fill",
		"rows": []UnitImportRow{{
			UnitID: row.UnitID,
			Label:  &label,
		}},
	})
	result, err := o.UnitsImport(ctx, importParams, callerID)
	if err != nil {
		return nil, err
	}

	now := time.Now().Unix()
	if err := o.Queries.UpdateUnitAliasProposalStatus(ctx, db.UpdateUnitAliasProposalStatusParams{
		ID:        req.ID,
		Status:    unitAliasStatusAccepted,
		DecidedAt: sql.NullInt64{Int64: now, Valid: true},
	}); err != nil {
		return nil, fmt.Errorf("mark proposal accepted: %w", err)
	}
	o.audit(ctx, fmt.Sprintf("admin: unit alias proposal %d (%d → %q) accepted by %s",
		row.ID, row.UnitID, row.Label, o.callerName(ctx, callerID)))
	o.broadcastAdminEvent("unitAlias.updated", nil)

	updated, err := o.Queries.GetUnitAliasProposal(ctx, req.ID)
	if err != nil {
		return nil, fmt.Errorf("fetch accepted proposal: %w", err)
	}
	return map[string]any{
		"proposal": mapUnitAliasProposal(updated),
		"import":   result,
	}, nil
}

// UnitAliasProposalsRescan runs the alias pipeline for a system and upserts proposals.
func (o *Operations) UnitAliasProposalsRescan(ctx context.Context, params json.RawMessage, callerID int64) (any, error) {
	var req struct {
		SystemID     int64 `json:"systemId"`
		LookbackDays int64 `json:"lookbackDays"`
		Limit        int64 `json:"limit"`
	}
	if params != nil {
		_ = json.Unmarshal(params, &req)
	}
	if req.SystemID <= 0 {
		return nil, UserError("systemId is required")
	}
	system, err := o.Queries.GetSystem(ctx, req.SystemID)
	if err != nil {
		return nil, UserError("system not found")
	}
	if req.LookbackDays <= 0 {
		req.LookbackDays = defaultAliasLookbackDays
	}
	if req.LookbackDays > maxAliasLookbackDays {
		req.LookbackDays = maxAliasLookbackDays
	}
	if req.Limit <= 0 {
		req.Limit = defaultAliasScanLimit
	}
	if req.Limit > maxAliasScanLimit {
		req.Limit = maxAliasScanLimit
	}

	now := time.Now().Unix()
	dateFrom := now - req.LookbackDays*86400
	calls, err := o.Queries.ListTranscribedCallsForAliasScan(ctx, db.ListTranscribedCallsForAliasScanParams{
		SystemID: req.SystemID,
		DateTime: dateFrom,
		Limit:    req.Limit,
	})
	if err != nil {
		return nil, fmt.Errorf("scan transcribed calls: %w", err)
	}

	// RIDs that already have a unit label (accepted or manual) stay out of the
	// open inbox — fill-only; rescan should surface unlabeled radios instead.
	labeledRIDs := map[int64]struct{}{}
	if units, err := o.Queries.ListUnitsBySystem(ctx, req.SystemID); err == nil {
		for _, u := range units {
			if u.Label.Valid && strings.TrimSpace(u.Label.String) != "" {
				labeledRIDs[u.UnitID] = struct{}{}
			}
		}
	}

	var events []unitalias.Evidence
	for _, c := range calls {
		var source *int64
		if c.Source.Valid {
			v := c.Source.Int64
			source = &v
		}
		var sourcesJSON *string
		if c.SourcesJson.Valid {
			s := c.SourcesJson.String
			sourcesJSON = &s
		}
		events = append(events, unitalias.EvidenceFromCall(unitalias.CallInput{
			ID:          c.ID,
			Source:      source,
			SourcesJSON: sourcesJSON,
			Transcript:  c.Transcript,
		}, unitalias.DefaultExcludeRIDs)...)
	}

	proposals := unitalias.Score(events, unitalias.DefaultExcludeRIDs)
	written := 0
	skippedLabeled := 0
	for _, p := range proposals {
		if _, labeled := labeledRIDs[p.UnitID]; labeled {
			skippedLabeled++
			continue
		}
		examples, _ := json.Marshal(p.ExampleCallIDs)
		if err := o.Queries.UpsertUnitAliasProposal(ctx, db.UpsertUnitAliasProposalParams{
			SystemID:           req.SystemID,
			UnitID:             p.UnitID,
			Label:              p.Label,
			N:                  int64(p.N),
			W:                  p.W,
			Share:              p.Share,
			NAlt:               int64(p.NAlt),
			Confidence:         p.Confidence,
			Status:             p.Status,
			ExampleCallIdsJson: string(examples),
			GeneratedAt:        now,
		}); err != nil {
			return nil, fmt.Errorf("upsert proposal %d/%q: %w", p.UnitID, p.Label, err)
		}
		written++
	}

	if err := o.Queries.DeleteStaleOpenUnitAliasProposals(ctx, db.DeleteStaleOpenUnitAliasProposalsParams{
		SystemID:    req.SystemID,
		GeneratedAt: now,
	}); err != nil {
		return nil, fmt.Errorf("prune stale proposals: %w", err)
	}

	inbox := 0
	if rows, err := o.Queries.ListUnitAliasProposalsBySystem(ctx, req.SystemID); err == nil {
		for _, r := range rows {
			switch r.Status {
			case unitalias.StatusConfirm, unitalias.StatusSuggest, unitalias.StatusConflict:
				inbox++
			}
		}
	}

	slog.Info("admin: unit alias rescan",
		"system_id", req.SystemID,
		"calls", len(calls),
		"evidence", len(events),
		"scored", len(proposals),
		"written", written,
		"skipped_labeled", skippedLabeled,
		"inbox", inbox,
		"by", callerID,
	)
	o.audit(ctx, fmt.Sprintf("admin: unit alias rescan on system %q by %s: %d single-RID calls, %d evidence, %d inbox proposals (%d skipped labeled)",
		system.Label, o.callerName(ctx, callerID), len(calls), len(events), inbox, skippedLabeled))
	o.broadcastAdminEvent("unitAlias.updated", nil)

	return map[string]any{
		"ok":             true,
		"scannedCalls":   len(calls),
		"evidence":       len(events),
		"scored":         len(proposals),
		"proposals":      written, // newly upserted open rows this pass
		"skippedLabeled": skippedLabeled,
		"inbox":          inbox,
		"generatedAt":    now,
		"lookbackDays":   req.LookbackDays,
		"limit":          req.Limit,
	}, nil
}

func mapUnitAliasProposal(r db.UnitAliasProposal) map[string]any {
	var examples any = []int64{}
	if r.ExampleCallIdsJson != "" {
		var ids []int64
		if err := json.Unmarshal([]byte(r.ExampleCallIdsJson), &ids); err == nil {
			examples = ids
		}
	}
	var decided any
	if r.DecidedAt.Valid {
		decided = r.DecidedAt.Int64
	}
	return map[string]any{
		"id":             r.ID,
		"systemId":       r.SystemID,
		"unitId":         r.UnitID,
		"label":          r.Label,
		"n":              r.N,
		"w":              r.W,
		"share":          r.Share,
		"nAlt":           r.NAlt,
		"confidence":     r.Confidence,
		"status":         r.Status,
		"exampleCallIds": examples,
		"generatedAt":    r.GeneratedAt,
		"decidedAt":      decided,
	}
}
