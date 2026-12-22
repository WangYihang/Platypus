import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";

const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));
const role = vi.hoisted(() => ({ value: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(role.value) };
});

vi.mock("../../lib/api", () => ({
    getAgentUpgradeSummary: vi.fn(),
    startBulkAgentUpgrade: vi.fn(),
}));

import {
    type AgentUpgradeSummary,
    getAgentUpgradeSummary,
    startBulkAgentUpgrade,
} from "../../lib/api";
import { renderWithQueryClient } from "../../testing/renderWithQueryClient";
import AgentUpgradeBadge from "./AgentUpgradeBadge";
import AgentUpgradeBanner from "./AgentUpgradeBanner";
import { confirmWith } from "@/testing/dialogs";

const summaryMock = vi.mocked(getAgentUpgradeSummary);
const startMock = vi.mocked(startBulkAgentUpgrade);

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

beforeEach(() => {
    vi.clearAllMocks();
    role.value = "admin";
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

    it("upgrades all affected hosts and leads to the task", async () => {
        summaryMock.mockResolvedValue(affected);
        startMock.mockResolvedValue({ id: "b1" });
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);

        fireEvent.click(await screen.findByTestId("agent-upgrade-all"));
        await confirmWith("Upgrade");
        await waitFor(() =>
            expect(startMock).toHaveBeenCalledWith("p1", {
                all_affected: true,
                target_version: "1.6.0",
                channel: "stable",
            }),
        );
        await waitFor(() => expect(openTask).toHaveBeenCalledWith({ id: "b1" }));
    });

    it("upgrades only the selected hosts", async () => {
        summaryMock.mockResolvedValue(affected);
        startMock.mockResolvedValue({ id: "b1" });
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);

        fireEvent.click(await screen.findByTestId("agent-upgrade-toggle"));
        expect(screen.getByTestId("agent-upgrade-selected")).toBeDisabled();
        fireEvent.click(screen.getByRole("checkbox", { name: "Select bravo" }));
        fireEvent.click(screen.getByTestId("agent-upgrade-selected"));
        await confirmWith("Upgrade");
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
        await confirmWith("Upgrade");
        expect(await screen.findByText("Forbidden")).toBeInTheDocument();
        expect(openTask).not.toHaveBeenCalled();
    });

    it("tells an operator, who may not upgrade", async () => {
        role.value = "operator";
        summaryMock.mockResolvedValue(affected);
        renderWithQueryClient(<AgentUpgradeBanner projectID="p1" />);
        fireEvent.click(await screen.findByTestId("agent-upgrade-toggle"));
        expect(screen.getByTestId("agent-upgrade-host-a1")).toBeInTheDocument();
        expect(screen.queryByRole("checkbox")).toBeNull();
        expect(screen.queryByRole("button", { name: /^Upgrade/ })).toBeNull();
    });
});

describe("<AgentUpgradeBadge>", () => {
    it("marks a held-back host and lists the reasons on hover", () => {
        renderWithQueryClient(<AgentUpgradeBadge row={affected.hosts[1]} latest="1.6.0" />);
        const badge = screen.getByTestId("agent-upgrade-badge-h2");
        expect(badge.textContent).toBe("Update available");
        expect(badge.getAttribute("title")).toBe(
            "agent 1.5.0 is older than 1.6.0\n" +
                "com.x.fs@1.1.0 held back: needs agent upgrade: missing host_fs_listdir_page",
        );
    });

    it("says nothing for unaffected hosts", () => {
        const { container } = renderWithQueryClient(
            <>
                <AgentUpgradeBadge row={affected.hosts[2]} latest="1.6.0" />
                <AgentUpgradeBadge row={undefined} latest="1.6.0" />
            </>,
        );
        expect(container.textContent).toBe("Update available");
    });
});
