import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";

const toastMocks = vi.hoisted(() => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: toastMocks }));

vi.mock("../../lib/api", () => ({
    getAgentUpgradeSummary: vi.fn(),
    startBulkAgentUpgrade: vi.fn(),
    getAgentUpgradeBatch: vi.fn(),
}));

import {
    type AgentUpgradeBatch,
    type AgentUpgradeSummary,
    getAgentUpgradeBatch,
    getAgentUpgradeSummary,
    startBulkAgentUpgrade,
} from "../../lib/api";
import { renderWithQueryClient } from "../../testing/renderWithQueryClient";
import AgentUpgradeBadge from "./AgentUpgradeBadge";
import AgentUpgradeBanner from "./AgentUpgradeBanner";

const summaryMock = vi.mocked(getAgentUpgradeSummary);
const startMock = vi.mocked(startBulkAgentUpgrade);
const batchMock = vi.mocked(getAgentUpgradeBatch);

const block = (plugin_id: string) => ({
    plugin_id,
    version: "1.1.0",
    reason: "needs agent upgrade: missing host_fs_listdir_page",
    missing: ["host_fs_listdir_page"],
    source: "reconcile",
    created_at_ms: 1,
    updated_at_ms: 1,
});

const affected: AgentUpgradeSummary = {
    latest_agent_version: "1.6.0",
    affected_hosts: 3,
    online_affected_hosts: 2,
    held_back_hosts: 2,
    outdated_hosts: 1,
    held_back_plugin_count: 8,
    held_back_plugins: [],
    hosts: [
        {
            host_id: "h1", agent_id: "a1", hostname: "alpha", online: true,
            build_version: "1.6.0", legacy_agent: true, outdated: false, held_back: true,
            blocks: [block("com.x.fs"), block("com.x.proc")],
        },
        {
            host_id: "h2", agent_id: "a2", hostname: "bravo", online: true,
            build_version: "1.5.0", legacy_agent: true, outdated: true, held_back: true,
            blocks: [block("com.x.fs")],
        },
        {
            host_id: "h3", agent_id: "a3", hostname: "charlie", online: false,
            build_version: "1.5.0", legacy_agent: false, outdated: true, held_back: false,
            blocks: [],
        },
    ],
};

const empty: AgentUpgradeSummary = {
    ...affected,
    affected_hosts: 0, online_affected_hosts: 0, held_back_hosts: 0, outdated_hosts: 0,
    held_back_plugin_count: 0, hosts: [],
};

function batch(done: boolean): AgentUpgradeBatch {
    return {
        id: "b1", project_id: "p1", target_version: "1.6.0", channel: "stable",
        max_concurrency: 4, created_at_ms: 1, done,
        items: [
            {
                agent_id: "a1", host_id: "h1", hostname: "alpha",
                ...(done
                    ? { state: "exited" as const, resolved_version: "1.6.0" }
                    : { state: "running" as const, phase: "PHASE_DOWNLOAD", bytes_done: 1, bytes_total: 4 }),
            },
            {
                agent_id: "a2", host_id: "h2", hostname: "bravo",
                ...(done
                    ? { state: "failed" as const, error_code: "signature_mismatch" }
                    : { state: "queued" as const }),
            },
            {
                agent_id: "a3", host_id: "h3", hostname: "charlie",
                state: "skipped_offline", error_message: "agent not connected",
            },
        ],
    };
}

beforeEach(() => {
    vi.clearAllMocks();
});

