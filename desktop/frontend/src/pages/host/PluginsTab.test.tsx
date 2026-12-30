// The plugins of a host: the list, its controls, the question before uninstalling, and the
// system plugins that fit its system and are not installed.

import { describe, expect, it, vi, beforeEach } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const toastMocks = vi.hoisted(() => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
}));
vi.mock("sonner", () => ({
    toast: toastMocks,
}));

vi.mock("../../lib/api/agents/plugins", () => ({
    REPORT_METHOD: "report",
    listPlugins: vi.fn(),
    enablePlugin: vi.fn(),
    uninstallPlugin: vi.fn(),
    installFromSystem: vi.fn(),
    getPluginCompat: vi.fn(),
    listAllPluginUpdates: vi.fn(),
    previewPluginUpgrade: vi.fn(),
    upgradePlugin: vi.fn(),
}));

vi.mock("../../lib/api/bulk", () => ({ taskOfOneEnded: vi.fn() }));
const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));

vi.mock("../../lib/api/marketplace", () => ({
    pluginVersions: vi.fn(),
}));

vi.mock("../../lib/api/system_plugins", () => ({
    listSystemPlugins: vi.fn(),
}));

import {
    listPlugins,
    enablePlugin,
    uninstallPlugin,
    installFromSystem,
    getPluginCompat,
    listAllPluginUpdates,
    previewPluginUpgrade,
    upgradePlugin,
} from "../../lib/api/agents/plugins";
import { type BulkTask, type BulkTaskHost, taskOfOneEnded } from "../../lib/api/bulk";
import { pluginVersions } from "../../lib/api/marketplace";
import { listSystemPlugins } from "../../lib/api/system_plugins";
import { ApiError } from "../../lib/apiError";
import { MemoryRouter } from "react-router-dom";
import { accessOnHost } from "@/lib/lookOnly";
import { accessAs } from "@/testing/access";
import { HostContextProvider, type HostContextValue } from "./HostContext";
import PluginsTab from "./PluginsTab";
import { useTerminals } from "@/terminal/terminals";

const TASK = { id: "t1" } as BulkTask;

function makeClient(): QueryClient {
    return new QueryClient({
        defaultOptions: {
            queries: { retry: false, refetchOnMount: false, refetchOnWindowFocus: false },
            mutations: { retry: false },
        },
    });
}

function renderTab(active = true, hostOS = "linux", at = ["/"]) {
    const client = makeClient();
    function Wrapper({ children }: { children: ReactNode }) {
        return (
            <MemoryRouter initialEntries={at}>
                <QueryClientProvider client={client}>{children}</QueryClientProvider>
            </MemoryRouter>
        );
    }
    return render(
        <PluginsTab
            projectID="proj1"
            agentID="agent-a1"
            hostOS={hostOS}
            active={active}
        />,
        { wrapper: Wrapper },
    );
}

const mocked = {
    listPlugins: vi.mocked(listPlugins),
    enablePlugin: vi.mocked(enablePlugin),
    uninstallPlugin: vi.mocked(uninstallPlugin),
    installFromSystem: vi.mocked(installFromSystem),
    listSystemPlugins: vi.mocked(listSystemPlugins),
    getPluginCompat: vi.mocked(getPluginCompat),
    listAllPluginUpdates: vi.mocked(listAllPluginUpdates),
    previewPluginUpgrade: vi.mocked(previewPluginUpgrade),
    upgradePlugin: vi.mocked(upgradePlugin),
    pluginVersions: vi.mocked(pluginVersions),
};

beforeEach(() => {
    // vi.mock binds these vi.fn() instances at module load; reset
    // their call history per-test so assertions like "did not call"
    // don't see leakage from earlier specs.
    mocked.listPlugins.mockReset();
    mocked.enablePlugin.mockReset();
    mocked.uninstallPlugin.mockReset();
    mocked.installFromSystem.mockReset();
    vi.mocked(taskOfOneEnded).mockReset().mockResolvedValue({ state: "succeeded" } as BulkTaskHost);
    mocked.listSystemPlugins.mockReset();
    // Default: empty system catalog so the legacy specs don't have
    // to think about Available section state.
    mocked.listSystemPlugins.mockResolvedValue([]);
    mocked.getPluginCompat.mockReset();
    mocked.getPluginCompat.mockResolvedValue({
        agent_support: { legacy: false, host_functions: [], features: [] },
        blocks: [],
    });
    mocked.listAllPluginUpdates.mockReset();
    mocked.listAllPluginUpdates.mockResolvedValue([]);
    mocked.previewPluginUpgrade.mockReset();
    mocked.upgradePlugin.mockReset();
    mocked.pluginVersions.mockReset();
    mocked.pluginVersions.mockResolvedValue([]);
});

