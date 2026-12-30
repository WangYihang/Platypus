import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";

vi.mock("../../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }),
    useShell: () => ({ projects: [], project: { id: "p1" } }),
}));
vi.mock("@/lib/useAccess", () => ({ useAccess: vi.fn() }));
vi.mock("./PluginUpdatesPanel", () => ({ default: () => null }));
vi.mock("../../lib/notify", async (original) => ({
    ...(await original<typeof import("../../lib/notify")>()),
    connectionState: () => "connected",
    onConnectionStateChange: () => () => {},
    onNotify: vi.fn(() => () => {}),
}));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    listHosts: vi.fn(),
    listHostPage: vi.fn(),
    listMatchingHosts: vi.fn(),
    listHostFilters: vi.fn(),
    listPendingApprovals: vi.fn(),
    approveHost: vi.fn(),
    getAgentUpgradeSummary: vi.fn(),
    lookupIpInfo: vi.fn(),
}));

import {
    approveHost,
    getAgentUpgradeSummary,
    type Host,
    listHostFilters,
    listHostPage,
    listHosts,
    listMatchingHosts,
    listPendingApprovals,
    lookupIpInfo,
} from "@/lib/api";
import { TooltipProvider } from "@/components/ui/tooltip";
import { nth } from "@/lib/list";
import { writePreference } from "@/lib/preferences";
import { useAccess } from "@/lib/useAccess";
import { accessAs } from "../../testing/access";
import { renderWithQueryClient } from "../../testing/renderWithQueryClient";
import HostsView from "./HostsView";

const host = (hostname: string, over: Partial<Host> = {}): Host => ({
    id: `h-${hostname}`,
    project_id: "p1",
    agent_id: `a-${hostname}`,
    fingerprint: hostname,
    fingerprint_fallback: false,
    forwards_ports: false,
    serves_ssh: false,
    takes_files: false,
    look_only: false,
    hostname,
    os: "linux",
    platform: "ubuntu",
    platform_version: "24.04",
    arch: "amd64",
    primary_ip: "192.0.2.1",
    build_version: "2.6.0",
    machine_id: `m-${hostname}`,
    first_seen_at: new Date().toISOString(),
    last_seen_at: new Date().toISOString(),
    online: true,
    approval_status: "approved",
    ...over,
});
const alpha = host("alpha", {
    tags: [{ key: "env", value: "prod" }, { key: "role", value: "web" }, { key: "team", value: "it" }],
});
const beta = host("beta", { online: false });

function Url() {
    const { pathname, search } = useLocation();
    return <output data-testid="url">{pathname + search}</output>;
}

function show(url = "/projects/shop/hosts") {
    renderWithQueryClient(
        <MemoryRouter initialEntries={[url]}>
            <TooltipProvider>
                <HostsView />
            </TooltipProvider>
            <Url />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

const values = {
    machines: 2,
    shared_machine: 0,
    status: [{ value: "online", count: 1 }, { value: "offline", count: 1 }],
    os: [{ value: "ubuntu", count: 2 }],
    machine_type: [{ value: "vm", count: 1 }],
    tag: [{ value: "env=prod", count: 1 }],
};

beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    vi.mocked(useAccess).mockReturnValue(accessAs("admin"));
    vi.mocked(listHostPage).mockResolvedValue({ items: [alpha, beta], total: 2 });
    vi.mocked(listHostFilters).mockResolvedValue(values);
    vi.mocked(listPendingApprovals).mockResolvedValue([]);
    vi.mocked(getAgentUpgradeSummary).mockResolvedValue({ affected_hosts: 0, hosts: [] } as never);
});

const lastQuery = () => vi.mocked(listHostPage).mock.lastCall![1];

