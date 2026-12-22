import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }),
}));

vi.mock("../lib/queries/hosts", () => ({
    useProjectHosts: () => ({ data: [] }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    searchProjectEnvironment: vi.fn(),
    searchProjectCommandHistory: vi.fn(),
}));

import { envSearchParams, historySearchParams, searchProjectCommandHistory, searchProjectEnvironment } from "../lib/api";
import InventorySearchPage from "./InventorySearchPage";
import { groupByHost } from "./inventory/shared";
import { dayToUnix } from "./inventory/HistorySearchPanel";

const envSearch = vi.mocked(searchProjectEnvironment);
const historySearch = vi.mocked(searchProjectCommandHistory);

function renderAt(url: string) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <InventorySearchPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

describe("<InventorySearchPage>", () => {
    beforeEach(() => {
        envSearch.mockReset();
        historySearch.mockReset();
    });

    it("searches environment variables on submit only and groups matches by host", async () => {
        envSearch.mockResolvedValue({
            matches: [
                { host_id: "h1", hostname: "alpha", source: "process", pid: 7, process: "app", name: "API_TOKEN", value: "[redacted]", collected_at_unix: 1 },
                { host_id: "h2", hostname: "beta", source: "file", path: "/etc/environment", name: "API_TOKEN", value: "[redacted]", collected_at_unix: 1 },
            ],
            hosts_scanned: 2,
            truncated: false,
            limit: 500,
            redaction: "all",
        });
        renderAt("/");
        fireEvent.change(screen.getByLabelText("Variable name"), { target: { value: "token" } });
        expect(envSearch).not.toHaveBeenCalled();
        fireEvent.click(screen.getByRole("button", { name: "Search" }));
        await screen.findByText("alpha");
        expect(envSearch).toHaveBeenCalledWith("p1", expect.objectContaining({ name: "token" }));
        expect(screen.getByText("beta").closest("a")?.getAttribute("href")).toBe("/projects/prod/hosts/h2/environment");
        expect(screen.getByText(/lacks inventory:secrets/)).toBeTruthy();
        expect(screen.getByRole("button", { name: "Export CSV" })).not.toHaveProperty("disabled", true);
    });

    it("explains a missing permission on the history tab", async () => {
        historySearch.mockRejectedValue(new Error('403: {"error":"forbidden","permission":"inventory:history"}'));
        renderAt("/?kind=history");
        expect(screen.getByRole("button", { name: "Export CSV" })).toHaveProperty("disabled", true);
        fireEvent.click(screen.getByRole("button", { name: "Search" }));
        await waitFor(() => expect(screen.getByText(/lacks the inventory:history permission/)).toBeTruthy());
    });

    it("reports entries withheld by a masking policy", async () => {
        historySearch.mockResolvedValue({ entries: [], total: 0, offset: 0, limit: 200, withheld: 2, redaction: "policy" });
        renderAt("/?kind=history");
        fireEvent.change(screen.getByLabelText("Command contains"), { target: { value: "secret" } });
        fireEvent.click(screen.getByRole("button", { name: "Search" }));
        await screen.findByText(/2 on this page hidden/);
        expect(historySearch).toHaveBeenCalledWith("p1", expect.objectContaining({ q: "secret", offset: 0, limit: 200 }));
    });
});

describe("inventory search helpers", () => {
    it("builds query strings without empty filters", () => {
        expect(envSearchParams({ name: " PATH ", exact: true, hosts: ["a", "b"], source: "" }).toString()).toBe(
            "name=PATH&exact=true&host=a&host=b",
        );
        expect(historySearchParams({ q: "curl", since: 10, offset: 0 }).toString()).toBe("q=curl&since=10");
    });

    it("converts date inputs to UTC day bounds", () => {
        expect(dayToUnix("2024-01-02", false)).toBe(1704153600);
        expect(dayToUnix("2024-01-02", true)).toBe(1704239999);
        expect(dayToUnix("", false)).toBeUndefined();
    });

    it("groups rows by host in first-seen order", () => {
        const g = groupByHost([
            { host_id: "b", hostname: "beta" },
            { host_id: "a", hostname: "alpha" },
            { host_id: "b", hostname: "beta" },
        ]);
        expect(g.map((x) => [x.hostID, x.rows.length])).toEqual([["b", 2], ["a", 1]]);
    });
});
