import { ApiError } from "@/lib/apiError";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    startBulkExec: vi.fn(),
    startBulkAgentUpgrade: vi.fn(),
    addSSHKeys: vi.fn(),
    sendFileToHosts: vi.fn(),
    checkPackageUpdates: vi.fn(),
    getAgentUpgradeSummary: vi.fn(),
}));
vi.mock("@/lib/api/agents/plugins", async (orig) => ({
    ...(await orig<typeof import("@/lib/api/agents/plugins")>()),
    startBulkInstall: vi.fn(),
    startBulkPluginUpgrade: vi.fn(),
    inspectPluginManifest: vi.fn(),
}));
vi.mock("@/lib/api/marketplace", async (orig) => ({
    ...(await orig<typeof import("@/lib/api/marketplace")>()),
    searchPlugins: vi.fn(),
    inspectMarketplacePlugin: vi.fn(),
}));

import {
    type AgentUpgradeSummary,
    type BulkTask,
    type Host,
    addSSHKeys,
    checkPackageUpdates,
    getAgentUpgradeSummary,
    sendFileToHosts,
    startBulkAgentUpgrade,
    startBulkExec,
} from "@/lib/api";
import {
    type PluginUpdate,
    inspectPluginManifest,
    startBulkInstall,
    startBulkPluginUpgrade,
} from "@/lib/api/agents/plugins";
import { type MarketplaceBuild, type MarketplacePlugin, inspectMarketplacePlugin, searchPlugins } from "@/lib/api/marketplace";
import { confirmWith } from "@/testing/dialogs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import BulkAddKeyDialog from "./BulkAddKeyDialog";
import BulkExecDialog from "./BulkExecDialog";
import BulkInstallPluginDialog from "./BulkInstallPluginDialog";
import BulkPluginUpgradeDialog from "./BulkPluginUpgradeDialog";
import BulkSendFileDialog from "./BulkSendFileDialog";
import BulkUpdatesDialog from "./BulkUpdatesDialog";
import BulkUpgradeDialog from "./BulkUpgradeDialog";

const mk = (id: string, agent_id: string | undefined, online: boolean) =>
    ({ id, agent_id, hostname: id, online, last_seen_at: "2026-01-01T00:00:00Z", build_version: "1.6.0" }) as Host;
const hosts = [mk("alpha", "a1", true), mk("bravo", "a2", true), mk("charlie", "a3", false), mk("delta", undefined, true)];
const task = { id: "t1" } as BulkTask;

const props = () => ({ projectID: "p1", hosts, selector: "tag:env=prod", open: true, onOpenChange: vi.fn() });

beforeEach(() => vi.resetAllMocks());

describe("running a command", () => {
    it("leaves look-only hosts out, and says how many", async () => {
        vi.mocked(startBulkExec).mockResolvedValue(task);
        const some = [{ ...hosts[0]!, look_only: true }, hosts[1]!];
        renderWithQueryClient(<BulkExecDialog {...props()} hosts={some} />);
        expect(screen.getByTestId("bulk-target-counts")).toHaveTextContent("1 of 2 hosts selected · 1 look only");
        expect(screen.getByRole("checkbox", { name: "Include alpha" })).toBeDisabled();
        expect(screen.getByText("look only, left out")).toBeInTheDocument();
        await userEvent.type(screen.getByLabelText("Command"), "uptime");
        await userEvent.click(screen.getByRole("button", { name: "Run on 1 host" }));
        expect(vi.mocked(startBulkExec).mock.calls[0]?.[1]).toMatchObject({ agent_ids: ["a2"] });
    });

    it("previews the hosts, with offline and agentless ones marked", () => {
        renderWithQueryClient(<BulkExecDialog {...props()} />);
        expect(screen.getByTestId("bulk-target-counts")).toHaveTextContent(
            "3 of 4 hosts selected · 1 offline · 1 without an agent",
        );
        expect(screen.getByRole("checkbox", { name: "Include delta" })).toBeDisabled();
    });

    it("needs the number of hosts, goes to the ticked ones and leads to the task", async () => {
        vi.mocked(startBulkExec).mockResolvedValue(task);
        const user = userEvent.setup();
        const p = props();
        renderWithQueryClient(<BulkExecDialog {...p} />);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await user.click(screen.getByRole("checkbox", { name: "Include bravo" }));
        const run = screen.getByRole("button", { name: "Run on 2 hosts" });
        expect(run).toBeDisabled();
        await user.type(screen.getByLabelText(/to confirm/), "2");
        await user.click(run);
        await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
        expect(p.onOpenChange).toHaveBeenCalledWith(false);
        expect(startBulkExec).toHaveBeenCalledWith("p1", {
            agent_ids: ["a1", "a3"],
            command: "uptime",
            shell: true,
            timeout_ms: 30_000,
            selector: "tag:env=prod",
        });
    });

    it("needs no number for one host", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<BulkExecDialog {...props()} hosts={hosts.slice(0, 1)} />);
        expect(screen.queryByLabelText(/to confirm/)).toBeNull();
        await user.type(screen.getByLabelText("Command"), "uptime");
        expect(screen.getByRole("button", { name: "Run on 1 host" })).toBeEnabled();
    });

    it("keeps the form when the server refuses", async () => {
        vi.mocked(startBulkExec).mockRejectedValue(new Error("too many tasks are running"));
        const user = userEvent.setup();
        renderWithQueryClient(<BulkExecDialog {...props()} hosts={hosts.slice(0, 1)} />);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await user.click(screen.getByRole("button", { name: "Run on 1 host" }));
        expect(await screen.findByText(/too many tasks are running/i)).toBeInTheDocument();
        expect(screen.getByLabelText("Command")).toHaveValue("uptime");
        expect(openTask).not.toHaveBeenCalled();
    });

    it("refuses more hosts than the server takes", () => {
        const many = Array.from({ length: 501 }, (_, i) => mk(`h${i}`, `a${i}`, true));
        renderWithQueryClient(<BulkExecDialog {...props()} hosts={many} />);
        expect(screen.getByText("At most 500 hosts at once; untick 1.")).toBeInTheDocument();
    });
});