describe("<HostsView>", () => {
    it("lists a page of hosts without reading all of them", async () => {
        show();
        const row = (await screen.findByRole("link", { name: "alpha" })).closest("tr")!;
        for (const text of ["Online", "env=prod", "role=web", "+1", "Ubuntu 24.04 amd64", "2.6.0", "just now"]) {
            expect(within(row).getByText(text)).toBeInTheDocument();
        }
        expect(screen.getByText("Offline")).toBeInTheDocument();
        expect(screen.getByText("2 hosts")).toBeInTheDocument();
        expect(screen.queryByRole("columnheader", { name: "Machine ID" })).toBeNull();
        expect(screen.queryByRole("columnheader", { name: "Egress IP" })).toBeNull();
        expect(screen.queryByRole("columnheader", { name: "Primary IP" })).toBeNull();
        expect(lastQuery()).toMatchObject({ status: ["online", "offline", "rejected"], sort: "hostname", desc: false });
        expect(listHosts).not.toHaveBeenCalled();
    });

    it("shows where a host is on the internet, from what came with the list", async () => {
        const at = (ip: string, over = {}) => ({ ip, ...over });
        vi.mocked(listHostPage).mockResolvedValue({
            items: [
                host("agent-says", {
                    public_ipv4: "203.0.113.8",
                    public_ipv4_info: at("203.0.113.8", { country: "中国", province: "北京市", city: "北京市", isp: "电信" }),
                    egress_ip: "198.51.100.1",
                }),
                host("link-says", { egress_ip: "198.51.100.2", egress_ip_info: at("198.51.100.2") }),
                host("behind-nat", { egress_ip: "10.0.0.3", egress_ip_info: at("10.0.0.3", { is_private: true }) }),
            ],
            total: 3,
        });
        show();
        const cell = async (name: string) => {
            const row = (await screen.findByRole("link", { name })).closest("tr")!;
            const column = screen.getAllByRole("columnheader").findIndex((h) => h.textContent === "Public IP");
            return nth(within(row).getAllByRole("cell"), column);
        };
        expect(await cell("agent-says")).toHaveTextContent("203.0.113.8中国 · 北京市 · 电信");
        expect((await cell("link-says")).textContent).toBe("198.51.100.2");
        expect((await cell("behind-nat")).textContent).toBe("—");
        expect(lookupIpInfo).not.toHaveBeenCalled();
    });

    it("shows the latency of the hosts that are online", async () => {
        vi.mocked(listHostPage).mockResolvedValue({
            items: [
                host("far", { latency_ms: 142 }),
                host("near", { latency_ms: 0 }),
                host("new"),
                host("gone", { online: false, latency_ms: 12 }),
            ],
            total: 4,
        });
        show();
        await screen.findByRole("link", { name: "far" });
        const column = screen.getAllByRole("columnheader").findIndex((h) => h.textContent === "Latency");
        const shown = screen.getAllByRole("row").slice(1).map((r) => nth(within(r).getAllByRole("cell"), column).textContent);
        expect(shown).toEqual(["142 ms", "<1 ms", "—", "—"]);
    });

    it("keeps the columns someone chose before", async () => {
        writePreference("ui.tables.columns", { hosts: { primary_ip: true, agent: false } });
        show();
        await screen.findByRole("link", { name: "alpha" });
        expect(screen.getByRole("columnheader", { name: "Primary IP" })).toBeInTheDocument();
        expect(screen.getByRole("columnheader", { name: "Public IP" })).toBeInTheDocument();
        expect(screen.queryByRole("columnheader", { name: "Agent version" })).toBeNull();
    });

    it("asks the server for what the URL says", async () => {
        show("/projects/shop/hosts?q=al&status=online&tag=env%3Dprod&os=ubuntu&sort=last_seen&desc=true");
        await screen.findByRole("link", { name: "alpha" });
        expect(lastQuery()).toEqual({
            q: "al", status: ["online"], tag: ["env=prod"], os: ["ubuntu"], agent: [], machine_type: [], machine: [],
            sort: "last_seen", desc: true,
        });
        expect(screen.getByRole("columnheader", { name: "Last seen" })).toHaveAttribute("aria-sort", "descending");
    });

    it("lists every host the Overview counts as outdated", async () => {
        show("/projects/shop/hosts?agent=outdated");
        expect(await screen.findByRole("button", { name: "Remove filter Agent Update available" })).toBeInTheDocument();
        expect(lastQuery()).toMatchObject({ agent: ["outdated"] });
    });

    it("filters by a tag clicked in a row", async () => {
        const user = show();
        await user.click(await screen.findByRole("button", { name: "env=prod" }));
        expect(screen.getByTestId("url")).toHaveTextContent("/projects/shop/hosts?tag=env%3Dprod");
        await waitFor(() => expect(lastQuery()).toMatchObject({ tag: ["env=prod"] }));
        expect(await screen.findByTestId("bulk-actions")).toBeInTheDocument();
    });

    it("selects all matching hosts over all pages", async () => {
        vi.mocked(listHostPage).mockResolvedValue({ items: [alpha, beta], total: 3, next_cursor: "c" });
        vi.mocked(listMatchingHosts).mockResolvedValue([alpha, beta, host("gamma")]);
        const user = show();
        await user.click(await screen.findByRole("checkbox", { name: "Select all loaded rows" }));
        await user.click(screen.getByRole("button", { name: "Select all 3 hosts" }));
        const bar = screen.getByTestId("selection-bar");
        await waitFor(() => expect(bar).toHaveTextContent("3 selected"));
        await user.click(within(bar).getByRole("button", { name: "Tag…" }));
        expect(await screen.findByRole("heading", { name: "Tag 3 hosts" })).toBeInTheDocument();
    });

    it("compares two selected hosts", async () => {
        const user = show();
        await user.click(await screen.findByRole("checkbox", { name: "Select alpha" }));
        const compare = () => screen.getByRole("button", { name: "Compare" });
        expect(compare()).toBeDisabled();
        await user.click(screen.getByRole("checkbox", { name: "Select beta" }));
        await user.click(compare());
        expect(screen.getByTestId("url")).toHaveTextContent(
            "/projects/shop/inventory/compare?host=h-alpha&host=h-beta",
        );
    });

    it("shows hosts waiting for approval above the list, whatever the filter", async () => {
        const waiting = host("newcomer", { approval_status: "pending" });
        vi.mocked(listPendingApprovals).mockResolvedValue([waiting]);
        vi.mocked(listHostPage).mockResolvedValue({ items: [], total: 0 });
        const user = show("/projects/shop/hosts?os=ubuntu");
        const band = await screen.findByTestId("pending-host");
        expect(band).toHaveTextContent("Pending approval");
        expect(await screen.findByText("No hosts match")).toBeInTheDocument();
        await user.click(within(band).getByRole("button", { name: "Approve" }));
        await waitFor(() => expect(approveHost).toHaveBeenCalledWith("p1", waiting.id, ""));
    });

    it("says how to get a first host", async () => {
        vi.mocked(listHostPage).mockResolvedValue({ items: [], total: 0 });
        show();
        expect(await screen.findByText("No hosts yet")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Enroll agent" })).toBeInTheDocument();
        expect(screen.queryByRole("searchbox")).toBeNull();
    });

    it("says to a member with some hosts why there are none", async () => {
        vi.mocked(listHostPage).mockResolvedValue({ items: [], total: 0 });
        vi.mocked(useAccess).mockReturnValue({ ...accessAs("admin"), hostTags: ["env=prod"] });
        show();
        expect(await screen.findByText("You can only access hosts with env=prod, and no host has that now.")).toBeInTheDocument();
        expect(screen.queryByRole("link", { name: "Enroll agent" })).toBeNull();
    });

    it("says how far a new host is, and nothing of an upgrade (#677)", async () => {
        const preparing = { kind: "first", state: "running", total: 31, done: 18, failed: 0 } as const;
        vi.mocked(listHostPage).mockResolvedValue({
            items: [host("alpha", { preparing }), host("beta", { preparing: { ...preparing, kind: "upgrade" } })],
            total: 2,
        });
        show();
        expect(await screen.findByText("Preparing")).toBeInTheDocument();
        expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "18 / 31");
        expect(within(screen.getByRole("link", { name: "beta" }).closest("tr")!).getByText("Online")).toBeInTheDocument();
    });

    it("marks an agent with an update", async () => {
        vi.mocked(getAgentUpgradeSummary).mockResolvedValue({
            affected_hosts: 1,
            latest_agent_version: "2.7.0",
            hosts: [{ host_id: beta.id, outdated: true, build_version: "2.6.0", blocks: [] }],
        } as never);
        show();
        const mark = await screen.findByTestId(`agent-upgrade-badge-${beta.id}`);
        expect(mark).toHaveTextContent("Update available");
        expect(mark).toHaveAttribute("title", "agent 2.6.0 is older than 2.7.0");
    });
});