describe("<PluginsTab>", () => {
    it("shows why a newer version is held back next to the installed plugin", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.2",
                author: "Platypus",
                enabled: true,
                granted_capabilities: [],
                install_unix: 1_700_000_000,
                publisher_key_id: "abcd",
                publisher_status: "trusted",
            },
        ]);
        mocked.getPluginCompat.mockResolvedValue({
            agent_support: { legacy: true, host_functions: ["host_log"], features: [] },
            blocks: [
                {
                    plugin_id: "com.platypus.sys-info",
                    version: "2.0.3",
                    reason: "needs agent upgrade: missing host_fs_listdir_page",
                    missing: ["host_fs_listdir_page"],
                    source: "reconcile",
                    created_at_ms: 1,
                    updated_at_ms: 1,
                },
                {
                    plugin_id: "com.platypus.sys-files-read",
                    version: "1.0.3",
                    reason: "needs agent upgrade: missing host_fs_listdir_page",
                    missing: ["host_fs_listdir_page"],
                    source: "reconcile",
                    created_at_ms: 1,
                    updated_at_ms: 1,
                },
            ],
        });
        renderTab();
        const row = await screen.findByTestId("held-back-com.platypus.sys-info");
        expect(row).toHaveTextContent(
            "v2.0.3 held back: needs agent upgrade: missing host_fs_listdir_page",
        );
        // Not installed at all: listed in its own section.
        expect(screen.getByText(/held back \(1\)/i)).toBeInTheDocument();
        expect(
            screen.getByTestId("held-back-com.platypus.sys-files-read"),
        ).toHaveTextContent("v1.0.3 held back");
        expect(mocked.getPluginCompat).toHaveBeenCalledWith("proj1", "agent-a1");
    });

    it("names the views a held-back plugin breaks and how to fix it", async () => {
        mocked.listPlugins.mockResolvedValueOnce([]);
        mocked.getPluginCompat.mockResolvedValue({
            agent_support: { legacy: true, host_functions: ["host_log"], features: [] },
            blocks: [
                {
                    plugin_id: "com.platypus.sys-env-linux",
                    version: "1.1.0",
                    reason: "needs agent upgrade: missing host_fs_listdir_page",
                    missing: ["host_fs_listdir_page"],
                    source: "reconcile",
                    created_at_ms: 1,
                    updated_at_ms: 1,
                },
            ],
        });
        renderTab();
        const row = await screen.findByTestId("held-back-com.platypus.sys-env-linux");
        expect(row).toHaveTextContent("Affects: Environment.");
        expect(row).toHaveTextContent("Upgrade the agent");
    });

    it("offers the report of every plugin that has one and is on", async () => {
        const plugin = {
            id: "io.github.ann.disk", name: "Disk", version: "1.0.0", author: "Ann", enabled: true,
            install_unix: 1, publisher_key_id: "abcd", publisher_status: "trusted",
        } as const;
        mocked.listPlugins.mockResolvedValueOnce([
            { ...plugin, granted_capabilities: [], methods: ["report"] },
            { ...plugin, id: "off", enabled: false, granted_capabilities: [], methods: ["report"] },
            { ...plugin, id: "included", publisher_status: "system", granted_capabilities: [], methods: ["report"] },
            { ...plugin, id: "without", granted_capabilities: [], methods: ["scan"] },
            { ...plugin, id: "old-agent", granted_capabilities: [], methods: undefined },
        ]);
        renderTab();
        const links = await screen.findAllByRole("link", { name: "Show report" });
        expect(links.map((l) => l.getAttribute("href"))).toEqual(["/?report=io.github.ann.disk", "/?report=included"]);
    });

    it("shows no held-back notice when nothing is blocked", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.3",
                author: "Platypus",
                enabled: true,
                granted_capabilities: [],
                install_unix: 1_700_000_000,
                publisher_key_id: "abcd",
                publisher_status: "trusted",
            },
        ]);
        renderTab();
        await screen.findByText(/System Info/i);
        await waitFor(() => expect(mocked.getPluginCompat).toHaveBeenCalled());
        expect(screen.queryByText(/held back/i)).not.toBeInTheDocument();
    });

    it("says why a version was withdrawn and offers to remove it", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "io.github.anna.disk",
                name: "Disk health",
                version: "1.0.0",
                author: "Anna",
                enabled: true,
                granted_capabilities: [],
                install_unix: 1_700_000_000,
                publisher_key_id: "abcd",
                publisher_status: "marketplace",
                withdrawn_reason: "sends data away",
            },
        ]);
        renderTab();
        expect(await screen.findByText(/withdrew it: sends data away$/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Uninstall" }));
        expect(await screen.findByText("Uninstall Disk health?")).toBeInTheDocument();
        expect(mocked.uninstallPlugin).not.toHaveBeenCalled();
    });

    it("renders the empty state when the agent has no plugins", async () => {
        mocked.listPlugins.mockResolvedValueOnce([]);
        renderTab();
        await waitFor(() => {
            expect(screen.getByText(/no plugins installed/i)).toBeInTheDocument();
        });
    });

    it("lists installed plugins and shows their granted capabilities", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: ["log", "fs.read"],
                install_unix: 1_700_000_000,
                publisher_key_id: "abcd",
                publisher_status: "trusted",
            },
        ]);
        renderTab();
        await waitFor(() => {
            expect(screen.getByText(/System Info/i)).toBeInTheDocument();
        });
        // Family names come from granted_capabilities and we surface
        // them so the operator can see what's been authorised.
        expect(screen.getByText(/log/)).toBeInTheDocument();
        expect(screen.getByText(/fs\.read/)).toBeInTheDocument();
    });

    it("offers no change of the plugins on a look-only host", async () => {
        const plugin = { author: "Platypus", enabled: true, granted_capabilities: [], install_unix: 0, publisher_key_id: "k", publisher_status: "system" as const };
        mocked.listPlugins.mockResolvedValue([{ ...plugin, id: "com.platypus.sys-info", name: "System Info", version: "2.0.0" }]);
        render(
            <MemoryRouter>
                <QueryClientProvider client={makeClient()}>
                    <HostContextProvider value={{ host: { look_only: true }, live: true, access: accessOnHost(accessAs("admin"), { look_only: true }) } as HostContextValue}>
                        <PluginsTab projectID="proj1" agentID="agent-a1" hostOS="linux" active />
                    </HostContextProvider>
                </QueryClientProvider>
            </MemoryRouter>,
        );
        expect(await screen.findByRole("switch")).toBeDisabled();
        expect(screen.getByText(/^This host is look only\. It takes only/)).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: /More actions/ }));
        const items = (await screen.findAllByRole("menuitem")).map((i) => i.textContent);
        expect(items.join()).not.toMatch(/Uninstall|Settings|version|Permissions/);
    });

    it("toggling enabled fires enablePlugin", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: [],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);
        mocked.enablePlugin.mockResolvedValueOnce(undefined);
        // After mutation react-query will refetch; the second list
        // call returns the toggled state.
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: false,
                granted_capabilities: [],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);

        renderTab();
        await waitFor(() => screen.getByText(/System Info/i));

        // The Switch primitive renders as role="switch" with an
        // accessible name from its label.
        const toggle = screen.getByRole("switch", { name: /enabled/i });
        fireEvent.click(toggle);

        await waitFor(() => {
            expect(mocked.enablePlugin).toHaveBeenCalledWith(
                "proj1",
                "agent-a1",
                "com.platypus.sys-info",
                false,
            );
        });
    });

    it("opens the log of a plugin in the panel", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            { id: "org.db", name: "Database", version: "1.0.0", author: "a", enabled: true, granted_capabilities: [], install_unix: 0, publisher_key_id: "k", publisher_status: "trusted" },
        ]);
        const user = userEvent.setup();
        renderTab();
        await user.click(await screen.findByRole("button", { name: /more actions/i }));
        await user.click(await screen.findByRole("menuitem", { name: "View logs" }));
        expect(useTerminals.getState()).toMatchObject({ part: "log", log: { channel: "org.db" } });
    });

    it("uninstall opens a confirm dialog and calls uninstallPlugin on accept", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: [],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);
        mocked.uninstallPlugin.mockResolvedValueOnce(undefined);
        mocked.listPlugins.mockResolvedValueOnce([]);

        const user = userEvent.setup();
        renderTab();
        await waitFor(() => screen.getByText(/System Info/i));

        // Radix DropdownMenu renders into a portal on click; userEvent
        // drives the keyboard/pointer dance correctly where fireEvent
        // doesn't (the trigger toggles via onPointerDown which
        // fireEvent.click doesn't simulate).
        await user.click(screen.getByRole("button", { name: /more actions/i }));
        await user.click(await screen.findByRole("menuitem", { name: /uninstall/i }));

        // AlertDialog uses role="alertdialog" — match either.
        await waitFor(() => {
            const d =
                screen.queryByRole("alertdialog", { name: /uninstall/i }) ||
                screen.queryByRole("dialog", { name: /uninstall/i });
            expect(d).not.toBeNull();
        });
        await user.click(screen.getByRole("button", { name: /^uninstall$/i }));

        await waitFor(() => {
            expect(mocked.uninstallPlugin).toHaveBeenCalledWith(
                "proj1",
                "agent-a1",
                "com.platypus.sys-info",
                expect.objectContaining({ purgeState: false }),
            );
        });
    });

    it("does not list plugins when the tab is inactive", () => {
        mocked.listPlugins.mockResolvedValue([]);
        renderTab(false);
        expect(mocked.listPlugins).not.toHaveBeenCalled();
    });

    // ---------------- Available section (M-phase follow-up) ----------------

    it("renders an Available section with un-installed system plugins", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: ["log", "fs.read"],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);
        mocked.listSystemPlugins.mockResolvedValueOnce([
            {
                // already installed → must NOT appear in Available
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log", "fs.read"],
            },
            {
                id: "com.platypus.sys-procs-linux",
                name: "Process list (linux)",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log", "fs.read"],
            },
            {
                id: "com.platypus.sys-disk-linux",
                name: "Disk usage (linux)",
                version: "1.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log", "exec"],
            },
        ]);

        renderTab();
        await waitFor(() => screen.getByRole("heading", { name: /available/i }));

        // sys-info is installed → only in Installed section, not Available.
        expect(screen.getByText("Process list")).toBeInTheDocument();
        expect(screen.getByText("Disk usage")).toBeInTheDocument();

        // Each Available row has an Install button.
        const installButtons = screen.getAllByRole("button", { name: /^install$/i });
        expect(installButtons.length).toBe(2);
    });

    it("filters Available by host OS via os_targets", async () => {
        mocked.listPlugins.mockResolvedValueOnce([]);
        mocked.listSystemPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-procs-linux",
                name: "Process list (linux)",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["fs.read"],
                os_targets: ["linux"],
            },
            {
                id: "com.platypus.sys-procs-darwin",
                name: "Process list (darwin)",
                version: "1.0.0",
                optional: false,
                scopes: [],
                capabilities: ["exec"],
                os_targets: ["darwin"],
            },
            {
                id: "com.platypus.sys-info",
                name: "System Info (multi)",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log"],
                // No os_targets → applies everywhere
            },
        ]);

        renderTab(true, "linux");
        await waitFor(() => screen.getByText("Process list"));

        // darwin variant must be hidden on a linux host.
        expect(screen.queryByText("com.platypus.sys-procs-darwin")).toBeNull();
        // No-os_targets entry shows up.
        expect(screen.getByText("System information")).toBeInTheDocument();
    });

    it("clicking Install on an Available row calls installFromSystem", async () => {
        mocked.listPlugins.mockResolvedValueOnce([]);
        mocked.listSystemPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-procs-linux",
                name: "Process list (linux)",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log", "fs.read"],
            },
        ]);
        mocked.installFromSystem.mockResolvedValueOnce(TASK);
        // Refetch returns the now-installed plugin.
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-procs-linux",
                name: "Process list (linux)",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: ["log", "fs.read"],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);

        const user = userEvent.setup();
        renderTab();
        await waitFor(() => screen.getByText("Process list"));

        await user.click(screen.getByRole("button", { name: /^install$/i }));

        await waitFor(() => {
            expect(mocked.installFromSystem).toHaveBeenCalledWith(
                "proj1",
                "agent-a1",
                expect.objectContaining({
                    pluginID: "com.platypus.sys-procs-linux",
                    version: "2.0.0",
                    grantedCapabilities: ["log", "fs.read"],
                }),
            );
        });
    });

    it("waits for the task that installs one, and says why it failed", async () => {
        mocked.listPlugins.mockResolvedValue([]);
        mocked.listSystemPlugins.mockResolvedValue([
            { id: "com.platypus.sys-procs-linux", name: "Process list (linux)", version: "2.0.0", optional: false, scopes: [], capabilities: [] },
        ]);
        mocked.installFromSystem.mockResolvedValue(TASK);
        let end: (h: BulkTaskHost) => void = () => {};
        vi.mocked(taskOfOneEnded).mockReturnValue(new Promise((r) => (end = r)));
        renderTab();
        const install = await screen.findByRole("button", { name: /^install$/i });
        await userEvent.click(install);
        await waitFor(() => expect(taskOfOneEnded).toHaveBeenCalledWith("proj1", "t1"));
        expect(install).toBeDisabled();
        end({ state: "failed", plugin: { status: "failed", code: "signature_mismatch" } } as BulkTaskHost);
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalledWith(expect.stringMatching(/changed after it was signed/)));
    });

    it.each([
        ["asks first in the address of the marketplace", ["/?install=com.platypus.sys-redis"]],
        ["asks first at Install", ["/"]],
    ])("a plugin that not every host gets %s, with its commands", async (_name, at) => {
        const command = "/usr/bin/redis-cli INFO (as root)";
        mocked.listPlugins.mockResolvedValue([]);
        mocked.listSystemPlugins.mockResolvedValue([
            {
                id: "com.platypus.sys-redis", name: "Redis", version: "1.0.0", optional: true,
                capabilities: ["commands"], scopes: [{ family: "commands", commands: [command] }],
            },
        ]);
        mocked.installFromSystem.mockResolvedValue(TASK);
        const user = userEvent.setup();
        renderTab(true, "linux", at);
        if (at[0] === "/") await user.click(await screen.findByRole("button", { name: /^install$/i }));

        const dialog = await screen.findByRole("dialog");
        expect(await within(dialog).findByText(command)).toBeInTheDocument();
        expect(mocked.installFromSystem).not.toHaveBeenCalled();
        expect(within(dialog).getByRole("checkbox")).toBeChecked();
        await user.click(within(dialog).getByRole("button", { name: /^install/i }));
        await waitFor(() =>
            expect(mocked.installFromSystem).toHaveBeenCalledWith(
                "proj1", "agent-a1", expect.objectContaining({ pluginID: "com.platypus.sys-redis", grantedCapabilities: ["commands"] }),
            ),
        );
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
    });

    // One that somebody chose, installed without a permission.
    const redis = "com.platypus.sys-redis";
    const scopes = [{ family: "commands", commands: ["/usr/bin/redis-cli INFO"] }, { family: "fs.read", paths: ["/proc"] }];
    const lacking = () => {
        mocked.listPlugins.mockResolvedValue([
            {
                id: redis, name: "Redis", version: "1.0.0", author: "Platypus", enabled: true, install_unix: 0,
                granted_capabilities: ["commands"], declared_scopes: scopes, publisher_key_id: "k", publisher_status: "system",
            },
        ]);
        mocked.listSystemPlugins.mockResolvedValue([
            { id: redis, name: "Redis", version: "1.0.0", optional: true, os_targets: ["linux"], capabilities: ["commands", "fs.read"], scopes },
        ]);
    };

    it("says what an installed plugin was not granted, and grants it in the same dialog", async () => {
        lacking();
        const change = { publisher_changed: false, scopes, digest: "d1" };
        mocked.installFromSystem
            .mockRejectedValueOnce(new ApiError(409, JSON.stringify({ error: "x", code: "scope_change_needs_approval", scope_change: change })))
            .mockResolvedValueOnce(TASK);
        const user = userEvent.setup();
        renderTab();
        expect(await screen.findByText("Not granted: Filesystem read")).toBeInTheDocument();
        await user.click(await screen.findByRole("button", { name: "Permissions…" }));
        const dialog = await screen.findByRole("dialog");
        expect(within(dialog).getByRole("checkbox", { name: "Run fixed commands" })).toBeChecked();
        await user.click(within(dialog).getByRole("checkbox", { name: "Filesystem read" }));
        await user.click(within(dialog).getByRole("button", { name: "Save" }));
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        expect(mocked.installFromSystem).toHaveBeenLastCalledWith(
            "proj1", "agent-a1", expect.objectContaining({ grantedCapabilities: ["commands", "fs.read"], approve: { digest: "d1" } }),
        );
        await waitFor(() => expect(toastMocks.success).toHaveBeenCalledWith("Permissions of Redis saved"));
    });

    it("approves no change that the dialog did not show", async () => {
        lacking();
        const change = { publisher_changed: false, scopes: [{ family: "fs.read", paths: ["/etc"] }], digest: "d1" };
        mocked.installFromSystem.mockRejectedValueOnce(
            new ApiError(409, JSON.stringify({ error: "x", code: "scope_change_needs_approval", scope_change: change })),
        );
        const user = userEvent.setup();
        renderTab(true, "linux", [`/?install=${redis}`]);
        await user.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Save" }));
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalled());
        expect(mocked.installFromSystem).toHaveBeenCalledOnce();
    });

    it.each([
        ["windows", redis, "Redis does not run on Windows."],
        ["linux", "org.gone", "The server has no plugin org.gone."],
    ])("says once why an address with an install leads nowhere: %s, %s", async (os, id, why) => {
        toastMocks.error.mockClear();
        lacking();
        renderTab(true, os, [`/?install=${id}`]);
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalledExactlyOnceWith(why));
        expect(screen.queryByRole("dialog")).toBeNull();
    });

    it("hides the Available section when every system plugin is already installed", async () => {
        mocked.listPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                author: "Platypus",
                enabled: true,
                granted_capabilities: ["log"],
                install_unix: 0,
                publisher_key_id: "k",
                publisher_status: "trusted",
            },
        ]);
        mocked.listSystemPlugins.mockResolvedValueOnce([
            {
                id: "com.platypus.sys-info",
                name: "System Info",
                version: "2.0.0",
                optional: false,
                scopes: [],
                capabilities: ["log"],
            },
        ]);

        renderTab();
        await waitFor(() => screen.getByText("System information"));

        expect(screen.queryByRole("heading", { name: /available/i })).toBeNull();
    });
});

