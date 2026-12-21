// Spec for the bulk plugin install (#508): pick a marketplace version
// or a self-built plugin's files, untick hosts, grant capabilities
// once, confirm, and read one outcome per host. The API clients are
// mocked; the server's fan-out is its own Go test.

import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const toastMocks = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn(), info: vi.fn() }));
vi.mock("sonner", () => ({ toast: toastMocks }));
vi.mock("@/lib/api/marketplace", () => ({ searchPlugins: vi.fn() }));
vi.mock("@/lib/api/agents/plugins", () => ({ bulkInstallPlugin: vi.fn(), inspectPluginManifest: vi.fn() }));

import type { Host } from "@/lib/api";
import { type BulkInstallResponse, bulkInstallPlugin, inspectPluginManifest } from "@/lib/api/agents/plugins";
import { type MarketplacePlugin, searchPlugins } from "@/lib/api/marketplace";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import BulkInstallPluginDialog from "./BulkInstallPluginDialog";

const installMock = vi.mocked(bulkInstallPlugin);
const searchMock = vi.mocked(searchPlugins);
const inspectMock = vi.mocked(inspectPluginManifest);

const now = new Date().toISOString();
const mk = (id: string, agent_id: string, online: boolean) =>
    ({ id, agent_id, hostname: id, online, last_seen_at: online ? now : "2020-01-01T00:00:00Z", build_version: "1.6.0" }) as Host;
const hosts = [mk("alpha", "a1", true), mk("bravo", "a2", true), mk("charlie", "a3", false), mk("delta", "a4", true)];

const plugin = {
    plugin_id: "com.example.hello", version: "0.2.0", name: "Hello", author: "", license: "", homepage: "",
    description: "says hello", latest_version: "0.2.0", publisher_key_id: "k", wasm_url: "", signature_url: "",
    wasm_sha256_hex: "", capabilities: ["log", "fs.read"],
} as MarketplacePlugin;

const response: BulkInstallResponse = {
    plugin_id: "com.example.hello",
    version: "0.2.0",
    results: [
        { agent_id: "a1", status: "installed", progress: [{ phase: "PHASE_INSTALLED" }] },
        { agent_id: "a2", status: "failed", code: "publisher_key_conflict", error: "pinned to another key" },
        { agent_id: "a3", status: "offline", error: "agent not connected" },
    ],
};

beforeEach(() => {
    vi.clearAllMocks();
    searchMock.mockResolvedValue([plugin]);
});

function renderDialog() {
    return renderWithQueryClient(
        <BulkInstallPluginDialog projectID="p1" hosts={hosts} selector="tag:env=prod" open onOpenChange={vi.fn()} />,
    );
}

/** Grants read-only inspection in the capability dialog, then confirms. */
async function grantAndConfirm(user: ReturnType<typeof userEvent.setup>) {
    await user.click(screen.getByTestId("bulk-install-next"));
    await user.click(await screen.findByRole("button", { name: /read-only inspection/i }));
    await user.click(screen.getByRole("button", { name: /^install$/i }));
    const confirm = await screen.findByTestId("bulk-install-confirm");
    expect(screen.getByRole("alertdialog")).toHaveTextContent("Install Hello 0.2.0 on 3 hosts?");
    await user.click(confirm);
}

