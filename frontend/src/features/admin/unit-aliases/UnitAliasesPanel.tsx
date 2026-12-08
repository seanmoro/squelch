import { useEffect, useMemo, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";
import { RotateCcw } from "lucide-react";
import {
  DataTable,
  FilterChips,
  PageHeader,
  useAcceptUnitAliasProposalMutation,
  useIgnoreUnitAliasProposalMutation,
  useListSystemsQuery,
  useListUnitAliasProposalsQuery,
  useRescanUnitAliasProposalsMutation,
  useToast,
  type Column,
} from "@/features/admin/_shell";
import type {
  AdminSystem,
  AdminUnitAliasProposal,
  UnitAliasProposalStatus,
} from "@/types";

type StatusFilter = "inbox" | "confirm" | "suggest" | "conflict" | "ignored" | "accepted";

const INBOX: UnitAliasProposalStatus[] = ["confirm", "suggest", "conflict"];

function statusesFor(filter: StatusFilter): UnitAliasProposalStatus[] | undefined {
  switch (filter) {
    case "inbox":
      return INBOX;
    case "confirm":
    case "suggest":
    case "conflict":
    case "ignored":
    case "accepted":
      return [filter];
    default:
      return INBOX;
  }
}

function message(e: unknown, fallback: string): string {
  return e instanceof Error && e.message ? e.message : fallback;
}

function pct(v: number): string {
  return `${Math.round(v * 100)}%`;
}

/** Review RID → apparatus label proposals before writing units.label. */
export default function UnitAliasesPanel() {
  const [search, setSearch] = useSearchParams();
  const toast = useToast();
  const { data: systems } = useListSystemsQuery();
  const systemList = useMemo(
    () => [...(systems ?? [])].sort((a, b) => a.order - b.order || a.id - b.id),
    [systems],
  );

  const systemFromUrl = Number(search.get("system") || 0) || undefined;
  const [systemId, setSystemId] = useState<number | undefined>(systemFromUrl);
  const [filter, setFilter] = useState<StatusFilter>("inbox");
  const [busyId, setBusyId] = useState<number | null>(null);
  const [rescanning, setRescanning] = useState(false);
  const [lastScan, setLastScan] = useState<string | null>(null);

  useEffect(() => {
    if (systemId !== undefined) return;
    if (systemFromUrl) {
      setSystemId(systemFromUrl);
      return;
    }
    if (systemList.length > 0) setSystemId(systemList[0].id);
  }, [systemId, systemFromUrl, systemList]);

  const statusList = statusesFor(filter);
  const { data, isLoading, refetch } = useListUnitAliasProposalsQuery(systemId, statusList);
  const [accept] = useAcceptUnitAliasProposalMutation();
  const [ignore] = useIgnoreUnitAliasProposalMutation();
  const [rescan] = useRescanUnitAliasProposalsMutation();

  const rows = useMemo(() => data ?? [], [data]);

  const selectSystem = (id: number) => {
    setSystemId(id);
    const params = new URLSearchParams(search);
    params.set("system", String(id));
    setSearch(params, { replace: true });
  };

  const onRescan = async () => {
    if (systemId === undefined) return;
    setRescanning(true);
    try {
      const result = await rescan({ systemId }).unwrap();
      const inbox = result.inbox ?? result.proposals;
      const skipped = result.skippedLabeled ?? 0;
      setLastScan(
        `Scanned ${result.scannedCalls} single-RID calls · ${result.evidence} evidence · ${inbox} in inbox` +
          (skipped > 0 ? ` · skipped ${skipped} already labeled` : ""),
      );
      toast.success(inbox > 0 ? `Rescan finished · ${inbox} in inbox` : "Rescan finished · inbox empty");
      refetch();
    } catch (e) {
      toast.error(message(e, "Rescan failed"));
    } finally {
      setRescanning(false);
    }
  };

  const onAccept = async (row: AdminUnitAliasProposal) => {
    setBusyId(row.id);
    try {
      await accept(row.id).unwrap();
      toast.success(`Accepted ${row.label} for ${row.unitId}`);
      refetch();
    } catch (e) {
      toast.error(message(e, "Accept failed"));
    } finally {
      setBusyId(null);
    }
  };

  const onIgnore = async (row: AdminUnitAliasProposal) => {
    setBusyId(row.id);
    try {
      await ignore(row.id).unwrap();
      toast.success(`Ignored ${row.unitId}`);
      refetch();
    } catch (e) {
      toast.error(message(e, "Ignore failed"));
    } finally {
      setBusyId(null);
    }
  };

  const columns: Column<AdminUnitAliasProposal>[] = [
    {
      id: "unit",
      header: "RID",
      phone: "title",
      sortValue: (r) => r.unitId,
      cell: (r) => <span className="font-mono">{r.unitId}</span>,
    },
    {
      id: "label",
      header: "Label",
      phone: "show",
      sortValue: (r) => r.label,
      cell: (r) => <span className="font-medium">{r.label}</span>,
    },
    {
      id: "confidence",
      header: "Confidence",
      phone: "show",
      sortValue: (r) => r.confidence,
      cell: (r) => <span className="tabular-nums">{r.confidence.toFixed(2)}</span>,
    },
    {
      id: "n",
      header: "n",
      sortValue: (r) => r.n,
      cell: (r) => <span className="tabular-nums">{r.n}</span>,
    },
    {
      id: "share",
      header: "Share",
      sortValue: (r) => r.share,
      cell: (r) => <span className="tabular-nums">{pct(r.share)}</span>,
    },
    {
      id: "status",
      header: "Status",
      phone: "show",
      sortValue: (r) => r.status,
      cell: (r) => <StatusBadge status={r.status} />,
    },
    {
      id: "actions",
      header: "Actions",
      phone: "show",
      cell: (r) => (
        <div className="flex flex-wrap gap-1.5">
          <button
            type="button"
            className="btn btn-sm btn-primary"
            disabled={
              busyId === r.id ||
              r.status === "conflict" ||
              r.status === "accepted" ||
              r.status === "ignored"
            }
            onClick={() => void onAccept(r)}
          >
            Accept
          </button>
          <button
            type="button"
            className="btn btn-sm btn-ghost"
            disabled={busyId === r.id || r.status === "accepted" || r.status === "ignored"}
            onClick={() => void onIgnore(r)}
          >
            Ignore
          </button>
        </div>
      ),
    },
  ];

  return (
    <div className="space-y-4">
      <PageHeader
        title="Unit aliases"
        subtitle={
          <>
            Proposed radio ID labels from transcripts. Accept writes with{" "}
            <span className="font-medium">fill</span> only (blank labels). Applied units live under{" "}
            <Link className="link" to="/admin/systems">
              Systems → Units
            </Link>
            .
          </>
        }
        actions={
          <button
            type="button"
            className="btn"
            disabled={systemId === undefined || rescanning}
            onClick={() => void onRescan()}
          >
            <RotateCcw className={`h-4 w-4 ${rescanning ? "animate-spin" : ""}`} aria-hidden="true" />
            Rescan
          </button>
        }
      />

      <div className="flex flex-wrap items-end gap-3">
        <label className="form-control w-full max-w-xs">
          <span className="label-text">System</span>
          <select
            className="select select-bordered"
            aria-label="System"
            value={systemId ?? ""}
            onChange={(e) => selectSystem(Number(e.target.value))}
            disabled={systemList.length === 0}
          >
            {systemList.length === 0 && <option value="">No systems</option>}
            {systemList.map((s: AdminSystem) => (
              <option key={s.id} value={s.id}>
                {s.label} ({s.systemId})
              </option>
            ))}
          </select>
        </label>
        {lastScan && <p className="text-sm text-base-content-dim">{lastScan}</p>}
      </div>

      <FilterChips
        label="Status"
        value={filter}
        onChange={setFilter}
        options={[
          { id: "inbox", label: "Inbox" },
          { id: "confirm", label: "Confirm" },
          { id: "suggest", label: "Suggest" },
          { id: "conflict", label: "Conflict" },
          { id: "ignored", label: "Ignored" },
          { id: "accepted", label: "Accepted" },
        ]}
      />

      <DataTable
        columns={columns}
        rows={rows}
        rowKey={(r) => r.id}
        caption="Unit alias proposals"
        loading={isLoading || systemId === undefined}
        defaultSort={{ id: "confidence", dir: "desc" }}
        pageSize={50}
        empty={
          systemId === undefined
            ? "Pick a system."
            : "No proposals yet. Run Rescan after transcriptions exist for this system."
        }
      />
    </div>
  );
}

function StatusBadge({ status }: { status: UnitAliasProposalStatus }) {
  const tone =
    status === "confirm"
      ? "badge-success"
      : status === "suggest"
        ? "badge-info"
        : status === "conflict"
          ? "badge-warning"
          : "badge-ghost";
  return <span className={`badge badge-sm ${tone}`}>{status}</span>;
}
