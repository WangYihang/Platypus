import { expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";

import ViewTabs from "./ViewTabs";

it("scrolls the row to the chosen tab, at first and when it changes, and nothing around it", () => {
    const page = vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(() => {});
    // A row of 100, with tabs of 80 in it.
    vi.spyOn(Element.prototype, "getBoundingClientRect").mockImplementation(function (this: Element) {
        const row = this.closest("[role=tablist]")!;
        const at = this === row ? 0 : [...row.children].indexOf(this) * 80 - row.scrollLeft;
        return { left: at, right: at + (this === row ? 100 : 80) } as DOMRect;
    });
    const tabs = (value: string) => (
        <ViewTabs
            value={value}
            onChange={() => {}}
            options={[
                { value: "a", label: "First" },
                { value: "b", label: "Last" },
            ]}
        />
    );
    const { rerender } = render(tabs("b"));
    const row = screen.getByRole("tablist");
    expect(row.scrollLeft).toBe(63);
    rerender(tabs("a"));
    expect(row.scrollLeft).toBeLessThanOrEqual(0);
    expect(page).not.toHaveBeenCalled();
    vi.restoreAllMocks();
});