it("upgrades agents to the latest build after a normal confirmation", async () => {
    vi.mocked(getAgentUpgradeSummary).mockResolvedValue({ latest_agent_version: "2.6.0" } as AgentUpgradeSummary);
    vi.mocked(startBulkAgentUpgrade).mockResolvedValue(task);
    renderWithQueryClient(<BulkUpgradeDialog {...props()} />);
    await screen.findByText("2.6.0");
    expect(screen.queryByLabelText(/to confirm/)).toBeNull();
    fireEvent.click(screen.getByRole("button", { name: "Upgrade on 3 hosts…" }));
    await confirmWith("Upgrade");
    await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
    expect(startBulkAgentUpgrade).toHaveBeenCalledWith("p1", {
        agent_ids: ["a1", "a2", "a3"],
        selector: "tag:env=prod",
        target_version: "2.6.0",
        channel: "stable",
    });
});

it("upgrades a plugin after a normal confirmation", async () => {
    vi.mocked(startBulkPluginUpgrade).mockResolvedValue(task);
    const update = {
        plugin_id: "com.example.hello",
        latest_version: "0.3.0",
        publisher_key_id: "k",
        publisher_status: "trusted",
        hosts_behind: 5,
    } as PluginUpdate;
    renderWithQueryClient(<BulkPluginUpgradeDialog {...props()} hosts={hosts.slice(0, 2)} update={update} />);
    expect(screen.getByText(/3 more hosts run an older version/)).toBeInTheDocument();
    fireEvent.click(screen.getByRole("button", { name: "Upgrade on 2 hosts…" }));
    await confirmWith("Upgrade");
    await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
    expect(startBulkPluginUpgrade).toHaveBeenCalledWith(
        "p1",
        ["a1", "a2"],
        "plugin_updates:com.example.hello",
        "com.example.hello",
        "0.3.0",
    );
});

describe("installing a plugin", () => {
    const plugin = {
        plugin_id: "com.example.hello", version: "0.2.0", name: "Hello", author: "", license: "", homepage: "",
        description: "says hello", latest_version: "0.2.0", publisher_key_id: "k", wasm_url: "", signature_url: "",
        wasm_sha256_hex: "", capabilities: ["log", "fs.read"],
    } as MarketplacePlugin;

    beforeEach(() => {
        vi.mocked(searchPlugins).mockResolvedValue([plugin]);
        vi.mocked(inspectMarketplacePlugin).mockResolvedValue({
            capabilities: [{ family: "log" }, { family: "fs.read", paths: ["/etc/example"] }], build_sha256: "f1",
        } as MarketplaceBuild);
    });

    it("takes a marketplace version, one grant, then the hosts", async () => {
        vi.mocked(startBulkInstall).mockResolvedValue(task);
        const user = userEvent.setup();
        renderWithQueryClient(<BulkInstallPluginDialog {...props()} />);
        await user.click(await screen.findByText("Hello"));
        expect(await screen.findByText("/etc/example")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: /read-only inspection/i }));
        await user.click(screen.getByRole("button", { name: /^install$/i }));
        await user.click(await screen.findByRole("button", { name: "Install on 3 hosts…" }));
        expect(await screen.findByRole("alertdialog")).toHaveTextContent("Install Hello 0.2.0 on 3 hosts?");
        await confirmWith("Install");
        await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
        const [pid, agents, selector, source] = vi.mocked(startBulkInstall).mock.calls[0]!;
        expect([pid, agents, selector]).toEqual(["p1", ["a1", "a2", "a3"], "tag:env=prod"]);
        expect(source).toMatchObject({ kind: "marketplace", pluginID: "com.example.hello", version: "0.2.0", buildSHA256: "f1" });
        expect(source.kind === "marketplace" && source.grantedCapabilities.length).toBeGreaterThan(0);
    });

    it("sends the files of a self-built plugin, and explains a refusal", async () => {
        vi.mocked(inspectPluginManifest).mockResolvedValue({
            plugin_id: "com.example.hello", name: "Hello", version: "0.2.0", author: "", description: "",
            entry: "hello.wasm", sig_file: "hello.wasm.minisig", manifest_key_id: "k", publisher_key_id: "k",
            capabilities: [{ family: "log" }],
        });
        vi.mocked(startBulkInstall).mockRejectedValue(
            new ApiError(403, '{"error":"forbidden","permission":"plugins:manage"}'),
        );
        const user = userEvent.setup();
        renderWithQueryClient(<BulkInstallPluginDialog {...props()} />);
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
        const next = screen.getByRole("button", { name: "Review capabilities" });
        await waitFor(() => expect(next).toBeEnabled());
        await user.click(next);
        await user.click(await screen.findByRole("button", { name: /^install$/i }));
        await user.click(await screen.findByRole("button", { name: "Install on 3 hosts…" }));
        await confirmWith("Install");
        expect(await screen.findByText(/plugins:manage/)).toBeInTheDocument();
        const source = vi.mocked(startBulkInstall).mock.calls[0]![3];
        if (source.kind !== "files") throw new Error("not from files");
        expect(Array.from(source.build.wasm)).toEqual([0, 97, 115, 109]);
        expect(source.build.publisherPubkey).toBe("untrusted comment: k\nRWQ");
    });
});

