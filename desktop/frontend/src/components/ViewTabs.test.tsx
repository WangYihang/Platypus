import { expect, it, vi } from "vitest";
import { render } from "@testing-library/react";

import ViewTabs from "./ViewTabs";

it("scrolls the chosen tab into view, at first and when it changes", () => {
    const shown: (string | null)[] = [];
    const spy = vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) {
        shown.push(this.textContent);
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
    rerender(tabs("b"));
    rerender(tabs("a"));
    expect(shown).toEqual(["Last", "First"]);
    spy.mockRestore();
});
