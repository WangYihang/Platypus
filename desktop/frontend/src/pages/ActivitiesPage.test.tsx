import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

import { TooltipProvider } from "@/components/ui/tooltip";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    listProjectActivities: vi.fn(),
}));

import { listProjectActivities } from "../lib/api";
import ActivitiesPage, { ACTIVITY_SEARCH_DEBOUNCE_MS } from "./ActivitiesPage";

const list = vi.mocked(listProjectActivities);

// q values the page has asked the server for, in order.
const searched = () => list.mock.calls.map(([, opts]) => opts?.q);

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <TooltipProvider>
                <ActivitiesPage />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

// Lets timers and the promises they resolve run inside act().
async function advance(ms: number) {
    await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
    });
}

describe("<ActivitiesPage> search", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        list.mockReset();
        list.mockResolvedValue({ items: [], total: 0 });
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it("waits for a pause in typing before searching, then sends one request", async () => {
        renderPage();
        await advance(0);
        expect(searched()).toEqual([undefined]);

        const box = screen.getByPlaceholderText("Search action / target / meta");
        for (const v of ["p", "pa", "pas", "pass"]) {
            fireEvent.change(box, { target: { value: v } });
            await advance(100);
        }
        // 100ms after the last keystroke: still nothing sent.
        expect(searched()).toEqual([undefined]);

        await advance(ACTIVITY_SEARCH_DEBOUNCE_MS - 100);
        expect(searched()).toEqual([undefined, "pass"]);

        await advance(ACTIVITY_SEARCH_DEBOUNCE_MS * 3);
        expect(searched()).toEqual([undefined, "pass"]);
    });

    it("clears the search at once", async () => {
        renderPage();
        const box = screen.getByPlaceholderText("Search action / target / meta");
        fireEvent.change(box, { target: { value: "exec" } });
        await advance(ACTIVITY_SEARCH_DEBOUNCE_MS);
        expect(searched().at(-1)).toBe("exec");

        fireEvent.change(box, { target: { value: "" } });
        await advance(0);
        expect(searched().at(-1)).toBeUndefined();
    });

    it("shows a capped total as 10,000+", async () => {
        list.mockResolvedValue({ items: [], total: 10000, total_capped: true });
        renderPage();
        await advance(0);
        expect(screen.getByText(`${(10000).toLocaleString()}+ events`)).toBeInTheDocument();
    });
});
