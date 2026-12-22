import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";

const toastMocks = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock("sonner", () => ({ toast: toastMocks }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    getAgentUpgradeSummary: vi.fn(),
    startBulkAgentUpgrade: vi.fn(),
    getAgentUpgradeBatch: vi.fn(),
}));

import {
    type AgentUpgradeBatch,
    getAgentUpgradeBatch,
    getAgentUpgradeSummary,
    type Host,
    startBulkAgentUpgrade,
} from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import BulkUpgradeDialog from "./BulkUpgradeDialog";
import { confirmWith } from "@/testing/dialogs";

const startMock = vi.mocked(startBulkAgentUpgrade);
const batchMock = vi.mocked(getAgentUpgradeBatch);

const mk = (id: string, agent_id: string, online: boolean) =>
    ({ id, agent_id, hostname: id, online, last_seen_at: "2026-01-01T00:00:00Z", build_version: "1.5.0" }) as Host;
const hosts = [mk("alpha", "a1", true), mk("charlie", "a3", false)];

const batch: AgentUpgradeBatch = {
    id: "b1", project_id: "p1", target_version: "1.6.0", channel: "stable", max_concurrency: 4,
    created_at_ms: 1, done: true,
    items: [
        { agent_id: "a1", host_id: "alpha", hostname: "alpha", state: "exited", resolved_version: "1.6.0" },
        { agent_id: "a3", host_id: "charlie", hostname: "charlie", state: "skipped_offline" },
    ],
};

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getAgentUpgradeSummary).mockResolvedValue({
        latest_agent_version: "1.6.0", affected_hosts: 0, online_affected_hosts: 0, held_back_hosts: 0,
        outdated_hosts: 0, held_back_plugin_count: 0, held_back_plugins: [], hosts: [],
    });
});

describe("<BulkUpgradeDialog>", () => {
    it("upgrades the previewed agents to the latest build and shows the batch", async () => {
        startMock.mockResolvedValue(batch);
        batchMock.mockResolvedValue(batch);
        renderWithQueryClient(
            <BulkUpgradeDialog projectID="p1" hosts={hosts} selector="tag:role=db" open onOpenChange={vi.fn()} />,
        );
        await waitFor(() => expect(screen.getByTestId("bulk-upgrade-target").textContent).toBe("1.6.0"));
        expect(screen.getByTestId("bulk-target-charlie").textContent).toContain("will be skipped and reported");

        fireEvent.click(screen.getByTestId("bulk-upgrade-start"));
        expect(startMock).not.toHaveBeenCalled();
        await confirmWith("Upgrade");
        await waitFor(() =>
            expect(startMock).toHaveBeenCalledWith("p1", {
                agent_ids: ["a1", "a3"],
                selector: "tag:role=db",
                target_version: "1.6.0",
                channel: "stable",
            }),
        );
        const status = await screen.findByTestId("agent-upgrade-batch-status");
        expect(status.textContent).toBe("Upgrade finished: 1 upgraded, 0 failed, 1 skipped");
        expect(screen.getByTestId("agent-upgrade-item-a3").dataset.state).toBe("skipped_offline");
        await waitFor(() =>
            expect(toastMocks.success).toHaveBeenCalledWith("Agent upgrade finished: 1 upgraded, 1 skipped"),
        );
    });
});
