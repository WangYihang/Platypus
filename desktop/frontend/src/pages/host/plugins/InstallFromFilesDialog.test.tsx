// Spec for "Install from files" (#509): the operator picks or drops
// the four files of a plugin they built and signed, sees what the
// manifest says, grants capabilities, and installs through the inline
// route. The API client is mocked; the server's manifest reading is
// its own Go test.

import { ApiError } from "@/lib/apiError";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const toastMocks = vi.hoisted(() => ({
    success: vi.fn(),
    error: vi.fn(),
    info: vi.fn(),
    warning: vi.fn(),
}));
vi.mock("sonner", () => ({ toast: toastMocks }));

vi.mock("@/lib/api/agents/plugins", () => ({
    inspectPluginManifest: vi.fn(),
    installFromFiles: vi.fn(),
}));

import { inspectPluginManifest, installFromFiles } from "@/lib/api/agents/plugins";
import type { PluginBundleInfo } from "@/lib/api/agents/plugins";
import InstallFromFilesDialog from "./InstallFromFilesDialog";

const mocked = {
    inspect: vi.mocked(inspectPluginManifest),
    install: vi.mocked(installFromFiles),
};

const PUB = "untrusted comment: minisign public key 0123456789abcdef\nRWQ...\n";

const info: PluginBundleInfo = {
    plugin_id: "com.example.hello",
    name: "Hello",
    version: "0.1.0",
    author: "Jane",
    description: "",
    entry: "hello.wasm",
    sig_file: "hello.wasm.minisig",
    manifest_key_id: "0123456789abcdef",
    publisher_key_id: "0123456789abcdef",
    capabilities: [{ family: "log" }, { family: "fs.read", paths: ["/etc"] }],
};

beforeEach(() => {
    mocked.inspect.mockReset();
    mocked.install.mockReset();
    toastMocks.error.mockReset();
});

