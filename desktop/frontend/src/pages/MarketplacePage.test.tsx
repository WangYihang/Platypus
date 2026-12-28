import { expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { toast } from "sonner";
import { setLanguage } from "@/i18n";
import { MemoryRouter, useLocation } from "react-router-dom";

vi.mock("../lib/api/marketplace", async (orig) => ({
    ...(await orig<typeof import("../lib/api/marketplace")>()),
    searchPlugins: vi.fn(async () => []),
    marketplaceStatus: vi.fn(),
    turnOnOfficialDirectory: vi.fn(async () => 1),
    refreshCatalog: vi.fn(),
}));
vi.mock("../lib/useAccess", async () => {
    const { toAccess } = await import("../lib/permissions");
    return { useAccess: () => toAccess([{ slug: "admin:settings", description: "", held: held.settings }]) };
});
vi.mock("../lib/useProjectsWhere", () => ({ useProjectsWhere: (projects: object[]) => (held.install ? projects : []) }));
vi.mock("../lib/api/system_plugins", () => ({ listSystemPlugins: vi.fn(async () => []) }));
vi.mock("../layout/ProjectShell", () => ({ useShell: () => ({ projects: [{ id: "p1", slug: "prod", name: "Prod" }] }) }));
vi.mock("../components/HostPicker", () => ({ default: (p: { onChange: (id: string) => void }) => <button onClick={() => p.onChange("h1")}>web-01</button> }));
vi.mock("../lib/queries/hosts", () => ({ useHost: (_project: string, id: string) => ({ data: id ? { id, os: held.os } : undefined }) }));
const held = vi.hoisted(() => ({ settings: true, install: true, os: "linux" }));

import { type MarketplaceStatus, marketplaceStatus, refreshCatalog, searchPlugins, turnOnOfficialDirectory } from "../lib/api/marketplace";
import { listSystemPlugins } from "../lib/api/system_plugins";
import MarketplacePage from "./MarketplacePage";

const synced = { index_url: "https://x", last_fetched_unix: 1, last_status: "ok", plugin_count: 0 } as const;

const listed = { plugin_id: "io.github.anna.disk", version: "1.0.0", latest_version: "1.0.0", name: "Disk health", description: "", author: "Anna", license: "MIT", homepage: "", publisher_key_id: "ab", capabilities: [], wasm_url: "", signature_url: "", wasm_sha256_hex: "", fetched_at_unix: 1 };

function Address() {
    const { pathname, search } = useLocation();
    return <output>{pathname + search}</output>;
}

function show(status: MarketplaceStatus, client = new QueryClient({ defaultOptions: { queries: { retry: false } } })) {
    vi.mocked(marketplaceStatus).mockResolvedValue(status);
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <MarketplacePage />
                <Address />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

it.each<[string, MarketplaceStatus, string, boolean]>([
    ["no index", { configured: false, official: false, official_available: false, status: "never_synced" }, "No plugin marketplace is set up", false],
    ["an index removed again", { configured: false, official: false, official_available: false, status: synced }, "No plugin marketplace is set up", false],
    ["never synced", { configured: true, official: false, official_available: false, status: "never_synced" }, "Not synced yet", true],
    ["failed", { configured: true, official: false, official_available: false, status: { ...synced, last_status: "http_error", last_error: "fetch: HTTP 404" } }, "fetch: HTTP 404", true],
    [
        "not signed",
        { configured: true, official: true, official_available: true, status: { ...synced, last_status: "signature_error", last_error: "minisign: x" } },
        "The plugin index is not signed by Platypus, or somebody changed it. The server keeps the list it had.",
        true,
    ],
    ["no list yet", { configured: true, official: true, official_available: true, status: { ...synced, last_status: "not_published" } }, "The official directory lists no plugins yet", true],
    ["no internet", { configured: true, official: true, official_available: true, status: { ...synced, last_status: "fetch_error", last_error: "dial tcp" } }, "The official directory cannot be reached", true],
    ["synced and empty", { configured: true, official: false, official_available: false, status: synced }, "No plugins yet", true],
])("says why it is empty: %s", async (_name, status, text, refresh) => {
    show(status);
    expect(await screen.findByText(text)).toBeInTheDocument();
    expect(screen.queryAllByRole("button", { name: "Sync index" })).toHaveLength(refresh ? 1 : 0);
});

it.each([true, false])("offers the official directory to those who may turn it on: %s", async (may) => {
    held.settings = may;
    show({ configured: false, official: false, official_available: true, status: "never_synced" });
    expect(await screen.findByText(/The official directory lists plugins to install where you need them/)).toBeInTheDocument();
    const button = screen.queryByRole("button", { name: "Use the official directory" });
    expect(button !== null).toBe(may);
    expect(screen.queryAllByText("A server admin can turn it on here.")).toHaveLength(may ? 0 : 1);
    if (!button) return;
    fireEvent.click(button);
    await waitFor(() => expect(turnOnOfficialDirectory).toHaveBeenCalledOnce());
});

it("keeps the list, calmly, while the official directory cannot be reached", async () => {
    vi.mocked(searchPlugins).mockResolvedValueOnce([{ ...listed, tags: ["look", "smart"] }]);
    show({ configured: true, official: true, official_available: true, status: { ...synced, last_status: "fetch_error", last_error: "dial tcp" } });
    expect(await screen.findByText("the official directory cannot be reached; the list from before stays")).toBeInTheDocument();
    expect(screen.getByText("Disk health")).toBeInTheDocument();
    for (const name of ["Look", "smart"]) expect(screen.getByRole("button", { name })).toBeInTheDocument();
    expect(screen.queryByText(/dial tcp|0 plugin versions/)).toBeNull();
});

it("shows a plugin in Chinese when it brings the texts", async () => {
    await setLanguage("zh-CN");
    vi.mocked(searchPlugins).mockResolvedValueOnce([{ ...listed, description: "Looks at disks", translations: { zh: { name: "磁盘检查" } } }]);
    show({ configured: true, official: true, official_available: true, status: synced });
    expect(await screen.findByRole("heading", { name: "磁盘检查" })).toBeInTheDocument();
    expect(screen.getByText("Looks at disks")).toBeInTheDocument();
    await setLanguage("en-US");
});

it("goes on syncing when the page is left, and does not start twice", async () => {
    const success = vi.spyOn(toast, "success");
    let end: (count: number) => void = () => {};
    vi.mocked(refreshCatalog).mockReturnValue(new Promise((resolve) => (end = resolve)));
    const [status, client] = [{ configured: true, official: false, official_available: false, status: synced }, new QueryClient()];
    const page = show(status, client);
    fireEvent.click(await screen.findByRole("button", { name: "Sync index" }));
    page.unmount();
    const again = show(status, client);
    expect(await screen.findByRole("button", { name: "Sync index" })).toBeDisabled();
    again.unmount();
    end(3);
    await waitFor(() => expect(success).toHaveBeenCalledOnce());
    expect(refreshCatalog).toHaveBeenCalledOnce();
});

const plugin = { name: "Redis", version: "1.0.0", capabilities: [], scopes: [], os_targets: ["linux"] };
const pickHost = async () => {
    vi.mocked(listSystemPlugins).mockResolvedValue([
        { ...plugin, id: "com.platypus.sys-redis", optional: true },
        { ...plugin, id: "com.platypus.sys-info", name: "On every host", optional: false },
    ]);
    show({ configured: false, official: false, official_available: false, status: "never_synced" });
    fireEvent.click(await screen.findByRole("button", { name: "Install on a host" }));
    expect(screen.queryByText("On every host")).toBeNull();
    expect(screen.getByRole("button", { name: "Continue" })).toBeDisabled();
    fireEvent.click(screen.getByRole("button", { name: "web-01" }));
};

it("lists what comes with the server without an index, and leads to a host to install it", async () => {
    await pickHost();
    fireEvent.click(screen.getByRole("button", { name: "Continue" }));
    expect(await screen.findByText("/projects/prod/hosts/h1/plugins?install=com.platypus.sys-redis")).toBeInTheDocument();
});

it("leads to no host on which the plugin does not run", async () => {
    held.os = "windows";
    await pickHost();
    expect(screen.getByText("Redis does not run on Windows.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "Continue" })).toBeDisabled();
});

it("offers no install to who may not install", async () => {
    held.install = false;
    vi.mocked(listSystemPlugins).mockResolvedValue([{ ...plugin, id: "com.platypus.sys-redis", optional: true }]);
    show({ configured: false, official: false, official_available: false, status: "never_synced" });
    expect(await screen.findByText("Redis")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Install on a host" })).toBeNull();
});
