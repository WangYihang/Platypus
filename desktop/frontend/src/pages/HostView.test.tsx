import { act, screen, waitFor } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import type { Host } from "@/lib/api";
import { toAccess } from "@/lib/permissions";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const held = vi.hoisted(() => ({ files: false, plugins: false }));

const host = {
    id: "h1",
    project_id: "p1",
    agent_id: "a1",
    os: "linux",
    approval_status: "approved",
    online: true,
    last_seen_at: new Date().toISOString(),
} as Host;

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: () => Promise.resolve(host),
    getPreparation: vi.fn(),
    getHostSysInfo: () => new Promise(() => {}),
    listHostSessions: () => Promise.resolve([]),
}));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "demo" }) }));
vi.mock("@/lib/useAccess", () => ({
    useAccess: () =>
        toAccess([
            { slug: "files:read", description: "Read files on managed hosts.", held: held.files },
            { slug: "plugins:read", description: "See plugins.", held: held.plugins },
            { slug: "rpc:invoke", description: "Call plugins.", held: held.files },
        ]),
}));
vi.mock("@/lib/api/agents/plugins", () => ({ listPlugins: vi.fn(), listPluginReports: vi.fn(async () => [{ id: "org.db", name: "Databases" }]) }));
vi.mock("./host/HostHeader", () => ({ default: () => null }));
vi.mock("./host/plugins/registry", () => ({ HOST_VIEW_COMPONENTS: { files: () => <p>The files</p> }, prepareView: () => {}, loadFiles: async () => {} }));

import { getPreparation } from "@/lib/api";
import { listPlugins } from "@/lib/api/agents/plugins";
import { milestone, plugin, preparation } from "@/preparation/testing";
import HostView from "./HostView";

const open = () =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostView projectID="p1" hostID="h1" view="files" />
        </MemoryRouter>,
    );

it("offers no Files to who may not read them, and a link there says what is missing", async () => {
    held.files = false;
    open();
    expect(await screen.findByText("You need permission to read files on managed hosts")).toBeInTheDocument();
    expect(screen.queryByText("The files")).toBeNull();
    expect(screen.queryByTestId("host-view-files")).toBeNull();
    expect(screen.getAllByTestId("host-view-processes")).not.toHaveLength(0);
});

it("shows Files to who may read them", async () => {
    held.files = true;
    open();
    expect(await screen.findByText("The files")).toBeInTheDocument();
    expect(screen.getAllByTestId("host-view-files")).not.toHaveLength(0);
});

it("leads who may call plugins, but not see them, to their reports", async () => {
    held.files = true;
    open();
    const [link] = await screen.findAllByRole("link", { name: "Databases" });
    expect(link).toHaveAttribute("href", "/projects/demo/hosts/h1/plugins?report=org.db");
    expect(listPlugins).not.toHaveBeenCalled();
});

it("shows how a new host is prepared, and a view once its plugins are there (#677)", async () => {
    Object.assign(held, { files: true, plugins: true });
    vi.mocked(listPlugins).mockResolvedValue([]);
    host.preparing = { kind: "first", state: "running", total: 2, done: 0, failed: 0 };
    const says = (done: number) =>
        vi.mocked(getPreparation).mockResolvedValue(
            preparation({
                milestones: [{ ...milestone("files", 100, 2), done }],
                plugins: ["com.platypus.sys-files-read", "com.platypus.sys-files-write"].slice(0, done).map((id) => plugin(id)),
            }),
        );
    says(1);
    vi.useFakeTimers({ shouldAdvanceTime: true });
    open();
    expect(await screen.findByRole("heading", { name: "Preparing the host" })).toBeInTheDocument();
    expect(await screen.findByText("Files opens when its plugins are installed.")).toBeInTheDocument();
    expect(screen.queryByText("The files")).toBeNull();
    says(2);
    await act(() => vi.advanceTimersByTimeAsync(1100));
    vi.useRealTimers();
    expect(await screen.findByText("The files")).toBeInTheDocument();
});

it("says that a host is being prepared before its first round, for a minute at most", async () => {
    Object.assign(held, { files: true, plugins: true });
    vi.mocked(listPlugins).mockResolvedValue([]);
    delete host.preparing;
    vi.mocked(getPreparation).mockResolvedValue(preparation({ state: "none" }));
    vi.useFakeTimers({ shouldAdvanceTime: true });
    open();
    const [services] = await screen.findAllByTestId("host-view-services");
    await waitFor(() => expect(services).toHaveTextContent(/Preparing/));
    await act(() => vi.advanceTimersByTimeAsync(60_000));
    vi.useRealTimers();
    expect(services).toHaveTextContent(/Needs plugin/);
});

it("says what a host lacks at once after its first round", async () => {
    Object.assign(held, { files: true, plugins: true });
    vi.mocked(listPlugins).mockResolvedValue([]);
    vi.mocked(getPreparation).mockResolvedValue(preparation({ state: "done" }));
    open();
    const [services] = await screen.findAllByTestId("host-view-services");
    await waitFor(() => expect(services).toHaveTextContent(/Needs plugin/));
});