function renderOpen() {
    const onClose = vi.fn();
    const onInstalled = vi.fn();
    const client = new QueryClient({
        defaultOptions: { queries: { retry: false }, mutations: { retry: false } },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    render(
        <InstallFromFilesDialog
            open={true}
            projectID="proj1"
            agentID="agent-a1"
            onClose={onClose}
            onInstalled={onInstalled}
        />,
        { wrapper: Wrapper },
    );
    return { onInstalled };
}

function pick(...files: File[]) {
    fireEvent.change(screen.getByLabelText("Plugin files"), { target: { files } });
}

const manifestFile = () => new File(["id: com.example.hello\n"], "plugin.yaml");
const wasmFile = () => new File([new Uint8Array([0, 97, 115, 109])], "hello.wasm");
const sigFile = () => new File(["untrusted comment: sig\n"], "hello.wasm.minisig");
const pubFile = () => new File([PUB], "me.pub");

function pickAll() {
    pick(sigFile(), manifestFile(), new File(["x"], "README.md"), wasmFile(), pubFile());
}

async function grantReadOnlyAndInstall() {
    const user = userEvent.setup();
    await user.click(await screen.findByRole("button", { name: /review capabilities/i }));
    await user.click(await screen.findByRole("button", { name: /read-only inspection/i }));
    await user.click(screen.getByRole("button", { name: /^install$/i }));
}

describe("<InstallFromFilesDialog>", () => {
    it("recognises the files by extension and shows the manifest", async () => {
        mocked.inspect.mockResolvedValue(info);
        renderOpen();
        pickAll();

        expect(screen.getByText("plugin.yaml")).toBeInTheDocument();
        expect(screen.getByText("hello.wasm")).toBeInTheDocument();
        expect(screen.getByText("hello.wasm.minisig")).toBeInTheDocument();
        expect(screen.getByText("me.pub")).toBeInTheDocument();
        expect(screen.getByText(/ignored: README.md/i)).toBeInTheDocument();

        const manifest = await screen.findByTestId("plugin-manifest");
        expect(manifest).toHaveTextContent("com.example.hello");
        expect(manifest).toHaveTextContent("0.1.0");
        expect(manifest).toHaveTextContent("0123456789abcdef");
        expect(manifest).toHaveTextContent("fs.read");
        await waitFor(() => expect(mocked.inspect).toHaveBeenLastCalledWith(expect.any(Uint8Array), PUB));
        expect(new TextDecoder().decode(mocked.inspect.mock.lastCall![0])).toBe("id: com.example.hello\n");
        expect(screen.getByRole("button", { name: /review capabilities/i })).toBeEnabled();
    });

    it("warns about a withdrawn version", async () => {
        mocked.inspect.mockResolvedValue({ ...info, withdrawn_reason: "sends data away" });
        renderOpen();
        pickAll();
        expect(await screen.findByText(/^Do not install this version\..*sends data away$/)).toBeInTheDocument();
    });

    it("waits for the public key before it can install", async () => {
        mocked.inspect.mockResolvedValue({ ...info, publisher_key_id: undefined });
        renderOpen();
        pick(manifestFile(), wasmFile(), sigFile());
        await screen.findByTestId("plugin-manifest");
        expect(screen.getByText(/missing \(.pub from plugin keygen\)/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /review capabilities/i })).toBeDisabled();
    });

    it("blocks a public key that the manifest does not name", async () => {
        mocked.inspect.mockResolvedValue({ ...info, key_id_error: "plugin.yaml names publisher key 0123456789abcdef, but this public key is fedcba9876543210" });
        renderOpen();
        pickAll();
        expect(await screen.findByText(/but this public key is fedcba9876543210\. Pick the .pub/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /review capabilities/i })).toBeDisabled();
    });

    it("grants through the capability dialog and sends the files", async () => {
        mocked.inspect.mockResolvedValue(info);
        mocked.install.mockResolvedValue({
            status: "installed",
            plugin_id: info.plugin_id,
            version: info.version,
            progress: [{ phase: "PHASE_VERIFY_SIG" }, { phase: "PHASE_INSTALLED" }],
        });
        const { onInstalled } = renderOpen();
        pickAll();
        await screen.findByTestId("plugin-manifest");
        await grantReadOnlyAndInstall();

        await waitFor(() => expect(mocked.install).toHaveBeenCalled());
        const [pid, agent, args] = mocked.install.mock.calls[0]!;
        expect([pid, agent]).toEqual(["proj1", "agent-a1"]);
        expect(args).toMatchObject({ pluginID: "com.example.hello", version: "0.1.0", publisherPubkey: PUB });
        expect(args.grantedCapabilities.sort()).toEqual(["fs.read", "log"]);
        expect(Array.from(args.wasm)).toEqual([0, 97, 115, 109]);
        expect(new TextDecoder().decode(args.signature)).toBe("untrusted comment: sig\n");
        expect(await screen.findByText("Installed")).toBeInTheDocument();
        expect(onInstalled).toHaveBeenCalledWith("com.example.hello");
    });

    it("explains a 409 needs_agent_upgrade refusal", async () => {
        mocked.inspect.mockResolvedValue(info);
        mocked.install.mockRejectedValue(
            new ApiError(409, '{"error":"x","code":"needs_agent_upgrade","plugin_id":"com.example.hello","version":"0.1.0","missing":["host_fs_readlink"]}'),
        );
        renderOpen();
        pickAll();
        await screen.findByTestId("plugin-manifest");
        await grantReadOnlyAndInstall();
        expect(await screen.findByText(/too old for the plugin \(missing host_fs_readlink\)/)).toBeInTheDocument();
    });

    it("explains the agent's publisher key conflict", async () => {
        mocked.inspect.mockResolvedValue(info);
        mocked.install.mockResolvedValue({
            status: "failed",
            plugin_id: info.plugin_id,
            version: info.version,
            progress: [
                {
                    phase: "PHASE_FAILED",
                    error_code: "publisher_key_conflict",
                    error_message: "key id 0123456789abcdef is already pinned to a different key",
                },
            ],
        });
        renderOpen();
        pickAll();
        await screen.findByTestId("plugin-manifest");
        await grantReadOnlyAndInstall();
        expect(await screen.findByText("Install failed")).toBeInTheDocument();
        expect(screen.getByText(/already trusts a different public key/)).toBeInTheDocument();
        expect(screen.getByText(/already pinned to a different key/)).toBeInTheDocument();
    });

    it("explains a bad signature", async () => {
        mocked.inspect.mockResolvedValue(info);
        mocked.install.mockResolvedValue({
            status: "failed",
            plugin_id: info.plugin_id,
            version: info.version,
            progress: [{ phase: "PHASE_FAILED", error_code: "signature_mismatch", error_message: "invalid signature" }],
        });
        renderOpen();
        pickAll();
        await screen.findByTestId("plugin-manifest");
        await grantReadOnlyAndInstall();
        expect(await screen.findByText(/changed after it was signed/)).toBeInTheDocument();
    });
});
