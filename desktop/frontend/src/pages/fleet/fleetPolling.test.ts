// @vitest-environment jsdom
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { renderHook } from "@testing-library/react";
import { createElement } from "react";
import { expect, it, vi } from "vitest";

import { onNotify } from "@/lib/notify";
import { qk } from "@/lib/queryKeys";

import { useLiveHosts } from "./fleetPolling";

vi.mock("@/lib/notify", async (real) => ({
    ...(await real<typeof import("@/lib/notify")>()),
    onNotify: vi.fn(() => () => {}),
}));

it("reads again whatever tells if a host is online, of this project only", () => {
    const client = new QueryClient();
    const shown = [
        qk.hostPages("p1", {}),
        qk.hostSummary("p1"),
        qk.pendingHosts("p1"),
        qk.host("p1", "h1"),
        qk.hostSessions("p1", "h1"),
        qk.sessionStats("p1"),
        qk.agentUpgradeSummary("p1"),
        qk.topology("p1"),
    ];
    const kept = [qk.hostSummary("p2"), qk.host("p2", "h1"), qk.hostSysInfo("p1", "h1")];
    for (const key of [...shown, ...kept]) client.setQueryData(key, {});
    const stale = (keys: readonly (readonly unknown[])[]) => keys.map((k) => client.getQueryState(k)?.isInvalidated);

    renderHook(() => useLiveHosts("p1"), {
        wrapper: ({ children }) => createElement(QueryClientProvider, { client }, children),
    });
    const push = vi.mocked(onNotify).mock.lastCall![1];
    push({ project_id: "p2" });
    expect(stale(shown)).not.toContain(true);
    push({ project_id: "p1" });
    expect(stale(shown)).not.toContain(false);
    expect(stale(kept)).not.toContain(true);
});
