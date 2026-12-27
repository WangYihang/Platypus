import { ApiError } from "@/lib/apiError";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { HostPlace, Project } from "@/lib/api";

const api = vi.hoisted(() => ({ role: "viewer" as string, authJSON: vi.fn(), failing: "", places: [] as HostPlace[] }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(api.role) };
});
vi.mock("@/lib/auth", async (orig) => ({
    ...(await orig<typeof import("@/lib/auth")>()),
    authJSON: api.authJSON,
    authJSONRevalidated: api.authJSON,
    getSessionUser: () => ({ id: "me", role: "viewer" }),
}));

import RefreshButton from "@/components/RefreshButton";
import { TooltipProvider } from "@/components/ui/tooltip";

import ProjectOverview from "./ProjectOverview";

const ANSWERS: Record<string, () => unknown> = {
    members: () => ({ members: [{ user_id: "me", role: api.role }] }),
    "hosts/summary": () => ({
        approved: 3, online: 2, waiting: 0, offline: 1, recently_offline: 0, recently_offline_days: 7, pending: 1,
        recently_offline_hosts: [], pending_hosts: [{ id: "h9", hostname: "new", alias: "", last_seen_at: "2026-01-01T00:00:00Z" }],
    }),
    "hosts/places": () => ({ places: api.places, no_address: { hosts: 3, online: 2, alerts: 0 }, unknown: { hosts: 0, online: 0, alerts: 0 }, through_others: 0, database: true }),
    "security-findings/summary": () => ({ critical: 0, high: 0, hosts: 0, categories: [], scanned_hosts: 3 }),
    problems: () => ({
        problems: [], counts: { critical: 0, high: 0, medium: 0, low: 0, info: 0 }, kinds: {}, hosts: 0, expected: 0, can_mark: false,
        coverage: [], all_kinds: ["hardware"],
    }),
    "alerts/summary": () => ({ open: 0, by_severity: {}, failing_channels: 0 }),
    "agent_upgrades/summary": () => ({ hosts: [] }),
    "plugins/updates": () => ({ plugins: [] }),
    "sessions/stats": () => ({
        since: "2026-01-01T00:00:00Z",
        total: 4321,
        live: 1234,
        hourly: [{ start: "2026-01-01T00:00:00Z", count: 4321 }],
        top_hosts: [{ host_id: "h1", hostname: "web", alias: "", count: 4000 }],
        recent: [{ session_id: "s", host_id: "h1", hostname: "web", alias: "", closed: true, at: "2026-01-01T00:00:00Z" }],
    }),
};

function open(role: string, failing = "") {
    api.role = role;
    api.failing = failing;
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false, staleTime: 30_000 } } })}>
            <TooltipProvider>
                <MemoryRouter>
                    <RefreshButton />
                    <ProjectOverview project={{ id: "p1", slug: "proj", name: "Proj" } as Project} />
                </MemoryRouter>
            </TooltipProvider>
        </QueryClientProvider>,
    );
    return screen.findByRole("region", { name: "Needs attention" });
}

beforeEach(() => {
    api.places = [];
    api.authJSON.mockReset();
    api.authJSON.mockImplementation(async (url: string) => {
        if (url === "/api/v1/info") return { public_addr: "s:9443" };
        const path = url.replace("/api/v1/projects/p1/", "").replace(/\?.*/, "");
        if (path === api.failing) throw new ApiError(500, "boom");
        const answer = ANSWERS[path];
        if (!answer) throw new Error(`unexpected request ${url}`);
        return answer();
    });
});

describe("<ProjectOverview>", () => {
    it("shows a viewer the server's counts and asks nothing an admin may", async () => {
        const top = await open("viewer");
        expect(await within(top).findByText("Nothing needs attention")).toBeInTheDocument();
        expect(within(top).getByText(/1 host has been offline for more than 7 days/)).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: "Enroll agent" })).toBeNull();
        const fleet = within(screen.getByRole("region", { name: "Fleet" }));
        expect(fleet.getByText("2 of 3 hosts")).toBeInTheDocument();
        expect(await fleet.findByText("1234")).toBeInTheDocument();
        expect(screen.getByText("4321 new, by hour")).toBeInTheDocument();
        const asked = api.authJSON.mock.calls.map(([url]) => url as string);
        expect(asked.filter((u) => /agent_upgrades|plugins/.test(u))).toEqual([]);
    });

    it("sends an admin to the waiting host", async () => {
        const top = await open("admin");
        expect(await within(top).findByRole("link", { name: "Review host" })).toHaveAttribute(
            "href",
            "/projects/proj/hosts/enrollment/approvals",
        );
        expect(screen.getByRole("link", { name: "Enroll agent" })).toHaveAttribute("href", "/projects/proj/hosts?enroll=1");
    });

    it("does not call it all clear, or show 0, when a source failed", async () => {
        const top = await open("viewer", "security-findings/summary");
        expect(await within(top).findByText("Could not load security findings")).toBeInTheDocument();
        expect(await within(top).findByText("Nothing else needs attention.")).toBeInTheDocument();
        expect(within(top).queryByText("Nothing needs attention")).toBeNull();

        api.failing = "";
        await userEvent.click(within(top).getByRole("button", { name: "Retry" }));
        expect(await within(top).findByText("Nothing needs attention")).toBeInTheDocument();
    });

    it("says so where the sessions could not be loaded", async () => {
        await open("viewer", "sessions/stats");
        await waitFor(() => expect(screen.getAllByRole("alert")).toHaveLength(3));
        expect(within(screen.getByRole("region", { name: "Fleet" })).getByText("Could not load")).toBeInTheDocument();
    });

    it("loads everything it shows again with the top bar's button, the map but not the graph behind it", async () => {
        // Hosts in one place or none are shown as the graph, so these are in two.
        api.places = ["Berlin", "Hamburg"].map((city, i) => ({
            id: `DE|${city}`, country: "Germany", country_code: "DE", city, precision: "city", lat: 52 + i, lon: 13 - i, hosts: 2, online: 2, alerts: 0,
        }));
        await open("admin");
        const asked = () => api.authJSON.mock.calls.map(([url]) => (url as string).replace(/\?.*/, "")).sort();
        // The map's code is loaded first, which a busy machine stretches.
        await screen.findByRole("region", { name: "Places" }, { timeout: 4000 });
        expect(asked()).toContain("/api/v1/projects/p1/hosts/places");
        await waitFor(() => expect(screen.getByRole("button", { name: "Refresh" })).not.toHaveAttribute("aria-busy"));
        const first = asked();
        api.authJSON.mockClear();
        await userEvent.click(screen.getByRole("button", { name: "Refresh" }));
        await waitFor(() => expect(asked()).toEqual(first));
        expect(first.filter((url) => url.endsWith("/topology"))).toEqual([]);
    });
});
