import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import { type PluginUpdate, listPluginUpdates } from "@/lib/api/agents/plugins";

import PluginUpdatesPanel from "./PluginUpdatesPanel";

vi.mock("@/lib/api/agents/plugins", () => ({ listPluginUpdates: vi.fn() }));
vi.mock("./bulk/BulkPluginUpgradeDialog", () => ({ default: () => null }));

it("names the hosts that run a withdrawn version, without an update to offer", async () => {
    const update: PluginUpdate = {
        plugin_id: "io.github.anna.disk",
        publisher_key_id: "k",
        publisher_status: "marketplace",
        installed: [{ version: "1.0.0", hosts: 3, withdrawn_reason: "sends data away" }],
        hosts_behind: 0,
        online_hosts_behind: 0,
        withdrawn_hosts: [{ id: "h1", name: "web-1" }, { id: "h2" }],
    };
    vi.mocked(listPluginUpdates).mockResolvedValue({ items: [update] });
    render(
        <QueryClientProvider client={new QueryClient()}>
            <MemoryRouter>
                <PluginUpdatesPanel projectID="p" slug="shop" />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    expect(await screen.findByText("Version 1.0.0: sends data away")).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "web-1" })).toHaveAttribute("href", "/projects/shop/hosts/h1/plugins");
    expect(screen.getByRole("link", { name: "h2" })).toBeInTheDocument();
    expect(screen.getByText("and 1 more")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Upgrade all" })).toBeNull();
});