// The agent-not-enrolled guard used to sit above seven hooks
// (useMutation / useState / useMemo), so the render where an agent
// finished enrolling called more hooks than the one before it. That is
// exactly the transition the empty state promises — "Plugins can be
// managed once the agent has connected" — and it threw
// "Rendered more hooks than during the previous render" instead.
describe("<PluginsTab> agent enrolls while mounted", () => {
    it("survives agentID going from empty to set", async () => {
        mocked.listPlugins.mockResolvedValue([]);
        const client = makeClient();
        function Wrapper({ children }: { children: ReactNode }) {
            return (
                <MemoryRouter>
                    <QueryClientProvider client={client}>{children}</QueryClientProvider>
                </MemoryRouter>
            );
        }

        const { rerender } = render(
            <PluginsTab projectID="proj1" agentID="" hostOS="linux" active />,
            { wrapper: Wrapper },
        );
        expect(await screen.findByText(/Agent not enrolled/i)).toBeInTheDocument();

        // The host query refetches with agent_id populated.
        rerender(
            <PluginsTab projectID="proj1" agentID="agent-a1" hostOS="linux" active />,
        );

        await waitFor(() => {
            expect(screen.queryByText(/Agent not enrolled/i)).not.toBeInTheDocument();
        });
    });
});

// Upgrades with approval (#475): the row offers the newer version,
// the dialog previews it, and a widening change needs the box ticked
// before the upgrade goes out with the change's digest.
describe("<PluginsTab> upgrade", () => {
    it("previews the scope change and sends its digest once approved", async () => {
        mocked.listPlugins.mockResolvedValue([
            {
                id: "com.acme.disk",
                name: "Disk",
                version: "1.0.0",
                author: "Acme",
                enabled: true,
                granted_capabilities: ["fs.read"],
                install_unix: 0,
                publisher_key_id: "ABCD",
                publisher_status: "marketplace",
            },
        ]);
        mocked.listAllPluginUpdates.mockResolvedValue([
            {
                plugin_id: "com.acme.disk",
                publisher_key_id: "abcd",
                publisher_status: "marketplace",
                installed: [{ version: "1.0.0", hosts: 1 }],
                latest_version: "1.1.0",
                hosts_behind: 1, online_hosts_behind: 1,
            },
        ]);
        mocked.pluginVersions.mockResolvedValue([
            { version: "1.0.0" },
            { version: "1.1.0" },
        ] as Awaited<ReturnType<typeof pluginVersions>>);
        const scope_change = {
            plugin_id: "com.acme.disk",
            from_version: "1.0.0",
            to_version: "1.1.0",
            known: true,
            scopes: [],
            to_key_id: "abcd",
            widened: { "fs.read": ["/home"] },
            granted_capabilities: ["fs.read"],
            widens: true,
            digest: "d1g3st",
        };
        mocked.previewPluginUpgrade.mockResolvedValue({
            plugin_id: "com.acme.disk",
            from_version: "1.0.0",
            to_version: "1.1.0",
            direction: "upgrade",
            publisher: { key_id: "abcd", status: "marketplace", allowed: true },
            compatible: true,
            needs_approval: true,
            build_sha256: "f1",
            scope_change,
        });
        mocked.upgradePlugin.mockResolvedValue(TASK);

        renderTab();
        expect(await screen.findByText("marketplace")).toBeInTheDocument();
        await userEvent.click(await screen.findByTestId("plugin-update-com.acme.disk"));

        expect(await screen.findByText(/fs\.read reaches more: \/home/)).toBeInTheDocument();
        expect(mocked.previewPluginUpgrade).toHaveBeenCalledWith("proj1", "agent-a1", "com.acme.disk", "1.1.0");
        const go = screen.getByTestId("scope-approval-go");
        expect(go).toBeDisabled();
        await userEvent.click(screen.getByTestId("scope-approval-check"));
        expect(go).toBeEnabled();
        await userEvent.click(go);
        await waitFor(() =>
            expect(mocked.upgradePlugin).toHaveBeenCalledWith("proj1", "agent-a1", "com.acme.disk", "1.1.0", "f1", {
                digest: "d1g3st",
            }),
        );
        await waitFor(() => expect(openTask).toHaveBeenCalledWith(TASK));
    });

    it("offers only the server's version of a plugin that comes with it", async () => {
        const id = "com.platypus.sys-redis";
        mocked.listPlugins.mockResolvedValue([
            {
                id, name: "Redis", version: "1.0.0", author: "Platypus", enabled: true, granted_capabilities: ["commands"],
                install_unix: 1, publisher_key_id: "abcd", publisher_status: "system",
            },
        ]);
        mocked.listAllPluginUpdates.mockResolvedValue([
            {
                plugin_id: id, publisher_key_id: "abcd", publisher_status: "system", installed: [{ version: "1.0.0", hosts: 1 }],
                latest_version: "1.1.0", hosts_behind: 1, online_hosts_behind: 1,
            },
        ]);
        mocked.previewPluginUpgrade.mockReturnValue(new Promise(() => {}));
        renderTab();
        await userEvent.click(await screen.findByTestId(`plugin-update-${id}`));
        await waitFor(() => expect(mocked.previewPluginUpgrade).toHaveBeenCalledWith("proj1", "agent-a1", id, "1.1.0"));
        expect(mocked.pluginVersions).not.toHaveBeenCalled();
    });
});
