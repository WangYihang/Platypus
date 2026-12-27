// The three phases of the dialog, pick, confirm and progress, and an empty marketplace.

import { describe, expect, it, vi, beforeEach } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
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

const openTask = vi.hoisted(() => vi.fn());
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => openTask }));
vi.mock("@/lib/api/bulk", () => ({ taskOfOneEnded: vi.fn() }));

vi.mock("../../../lib/api/marketplace", () => ({
    searchPlugins: vi.fn(),
    inspectMarketplacePlugin: vi.fn(),
}));
vi.mock("../../../lib/api/agents/plugins", () => ({
    installFromMarketplace: vi.fn(),
}));

import { type MarketplaceBuild, inspectMarketplacePlugin, searchPlugins } from "../../../lib/api/marketplace";
import { installFromMarketplace } from "../../../lib/api/agents/plugins";
import type { BulkTask } from "@/lib/api/bulk";
import { ApiError } from "@/lib/apiError";
import InstallFromMarketplaceDialog from "./InstallFromMarketplaceDialog";

const TASK = { id: "t1" } as BulkTask;

const mocked = {
    searchPlugins: vi.mocked(searchPlugins),
    installFromMarketplace: vi.mocked(installFromMarketplace),
};

beforeEach(() => {
    mocked.searchPlugins.mockReset();
    mocked.installFromMarketplace.mockReset();
    vi.mocked(inspectMarketplacePlugin).mockReset().mockResolvedValue(build);
});

function makeClient(): QueryClient {
    return new QueryClient({
        defaultOptions: {
            queries: { retry: false, refetchOnMount: false, refetchOnWindowFocus: false },
            mutations: { retry: false },
        },
    });
}

function renderOpen() {
    const onClose = vi.fn();
    const client = makeClient();
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    const page = render(
        <InstallFromMarketplaceDialog
            open={true}
            projectID="proj1"
            agentID="agent-a1"
            onClose={onClose}
        />,
        { wrapper: Wrapper },
    );
    return { onClose, unmount: page.unmount };
}

const fakePlugin = {
    plugin_id: "com.example.x",
    version: "1.0.0",
    name: "Example Plugin",
    author: "Example Author",
    license: "Apache-2.0",
    homepage: "",
    description: "Does X",
    latest_version: "1.0.0",
    publisher_key_id: "abc",
    wasm_url: "",
    signature_url: "",
    wasm_sha256_hex: "",
    capabilities: ["fs.read", "log"],
    fetched_at_unix: 0,
};

const build = {
    plugin_id: fakePlugin.plugin_id,
    version: fakePlugin.version,
    capabilities: [{ family: "fs.read", paths: ["/etc/example"] }, { family: "log" }],
    build_sha256: "f1",
} as MarketplaceBuild;

describe("<InstallFromMarketplaceDialog>", () => {
    it("shows the catalog list when opened", async () => {
        mocked.searchPlugins.mockResolvedValueOnce([fakePlugin]);
        renderOpen();
        await waitFor(() => {
            expect(screen.getByText(/Example Plugin/i)).toBeInTheDocument();
        });
    });

    it("shows an empty state when the catalog is empty", async () => {
        mocked.searchPlugins.mockResolvedValueOnce([]);
        renderOpen();
        await waitFor(() => {
            expect(screen.getByText(/no plugins/i)).toBeInTheDocument();
        });
    });

    it("picks a plugin → opens cap confirm → install fires", async () => {
        mocked.searchPlugins.mockResolvedValueOnce([fakePlugin]);
        mocked.installFromMarketplace.mockResolvedValueOnce(TASK);

        const { onClose } = renderOpen();
        const user = userEvent.setup();

        await waitFor(() => screen.getByText(/Example Plugin/i));

        // Pick the plugin (its row's name is clickable).
        await user.click(screen.getByText(/Example Plugin/i));

        // What the version asks for is there without a click.
        expect(await screen.findByText("/etc/example")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: /read-only inspection/i }));
        await user.click(screen.getByRole("button", { name: /^install$/i }));

        await waitFor(() => {
            expect(mocked.installFromMarketplace).toHaveBeenCalledWith(
                "proj1",
                "agent-a1",
                expect.objectContaining({
                    pluginID: "com.example.x",
                    version: "1.0.0",
                    buildSHA256: "f1",
                    grantedCapabilities: expect.arrayContaining(["log", "fs.read"]),
                }),
            );
        });

        await waitFor(() => expect(openTask).toHaveBeenCalledWith(TASK));
        expect(onClose).toHaveBeenCalledOnce();
    });

    it("says why it was refused, also to who has left", async () => {
        mocked.searchPlugins.mockResolvedValue([fakePlugin]);
        let refuse: (e: Error) => void = () => {};
        mocked.installFromMarketplace.mockReturnValue(new Promise((_, no) => (refuse = no)));
        const { unmount } = renderOpen();
        const user = userEvent.setup();
        await user.click(await screen.findByText(/Example Plugin/i));
        await screen.findByText("/etc/example");
        await user.click(screen.getByRole("button", { name: /^install$/i }));
        expect(await screen.findByText("Checking the host…")).toBeInTheDocument();
        unmount();
        refuse(new ApiError(409, '{"error":"x","code":"publisher_not_trusted","key_id":"k1"}'));
        await waitFor(() => expect(toastMocks.error).toHaveBeenCalledWith(expect.stringMatching(/k1/)));
    });
});