describe("<AgentUpgradeBanner>", () => {
    it("renders nothing when no host needs an upgrade", async () => {
        summaryMock.mockResolvedValue(empty);
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);
        await waitFor(() => expect(summaryMock).toHaveBeenCalledWith("p1"));
        expect(screen.queryByTestId("agent-upgrade-banner")).toBeNull();
    });

    it("summarises affected hosts and lists the reasons per host", async () => {
        summaryMock.mockResolvedValue(affected);
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);

        const headline = await screen.findByTestId("agent-upgrade-headline");
        expect(headline.textContent).toBe("2 hosts need an agent upgrade to receive 8 plugin updates");
        const banner = screen.getByTestId("agent-upgrade-banner");
        expect(banner.textContent).toContain("1 host older than 1.6.0");
        expect(banner.textContent).toContain("1 offline");

        fireEvent.click(screen.getByTestId("agent-upgrade-toggle"));
        const alpha = screen.getByTestId("agent-upgrade-host-a1");
        expect(alpha.textContent).toContain("com.x.fs@1.1.0 held back: needs agent upgrade");
        expect(alpha.textContent).toContain("com.x.proc@1.1.0");
        const charlie = screen.getByTestId("agent-upgrade-host-a3");
        expect(charlie.textContent).toContain("agent 1.5.0 is older than 1.6.0");
        expect(charlie.textContent).toContain("offline");
        expect(screen.getByRole("checkbox", { name: "Select charlie" })).toBeDisabled();
    });

    it("upgrades all affected hosts and shows per-host progress until done", async () => {
        summaryMock.mockResolvedValue(affected);
        startMock.mockResolvedValue(batch(false));
        batchMock.mockResolvedValueOnce(batch(false)).mockResolvedValue(batch(true));
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);

        fireEvent.click(await screen.findByTestId("agent-upgrade-all"));
        fireEvent.click(await screen.findByTestId("agent-upgrade-confirm"));
        await waitFor(() =>
            expect(startMock).toHaveBeenCalledWith("p1", {
                all_affected: true,
                target_version: "1.6.0",
                channel: "stable",
            }),
        );

        // Running: per-host state while the batch is in flight.
        const status = await screen.findByTestId("agent-upgrade-batch-status");
        expect(status.textContent).toContain("1 of 3 done");
        expect(screen.getByTestId("agent-upgrade-item-a1").dataset.state).toBe("running");
        expect(screen.getByTestId("agent-upgrade-item-a1").textContent).toContain("download 25%");
        expect(screen.getByTestId("agent-upgrade-item-a3").textContent).toContain("skipped: offline");
        expect(screen.getByTestId("agent-upgrade-all")).toBeDisabled();

        // Polling picks up the finished batch; the summary is refetched.
        await waitFor(
            () =>
                expect(screen.getByTestId("agent-upgrade-batch-status").textContent).toBe(
                    "Upgrade finished: 1 upgraded, 1 failed, 1 skipped",
                ),
            { timeout: 5000 },
        );
        expect(batchMock).toHaveBeenCalledWith("p1", "b1");
        expect(screen.getByTestId("agent-upgrade-item-a2").textContent).toContain("signature_mismatch");
        expect(toastMocks.warning).toHaveBeenCalledWith(
            "Agent upgrade finished: 1 upgraded, 1 failed, 1 skipped",
        );
        await waitFor(() => expect(summaryMock.mock.calls.length).toBeGreaterThan(1));
    });

    it("upgrades only the selected hosts", async () => {
        summaryMock.mockResolvedValue(affected);
        startMock.mockResolvedValue(batch(true));
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);

        fireEvent.click(await screen.findByTestId("agent-upgrade-toggle"));
        expect(screen.getByTestId("agent-upgrade-selected")).toBeDisabled();
        fireEvent.click(screen.getByRole("checkbox", { name: "Select bravo" }));
        fireEvent.click(screen.getByTestId("agent-upgrade-selected"));
        fireEvent.click(await screen.findByTestId("agent-upgrade-confirm"));
        await waitFor(() =>
            expect(startMock).toHaveBeenCalledWith("p1", {
                agent_ids: ["a2"],
                target_version: "1.6.0",
                channel: "stable",
            }),
        );
    });

    it("reports a refused bulk upgrade", async () => {
        summaryMock.mockResolvedValue(affected);
        startMock.mockRejectedValue(new Error("forbidden"));
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);
        fireEvent.click(await screen.findByTestId("agent-upgrade-all"));
        fireEvent.click(await screen.findByTestId("agent-upgrade-confirm"));
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalled());
        expect(screen.queryByTestId("agent-upgrade-batch")).toBeNull();
    });
});

describe("<AgentUpgradeBadge>", () => {
    it("marks a held-back host and lists the reasons on hover", () => {
        renderWithQueryClient(<AgentUpgradeBadge row={affected.hosts[1]} latest="1.6.0" />);
        const badge = screen.getByTestId("agent-upgrade-badge-h2");
        expect(badge.textContent).toBe("upgrade agent · 1 held back");
        expect(badge.getAttribute("title")).toBe(
            "agent 1.5.0 is older than 1.6.0\n" +
                "com.x.fs@1.1.0 held back: needs agent upgrade: missing host_fs_listdir_page",
        );
    });

    it("says outdated when nothing is held back, and nothing for unaffected hosts", () => {
        const { container } = renderWithQueryClient(
            <>
                <AgentUpgradeBadge row={affected.hosts[2]} latest="1.6.0" />
                <AgentUpgradeBadge row={undefined} latest="1.6.0" />
            </>,
        );
        expect(container.textContent).toBe("agent outdated");
    });
});
