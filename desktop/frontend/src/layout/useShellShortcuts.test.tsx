// @vitest-environment jsdom
import { act, fireEvent, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import { writePreference } from "@/lib/preferences";
import { offered } from "@/lib/shortcuts";
import { useShellShortcuts } from "./useShellShortcuts";

afterEach(() => localStorage.clear());

it("the single keys can be switched off, the others stay", () => {
    const palette = vi.fn();
    const overview = vi.fn();
    function Shell() {
        useShellShortcuts(palette, overview);
        return null;
    }
    render(<Shell />);
    fireEvent.keyDown(document.body, { key: "?" });
    expect(overview).toHaveBeenCalledOnce();

    act(() => writePreference("ui.singleKeys", false));
    fireEvent.keyDown(document.body, { key: "?" });
    fireEvent.keyDown(document.body, { key: "k", ctrlKey: true });
    expect(overview).toHaveBeenCalledOnce();
    expect(palette).toHaveBeenCalledOnce();
    expect([...offered()]).toEqual(["general.palette", "general.server"]);
});
