import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import type { Host, IssueInstallResponse, RelayPolicy } from "@/lib/api";
import { setLanguage } from "@/i18n";
import ThroughHosts from "@/pages/enrollment/install/ThroughHosts";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ getRelayPolicy: vi.fn(), setRelayPolicy: vi.fn(), setHostRelay: vi.fn(), listHosts: vi.fn(), listJoinKeys: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), ...api }));
const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }) }));
vi.mock("@/pages/host/HostTags", () => ({ default: () => null }));

import HostHeader from "@/pages/host/HostHeader";
import RelayCard from "./RelayCard";

const policy = (more: Partial<RelayPolicy> = {}): RelayPolicy => ({ server_enabled: true, enabled: true, never_hosts: [], refusing_hosts: [], ...more });
const host = { id: "h1", project_id: "p1", hostname: "web-1", os: "linux", online: true, approval_status: "approved", last_seen_at: new Date().toISOString() } as Host;

beforeEach(async () => {
    vi.clearAllMocks();
    as.role = "admin";
    await setLanguage("en-US");
    api.getRelayPolicy.mockResolvedValue(policy());
    api.setRelayPolicy.mockImplementation(async (_: string, enabled: boolean) => policy({ enabled }));
    api.setHostRelay.mockResolvedValue(undefined);
    api.listHosts.mockResolvedValue([host]);
    api.listJoinKeys.mockResolvedValue({ items: [
        { key_id: "plt_a", description: "Search only", includes_server: false },
        { key_id: "plt_b", description: "With address", includes_server: true },
    ] });
});

const card = () => renderWithQueryClient(<MemoryRouter><RelayCard project={{ id: "p1", slug: "shop" }} /></MemoryRouter>);
const header = () => renderWithQueryClient(<MemoryRouter><HostHeader host={host} access={accessAs(as.role)} live /></MemoryRouter>);
const button = () => screen.findByRole("switch", { name: "Connect them through other hosts" });

it("turns on at once, and off only after a question, as hosts go offline", async () => {
    api.getRelayPolicy.mockResolvedValue(policy({ enabled: false }));
    card();
    await userEvent.click(await button());
    expect(api.setRelayPolicy).toHaveBeenLastCalledWith("p1", true);
    await waitFor(async () => expect(await button()).toBeChecked());
    await userEvent.click(await button());
    expect(api.setRelayPolicy).toHaveBeenCalledTimes(1);
    const question = await screen.findByRole("alertdialog");
    expect(question).toHaveTextContent("go offline now");
    expect(await within(question).findByText(/until this is on again: Search only\.$/)).toBeInTheDocument();
    await userEvent.click(within(question).getByRole("button", { name: "Turn off" }));
    expect(api.setRelayPolicy).toHaveBeenLastCalledWith("p1", false);
});

it("says that the server has it off, and lets a viewer change nothing", async () => {
    as.role = "viewer";
    api.getRelayPolicy.mockResolvedValue(policy({ server_enabled: false, never_hosts: ["h1"] }));
    card();
    expect(await button()).toBeDisabled();
    expect(screen.getByText(/off on this server/)).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "web-1" })).toHaveAttribute("href", "/projects/shop/hosts/h1/info");
    expect(screen.queryByRole("button", { name: /Allow/ })).toBeNull();
});

it("lists the hosts that connect no others, and lets them again", async () => {
    api.getRelayPolicy.mockResolvedValue(policy({ never_hosts: ["h1"] }));
    card();
    await userEvent.click(await screen.findByRole("button", { name: "Allow web-1 to connect others" }));
    expect(api.setHostRelay).toHaveBeenCalledWith("p1", "h1", false);
});

it("marks a host in its menu, where the project has it on", async () => {
    header();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    await userEvent.click(await screen.findByRole("menuitem", { name: "Connect no other hosts through it" }));
    expect(api.setHostRelay).toHaveBeenCalledWith("p1", "h1", true);
});

it("says that a host refuses by itself, which nobody can lift here", async () => {
    api.getRelayPolicy.mockResolvedValue(policy({ never_hosts: ["h1"], refusing_hosts: ["h1"] }));
    const { unmount } = card();
    expect(await screen.findByText(/started with --no-relay/)).toBeInTheDocument();
    expect(screen.getAllByRole("listitem")).toHaveLength(1);
    expect(screen.queryByRole("button", { name: /Allow/ })).toBeNull();
    unmount();
    header();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    expect(await screen.findByRole("menuitem", { name: "Its agent refuses to connect other hosts" })).toHaveAttribute("aria-disabled", "true");
});

it("has nothing to mark where it is off", async () => {
    api.getRelayPolicy.mockResolvedValue(policy({ enabled: false }));
    header();
    await userEvent.click(screen.getByRole("button", { name: "More actions" }));
    await waitFor(() => expect(screen.getAllByRole("menuitem").map((item) => item.textContent)).toEqual(["Mute alerts…", "Stop agent…", "Remove host…"]));
});

it("offers the command through each host, and none where there is none", async () => {
    const through = (hostname: string, address: string) => ({ host_id: hostname, hostname, address, command: `install via ${address}` });
    const result = { through_hosts: [through("gw", "10.0.0.1:7420"), through("db", "10.0.0.2:7420")] } as IssueInstallResponse;
    const { container, rerender } = renderWithQueryClient(<ThroughHosts result={result} lookOnly={false} />);
    await userEvent.click(screen.getByText("The host cannot reach the server?"));
    expect(container).toHaveTextContent("install via 10.0.0.1:7420");
    rerender(<ThroughHosts result={{} as IssueInstallResponse} lookOnly={false} />);
    expect(container).toBeEmptyDOMElement();
});
