// @vitest-environment jsdom
import { expect, it } from "vitest";

import { pressesControl } from "./keymap";

const inside = (html: string) => {
    document.body.innerHTML = html;
    return document.querySelector("i");
};

it("leaves Enter and Space to a button, but not to a tile, which stands for its file", () => {
    expect(pressesControl(inside("<button><i></i></button>"))).toBe(true);
    expect(pressesControl(inside('<button data-entry-name="a.txt"><i></i></button>'))).toBe(false);
    expect(pressesControl(inside("<div><i></i></div>"))).toBe(false);
});
