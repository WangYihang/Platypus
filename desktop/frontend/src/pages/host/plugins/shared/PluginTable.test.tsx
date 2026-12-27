import type { ReactNode } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { toast } from "sonner";

import type { CompleteColumn } from "@/components/DataTable";
import { type Acting, getInventoryStatus, type InventoryStatus } from "@/lib/api";
import { invokePluginRPC } from "@/lib/api/agents/plugins";
import { nth } from "@/lib/list";
import type { Permission } from "@/lib/permissions";
import { accessAs } from "@/testing/access";
import { pickOption } from "@/testing/dialogs";

import { field } from "@/components/tableField";
import { HostContextProvider, type HostContextValue } from "../../HostContext";
import PluginTable, { MAX_ROWS, type PluginAnswer } from "./PluginTable";
import type { RowAction } from "./RowActions";

vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/lib/api/agents/plugins", () => ({ invokePluginRPC: vi.fn() }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), getInventoryStatus: vi.fn() }));

const rpc = vi.mocked(invokePluginRPC);
const acts = (actions: Acting[]) => vi.mocked(getInventoryStatus).mockResolvedValue({ kinds: [], reads: [], actions } as unknown as InventoryStatus);

interface Unit {
    name: string;
    state?: string;
    pid?: number;
}

const UNITS: Unit[] = [
    { name: "ssh", state: "active", pid: 30 },
    { name: "nginx", state: "active", pid: 200 },
    { name: "broken", state: "failed" },
];
const COLUMNS: readonly CompleteColumn<Unit>[] = [
    field("name", "Service", { primary: true }),
    field("state", "State", { filter: true, cell: (u) => <em>{u.state}</em> }),
    field("pid", "PID"),
];
const ACTIONS: readonly RowAction<Unit>[] = [
    { id: "start", label: "Start", method: "act", args: (u) => ({ start: u.name }) },
    {
        id: "stop",
        label: "Stop",
        method: "act",
        args: (u) => ({ stop: u.name }),
        confirm: "Until it is started again.",
        danger: true,
    },
];
const TOGGLES = [{ id: "all", label: "Include disabled" }];

interface Answer extends PluginAnswer {
    units?: Unit[];
    cut?: number;
}

type Extra = Partial<Parameters<typeof PluginTable<Answer, Unit>>[0]>;

function show({ active = true, holds, ...extra }: Extra & { active?: boolean; holds?: readonly Permission[] } = {}) {
    const access = holds && accessAs(holds);
    return render(
        <MemoryRouter>
            <HostContextProvider value={access ? ({ access, host: { id: "h1", project_id: "p1" } } as HostContextValue) : null}>
            <QueryClientProvider client={new QueryClient()}>
                <PluginTable<Answer, Unit>
                    plugin={{ projectID: "p1", hostID: "h1", agentID: "a1", pluginID: "plug", active }}
                    method="list"
                    id="units"
                    noun="unit"
                    columns={COLUMNS}
                    rowsFrom={(r) => r.units}
                    rowID={(u) => u.name}
                    search="Search units"
                    empty="No units"
                    {...extra}
                />
            </QueryClientProvider>
            </HostContextProvider>
        </MemoryRouter>,
    );
}

// names are the first cells of the rows on screen.
const names = () =>
    screen
        .getAllByRole("row")
        .slice(1)
        .map((r) => nth(within(r).getAllByRole("cell"), 0).textContent);
const requests = () => rpc.mock.calls.map((c) => c[4]);

beforeEach(() => {
    vi.clearAllMocks();
    rpc.mockReset().mockResolvedValue({ units: UNITS });
    acts([]);
    localStorage.clear();
});