describe("<BulkInstallPluginDialog>", () => {
    it("installs a marketplace version on the ticked hosts with one grant and reports each host", async () => {
        const user = userEvent.setup();
        installMock.mockResolvedValue(response);
        renderDialog();

        await user.click(await screen.findByText("Hello"));
        expect(screen.getByTestId("bulk-target-charlie")).toHaveTextContent("offline");
        await user.click(screen.getByRole("checkbox", { name: "Include delta" }));
        await grantAndConfirm(user);

        await screen.findByTestId("bulk-install-results");
        expect(installMock).toHaveBeenCalledTimes(1);
        const [pid, agents, selector, source] = installMock.mock.calls[0]!;
        expect(pid).toBe("p1");
        expect(agents).toEqual(["a1", "a2", "a3"]);
        expect(selector).toBe("tag:env=prod");
        expect(source).toMatchObject({ kind: "marketplace", pluginID: "com.example.hello", version: "0.2.0" });
        expect(source.kind === "marketplace" && source.grantedCapabilities.length).toBeGreaterThan(0);

        const summary = screen.getByTestId("bulk-install-summary");
        expect(summary).toHaveTextContent("1 installed");
        expect(summary).toHaveTextContent("1 failed");
        expect(summary).toHaveTextContent("1 offline");
        expect(within(screen.getByTestId("bulk-install-row-a2")).getByText(/already trusts a different public key/)).toBeInTheDocument();
        expect(screen.getByTestId("bulk-install-row-a3")).toHaveTextContent("not connected");
        expect(toastMocks.warning).toHaveBeenCalledWith("com.example.hello: installed on 1 of 3 hosts");

        const writeText = vi.fn().mockResolvedValue(undefined);
        Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
        await user.click(screen.getByRole("button", { name: /copy failed hosts/i }));
        expect(writeText).toHaveBeenCalledWith("bravo\ncharlie");
    });

    it("sends a self-built plugin's files once and says which hosts need an agent upgrade", async () => {
        const user = userEvent.setup();
        inspectMock.mockResolvedValue({
            plugin_id: "com.example.hello", name: "Hello", version: "0.2.0", author: "", description: "",
            entry: "hello.wasm", sig_file: "hello.wasm.minisig", manifest_key_id: "k", publisher_key_id: "k",
            capabilities: [{ family: "log" }],
        });
        installMock.mockResolvedValue({
            ...response,
            results: [
                { agent_id: "a1", status: "installed" },
                { agent_id: "a2", status: "incompatible", code: "needs_agent_upgrade", missing: ["host_fs_listdir_page"] },
                { agent_id: "a3", status: "offline" },
                { agent_id: "a4", status: "installed" },
            ],
        });
        renderDialog();

        await user.click(screen.getByRole("tab", { name: "From files" }));
        fireEvent.change(screen.getByLabelText("Plugin files"), {
            target: {
                files: [
                    new File(["id: com.example.hello\n"], "plugin.yaml"),
                    new File([new Uint8Array([0, 97, 115, 109])], "hello.wasm"),
                    new File(["sig"], "hello.wasm.minisig"),
                    new File(["untrusted comment: k\nRWQ"], "me.pub"),
                ],
            },
        });
        await waitFor(() => expect(screen.getByTestId("bulk-install-files-next")).toBeEnabled());
        await user.click(screen.getByTestId("bulk-install-files-next"));
        await user.click(screen.getByTestId("bulk-install-next"));
        await user.click(await screen.findByRole("button", { name: /^install$/i }));
        await user.click(await screen.findByTestId("bulk-install-confirm"));

        await screen.findByTestId("bulk-install-results");
        const source = installMock.mock.calls[0]![3];
        expect(source.kind).toBe("files");
        if (source.kind === "files") {
            expect(Array.from(source.build.wasm)).toEqual([0, 97, 115, 109]);
            expect(source.build.publisherPubkey).toBe("untrusted comment: k\nRWQ");
            expect(source.build.grantedCapabilities).toEqual([]);
        }
        expect(installMock.mock.calls[0]![1]).toEqual(["a1", "a2", "a3", "a4"]);
        const row = screen.getByTestId("bulk-install-row-a2");
        expect(row).toHaveTextContent("needs agent upgrade");
        expect(row).toHaveTextContent("missing host_fs_listdir_page");
    });

    it("shows the server's refusal and keeps the hosts", async () => {
        const user = userEvent.setup();
        installMock.mockRejectedValue(new Error('403: {"error":"forbidden","permission":"plugins:manage"}'));
        renderDialog();
        await user.click(await screen.findByText("Hello"));
        await user.click(screen.getByRole("checkbox", { name: "Include delta" }));
        await grantAndConfirm(user);
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalled());
        expect(screen.queryByTestId("bulk-install-results")).toBeNull();
        expect(screen.getByTestId("bulk-target-list")).toBeInTheDocument();
    });
});
