import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";

import RelativeTime from "./RelativeTime";

describe("RelativeTime", () => {
    it("renders a <time> with the relative text and absolute title", () => {
        const iso = new Date(Date.now() - 2 * 60 * 60 * 1000).toISOString(); // ~2h ago
        render(<RelativeTime value={iso} />);
        const el = screen.getByText(/ago$/);
        expect(el.tagName.toLowerCase()).toBe("time");
        expect(el.getAttribute("datetime")).toBe(iso);
        expect(el.getAttribute("title")).toContain("(UTC)");
    });

    it("reads 'just now' when online, ignoring a stale last_seen_at", () => {
        const stale = new Date(Date.now() - 5 * 24 * 3600 * 1000).toISOString();
        render(<RelativeTime value={stale} online />);
        expect(screen.getByText("just now").tagName.toLowerCase()).toBe("time");
    });

    it("renders an em dash and no dateTime for missing input", () => {
        render(<RelativeTime value={null} />);
        const el = screen.getByText("—");
        expect(el.getAttribute("datetime")).toBeNull();
        expect(el.getAttribute("title")).toBe("—");
    });
});