describe("<PluginTable>", () => {
    it("lists what the RPC returns", async () => {
        show();
        await screen.findByText("ssh");
        expect(names()).toEqual(["ssh", "nginx", "broken"]);
        expect(rpc).toHaveBeenCalledWith("p1", "a1", "plug", "list", {}, expect.anything());
        expect(screen.getByRole("columnheader", { name: "PID" })).toBeInTheDocument();
        expect(screen.getByText("failed").tagName).toBe("EM");
        expect(screen.getByText("3 units")).toBeInTheDocument();
    });

    it("sorts, searches and filters in the browser", async () => {
        show();
        await userEvent.click(await screen.findByRole("button", { name: "PID" }));
        // As numbers, and without one last.
        expect(names()).toEqual(["ssh", "nginx", "broken"]);
        await userEvent.type(screen.getByRole("searchbox"), "ng");
        await waitFor(() => expect(names()).toEqual(["nginx"]));
        await userEvent.clear(screen.getByRole("searchbox"));
        // The filter; the other one is the head of the column.
        await userEvent.click(nth(screen.getAllByRole("button", { name: "State" }), 0));
        await userEvent.click(await screen.findByRole("menuitemcheckbox", { name: /failed/ }));
        await userEvent.keyboard("{Escape}");
        await waitFor(() => expect(names()).toEqual(["broken"]));
        expect(rpc).toHaveBeenCalledTimes(1);
    });

    it("asks again when a toggle changes, also from an empty list", async () => {
        rpc.mockResolvedValue({ units: [] });
        show({ toggles: TOGGLES, request: (on) => ({ all: on.includes("all") }) });
        expect(await screen.findByText("No units")).toBeInTheDocument();
        await userEvent.click(screen.getByRole("checkbox", { name: "Include disabled" }));
        await waitFor(() => expect(requests()).toEqual([{ all: false }, { all: true }]));
    });

    it("asks nothing while the view is not shown", () => {
        show({ active: false });
        expect(rpc).not.toHaveBeenCalled();
    });

    it("shows why a list could not be read", async () => {
        rpc.mockRejectedValueOnce(new Error("agent offline")).mockResolvedValue({ error: "getcap_not_installed" });
        show();
        expect(await screen.findByText(/agent offline/i)).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: /retry/i }));
        // The plugin answered, with an error in place of rows.
        expect(await screen.findByText(/getcap_not_installed/i)).toBeInTheDocument();
        expect(screen.queryByText("No units")).toBeNull();
    });
});

describe("<PluginTable> beside another list of the same method", () => {
    const list = (id: string, rowsFrom: (r: Answer) => Unit[] | undefined) => (
        <PluginTable<Answer, Unit>
            plugin={{ projectID: "p1", hostID: "h1", agentID: "a1", pluginID: "plug", active: true }}
            method="list" id={id} noun="unit" columns={COLUMNS} rowsFrom={rowsFrom} rowID={(u) => u.name} empty="No units"
        />
    );
    const units = list("units", (r) => r.units);
    const failed = list("failed", (r) => r.units?.filter((u) => u.state === "failed"));
    const page = (client: QueryClient, children: ReactNode) => (
        <MemoryRouter>
            <QueryClientProvider client={client}>{children}</QueryClientProvider>
        </MemoryRouter>
    );

    it("keeps its own rows", async () => {
        const client = new QueryClient({ defaultOptions: { queries: { staleTime: Infinity } } });
        const { rerender } = render(page(client, <div key="a">{units}</div>));
        await screen.findByText("ssh");
        rerender(page(client, <div key="b">{failed}</div>));
        await screen.findByText("broken");
        expect(names()).toEqual(["broken"]);
    });

    it("shows none of the other's while it is read in the same place", async () => {
        const client = new QueryClient();
        const { rerender } = render(page(client, units));
        await screen.findByText("ssh");
        rpc.mockReturnValue(new Promise(() => {}));
        rerender(page(client, failed));
        expect(screen.queryByText("ssh")).toBeNull();
    });
});

