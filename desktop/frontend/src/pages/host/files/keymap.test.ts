// @vitest-environment jsdom
import { describe, expect, it } from "vitest";

import { shouldSkipBrowserShortcut } from "./keymap";

// Shortcuts are off in inputs, in CodeMirror, which is a contenteditable, and while the
// editor is open. Backspace in it once left the folder.

function el(tag: string, attrs: Record<string, string> = {}): HTMLElement {
    const node = document.createElement(tag);
    for (const [k, v] of Object.entries(attrs)) {
        node.setAttribute(k, v);
    }
    return node;
}

describe("shouldSkipBrowserShortcut", () => {
    it("skips for <input>", () => {
        const target = el("input");
        expect(shouldSkipBrowserShortcut(target, false)).toBe(true);
    });

    it("skips for <textarea>", () => {
        const target = el("textarea");
        expect(shouldSkipBrowserShortcut(target, false)).toBe(true);
    });

    it("skips for contenteditable elements", () => {
        const target = el("div", { contenteditable: "true" });
        expect(shouldSkipBrowserShortcut(target, false)).toBe(true);
    });

    it("skips for role=textbox", () => {
        const target = el("div", { role: "textbox" });
        expect(shouldSkipBrowserShortcut(target, false)).toBe(true);
    });

    it("skips for descendants of a CodeMirror editor", () => {
        const editor = el("div", { class: "cm-editor" });
        const inner = el("span");
        editor.appendChild(inner);
        document.body.appendChild(editor);
        expect(shouldSkipBrowserShortcut(inner, false)).toBe(true);
        document.body.removeChild(editor);
    });

    it("does NOT skip for a plain div", () => {
        const target = el("div");
        expect(shouldSkipBrowserShortcut(target, false)).toBe(false);
    });

    it("skips for ANYTHING when an editor is open", () => {
        const target = el("div");
        expect(shouldSkipBrowserShortcut(target, true)).toBe(true);
    });

    it("returns false for null target without an open editor", () => {
        expect(shouldSkipBrowserShortcut(null, false)).toBe(false);
    });
});
