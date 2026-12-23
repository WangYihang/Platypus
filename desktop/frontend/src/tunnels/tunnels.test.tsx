import { act, cleanup, fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import i18n from "@/i18n";
import en from "@/i18n/locales/en-US/tunnels.json";
import zh from "@/i18n/locales/zh-CN/tunnels.json";
import type { Tunnel, TunnelPolicy } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { HostContextProvider, type HostContextValue } from "@/pages/host/HostContext";
import PortForwardingTab from "@/pages/host/PortForwardingTab";
import PortForwardingSettings from "@/pages/settings/PortForwardingSettings";
import { accessAs } from "@/testing/access";
import { confirmWith } from "@/testing/dialogs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({
    listTunnels: vi.fn(),
    openTunnel: vi.fn(),
    endTunnel: vi.fn(),
    getTunnelPolicy: vi.fn(),
    setTunnelPolicy: vi.fn(),
    getMCPInfo: vi.fn(),
    getServerInfo: vi.fn(),
}));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), ...api }));

const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
const toast = vi.hoisted(() => ({ success: vi.fn(), error: vi.fn(), warning: vi.fn() }));
vi.mock("sonner", () => ({ toast }));

const tunnel = (id: string, more: Partial<Tunnel> = {}): Tunnel => ({
    id,
    host_id: "h1",
    hostname: "web-1",
    user_id: "u1",
    username: "vera",
    mode: "ports",
    started_at: new Date().toISOString(),
    ...more,
});
const policy = (more: Partial<TunnelPolicy> = {}): TunnelPolicy => ({
    server_enabled: true,
    enabled: true,
    targets: [{ target: "db.internal:5432", metadata: false }],
    ...more,
});

beforeEach(() => {
    vi.clearAllMocks();
    as.role = "admin";
    api.listTunnels.mockResolvedValue([]);
    api.getTunnelPolicy.mockResolvedValue(policy());
    api.getMCPInfo.mockResolvedValue({ url: "https://p.example/" });
    api.getServerInfo.mockResolvedValue({});
});
afterEach(async () => {
    vi.useRealTimers();
    await i18n.changeLanguage("en-US");
});

const settings = () =>
    renderWithQueryClient(
        <MemoryRouter>
            <PortForwardingSettings />
        </MemoryRouter>,
    );

const hostPage = (live = true, forwards_ports = true) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider value={{ access: accessAs(as.role), live, host: { forwards_ports } } as HostContextValue}>
                <PortForwardingTab projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="" active />
            </HostContextProvider>
        </MemoryRouter>,
    );

it("has the same texts in both languages", () => {
    const holes = (texts: Record<string, string>) =>
        Object.fromEntries(Object.entries(texts).map(([k, v]) => [k, [...new Set(v.match(/{{\w+}}/g))].toSorted()]));
    expect(holes(zh)).toEqual(holes(en));
});

