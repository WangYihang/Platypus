// @vitest-environment jsdom
import { act, renderHook } from "@testing-library/react";
import { describe, expect, it } from "vitest";

import { useShowMore } from "./showMore";

describe("useShowMore", () => {
    const items = Array.from({ length: 250 }, (_, i) => i);

    it("shows a window and grows it by a step", () => {
        const { result } = renderHook(() => useShowMore(items, "", 100));
        expect(result.current.visible).toHaveLength(100);
        expect(result.current.remaining).toBe(150);
        act(() => result.current.more());
        expect(result.current.visible).toHaveLength(200);
        act(() => result.current.more());
        expect(result.current.visible).toHaveLength(250);
        expect(result.current.remaining).toBe(0);
    });

    it("starts again from the first window when the key changes", () => {
        const { result, rerender } = renderHook(({ key }) => useShowMore(items, key, 100), {
            initialProps: { key: "a" },
        });
        act(() => result.current.more());
        expect(result.current.visible).toHaveLength(200);
        rerender({ key: "b" });
        expect(result.current.visible).toHaveLength(100);
    });
});
