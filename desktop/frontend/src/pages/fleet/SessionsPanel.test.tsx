import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { SessionRow } from "@/lib/api";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listProjectSessions: vi.fn(),
}));

import { listProjectSessions } from "@/lib/api";
import SessionsPanel from "./SessionsPanel";

const list = vi.mocked(listProjectSessions);
const row = (id: string) =>
    ({ id, host_id: "h1", host_name: "web-1", ingress_addr: "in:1", connected_at: "2026-01-01T00:00:00Z" }) as SessionRow;

// Sessions are paged and searched on the server, so neither stops at
// the rows loaded first (#526).
describe("<SessionsPanel>", () => {
    beforeEach(() => {
        list.mockReset();
        list.mockImplementation(async (_pid, opts = {}) => {
            if (opts.q) return { items: [row("match-from-page-9")] };
            if (opts.cursor) return { items: [row("second-page-row")] };
            return { items: [row("first-page-row")], next_cursor: "c1" };
        });
        render(
            <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                <MemoryRouter>
                    <SessionsPanel />
                </MemoryRouter>
            </QueryClientProvider>,
        );
    });

    it("loads further pages and counts honestly", async () => {
        expect(await screen.findByText("1+ sessions")).toBeInTheDocument();
        fireEvent.click(screen.getByTestId("load-more"));
        expect(await screen.findByText("second-page-row")).toBeInTheDocument();
        expect(screen.getByText("2 sessions")).toBeInTheDocument();
        expect(screen.queryByTestId("load-more")).toBeNull();
        expect(screen.getAllByRole("link", { name: "web-1" })).toHaveLength(2);
    });

    it("searches, filters and sorts on the server", async () => {
        await screen.findByText("1+ sessions");
        fireEvent.change(screen.getByRole("searchbox", { name: "Search session, host, user" }), {
            target: { value: " web " },
        });
        expect(await screen.findByText("match-from-page-9")).toBeInTheDocument();
        expect(screen.getByText("1 session")).toBeInTheDocument();

        await userEvent.click(screen.getByRole("button", { name: "Status" }));
        await userEvent.click(screen.getByRole("menuitemcheckbox", { name: "Live" }));
        await userEvent.keyboard("{Escape}");
        await userEvent.click(screen.getByRole("button", { name: "Connected" }));
        await waitFor(() =>
            expect(list).toHaveBeenLastCalledWith(
                "p1",
                expect.objectContaining({ live: true, q: "web", sort: "connected_at", desc: false, cursor: undefined }),
            ),
        );
    });
});
