import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { Host, InstallArtifactListItem } from "../../lib/api";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("../../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));

vi.mock("../../lib/useProjectRole", () => ({ useProjectRole: () => "admin" }));

vi.mock("../../lib/api", async (orig) => ({
    ...(await orig<typeof import("../../lib/api")>()),
    listHosts: vi.fn(),
    listInstallArtifacts: vi.fn(),
    getAgentUpgradeSummary: vi.fn().mockResolvedValue({ latest_agent_version: "", hosts: [] }),
}));

// A controllable /notify: tests flip the connection and push events.
const notify = vi.hoisted(() => ({
    state: "closed" as string,
    listeners: new Map<string, (data: unknown) => void>(),
    stateListeners: new Set<(serverId: string, state: string) => void>(),
}));
vi.mock("../../lib/servers", async (orig) => ({
    ...(await orig<typeof import("../../lib/servers")>()),
    getActiveServerId: () => "srv",
}));
vi.mock("../../lib/notify", async (orig) => ({
    ...(await orig<typeof import("../../lib/notify")>()),
    connectionState: () => notify.state,
    onConnectionStateChange: (fn: (serverId: string, state: string) => void) => {
        notify.stateListeners.add(fn);
        return () => notify.stateListeners.delete(fn);
    },
    onNotify: (type: string, fn: (data: unknown) => void) => {
        notify.listeners.set(type, fn);
        return () => notify.listeners.delete(type);
    },
}));

import { listHosts, listInstallArtifacts } from "../../lib/api";
import HostsCardPanel from "./HostsCardPanel";
import {
    FLEET_POLL_PENDING_MS,
    FLEET_POLL_PUSHED_MS,
    FLEET_POLL_UNPUSHED_MS,
} from "./fleetPolling";

const hostsFn = vi.mocked(listHosts);
const artifactsFn = vi.mocked(listInstallArtifacts);

const host = (approval: Host["approval_status"]): Host =>
    ({
        id: "h1",
        project_id: "p1",
        fingerprint: "fp",
        fingerprint_fallback: false,
        hostname: "alpha",
        first_seen_at: "2026-01-01T00:00:00Z",
        last_seen_at: "2026-01-01T00:00:00Z",
        online: true,
        approval_status: approval,
    }) as Host;

const pendingInstall = { download_id: "d1", status: "pending" } as InstallArtifactListItem;

function renderPanel() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <HostsCardPanel />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

async function advance(ms: number) {
    await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
    });
}

// Host-list fetches seen so far.
const polls = () => hostsFn.mock.calls.length;

describe("<HostsCardPanel> polling cadence", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        notify.state = "closed";
        notify.listeners.clear();
        notify.stateListeners.clear();
        hostsFn.mockReset();
        artifactsFn.mockReset();
        hostsFn.mockResolvedValue([host("approved")]);
        artifactsFn.mockResolvedValue({ items: [] });
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it("polls slowly when nothing is pending and nothing is pushed", async () => {
        renderPanel();
        await advance(0);
        expect(polls()).toBe(1);
        await advance(FLEET_POLL_PENDING_MS * 3);
        expect(polls()).toBe(1);
        await advance(FLEET_POLL_UNPUSHED_MS - FLEET_POLL_PENDING_MS * 3);
        expect(polls()).toBe(2);
    });

    it("polls fast while an install or approval is pending, then slows down", async () => {
        artifactsFn.mockResolvedValue({ items: [pendingInstall] });
        renderPanel();
        await advance(0);
        await advance(FLEET_POLL_PENDING_MS);
        expect(polls()).toBe(2);
        await advance(FLEET_POLL_PENDING_MS);
        expect(polls()).toBe(3);

        // The agent dialled in: the install is consumed, the host waits
        // for approval — still fast.
        artifactsFn.mockResolvedValue({ items: [] });
        hostsFn.mockResolvedValue([host("pending")]);
        await advance(FLEET_POLL_PENDING_MS);
        await advance(FLEET_POLL_PENDING_MS);
        const beforeApproval = polls();

        // Approved: nothing pending any more.
        hostsFn.mockResolvedValue([host("approved")]);
        await advance(FLEET_POLL_PENDING_MS);
        const settled = polls();
        expect(settled).toBe(beforeApproval + 1);
        // The slow interval starts when the cadence switches, so allow
        // a second's slack either side.
        await advance(FLEET_POLL_UNPUSHED_MS - 1000);
        expect(polls()).toBe(settled);
        await advance(2000);
        expect(polls()).toBe(settled + 1);
    });

    it("polls at the slowest rate while /notify is connected and refetches on a push", async () => {
        notify.state = "connected";
        renderPanel();
        await advance(0);
        expect(polls()).toBe(1);
        await advance(FLEET_POLL_UNPUSHED_MS);
        expect(polls()).toBe(1);

        // A push for another project is ignored; one for this project
        // refetches at once.
        act(() => notify.listeners.get("hosts.changed")?.({ project_id: "other" }));
        await advance(0);
        expect(polls()).toBe(1);
        act(() => notify.listeners.get("hosts.changed")?.({ project_id: "p1" }));
        await advance(0);
        expect(polls()).toBe(2);
        expect(artifactsFn.mock.calls.length).toBe(2);

        await advance(FLEET_POLL_PUSHED_MS);
        expect(polls()).toBe(3);
    });

    it("falls back to the unpushed rate when the socket closes", async () => {
        notify.state = "connected";
        renderPanel();
        await advance(0);
        act(() => {
            for (const fn of notify.stateListeners) fn("srv", "closed");
        });
        await advance(FLEET_POLL_UNPUSHED_MS);
        expect(polls()).toBe(2);
    });
});
