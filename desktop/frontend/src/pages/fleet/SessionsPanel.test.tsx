import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { SessionRow } from "@/lib/api";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listHosts: vi.fn(async () => []),
    listProjectSessions: vi.fn(),
}));

import { listProjectSessions } from "@/lib/api";
import SessionsPanel from "./SessionsPanel";

const list = vi.mocked(listProjectSessions);
const row = (id: string) =>
    ({ id, host_id: "h1", ingress_addr: "in:1", connected_at: "2026-01-01T00:00:00Z" }) as SessionRow;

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

    it("loads further pages", async () => {
        expect(await screen.findByText("1+ live")).toBeInTheDocument();
        fireEvent.click(screen.getByTestId("load-more"));
        expect(await screen.findByText(/^second-page-row/)).toBeInTheDocument();
        expect(screen.getByText("2 live")).toBeInTheDocument();
        expect(screen.queryByTestId("load-more")).toBeNull();
    });

    it("searches on the server", async () => {
        await screen.findByText("1+ live");
        fireEvent.change(screen.getByPlaceholderText("Search session, host, user"), { target: { value: " web " } });
        await waitFor(() => expect(screen.getByText(/^match-from-page/)).toBeInTheDocument());
        expect(list).toHaveBeenLastCalledWith("p1", { live: true, q: "web", cursor: undefined });
        expect(screen.getByText("1 matching")).toBeInTheDocument();
    });
});