describe("the project's settings", () => {
    it("say what a wide range opens and who can open tunnels", async () => {
        settings();
        expect(await screen.findByText(en["targets.wide"])).toBeInTheDocument();
        expect(screen.getByText(/169\.254\.169\.254/)).toBeInTheDocument();
        expect(screen.getByText(/operators and admins/)).toBeInTheDocument();
        cleanup();
        await i18n.changeLanguage("zh-CN");
        settings();
        expect(await screen.findByText(zh["targets.wide"])).toBeInTheDocument();
        expect(screen.getByText(/操作员和管理员/)).toBeInTheDocument();
    });

    it("add a target, warn if it includes metadata, and remove one", async () => {
        const wide = { target: "0.0.0.0/0:*", metadata: true };
        api.setTunnelPolicy.mockResolvedValue(policy({ targets: [...policy().targets, wide] }));
        settings();
        const box = await screen.findByRole("textbox", { name: "Target and ports" });
        const add = (text: string) => {
            fireEvent.change(box, { target: { value: text } });
            fireEvent.click(screen.getByRole("button", { name: "Add" }));
        };
        add("db.internal:5432");
        expect(await screen.findByText("db.internal:5432 is already in the list.")).toBeInTheDocument();
        expect(api.setTunnelPolicy).not.toHaveBeenCalled();

        add(" 0.0.0.0/0:* ");
        expect(await screen.findByText(en["targets.metadata"])).toBeInTheDocument();
        expect(api.setTunnelPolicy).toHaveBeenCalledWith("p1", true, ["db.internal:5432", "0.0.0.0/0:*"]);
        expect(toast.warning).toHaveBeenCalledWith(expect.stringContaining("metadata address"));
        expect(box).toHaveValue("");

        api.setTunnelPolicy.mockResolvedValue(policy());
        fireEvent.click(screen.getByRole("button", { name: "Remove 0.0.0.0/0:*" }));
        await confirmWith("Remove");
        await waitFor(() => expect(api.setTunnelPolicy).toHaveBeenLastCalledWith("p1", true, ["db.internal:5432"]));

        api.setTunnelPolicy.mockRejectedValue(new ApiError(400, JSON.stringify({ error: '"nope" has no ports' })));
        add("nope");
        expect(await screen.findByText('"nope" has no ports')).toBeInTheDocument();
        expect(box).toHaveValue("nope");
    });

    it("turn it on at once, and off after a question", async () => {
        api.getTunnelPolicy.mockResolvedValue(policy({ enabled: false }));
        api.setTunnelPolicy.mockResolvedValueOnce(policy());
        settings();
        const toggle = await screen.findByRole("switch", { name: "Allow port forwarding" });
        fireEvent.click(toggle);
        await waitFor(() => expect(toggle).toBeChecked());
        expect(api.setTunnelPolicy).toHaveBeenLastCalledWith("p1", true, ["db.internal:5432"]);

        api.setTunnelPolicy.mockResolvedValueOnce(policy({ enabled: false }));
        fireEvent.click(toggle);
        expect(api.setTunnelPolicy).toHaveBeenCalledTimes(1);
        await confirmWith("Turn off");
        await waitFor(() => expect(toggle).not.toBeChecked());
    });

    it("say that the server has it off", async () => {
        api.getTunnelPolicy.mockResolvedValue(policy({ server_enabled: false }));
        settings();
        expect(await screen.findByText(en["policy.serverOff"])).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Server settings" })).toHaveAttribute("href", "/admin/settings");
    });

    it("are read only without the permission", async () => {
        as.role = "operator";
        settings();
        expect(await screen.findByRole("switch")).toBeDisabled();
        expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
        expect(screen.queryByRole("button", { name: /Remove/ })).not.toBeInTheDocument();
        expect(screen.getByText(en["list.own"])).toBeInTheDocument();
    });

    it("list the open tunnels and end one", async () => {
        api.listTunnels.mockResolvedValue([tunnel("t1"), tunnel("t2", { username: "omar", hostname: "db-1", mode: "socks" })]);
        settings();
        const row = (await screen.findByText("omar")).closest("tr")!;
        expect(row).toHaveTextContent("SOCKS");
        expect(within(row).getByRole("link", { name: "db-1" })).toHaveAttribute("href", "/projects/prod/hosts/h1/port-forwarding");
        fireEvent.click(within(row).getByRole("button", { name: "End the tunnel of omar through db-1" }));
        expect(api.endTunnel).not.toHaveBeenCalled();
        await confirmWith("End");
        await waitFor(() => expect(api.endTunnel).toHaveBeenCalledWith("p1", "t2"));
    });
});

