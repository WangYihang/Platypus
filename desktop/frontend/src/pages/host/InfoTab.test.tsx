import { fireEvent, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import type { Host, HostSysInfo } from "@/lib/api";
import { TooltipProvider } from "@/components/ui/tooltip";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listInstallPlatforms: () => Promise.resolve({ version: "v2.0.1", platforms: [{ os: "linux", arch: "amd64" }] }),
}));
vi.mock("@/pages/tasks/useOpenTask", () => ({ useOpenTask: () => vi.fn() }));
vi.mock("@/pages/alerts/mutes/later", () => ({ HostMuted: () => null }));
vi.mock("./HostProblems", () => ({ default: () => null }));
vi.mock("./NewHostScripts", () => ({ default: () => null }));
vi.mock("./HostNote", () => ({ default: () => null }));
vi.mock("./ControlProof", () => ({ default: () => null }));

import { HostContextProvider } from "./HostContext";
import InfoTab from "./InfoTab";

const host = { id: "h1", project_id: "p1", agent_id: "a1", os: "linux", arch: "amd64", approval_status: "approved", online: true } as Host;

const page = (changed: Partial<Host>, sysInfo: Partial<HostSysInfo> | null) => (
    <MemoryRouter>
        <TooltipProvider>
        <HostContextProvider
            value={{
                host: { ...host, ...changed },
                hostID: "h1",
                access: accessAs("admin"),
                live: true,
                installed: null,
                sysInfo: sysInfo as HostSysInfo | null,
                sysInfoError: null,
                sysInfoAt: Date.now(),
                refreshSysInfo: () => {},
            }}
        >
            <InfoTab />
        </HostContextProvider>
        </TooltipProvider>
    </MemoryRouter>
);

const show = (changed: Partial<Host>, sysInfo: Partial<HostSysInfo> | null = {}) => renderWithQueryClient(page(changed, sysInfo));

// The agent answered before the upgrade; the server has recorded the new one.
it("shows the version that the agent has after an upgrade", async () => {
    show({ build_version: "v2.0.1" }, { build_version: "v2.0.0" });
    expect(await screen.findByText("up to date")).toBeInTheDocument();
    expect(screen.getByText("v2.0.1")).toBeInTheDocument();
    expect(screen.queryByText("v2.0.0")).toBeNull();
});

// The live answer takes the row "Memory" away, which is above the version.
it("keeps the open upgrade dialog when the agent answers", async () => {
    const old = { build_version: "v2.0.0", mem_total_bytes: 1024 ** 3 };
    const { rerender } = show(old, null);
    fireEvent.click(await screen.findByRole("button", { name: /upgrade/i }));
    const dialog = await screen.findByRole("alertdialog");
    expect(screen.getByText("Memory")).toBeInTheDocument();
    rerender(page(old, { build_version: "v2.0.0" }));
    expect(screen.queryByText("Memory")).toBeNull();
    expect(dialog).toBeInTheDocument();
});

it.each<[string, Partial<Host>, string[]]>([
    ["both", { machine_id: "m1", machine: { hardware_id: "4c4c4544", serial_number: "2Q55JM2" } }, ["4c4c4544", "2Q55JM2"]],
    ["a virtual machine", { machine_id: "m1", machine_type: "vm", machine: { hardware_id: "4c4c4544" } }, ["A virtual machine has none of its own"]],
    ["nothing", { machine: { missing: "no_permission" } }, [
        "None. If the agent is installed again, this will be a new host.",
        "Not known: the agent does not run as root. If the system is installed again, it will not be recognised.",
    ]],
    ["no permission to see it", { machine: { hidden: true } }, ["None", "Hidden. You need the permission inventory:secrets."]],
])("says what tells the machine: %s", (_, changed, texts) => {
    show(changed);
    for (const text of texts) expect(screen.getAllByText(text).length).toBeGreaterThan(0);
});

it("says how each public address was found, as the agent says now", async () => {
    const info = { ip: "198.51.100.7", version: 4 };
    show(
        { public_ipv4: "198.51.100.7", public_addresses: [{ ip: "198.51.100.7", source: "link", info }] },
        { public_addresses: [{ ip: "198.51.100.7", source: "link" }, { ip: "2001:db8::7", source: "website", by: "api6.ipify.org" }] },
    );
    expect(await screen.findByText("Seen by the server")).toBeInTheDocument();
    expect(screen.getByText("Website api6.ipify.org")).toBeInTheDocument();
});
