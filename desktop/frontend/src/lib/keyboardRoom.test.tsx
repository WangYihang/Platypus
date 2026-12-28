import { act, renderHook } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { useKeyboardRoom } from "./keyboardRoom";

it("is there from typing into a terminal until the keyboard goes", () => {
    const view = Object.assign(new EventTarget(), { height: 800, offsetTop: 0, scale: 1 });
    vi.stubGlobal("visualViewport", view);
    vi.spyOn(document.documentElement, "clientHeight", "get").mockReturnValue(800);
    document.body.innerHTML = `<input id="page"><div data-testid="terminal-dock"><button></button><div class="xterm"><textarea></textarea></div></div>`;
    const focus = (what: string) => act(() => document.querySelector<HTMLElement>(what)!.focus());
    const height = (h: number) => act(() => {
        view.height = h;
        view.dispatchEvent(new Event("resize"));
    });
    const { result } = renderHook(useKeyboardRoom);

    focus("#page");
    height(500);
    expect(result.current).toBeUndefined();
    focus("textarea");
    expect(result.current).toEqual({ top: 0, height: 500 });
    focus("button");
    expect(result.current).toEqual({ top: 0, height: 500 });
    height(740); // only a bar of the browser
    expect(result.current).toBeUndefined();
});
