import { describe, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { Host, Project } from "@/lib/api";

const host = (id: string, approval_status: Host["approval_status"], online: boolean) =>
    ({ id, hostname: id, approval_status, online }) as Host;

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    getServerInfo: vi.fn(async () => ({ public_addr: "s:9443" })),
    // The pending host claims to be online, as an old server says it.
    listHosts: vi.fn(async () => [host("a", "approved", true), host("b", "approved", false), host("c", "pending", true)]),
    getSessionStats: vi.fn(async () => ({
        since: "2026-01-01T00:00:00Z",
        total: 4321,
        live: 1234,
        hourly: [{ start: "2026-01-01T00:00:00Z", count: 4321 }],
        top_hosts: [{ host_id: "a", hostname: "a", alias: "", count: 4000 }],
    })),
    listProjectSessions: vi.fn(async () => ({ items: [], next_cursor: "more" })),
}));

import ProjectOverview from "./ProjectOverview";

describe("<ProjectOverview>", () => {
    it("shows the server's session counts and the hosts waiting for approval (#526)", async () => {
        render(
            <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
                <MemoryRouter>
                    <ProjectOverview project={{ id: "p1", slug: "proj", name: "Proj" } as Project} />
                </MemoryRouter>
            </QueryClientProvider>,
        );
        const tile = async (label: string) =>
            within((await screen.findByText(label)).closest('[data-testid="metric-card"]') as HTMLElement);
        expect((await tile("Live sessions")).getByText("1234")).toBeInTheDocument();
        expect((await tile("Online now")).getByText("1 of 2 hosts reachable")).toBeInTheDocument();
        const pending = await tile("Pending approval");
        expect(pending.getByText("1")).toBeInTheDocument();
        expect(pending.getByRole("link")).toHaveAttribute("href", "/projects/proj/hosts/enrollment/approvals");
    });
});
