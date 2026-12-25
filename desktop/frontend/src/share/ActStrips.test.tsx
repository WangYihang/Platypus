import { act, render, renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import type { HostActPayload } from "@/lib/notify";

import { EndedByAct, useActsOn } from "./ActStrips";

const tell = vi.hoisted(() => ({ all: new Set<(data: unknown) => void>() }));
vi.mock("@/lib/notify", async (original) => ({
    ...(await original<object>()),
    onNotify: (_: number, to: (data: unknown) => void) => {
        tell.all.add(to);
        return () => tell.all.delete(to);
    },
}));

const on = (host_id: string, target: string, user_id = "zhao", action = "restart_service") =>
    act(() => tell.all.forEach((to) => to({ host_id, target, user_id, action, username: user_id, at: 1 } as HostActPayload)));

it("keeps what others do to the host while something is open there", () => {
    const { result, rerender } = renderHook(({ open }) => useActsOn("h1", open), { initialProps: { open: false } });
    on("h1", "before");
    rerender({ open: true });
    on("h1", "nginx");
    on("h2", "other host");
    on("h1", "unknown", "zhao", "paint_it");
    expect(result.current[0].map((a) => a.target)).toEqual(["nginx"]);
    act(() => result.current[1]());
    expect(result.current[0]).toEqual([]);
});

it("names who ended what was open, after it ended", () => {
    const { result, rerender } = renderHook(({ open }) => useActsOn("h1", open), { initialProps: { open: true } });
    on("h1", "", "lina", "stop_agent");
    on("h1", "nginx");
    rerender({ open: false });
    const { container } = render(<EndedByAct acts={result.current[0]} />);
    expect(container).toHaveTextContent(/^lina is stopping the agent/);
    expect(render(<EndedByAct acts={result.current[0].slice(1)} />).container).toBeEmptyDOMElement();
});
