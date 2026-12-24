import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { ActivityItem } from "@/lib/api";
import { nth } from "@/lib/list";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    listProjectActivities: vi.fn(),
}));

import { listProjectActivities } from "../lib/api";
import ActivitiesPage from "./ActivitiesPage";

const PAUSE_MS = 250;

const list = vi.mocked(listProjectActivities);

// q values the page has asked the server for, in order.
const searched = () => list.mock.calls.map(([, opts]) => opts?.q);

function renderPage(url = "/") {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <ActivitiesPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

// Lets timers and the promises they resolve run inside act().
async function advance(ms: number) {
    await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
    });
}

// Local wall-clock times, so the expected "10:01–10:05" holds in any TZ.
const FIRST = new Date(2026, 2, 1, 10, 1, 0).toISOString();
const LAST = new Date(2026, 2, 1, 10, 5, 30).toISOString();
const ITEM = {
    id: 1,
    at: FIRST,
    first_at: FIRST,
    last_at: FIRST,
    count: 1,
    project_id: "p1",
    actor_type: "user",
    actor_user: "0b7c2f52-6c1e-4a53-9f0e-2f6f0f1c9a11",
    actor_name: "alice",
    category: "file",
    action: "file.list",
    target_type: "agent",
    target_id: "h1",
    outcome: "success",
    request_id: "req-1",
} satisfies ActivityItem;

describe("<ActivitiesPage>", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        list.mockReset();
        list.mockImplementation(async (_, opts) => (opts?.q ? { items: [], total: 0 } : { items: [ITEM], total: 1 }));
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it("waits for a pause in typing before searching, then sends one request", async () => {
        renderPage();
        await advance(0);
        expect(searched()).toEqual([""]);

        const box = screen.getByPlaceholderText("Search action / target / meta");
        for (const v of ["p", "pa", "pas", "pass"]) {
            fireEvent.change(box, { target: { value: v } });
            await advance(100);
        }
        // 100ms after the last keystroke: still nothing sent.
        expect(searched()).toEqual([""]);

        await advance(PAUSE_MS - 100);
        expect(searched()).toEqual(["", "pass"]);

        await advance(PAUSE_MS * 3);
        expect(searched()).toEqual(["", "pass"]);
    });

    it("clears the search at once", async () => {
        renderPage();
        const box = screen.getByPlaceholderText("Search action / target / meta");
        fireEvent.change(box, { target: { value: "exec" } });
        await advance(PAUSE_MS);
        expect(searched().at(-1)).toBe("exec");

        await advance(0);
        fireEvent.click(screen.getByRole("button", { name: "Clear filters" }));
        await advance(0);
        expect(searched().at(-1)).toBe("");
    });

    it("calls the actor by name, and by a short ID once deleted", async () => {
        const gone = "5c861924-5291-4c79-9293-731251d79272";
        list.mockResolvedValue({
            items: [
                ITEM,
                { ...ITEM, id: 2, actor_user: gone, actor_name: gone },
                { ...ITEM, id: 3, actor_type: "system", actor_user: "", actor_name: "system" },
            ],
            total: 3,
        });
        renderPage();
        await advance(0);
        expect(screen.getByText("alice")).toBeInTheDocument();
        expect(screen.getByTitle(gone)).toHaveTextContent("5c861924…");
        expect(screen.getByText("system")).toBeInTheDocument();

        fireEvent.click(nth(screen.getAllByRole("button", { name: "Details" }), 0));
        expect(screen.getByText(ITEM.actor_user)).toBeInTheDocument();
    });

    it("shows the command of an event: all of it, or that it is shortened", async () => {
        const meta = { command: "sh", args: ["-c", "curl a…"] };
        list.mockResolvedValue({
            items: [
                { ...ITEM, meta, full_command: "sh -c 'curl a | b'" },
                { ...ITEM, id: 2, meta, full_command_hidden: true },
                { ...ITEM, id: 3, meta: { path: "/etc" } },
            ],
            total: 3,
        });
        renderPage();
        await advance(0);
        for (const button of screen.getAllByRole("button", { name: "Details" })) fireEvent.click(button);
        const [all, short, ...rest] = screen.getAllByRole("region", { name: "Command" });
        expect(rest).toHaveLength(0);
        expect(within(all!).getByText("sh -c 'curl a | b'")).toBeInTheDocument();
        expect(within(all!).getByRole("button", { name: "Copy" })).toBeInTheDocument();
        expect(within(all!).queryByText(/shortened/)).toBeNull();
        expect(within(short!).getByText("sh -c 'curl a…'")).toBeInTheDocument();
        expect(within(short!).getByText(/you need the permission inventory:history/)).toBeInTheDocument();
    });

    it("shows a capped total as 10,000+", async () => {
        list.mockResolvedValue({ items: [ITEM], total: 10000, total_capped: true });
        renderPage();
        await advance(0);
        expect(screen.getByText("10,000+ events")).toBeInTheDocument();
    });

    it("asks the server for what the URL filters by", async () => {
        renderPage("/?within=24h&category=auth&category=file&source=agent&actor=ada&outcome=denied&scope=all");
        await advance(0);
        const opts = nth(list.mock.calls, 0)[1]!;
        expect(opts).toMatchObject({
            category: ["auth", "file"],
            sources: ["agent"],
            actor: "ada",
            outcome: "denied",
            includeGlobal: true,
            includeTotal: true,
        });
        expect(Date.now() - opts.from!.getTime()).toBeLessThanOrEqual(24 * 3600_000 + 1000);
    });

    it("shows the call count and time range on a coalesced row only", async () => {
        list.mockResolvedValue({
            items: [
                { ...ITEM, count: 12, first_at: FIRST, last_at: LAST },
                { ...ITEM, id: 2, action: "command.exec", count: 1, first_at: FIRST, last_at: FIRST },
                { ...ITEM, id: 3, action: "file.stat" }, // older server: no count fields
            ],
            total: 3,
        });
        renderPage();
        await advance(0);
        const badge = screen.getByTestId("activity-coalesced");
        expect(badge).toHaveTextContent("×12, 10:01–10:05");
        expect(badge.getAttribute("title")).toMatch(/12 identical reads between 10:01 and 10:05/);
        const row = badge.closest("tr")!;
        expect(within(row).getByText("file.list")).toBeInTheDocument();

        fireEvent.click(within(row).getByRole("button", { name: "Details" }));
        expect(screen.getByText("req-1")).toBeInTheDocument();
        expect(screen.getByText("Calls").nextSibling).toHaveTextContent("12");
    });
});
