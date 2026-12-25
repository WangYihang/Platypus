import { act, render, renderHook } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { type HostActPayload, NotifyEvent } from "@/lib/notify";

import ActStrips, { EndedByAct, useActsOn } from "./ActStrips";
import { ENDED_MS, longest } from "./acts";

const tell = vi.hoisted(() => ({ all: new Map<(data: unknown) => void, string>() }));
vi.mock("@/lib/notify", async (original) => ({
    ...(await original<object>()),
    onNotify: (event: string, to: (data: unknown) => void) => {
        tell.all.set(to, event);
        return () => tell.all.delete(to);
    },
}));

const on = (host_id: string, target: string, user_id = "zhao", action = "restart_service") =>
    send({ host_id, target, user_id, action, username: user_id, at: 1 });

const send = (sent: HostActPayload | Omit<HostActPayload, "project_id">) =>
    act(() => tell.all.forEach((event, to) => event === (sent.end ? NotifyEvent.HostActEnded : NotifyEvent.HostAct) && to(sent)));

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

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

const RESTART = { host_id: "h1", target: "W32Time", user_id: "zhao", action: "restart_service", username: "zhao", at: 1 };

function Strips() {
    const [acts, forget] = useActsOn("h1", true);
    return <ActStrips acts={acts} onClose={forget} />;
}

it.each([
    ["done", /^zhao restarted the service W32Time/],
    ["failed", /^zhao tried to restart the service W32Time, but it failed/],
] as const)("says that it is %s, and goes", (end, text) => {
    const { container } = render(<Strips />);
    send(RESTART);
    expect(container).toHaveTextContent(/^zhao is restarting the service W32Time/);
    send({ ...RESTART, at: 2, end });
    expect(container).toHaveTextContent(/^zhao is restarting/);
    send({ ...RESTART, end });
    expect(container).toHaveTextContent(text);
    act(() => void vi.advanceTimersByTime(ENDED_MS));
    expect(container).toBeEmptyDOMElement();
});

it("does not claim for ever what has no known end", () => {
    const { container } = render(<Strips />);
    send(RESTART);
    send({ ...RESTART, end: "unknown" });
    expect(container).toBeEmptyDOMElement();
    send(RESTART);
    act(() => void vi.advanceTimersByTime(longest("restart_service") - 1));
    expect(container).not.toBeEmptyDOMElement();
    act(() => void vi.advanceTimersByTime(1));
    expect(container).toBeEmptyDOMElement();
});

it("names who stopped the agent in one place, and also after the strip is gone", () => {
    const { result, rerender } = renderHook(({ open }) => useActsOn("h1", open), { initialProps: { open: true } });
    const stop = { ...RESTART, target: "", action: "stop_agent" };
    send(stop);
    rerender({ open: false });
    send({ ...stop, end: "done" });
    const [acts] = result.current;
    const { container } = render(<EndedByAct acts={acts} strips={acts} />);
    expect(container).toBeEmptyDOMElement();
    act(() => void vi.advanceTimersByTime(ENDED_MS));
    expect(container).toHaveTextContent(/^zhao stopped the agent/);
});
