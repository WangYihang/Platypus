import { act, renderHook } from "@testing-library/react";
import { expect, it } from "vitest";

import type { Host } from "@/lib/api";
import { useTerminals } from "@/terminal/terminals";

import { useShellOfTab } from "./useShellOfTab";

const front = () => {
    const { shells, activeID } = useTerminals.getState();
    return shells.find((s) => s.id === activeID)?.host.id;
};

it("brings back the terminal of each tab, also a new one after a restart ended both", () => {
    const { openShell, endShell, startAgain } = useTerminals.getState();
    const open = (id: string) => openShell({ projectID: "p1", host: { id, hostname: id } as Host });
    const { rerender } = renderHook(({ tab }) => useShellOfTab(tab), { initialProps: { tab: "a" } });
    act(() => open("a"));
    rerender({ tab: "b" });
    act(() => open("b"));
    rerender({ tab: "a" });
    expect(front()).toBe("a");

    // Both are over; that of a starts again from the tab of b.
    act(() => useTerminals.getState().shells.forEach((s) => endShell(s.id, "restarted")));
    rerender({ tab: "b" });
    act(() => startAgain(useTerminals.getState().shells.find((s) => s.host.id === "a")!.id));
    act(() => useTerminals.getState().activate(useTerminals.getState().shells.find((s) => s.host.id === "b")!.id));
    rerender({ tab: "a" });
    expect(front()).toBe("a");
});
