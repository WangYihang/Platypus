import { beforeEach, expect, it, vi } from "vitest";
import { render, screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, Route, Routes } from "react-router-dom";

import { type HostListeners, type Listener, listHostListeners } from "@/lib/api";
import { invokePluginRPC } from "@/lib/api/agents/plugins";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import { Network } from "./Network";

vi.mock("@/lib/api", async (original) => ({ ...(await original<object>()), listHostListeners: vi.fn() }));
vi.mock("@/lib/api/agents/plugins", () => ({ invokePluginRPC: vi.fn() }));

const api = vi.mocked(listHostListeners);

const listener = (l: Partial<Listener>): Listener => ({
    protocol: "tcp",
    family: "ipv4",
    address: "0.0.0.0",
    port: 80,
    exposure: "any",
    user: "root",
    processes: 1,
    owners: [],
    ...l,
});

const LISTENERS = [
    listener({
        port: 443,
        processes: 5,
        owners: [{ pid: 100, ppid: 1, name: "nginx", user: "root", exe: "/usr/sbin/nginx", command: "nginx -g daemon off;", unit: "nginx.service" }],
    }),
    listener({
        port: 5432,
        address: "127.0.0.1",
        exposure: "loopback",
        owners: [{ pid: 7, ppid: 1, name: "docker-proxy", user: "root", unit: "docker.service", container_id: "ab".repeat(32), container_name: "db" }],
    }),
    listener({ port: 8000, owners: [{ pid: 9, ppid: 8, name: "python3", user: "ann", unit: "session-3.scope" }] }),
    listener({ port: 9000, protocol: "udp", processes: 0 }),
    listener({ port: 40123, protocol: "udp", client_port: true, owners: [{ pid: 12, ppid: 1, name: "chronyd", user: "root" }] }),
];

const answer = (a: Partial<HostListeners> = {}): HostListeners => ({
    host_id: "h1",
    listeners: LISTENERS,
    total: LISTENERS.length,
    owners_supported: true,
    unreadable_processes: 0,
    redaction: "none",
    ...a,
});

function show(hostOS = "linux", look_only = false) {
    render(
        <MemoryRouter initialEntries={["/hosts/h1/network"]}>
            <QueryClientProvider client={new QueryClient()}>
                <Routes>
                    <Route
                        path="/hosts/h1/network"
                        element={
                            <HostContextProvider value={{ host: { look_only } } as HostContextValue}>
                                <Network projectID="p1" hostID="h1" agentID="a1" hostOS={hostOS} pluginID="com.platypus.sys-net-linux" active />
                            </HostContextProvider>
                        }
                    />
                </Routes>
            </QueryClientProvider>
        </MemoryRouter>,
    );
}

const row = (port: string) => screen.findByRole("row", { name: new RegExp(`\\b${port}\\b`) });

beforeEach(() => {
    window.localStorage.clear();
    api.mockReset().mockResolvedValue(answer());
});

it("shows the process, service and container behind a port", async () => {
    show();
    const nginx = within(await row("443"));
    expect(nginx.getByText("nginx -g daemon off;")).toBeTruthy();
    expect(nginx.getByText("All addresses")).toBeTruthy();
    expect(nginx.getByRole("link", { name: "nginx.service" }).getAttribute("href")).toBe("/hosts/h1/services?q=nginx.service");

    const db = within(await row("5432"));
    expect(db.getByText("This host only")).toBeTruthy();
    expect(db.getByRole("link", { name: "db" }).getAttribute("href")).toBe("/hosts/h1/containers?q=db");

    const session = within(await row("8000"));
    expect(session.getByText("Login session")).toBeTruthy();
    expect(session.queryByRole("link")).toBeNull();
    expect(within(await row("9000")).getByText("Not found")).toBeTruthy();
    expect(within(await row("9000")).getByText("UDP")).toBeTruthy();
    expect(within(await row("40123")).getByText("UDP client")).toBeTruthy();
    expect(screen.queryByRole("status")).toBeNull();
});

it("tells the rest when a row is opened", async () => {
    show();
    await userEvent.click(within(await row("443")).getByText("All addresses"));
    expect(await screen.findByText("/usr/sbin/nginx")).toBeTruthy();
    expect(screen.getByText("4 more processes have this port open.")).toBeTruthy();
});

it("says why processes are missing", async () => {
    api.mockResolvedValue(answer({ unreadable_processes: 12, owners_limited: true, redaction: "policy", masked_values: 2 }));
    show();
    expect(await screen.findByText(/may not look into 12 processes.*too many open files/)).toBeTruthy();
    expect(screen.getByText(/masks secrets \(2 masked\)/)).toBeTruthy();
});

it("does not advise root on a look-only host", async () => {
    api.mockResolvedValue(answer({ unreadable_processes: 1 }));
    show("linux", true);
    expect(await screen.findByText("This host is look only: the agent does not look into 1 process, so a port may lack its process.")).toBeTruthy();
});

it.each([
    ["linux", /Update the plugin sys-net-linux/],
    ["darwin", /only known on Linux/],
])("shows ports without processes where the plugin cannot tell (%s)", async (os, note) => {
    api.mockResolvedValue(answer({ owners_supported: false, listeners: LISTENERS.map((l) => ({ ...l, user: undefined, processes: 0, owners: [] })) }));
    show(os);
    expect(await screen.findByText(note)).toBeTruthy();
    expect(await row("443")).toBeTruthy();
    expect(screen.queryByRole("columnheader", { name: /Process/ })).toBeNull();
});

it("shows the process of a connection, if the plugin says it", async () => {
    vi.mocked(invokePluginRPC).mockResolvedValue({
        connections: [
            { proto: "tcp", localAddr: "10.0.0.7", localPort: 22, peerAddr: "10.0.0.9", peerPort: 51000, state: "ESTABLISHED", pid: 70, process: "sshd" },
            { proto: "tcp", localAddr: "10.0.0.7", localPort: 23, peerAddr: "10.0.0.9", peerPort: 51001, state: "TIME_WAIT" },
        ],
    });
    show();
    await userEvent.click(screen.getByRole("tab", { name: "Connections" }));
    expect(await screen.findByText("sshd (70)")).toBeTruthy();
});
