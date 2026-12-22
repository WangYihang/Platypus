import { act, render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { type Host, listHostPage } from "@/lib/api";

import EnrollmentWaitBanner from "./EnrollmentWaitBanner";

vi.mock("@/lib/api", () => ({ listHostPage: vi.fn() }));

const host = (id: string, first_seen_at: string) => ({ id, hostname: id, first_seen_at }) as Host;
const has = (...items: Host[]) => vi.mocked(listHostPage).mockResolvedValue({ items, total: items.length });
const wait = (ms: number) => act(() => vi.advanceTimersByTimeAsync(ms));

describe("<EnrollmentWaitBanner>", () => {
    beforeEach(() => vi.useFakeTimers());
    afterEach(() => vi.useRealTimers());
    const show = async (url = "/?await=enroll") => {
        render(
            <MemoryRouter initialEntries={[url]}>
                <EnrollmentWaitBanner projectID="p1" projectSlug="demo" />
            </MemoryRouter>,
        );
        await wait(0);
    };

    it("names the host that is newer than those there at the start", async () => {
        has(host("old", "2026-01-02T00:00:00Z"));
        await show();
        expect(screen.getByText("Waiting for an agent to enroll")).toBeInTheDocument();
        // One went away, so an older one is on the page now: not new.
        has(host("older", "2026-01-01T00:00:00Z"));
        await wait(3000);
        expect(screen.getByText("Waiting for an agent to enroll")).toBeInTheDocument();
        has(host("web-1", "2026-01-03T00:00:00Z"), host("old", "2026-01-02T00:00:00Z"));
        await wait(3000);
        expect(screen.getByText("Agent web-1 enrolled")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Open host" })).toHaveAttribute(
            "href",
            expect.stringMatching(/^\/projects\/demo\/hosts\/web-1/),
        );
    });

    it("sees the first host of a project, and stops promising after a while", async () => {
        has();
        await show();
        await wait(93_000);
        expect(screen.getByText("Still waiting for an agent")).toBeInTheDocument();
        has(host("web-1", "2026-01-03T00:00:00Z"));
        await wait(3000);
        expect(screen.getByText("Agent web-1 enrolled")).toBeInTheDocument();
    });

    it("asks nothing unless the page was opened to wait", async () => {
        vi.mocked(listHostPage).mockClear();
        await show("/");
        await wait(6000);
        expect(listHostPage).not.toHaveBeenCalled();
    });
});