describe("<PluginTable> actions", () => {
    const menu = async (name: string) => {
        await userEvent.click(await screen.findByRole("button", { name: `Actions for ${name}` }));
        return screen.findAllByRole("menuitem");
    };

    it("runs one and reads the list again", async () => {
        show({ actions: ACTIONS });
        const items = await menu("ssh");
        const [start, stop] = [nth(items, 0), nth(items, 1)];
        expect(start).toHaveAttribute("data-variant", "default");
        expect(stop).toHaveAttribute("data-variant", "destructive");
        await userEvent.click(start);
        await waitFor(() => expect(toast.success).toHaveBeenCalledWith("Start ssh: succeeded"));
        expect(rpc.mock.calls.slice(1).map((c) => [c[3], c[4]])).toEqual([
            ["act", { start: "ssh" }],
            ["list", {}],
        ]);
    });

    it("asks before one that needs it", async () => {
        show({ actions: ACTIONS, holds: ["rpc:invoke", "hosts:exec"] });
        await userEvent.click(nth(await menu("nginx"), 1));
        const dialog = await screen.findByRole("alertdialog");
        expect(dialog).toHaveTextContent("Stop nginx?");
        expect(rpc).toHaveBeenCalledTimes(1);
        await userEvent.click(within(dialog).getByRole("button", { name: "Stop" }));
        await waitFor(() => expect(rpc.mock.calls[1]?.[4]).toEqual({ stop: "nginx" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    });

    it("needs the permission to run commands", async () => {
        show({ actions: ACTIONS, holds: ["rpc:invoke"] });
        const button = await screen.findByRole("button", { name: "Actions for ssh" });
        expect(button).toBeDisabled();
        expect(button.parentElement).toHaveAttribute("title", "You need permission to use hosts:exec");
    });

    it("offers them to who may run commands", async () => {
        show({ actions: ACTIONS, holds: ["rpc:invoke", "hosts:exec"] });
        expect(await menu("ssh")).toHaveLength(2);
    });

    it("says when the plugin could not do it", async () => {
        show({ actions: ACTIONS });
        const start = nth(await menu("ssh"), 0);
        rpc.mockResolvedValueOnce({ error: "unit is masked" });
        await userEvent.click(start);
        await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Start ssh: failed", { description: expect.stringMatching(/unit is masked/i), duration: Infinity }));
        expect(toast.success).not.toHaveBeenCalled();
    });

    it.each([
        [{ ok: false, exitCode: 1, output: "Job for ssh.service failed\n" }, /job for ssh\.service failed/i],
        [{ ok: false, exitCode: 5 }, /failed with exit code 5/],
    ])("says when the command failed, although the answer has no error: %j", async (answer, why) => {
        show({ actions: ACTIONS });
        const start = nth(await menu("ssh"), 0);
        rpc.mockResolvedValueOnce(answer);
        await userEvent.click(start);
        await waitFor(() => expect(toast.error).toHaveBeenCalledWith("Start ssh: failed", expect.objectContaining({ description: expect.stringMatching(why) })));
        expect(toast.success).not.toHaveBeenCalled();
        // The state may have changed all the same.
        await waitFor(() => expect(rpc.mock.calls.at(-1)?.[3]).toBe("list"));
    });

    it("closes the question at once, and the row says what goes on", async () => {
        show({ actions: ACTIONS, stateColumn: "state", holds: ["rpc:invoke", "hosts:exec"] });
        const stop = nth(await menu("nginx"), 1);
        rpc.mockReturnValueOnce(new Promise(() => {}));
        await userEvent.click(stop);
        await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Stop" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        const row = screen.getByRole("row", { name: /nginx/ });
        expect(row).toHaveTextContent("stopping");
        expect(row).not.toHaveTextContent("active");
        expect(screen.getByRole("row", { name: /ssh/ })).toHaveTextContent("active");
    });

    it("shows what was begun before, and reads the list again when it ends", async () => {
        acts([{ kind: "service", target: "nginx", action: "restart", since_unix: 1_700_000_000 }]);
        show({ actions: ACTIONS, stateColumn: "state" });
        expect(await screen.findByText("restarting")).toBeInTheDocument();
        expect(screen.getByText(/^since /)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Actions for nginx" })).toBeDisabled();
        acts([]);
        rpc.mockClear();
        await waitFor(() => expect(screen.queryByText("restarting")).toBeNull(), { timeout: 4000 });
        await waitFor(() => expect(rpc.mock.calls.map((c) => c[3])).toEqual(["list"]));
    });

    it("shows that one is running, and does not start another", async () => {
        show({ actions: ACTIONS });
        const start = nth(await menu("ssh"), 0);
        const { promise, resolve } = Promise.withResolvers<unknown>();
        rpc.mockReturnValueOnce(promise);
        await userEvent.click(start);
        const button = await screen.findByRole("button", { name: "Actions for ssh" });
        await waitFor(() => expect(button).toBeDisabled());
        expect(button).toHaveAttribute("aria-busy", "true");
        resolve({ ok: true, exitCode: 0 });
        await waitFor(() => expect(button).toBeEnabled());
    });
});

describe("<PluginTable> of a long list", () => {
    // host has n units and answers in pages of what is asked for.
    const host = (n: number) =>
        rpc.mockImplementation(async (_p, _a, _i, _m, req) => {
            const { offset, limit, filter } = req as { offset: number; limit: number; filter?: string };
            const all = Array.from({ length: n }, (_, i) => ({ name: `unit${i}` })).filter(
                (u) => !filter || u.name.includes(filter),
            );
            const units = all.slice(offset, offset + limit);
            return { units, totalCount: all.length, hasMore: offset + units.length < all.length };
        });

    // names() reads each cell by its role, too slow to ask again and again while
    // a hundred rows are there.
    it("reads every page, so the browser has every row", async () => {
        host(1500);
        show({ paged: true });
        expect(await screen.findByText("1,500 units")).toBeInTheDocument();
        expect(requests()).toEqual([
            { offset: 0, limit: 1000 },
            { offset: 1000, limit: 1000 },
        ]);
        expect(screen.queryByRole("status")).toBeNull();
        await userEvent.type(screen.getByRole("searchbox"), "1499");
        await screen.findByText("unit1499", undefined, { timeout: 4000 });
        expect(names()).toEqual(["unit1499"]);
    });

    it("stops at a limit, says so, and leaves the search to the host", async () => {
        host(MAX_ROWS + 10);
        show({ paged: true, hostSearch: "filter" });
        expect(await screen.findByText("5,010 units")).toBeInTheDocument();
        expect(screen.getByRole("status")).toHaveTextContent("The host has 5,010; the first 5,000 are listed");
        // Neither a sort nor a filter over a part of the list.
        expect(screen.getByRole("columnheader", { name: "PID" })).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "PID" })).toBeNull();
        expect(screen.queryByRole("button", { name: "State" })).toBeNull();
        await userEvent.type(screen.getByRole("searchbox"), "5009");
        await screen.findByText("unit5009", undefined, { timeout: 4000 });
        expect(names()).toEqual(["unit5009"]);
        expect(requests()).toContainEqual({ filter: "5009", offset: 0, limit: 1000 });
        expect(screen.getByRole("status")).toHaveTextContent("The host found 1");
    });

    it("has no search where nobody could answer it", async () => {
        rpc.mockResolvedValue({ units: UNITS, cut: 9 });
        show({ cutFrom: (r) => r.cut });
        expect(await screen.findByText("9 units")).toBeInTheDocument();
        expect(screen.queryByRole("searchbox")).toBeNull();
    });
});

describe("<PluginTable> refresh", () => {
    it("says when the list was read", async () => {
        show();
        await within(screen.getByTestId("rpc-meta-strip")).findByText(/^Updated/);
    });

    it("keeps the chosen interval for the next visit", async () => {
        const { unmount } = show({ refreshMs: 15_000 });
        const interval = () => screen.getByRole("combobox", { name: /auto refresh/i });
        expect(interval()).toHaveTextContent("15s");
        await pickOption(interval(), "5s");
        unmount();
        show({ refreshMs: 15_000 });
        expect(interval()).toHaveTextContent("5s");
    });
});
