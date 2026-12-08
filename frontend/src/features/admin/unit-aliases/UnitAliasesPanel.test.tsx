import { describe, it, expect, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import UnitAliasesPanel from "./UnitAliasesPanel";
import { ToastProvider } from "@/features/admin/_shell";
import type { AdminUnitAliasProposal } from "@/types";

const proposals: AdminUnitAliasProposal[] = [
  {
    id: 1,
    systemId: 2,
    unitId: 3228192,
    label: "Engine 213",
    n: 6,
    w: 6,
    share: 1,
    nAlt: 1,
    confidence: 0.95,
    status: "confirm",
    exampleCallIds: [57523],
    generatedAt: 1_700_000_000,
    decidedAt: null,
  },
];

const accept = vi.fn();
const ignore = vi.fn();
const rescan = vi.fn();

vi.mock("@/features/admin/_shell", async (importOriginal) => ({
  ...(await importOriginal<typeof import("@/features/admin/_shell")>()),
  useListSystemsQuery: () => ({
    data: [
      {
        id: 2,
        systemId: 2,
        label: "TOPAZ",
        order: 0,
        autoPopulateTalkgroups: 1,
        blacklistsJson: null,
        led: null,
        talkgroups: 0,
        units: 0,
        calls24h: 0,
        lastCall: null,
        blocked: [],
      },
    ],
  }),
  useListUnitAliasProposalsQuery: () => ({
    data: proposals,
    isLoading: false,
    refetch: vi.fn(),
  }),
  useAcceptUnitAliasProposalMutation: () => [
    (id: number) => ({ unwrap: () => accept(id) }),
    {},
  ],
  useIgnoreUnitAliasProposalMutation: () => [
    (id: number) => ({ unwrap: () => ignore(id) }),
    {},
  ],
  useRescanUnitAliasProposalsMutation: () => [
    (arg: unknown) => ({ unwrap: () => rescan(arg) }),
    {},
  ],
}));

describe("UnitAliasesPanel", () => {
  it("lists proposals and accepts one", async () => {
    accept.mockReset().mockResolvedValue({
      proposal: { ...proposals[0], status: "accepted" },
      import: { ok: true, created: 1, updated: 0, unchanged: 0 },
    });
    const user = userEvent.setup();
    render(
      <MemoryRouter>
        <ToastProvider>
          <UnitAliasesPanel />
        </ToastProvider>
      </MemoryRouter>,
    );
    expect(screen.getByRole("heading", { name: "Unit aliases" })).toBeInTheDocument();
    expect(screen.getByText("Engine 213")).toBeInTheDocument();
    expect(screen.getByText("3228192")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Accept" }));
    expect(accept).toHaveBeenCalledWith(1);
  });
});