describe("the host page", () => {
    const fill = async (target: string) =>
        fireEvent.change(await screen.findByRole("textbox", { name: "Target" }), { target: { value: target } });

    it("writes the command for a target and for SOCKS", async () => {
        hostPage();
        await fill("web.internal:443");
        expect(screen.getByText("platypus-cli forward -L 8443:web.internal:443 --server https://p.example")).toBeInTheDocument();
        fireEvent.change(screen.getByRole("textbox", { name: "Port on your computer" }), { target: { value: "9000" } });
        expect(screen.getByText(/-L 9000:web\.internal:443/)).toBeInTheDocument();

        await fill("web.internal");
        expect(screen.getByText(en["open.targetError"])).toBeInTheDocument();
        expect(screen.queryByText(/platypus-cli forward/)).not.toBeInTheDocument();

        fireEvent.mouseDown(screen.getByRole("tab", { name: "SOCKS proxy" }), { button: 0 });
        expect(await screen.findByText("platypus-cli forward -D 1080 --server https://p.example")).toBeInTheDocument();
    });

    it("offers the certificate the command has to trust", async () => {
        api.getMCPInfo.mockResolvedValue({ url: "https://p.example", ca_pem: "PEM" });
        hostPage();
        await fill("db.internal:5432");
        expect(screen.getByText(/--ca platypus-ca\.pem$/)).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "platypus-ca.pem" })).toHaveAttribute("download", "platypus-ca.pem");
    });

    it("shows the code while it works, and that the tunnel is open", async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        // Its clock is an hour behind: that must not matter.
        const expires_at = new Date(Date.now() - 3_600_000).toISOString();
        api.openTunnel.mockImplementation(async () => ({ id: "t9", code: "SECRET", expires_at }));
        hostPage();
        await fill("db.internal:5432");
        fireEvent.click(screen.getByRole("button", { name: "Get a code" }));
        expect(await screen.findByText("t9.SECRET")).toBeInTheDocument();
        expect(api.openTunnel).toHaveBeenCalledWith("p1", "h1", "ports");
        expect(screen.getByText(/for \d+ more seconds/)).toBeInTheDocument();

        await act(() => vi.advanceTimersByTimeAsync(61_000));
        expect(screen.queryByText("t9.SECRET")).not.toBeInTheDocument();
        expect(screen.getByText(en["open.codeOver"])).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "Get a new code" }));
        await screen.findByText("t9.SECRET");
        api.listTunnels.mockResolvedValue([tunnel("t9")]);
        await act(() => vi.advanceTimersByTimeAsync(3_000));
        expect(await screen.findByText(en["open.connected"])).toBeInTheDocument();
        expect(screen.queryByText("t9.SECRET")).not.toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Get a new code" })).toBeEnabled();
    });

    it("passes on why the server refuses", async () => {
        api.openTunnel.mockRejectedValue(
            new ApiError(501, JSON.stringify({ error: "the agent of this host does not forward ports", code: "unsupported" })),
        );
        hostPage();
        await fill("db.internal:5432");
        fireEvent.click(screen.getByRole("button", { name: "Get a code" }));
        expect(await screen.findByText("The agent of this host does not forward ports")).toBeInTheDocument();
    });

    it("says what is off and who can change it", async () => {
        api.getTunnelPolicy.mockResolvedValue(policy({ enabled: false }));
        hostPage();
        expect(await screen.findByText(en["open.projectOff"])).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Project settings" })).toHaveAttribute("href", "/projects/prod/settings/port-forwarding");
        expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
        cleanup();
        api.getTunnelPolicy.mockResolvedValue(policy({ server_enabled: false }));
        hostPage();
        expect(await screen.findByText(en["policy.serverOff"])).toBeInTheDocument();
        cleanup();
        api.getTunnelPolicy.mockResolvedValue(policy({ targets: [] }));
        hostPage();
        expect(await screen.findByText(en["open.allowedNone"])).toBeInTheDocument();
        cleanup();
        hostPage(true, false);
        expect(await screen.findByText(en["open.agent"])).toBeInTheDocument();
        expect(screen.queryByRole("textbox")).not.toBeInTheDocument();
    });

    it("opens nothing through a host that is offline, and lists only its tunnels", async () => {
        api.listTunnels.mockResolvedValue([tunnel("t1"), tunnel("t2", { host_id: "h2", username: "omar" })]);
        hostPage(false);
        await fill("db.internal:5432");
        expect(screen.getByRole("button", { name: "Get a code" })).toBeDisabled();
        expect(await screen.findByText("vera")).toBeInTheDocument();
        expect(screen.queryByText("omar")).not.toBeInTheDocument();
    });
});
