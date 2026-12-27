import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("../../../../lib/api", () => ({
    listInstallPlatforms: vi.fn().mockResolvedValue({ version: "v2.5.0", platforms: [{ os: "linux", arch: "amd64" }] }),
}));
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => vi.fn() }));

import AgentUpgradeNotice from "./AgentUpgradeNotice";

function renderNotice(needsUpgrade: boolean, platform = "linux/amd64") {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <AgentUpgradeNotice
                feature="Environment"
                pluginID="com.platypus.sys-env-linux"
                hold={{
                    version: "1.1.0",
                    reason: needsUpgrade
                        ? "needs agent upgrade: missing host_fs_listdir_page"
                        : "unsupported plugin: imports env::x that no agent provides",
                    missing: ["host_fs_listdir_page"],
                    needs_agent_upgrade: needsUpgrade,
                }}
                projectID="p1"
                hostID="h1"
                agentID="a1"
                agentVersion="v2.0.0"
                platform={platform}
            />
        </QueryClientProvider>,
    );
}

describe("<AgentUpgradeNotice>", () => {
    it("explains the held-back collector and offers the upgrade", async () => {
        renderNotice(true);
        expect(screen.getByText("Environment needs a newer agent")).toBeInTheDocument();
        expect(screen.getByRole("alert")).toHaveTextContent("missing host_fs_listdir_page");
        expect(await screen.findByText(/Upgrade the agent to v2.5.0/)).toBeInTheDocument();
        expect(screen.getByTestId("host-upgrade-button")).toHaveTextContent("Upgrade");
    });

    it("offers no upgrade to an agent that does not exist for the platform", async () => {
        renderNotice(true, "linux/mips");
        expect(await screen.findByText(/There is no agent v2.5.0 for linux\/mips/)).toBeInTheDocument();
        expect(screen.queryByTestId("host-upgrade-button")).not.toBeInTheDocument();
    });

    it("offers no upgrade when an upgrade would not help", () => {
        renderNotice(false);
        expect(screen.getByText("Environment cannot run on this agent")).toBeInTheDocument();
        expect(screen.queryByTestId("host-upgrade-button")).not.toBeInTheDocument();
    });
});
