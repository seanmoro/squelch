package admin

import (
	"context"
	"database/sql"
	"encoding/json"
	"fmt"
	"log/slog"
	"time"

	"github.com/revtex/squelch/internal/db"
	"github.com/revtex/squelch/internal/unitalias"
)

const (
	unitAliasStatusIgnored  = "ignored"
	unitAliasStatusAccepted = "accepted"

	defaultAliasLookbackDays = 30
	defaultAliasScanLimit    = 5000
	maxAliasScanLimit        = 20000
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
	if req.LookbackDays > 365 {
		req.LookbackDays = 365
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
	for _, p := range proposals {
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

	slog.Info("admin: unit alias rescan",
		"system_id", req.SystemID,
		"calls", len(calls),
		"evidence", len(events),
		"proposals", written,
		"by", callerID,
	)
	o.audit(ctx, fmt.Sprintf("admin: unit alias rescan on system %q by %s: %d calls, %d proposals",
		system.Label, o.callerName(ctx, callerID), len(calls), written))
	o.broadcastAdminEvent("unitAlias.updated", nil)

	return map[string]any{
		"ok":            true,
		"scannedCalls":  len(calls),
		"evidence":      len(events),
		"proposals":     written,
		"generatedAt":   now,
		"lookbackDays":  req.LookbackDays,
		"limit":         req.Limit,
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
