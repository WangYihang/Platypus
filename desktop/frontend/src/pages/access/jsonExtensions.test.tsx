import { afterEach, expect, it } from "vitest";
import { EditorState } from "@codemirror/state";
import { EditorView } from "@codemirror/view";

import { accessExtensions } from "./jsonExtensions";

let view: EditorView | undefined;
afterEach(() => view?.destroy());

const editor = (doc: string, notes: Map<number, string[]>) =>
    (view = new EditorView({ state: EditorState.create({ doc, extensions: accessExtensions("the text", notes, [{ label: "hosts:read" }]) }) }));

it("marks a line and says below it what is wrong", () => {
    const { dom } = editor('{\n"a": 1\n}', new Map([[2, ["<b>first</b>", "second"]], [9, ["of an earlier text"]]]));
    expect([...dom.querySelectorAll(".cm-access-line")].map((l) => l.textContent)).toEqual(['"a": 1']);
    // Text of a document is never HTML.
    expect([...dom.querySelectorAll(".cm-access-note > div")].map((l) => l.textContent)).toEqual(["<b>first</b>", "second"]);
    expect(dom.querySelector(".cm-content")).toHaveAttribute("aria-label", "the text");
});
