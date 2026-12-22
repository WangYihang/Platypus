import { expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("../lib/api/marketplace", async (orig) => ({
    ...(await orig<typeof import("../lib/api/marketplace")>()),
    searchPlugins: vi.fn(async () => []),
    marketplaceStatus: vi.fn(),
}));

import { type MarketplaceStatus, marketplaceStatus } from "../lib/api/marketplace";
import MarketplacePage from "./MarketplacePage";

const synced = { index_url: "https://x", last_fetched_unix: 1, last_status: "ok", plugin_count: 0 } as const;

it.each<[string, MarketplaceStatus, string, boolean]>([
    ["no index", { configured: false, status: "never_synced" }, "No plugin marketplace is set up", false],
    ["an index removed again", { configured: false, status: synced }, "No plugin marketplace is set up", false],
    ["never synced", { configured: true, status: "never_synced" }, "Not synced yet", true],
    ["failed", { configured: true, status: { ...synced, last_status: "http_error", last_error: "fetch: HTTP 404" } }, "fetch: HTTP 404", true],
    ["synced and empty", { configured: true, status: synced }, "No plugins yet", true],
])("says why it is empty: %s", async (_name, status, text, refresh) => {
    vi.mocked(marketplaceStatus).mockResolvedValue(status);
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <MemoryRouter>
                <MarketplacePage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: "Sync index" })).toHaveLength(refresh ? 1 : 0);
});
