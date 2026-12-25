import { beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

const access = vi.hoisted(() => ({ role: "admin" as "admin" | "viewer" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(access.role) };
});
const session = vi.hoisted(() => ({ serverURL: "" }));
vi.mock("@/lib/auth", async (original) => ({ ...(await original<typeof import("@/lib/auth")>()), getSession: () => session }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHostSummary: vi.fn(async () => ({ waiting: 0 })),
    listSettings: vi.fn(),
    updateSetting: vi.fn(),
    issueInstallArtifact: vi.fn(),
}));

import { type HostFilterValues, getHostSummary, issueInstallArtifact, listSettings, updateSetting } from "@/lib/api";
import LostHostsNotice from "@/pages/fleet/LostHostsNotice";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import ServerAddressNotice from "./ServerAddressNotice";

const values = (over: Partial<HostFilterValues>): HostFilterValues => ({
    machines: 3,
    shared_machine: 0,
    status: [{ value: "offline", count: 3 }],
    os: [{ value: "debian", count: 2 }, { value: "Microsoft Windows Server 2022 Standard Evaluation", count: 1 }],
    windows: 1,
    machine_type: [],
    tag: [],
    last_address: "old.test:443",
    ...over,
});

let known: string[];
beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    access.role = "admin";
    session.serverURL = "https://new.test";
    known = ["old.test:443", "lan.test:9443"];
    vi.mocked(listSettings).mockImplementation(async () => [{ key: "server.addresses", effective: known }] as never);
    vi.mocked(updateSetting).mockImplementation(async (_, v) => void (known = v as string[]));
    vi.mocked(issueInstallArtifact).mockImplementation(async (_, req) => ({ install_command: `install ${req.target_os || "unix"}` }) as never);
});

it("puts the address of the page first, once an administrator says so", async () => {
    renderWithQueryClient(<ServerAddressNotice />);
    await userEvent.click(await screen.findByRole("button", { name: "Use new.test:443 from now on" }));
    await waitFor(() => expect(screen.queryByRole("alert")).toBeNull());
    expect(updateSetting).toHaveBeenCalledExactlyOnceWith("server.addresses", ["new.test:443", "old.test:443", "lan.test:9443"]);
});

it("forgets the quick tunnel that the address of the page replaces", async () => {
    known = ["a-b.trycloudflare.com:443", "lan.test:9443"];
    renderWithQueryClient(<ServerAddressNotice />);
    await userEvent.click(await screen.findByRole("button", { name: "Use new.test:443 from now on" }));
    await waitFor(() => expect(known).toEqual(["new.test:443", "lan.test:9443"]));
});

it("does not ask again about an address that is no new one", async () => {
    const { unmount } = renderWithQueryClient(<ServerAddressNotice />);
    await userEvent.click(await screen.findByRole("button", { name: "It has not changed" }));
    expect(screen.queryByRole("alert")).toBeNull();
    unmount();
    renderWithQueryClient(<ServerAddressNotice />);
    await waitFor(() => expect(listSettings).toHaveBeenCalledTimes(2));
    expect(screen.queryByRole("alert")).toBeNull();
});

it.each([
    ["https://LAN.test:9443", "admin"],
    ["https://localhost:9443", "admin"],
    ["http://new.test", "admin"],
    ["https://new.test", "viewer"],
] as const)("says nothing at %s to %s", async (url, role) => {
    session.serverURL = url;
    access.role = role;
    renderWithQueryClient(<ServerAddressNotice />);
    await new Promise((r) => setTimeout(r));
    expect(screen.queryByRole("alert")).toBeNull();
});

it("gives a command for each kind of lost host, with an address that is then known", async () => {
    renderWithQueryClient(<LostHostsNotice projectID="p1" values={values({})} />);
    expect(await screen.findByText(/they know this server as old.test:443/)).toBeInTheDocument();
    await waitFor(() => expect(listSettings).toHaveBeenCalled());
    await userEvent.click(screen.getByRole("button", { name: "Make the command" }));
    expect(await screen.findByText("install unix")).toBeInTheDocument();
    expect(screen.getByText("install windows")).toBeInTheDocument();
    expect(known[0]).toBe("new.test:443");
    expect(vi.mocked(issueInstallArtifact).mock.calls.map(([, r]) => [r.server_endpoint, r.max_uses])).toEqual([["new.test:443", 2], ["new.test:443", 1]]);
});

it.each([
    [undefined, ["install unix", 3]],
    [3, ["install windows", 3]],
] as const)("gives one command when all lost hosts have the same system (Windows: %s)", async (windows, [command, uses]) => {
    renderWithQueryClient(<LostHostsNotice projectID="p1" values={values({ windows })} />);
    await userEvent.click(await screen.findByRole("button", { name: "Make the command" }));
    expect(await screen.findByText(command)).toBeInTheDocument();
    expect(vi.mocked(issueInstallArtifact).mock.calls.map(([, r]) => r.max_uses)).toEqual([uses]);
});

it("is silent while a host is online, hosts come back, or the address is the same", async () => {
    vi.mocked(getHostSummary).mockImplementation(async (project) => ({ waiting: project === "p2" ? 3 : 0 }) as never);
    const { container } = renderWithQueryClient(
        <>
            <LostHostsNotice projectID="p1" values={values({ last_address: undefined })} />
            <LostHostsNotice projectID="p1" values={values({ last_address: "New.test:443" })} />
            <LostHostsNotice projectID="p2" values={values({})} />
        </>,
    );
    await waitFor(() => expect(getHostSummary).toHaveBeenCalledTimes(2));
    await new Promise((r) => setTimeout(r));
    expect(container).toBeEmptyDOMElement();
});
