import { fireEvent, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import en from "@/i18n/locales/en-US/sshTools.json";
import type { ActivityItem, Host } from "@/lib/api";
import SSHToolsSettings from "@/pages/settings/SSHToolsSettings";
import { accessAs } from "@/testing/access";
import { confirmWith } from "@/testing/dialogs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { HostContextProvider, type HostContextValue } from "./HostContext";
import SSHToolsTab from "./SSHToolsTab";

const api = vi.hoisted(() => ({ getSSHPolicy: vi.fn(), setSSHPolicy: vi.fn(), listProjectActivities: vi.fn() }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), ...api }));
const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const event = (id: number, action: string, more: Partial<ActivityItem> = {}): ActivityItem =>
    ({ id, action, outcome: "success", at: new Date().toISOString(), actor_name: "li", count: 1, ...more }) as ActivityItem;

beforeEach(() => {
    vi.clearAllMocks();
    as.role = "admin";
    api.getSSHPolicy.mockResolvedValue({ enabled: true, recorded: true });
    api.listProjectActivities.mockResolvedValue({ items: [] });
});

const page = (host: Partial<Host> = {}) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider value={{ access: accessAs("admin"), live: true, host: { hostname: "web-01", serves_ssh: true, forwards_ports: true, ...host } } as HostContextValue}>
                <SSHToolsTab projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="" active />
            </HostContextProvider>
        </MemoryRouter>,
    );

it("gives the two commands, with the project and the name of the host", async () => {
    page({ primary_alias: "shop.web" });
    expect(await screen.findByText("platypus-cli ssh setup --project prod")).toBeInTheDocument();
    expect(screen.getByText("ssh shop.web")).toBeInTheDocument();
    expect(screen.getByText(en.use.recorded)).toBeInTheDocument();
});

it("offers VS Code only where the agent forwards ports", async () => {
    const { unmount } = page();
    expect(await screen.findByText(/in the list of VS Code/)).toBeInTheDocument();
    unmount();
    page({ forwards_ports: false });
    expect(await screen.findByText(/VS Code and ssh -L do not work here/)).toBeInTheDocument();
});

it("gives no command for a name that setup leaves out", async () => {
    page({ primary_alias: "shop web" });
    expect(await screen.findByText(/SSH cannot take the name shop web/)).toBeInTheDocument();
    expect(screen.queryByText(/ssh setup/)).not.toBeInTheDocument();
});

it("says why it does not work, and what is not recorded", async () => {
    const { unmount } = page({ serves_ssh: false });
    expect(await screen.findByText(en.use.agent)).toBeInTheDocument();
    unmount();
    api.getSSHPolicy.mockResolvedValue({ enabled: true, recorded: false });
    const second = page();
    expect(await screen.findByText(en.use.notRecorded)).toBeInTheDocument();
    second.unmount();
    api.getSSHPolicy.mockResolvedValue({ enabled: false, recorded: true });
    page();
    expect(await screen.findByText(en.use.projectOff)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: en.use.settings })).toHaveAttribute("href", "/projects/prod/settings/ssh-tools");
});

it("lists what was done, and says of a shell alone whether it was recorded", async () => {
    api.listProjectActivities.mockResolvedValue({
        items: [
            event(5, "ssh.shell", { meta: { host_user: "deploy", recorded: true } }),
            event(4, "ssh.shell", { meta: { host_user: "deploy", recorded: false } }),
            event(3, "ssh.command", { meta: { command: "rsync --server ." } }),
            event(2, "ssh.connect", { meta: { target: "localhost:8080" } }),
            event(1, "ssh.shell", { outcome: "error", error: "the recording cannot be written", meta: { recorded: false } }),
        ],
    });
    page();
    await screen.findByText("rsync --server .");
    const rows = screen.getAllByRole("row").slice(1).map((row) => row.textContent);
    expect(rows[0]).toContain("Opened a shell, recorded");
    expect(rows[1]).toContain("Opened a shell, not recorded");
    expect(rows[2]).not.toContain("recorded");
    expect(rows[3]).toContain("Forwarded a port to localhost:8080");
    expect(rows[4]).toContain("the recording cannot be written");
    expect(rows[4]).not.toContain("not recorded");
    expect(api.listProjectActivities).toHaveBeenCalledWith("p1", expect.objectContaining({ targetId: "a1" }));
});

it("says that a connection was refused, and why", async () => {
    api.listProjectActivities.mockResolvedValue({
        items: [
            event(4, "ssh.open", { outcome: "denied", error: "ssh is turned off", meta: { refused: "conflict" } }),
            event(3, "ssh.open", { outcome: "denied", error: "forbidden" }),
            event(2, "ssh.open", { outcome: "error", error: "agent a1 not connected", meta: { refused: "offline" } }),
            event(1, "ssh.open"),
        ],
    });
    page();
    await screen.findByText(en.recent.why.off);
    const rows = screen.getAllByRole("row").slice(1).map((row) => row.textContent);
    expect(rows[0]).toContain(en.recent.refused + en.recent.why.off);
    expect(rows[1]).toContain(en.recent.refused + en.recent.why.denied);
    expect(rows[2]).toContain(en.recent.notOpen + "agent a1 not connected");
    expect(rows[3]).toContain(en.recent.open);
    expect(rows.join()).not.toContain("ssh is turned off");
});

const settings = () => renderWithQueryClient(<MemoryRouter><SSHToolsSettings /></MemoryRouter>);

it("is turned off after a question", async () => {
    api.setSSHPolicy.mockResolvedValue({ enabled: false, recorded: true });
    settings();
    const toggle = await screen.findByRole("switch", { name: en.policy.switch });
    fireEvent.click(toggle);
    expect(api.setSSHPolicy).not.toHaveBeenCalled();
    await confirmWith(en.policy.turnOffButton);
    await waitFor(() => expect(api.setSSHPolicy).toHaveBeenCalledWith("p1", false));
    await waitFor(() => expect(toggle).not.toBeChecked());
});

it("shows the switch to those who may not change it", async () => {
    as.role = "viewer";
    settings();
    expect(await screen.findByRole("switch", { name: en.policy.switch })).toBeDisabled();
});
