import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import type { Host, HostSysInfo } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listInstallPlatforms: () => Promise.resolve({ version: "v2.0.1", platforms: [{ os: "linux", arch: "amd64" }] }),
}));
vi.mock("@/pages/alerts/mutes/later", () => ({ HostMuted: () => null }));
vi.mock("./HostProblems", () => ({ default: () => null }));
vi.mock("./HostNote", () => ({ default: () => null }));
vi.mock("./ControlProof", () => ({ default: () => null }));

import { HostContextProvider } from "./HostContext";
import InfoTab from "./InfoTab";

const host = { id: "h1", project_id: "p1", agent_id: "a1", os: "linux", arch: "amd64", approval_status: "approved", online: true } as Host;

// The agent answered before the upgrade; the server has recorded the new one.
it("shows the version that the agent has after an upgrade", async () => {
    renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider
                value={{
                    host: { ...host, build_version: "v2.0.1" },
                    hostID: "h1",
                    access: accessAs("admin"),
                    live: true,
                    installed: null,
                    sysInfo: { build_version: "v2.0.0" } as HostSysInfo,
                    sysInfoError: null,
                    sysInfoAt: Date.now(),
                    refreshSysInfo: () => {},
                }}
            >
                <InfoTab />
            </HostContextProvider>
        </MemoryRouter>,
    );
    expect(await screen.findByText("up to date")).toBeInTheDocument();
    expect(screen.getByText("v2.0.1")).toBeInTheDocument();
    expect(screen.queryByText("v2.0.0")).toBeNull();
});
