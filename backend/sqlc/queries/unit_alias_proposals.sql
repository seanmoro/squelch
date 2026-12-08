-- name: GetUnitAliasProposal :one
SELECT * FROM unit_alias_proposals WHERE id = ? LIMIT 1;

-- name: ListUnitAliasProposalsBySystem :many
SELECT * FROM unit_alias_proposals
WHERE system_id = ?
ORDER BY confidence DESC, n DESC, unit_id ASC, label ASC;

-- name: UpsertUnitAliasProposal :exec
INSERT INTO unit_alias_proposals (
    system_id,
    unit_id,
    label,
    n,
    w,
    share,
    n_alt,
    confidence,
    status,
    example_call_ids_json,
    generated_at,
    decided_at
) VALUES (
    :system_id,
    :unit_id,
    :label,
    :n,
    :w,
    :share,
    :n_alt,
    :confidence,
    :status,
    :example_call_ids_json,
    :generated_at,
    NULL
)
ON CONFLICT (system_id, unit_id, label) DO UPDATE SET
    n = excluded.n,
    w = excluded.w,
    share = excluded.share,
    n_alt = excluded.n_alt,
    confidence = excluded.confidence,
    status = CASE
        WHEN unit_alias_proposals.status IN ('ignored', 'accepted') THEN unit_alias_proposals.status
        ELSE excluded.status
    END,
    example_call_ids_json = excluded.example_call_ids_json,
    generated_at = excluded.generated_at;

-- name: UpdateUnitAliasProposalStatus :exec
UPDATE unit_alias_proposals SET
    status = :status,
    decided_at = :decided_at
WHERE id = :id;

-- name: DeleteStaleOpenUnitAliasProposals :exec
DELETE FROM unit_alias_proposals
WHERE system_id = ?
  AND status NOT IN ('ignored', 'accepted')
  AND generated_at < ?;

-- name: ListTranscribedCallsForAliasScan :many
SELECT
    c.id,
    c.system_id,
    c.source,
    c.sources_json,
    c.date_time,
    t.text AS transcript
FROM calls c
INNER JOIN transcriptions t ON t.call_id = c.id
WHERE c.system_id = ?
  AND t.text <> ''
  AND c.date_time >= ?
ORDER BY c.date_time DESC
LIMIT ?;
