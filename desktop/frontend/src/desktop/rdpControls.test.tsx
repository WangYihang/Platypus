import { expect, it, vi } from "vitest";

import { Controls } from "./rdpControls";

it("keeps the keys of the desktop from the shortcuts of the page", () => {
    const canvas = document.createElement("canvas");
    document.body.append(canvas);
    const [page, sent] = [vi.fn(), vi.fn()];
    window.addEventListener("keydown", page);
    new Controls(canvas).control(sent);
    canvas.dispatchEvent(new KeyboardEvent("keydown", { code: "KeyK", key: "k", ctrlKey: true, bubbles: true, cancelable: true }));
    expect(sent).toHaveBeenCalledOnce();
    expect(page).not.toHaveBeenCalled();
    window.removeEventListener("keydown", page);
});
