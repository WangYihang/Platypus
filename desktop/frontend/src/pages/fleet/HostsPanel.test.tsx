import { describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, useLocation } from "react-router-dom";

import type { Host } from "../../lib/api";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("../../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));

const hosts: Host[] = [
    { name: "alpha", tags: [{ key: "env", value: "prod" }, { key: "role", value: "dc" }] },
    { name: "beta", tags: [{ key: "env", value: "prod" }] },
    { name: "gamma", tags: [{ key: "env", value: "dev" }] },
].map(
    (h) =>
        ({
            id: h.name,
            project_id: "p1",
            fingerprint: "fp",
            fingerprint_fallback: false,
            hostname: h.name,
            first_seen_at: "2026-01-01T00:00:00Z",
            last_seen_at: "2026-01-01T00:00:00Z",
            online: true,
            approval_status: "approved",
            tags: h.tags,
        }) as Host,
);

vi.mock("../../lib/api", async (orig) => ({
    ...(await orig<typeof import("../../lib/api")>()),
    listHosts: vi.fn(async () => hosts),
    getAgentUpgradeSummary: vi.fn().mockResolvedValue({ latest_agent_version: "", hosts: [] }),
}));

import HostsPanel from "./HostsPanel";

function Search() {
    const loc = useLocation();
    return <div data-testid="search">{loc.pathname + loc.search}</div>;
}

function renderPanel(url: string) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <HostsPanel />
                <Search />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

const shown = () =>
    ["alpha", "beta", "gamma"].filter((n) => screen.queryByText(n, { selector: "span.font-medium" }));

// The table view filters by the ?tag= filters in the URL (#503), shows
// each host's tags, and clicking a tag chip adds it as a filter.
describe("<HostsPanel> tag filter", () => {
    it("keeps the hosts carrying every tag in the URL", async () => {
        renderPanel("/?tag=env=prod");
        await waitFor(() => expect(shown()).toEqual(["alpha", "beta"]));
        expect(screen.getByText(/2 of 3 total/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Remove tag filter env=prod" })).toBeInTheDocument();
    });

    it("adds a filter when a tag chip is clicked, without opening the host", async () => {
        renderPanel("/?tag=env=prod");
        await waitFor(() => expect(shown()).toEqual(["alpha", "beta"]));
        fireEvent.click(screen.getByRole("button", { name: "role=dc" }));
        await waitFor(() => expect(shown()).toEqual(["alpha"]));
        expect(screen.getByTestId("search").textContent).toBe("/?tag=env%3Dprod&tag=role%3Ddc");

        fireEvent.click(screen.getByRole("button", { name: "Remove tag filter env=prod" }));
        fireEvent.click(screen.getByRole("button", { name: "Remove tag filter role=dc" }));
        await waitFor(() => expect(shown()).toEqual(["alpha", "beta", "gamma"]));
    });

    it("says no host matches when none carries all the tags", async () => {
        renderPanel("/?tag=env=dev&tag=role");
        await waitFor(() => expect(screen.getByText(/carries all of: env=dev, role/)).toBeInTheDocument());
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
    });

    it("offers bulk actions on the filtered hosts only while a tag filter is active (#502)", async () => {
        renderPanel("/");
        await waitFor(() => expect(shown()).toEqual(["alpha", "beta", "gamma"]));
        expect(screen.queryByTestId("bulk-actions")).toBeNull();
        fireEvent.click(screen.getAllByRole("button", { name: "env=prod" })[0]);
        await waitFor(() => expect(screen.getByTestId("bulk-actions").textContent).toBe("Bulk actions (2)"));
    });
});

// A large fleet renders a window of rows at a time (#518); the filter
// and bulk actions still see every host.
describe("<HostsPanel> large fleet", () => {
    it("renders the first 100 hosts and shows more on demand", async () => {
        const { listHosts } = await import("../../lib/api");
        const many = Array.from({ length: 250 }, (_, i) => ({
            ...hosts[0],
            id: `h${i}`,
            hostname: `host-${String(i).padStart(3, "0")}`,
            tags: [],
        }));
        vi.mocked(listHosts).mockResolvedValueOnce(many);
        renderPanel("/");
        await waitFor(() => expect(screen.getByText("host-099")).toBeInTheDocument());
        expect(screen.queryByText("host-100")).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "Show more (150 more)" }));
        await waitFor(() => expect(screen.getByText("host-199")).toBeInTheDocument());
        fireEvent.click(screen.getByRole("button", { name: "Show more (50 more)" }));
        await waitFor(() => expect(screen.getByText("host-249")).toBeInTheDocument());
        expect(screen.queryByTestId("load-more")).toBeNull();
    });
});

describe("<HostsPanel> pending hosts (#526)", () => {
    it("lists them first, marked, and out of the online count", async () => {
        const { listHosts } = await import("../../lib/api");
        vi.mocked(listHosts).mockResolvedValueOnce([hosts[0], { ...hosts[1], approval_status: "pending" }]);
        renderPanel("/");
        await waitFor(() => expect(screen.getByText("2 total · 1 online · 1 pending approval")).toBeInTheDocument());
        const rows = screen.getAllByRole("row").slice(1);
        expect(rows[0]).toHaveTextContent(/beta.*Pending approval/);
        expect(rows[1]).toHaveTextContent("alpha");
        expect(rows[1]).not.toHaveTextContent("Pending approval");
    });
});
