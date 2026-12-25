// @vitest-environment jsdom
import { fireEvent, render } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { SHORTCUTS, type ShortcutID, keyLabels, offered, pressed, useShortcuts } from "@/lib/shortcuts";
import en from "@/i18n/locales/en-US/shortcuts.json";
import zh from "@/i18n/locales/zh-CN/shortcuts.json";
import guideEn from "../../../../../docs/keyboard.md?raw";
import guideZh from "../../../../../docs/zh/keyboard.md?raw";

const key = (over: KeyboardEventInit) => new KeyboardEvent("keydown", over);

it("the overview has a text for every shortcut, and none besides", () => {
    const named = Object.entries(en.names).flatMap(([group, texts]) => Object.keys(texts).map((name) => `${group}.${name}`));
    expect(named.toSorted()).toEqual(Object.keys(SHORTCUTS).toSorted());
});

it.each([["English", guideEn, en], ["Chinese", guideZh, zh]] as const)("the guide in %s has the same shortcuts", (_, guide, { names }) => {
    const rows = Object.entries(names).flatMap(([group, texts]) =>
        Object.entries(texts).map(([name, text]) => {
            const keys = keyLabels(`${group}.${name}` as ShortcutID).map((k) => (k.includes("`") ? `\`\` ${k} \`\`` : `\`${k}\``));
            return `| ${text} | ${keys.join(" ")} |`;
        }),
    );
    expect(rows.filter((row) => !guide.includes(row))).toEqual([]);
});

describe("the keys of a shortcut", () => {
    it.each<[ShortcutID, KeyboardEventInit, boolean]>([
        ["general.palette", { key: "k", ctrlKey: true }, true],
        ["general.palette", { key: "K", ctrlKey: true }, true], // Caps Lock
        ["general.palette", { key: "k", ctrlKey: true, shiftKey: true }, false],
        ["general.palette", { key: "k" }, false],
        ["general.search", { key: "/", shiftKey: true }, true], // a German keyboard
        ["general.search", { key: "/", ctrlKey: true }, false],
        ["general.server", { key: "&", code: "Digit1", altKey: true }, true], // a French one
        ["general.server", { key: "0", code: "Digit0", altKey: true }, false],
        ["map.zoomIn", { key: "+" }, true],
        ["list.select", { key: " " }, true],
    ])("%s with %o: %s", (id, over, fits) => {
        expect(pressed(key(over), id)).toBe(fits);
    });

    it("are written as on the keyboard", () => {
        expect((["general.palette", "files.back", "general.server", "map.zoomIn"] as const).map(keyLabels)).toEqual([["Ctrl+K"], ["Alt+←"], ["Alt+1–9"], ["+", "="]]);
    });
});

describe("a handler", () => {
    const up = vi.fn();
    const palette = vi.fn();
    const terminal = vi.fn();
    function Page() {
        useShortcuts({ "files.up": up, "general.palette": palette, "general.terminal": terminal, "files.rename": undefined });
        return (
            <>
                <main />
                <input />
                <div className="xterm"><textarea /></div>
                <div role="dialog"><p /></div>
            </>
        );
    }
    beforeEach(() => [up, palette, terminal].forEach((f) => f.mockClear()));

    it.each([
        ["main", [1, 1, 1]],
        ["input", [0, 1, 1]],
        ["p", [0, 1, 1]], // in a dialog
    ])("in %s", (where, calls) => {
        const { container } = render(<Page />);
        const target = container.querySelector(where)!;
        fireEvent.keyDown(target, { key: "Backspace" });
        fireEvent.keyDown(target, { key: "k", ctrlKey: true });
        fireEvent.keyDown(target, { key: "`", ctrlKey: true });
        expect([up, palette, terminal].map((f) => f.mock.calls.length)).toEqual(calls);
    });

    it("is offered while its page is there", () => {
        const { unmount } = render(<Page />);
        expect([...offered()]).toEqual(["files.up", "general.palette", "general.terminal"]);
        unmount();
        expect(offered().size).toBe(0);
    });
});