it("checks for updates at once, for security only unless told otherwise", async () => {
    vi.mocked(checkPackageUpdates).mockResolvedValue(task);
    const user = userEvent.setup();
    renderWithQueryClient(<BulkUpdatesDialog {...props()} />);
    expect(screen.getByRole("radio", { name: /Security updates/ })).toBeChecked();
    await user.click(screen.getByRole("radio", { name: /All updates/ }));
    await user.click(screen.getByRole("button", { name: "Check 3 hosts" }));
    await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
    expect(checkPackageUpdates).toHaveBeenCalledWith("p1", { agent_ids: ["a1", "a2", "a3"], security_only: false, selector: "tag:env=prod" });
});

it("adds keys, one per line, for a user", async () => {
    vi.mocked(addSSHKeys).mockResolvedValue(task);
    const user = userEvent.setup();
    renderWithQueryClient(<BulkAddKeyDialog {...props()} />);
    fireEvent.change(screen.getByLabelText("Public keys"), { target: { value: " ssh-ed25519 AAAA a \n\nssh-ed25519 BBBB b" } });
    await user.type(screen.getByLabelText(/to confirm/), "3");
    const add = screen.getByRole("button", { name: "Add on 3 hosts" });
    expect(add).toBeDisabled();
    await user.type(screen.getByLabelText("User"), "deploy");
    await user.click(add);
    await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
    expect(addSSHKeys).toHaveBeenCalledWith("p1", {
        agent_ids: ["a1", "a2", "a3"], user: "deploy", keys: ["ssh-ed25519 AAAA a", "ssh-ed25519 BBBB b"], selector: "tag:env=prod",
    });
});

describe("sending a file", () => {
    const takers = [
        { ...mk("alpha", "a1", true), os: "linux", takes_files: true },
        { ...mk("bravo", "a2", true), os: "linux", takes_files: false },
        { ...mk("charlie", "a3", true), os: "windows", takes_files: false },
    ];

    it("goes to the hosts that can take it, into a folder under its own name", async () => {
        vi.mocked(sendFileToHosts).mockResolvedValue(task);
        const user = userEvent.setup();
        renderWithQueryClient(<BulkSendFileDialog {...props()} hosts={takers} />);
        expect(screen.getByTestId("bulk-target-bravo")).toHaveTextContent("agent too old: upgrade it first");
        expect(screen.getByTestId("bulk-target-charlie")).toHaveTextContent("not a Linux host");
        const send = screen.getByRole("button", { name: "Send to 1 host" });
        await user.type(screen.getByLabelText("Path on the hosts"), "/etc/nginx/");
        expect(send).toBeDisabled();
        const file = new File(["user www;"], "nginx.conf");
        await user.upload(screen.getByLabelText("File"), file);
        expect(screen.getByLabelText("Path on the hosts")).toHaveValue("/etc/nginx/nginx.conf");
        await user.type(screen.getByLabelText("Mode (optional)"), "0640");
        await user.click(send);
        await waitFor(() => expect(openTask).toHaveBeenCalledWith(task));
        expect(sendFileToHosts).toHaveBeenCalledWith("p1", file, {
            agent_ids: ["a1"], path: "/etc/nginx/nginx.conf", owner: undefined, mode: "0640", selector: "tag:env=prod",
        });
    });

    it("refuses a file that is too large before it is sent", async () => {
        const user = userEvent.setup();
        renderWithQueryClient(<BulkSendFileDialog {...props()} hosts={takers} />);
        const file = new File([""], "disk.img");
        Object.defineProperty(file, "size", { value: (64 << 20) + 1 });
        await user.upload(screen.getByLabelText("File"), file);
        await user.type(screen.getByLabelText("Path on the hosts"), "/srv/disk.img");
        expect(screen.getByRole("alert")).toHaveTextContent("The file is larger than 64 MB.");
        expect(screen.getByRole("button", { name: "Send to 1 host" })).toBeDisabled();
    });
});
