import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes, useLocation } from "react-router-dom";

const project = { id: "p1", slug: "shop", name: "Shop" };
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => project,
    useShell: () => ({ project, projects: [project] }),
}));
const role = vi.hoisted(() => ({ value: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(role.value) };
});
vi.mock("@/lib/notify", async (orig) => ({
    ...(await orig<typeof import("@/lib/notify")>()),
    onNotify: vi.fn(() => () => {}),
}));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listBulkTasks: vi.fn(),
    getBulkTask: vi.fn(),
    listBulkTaskHosts: vi.fn(),
    listAllBulkTaskHosts: vi.fn(),
    getBulkTaskHost: vi.fn(),
    cancelBulkTask: vi.fn(),
    retryBulkTask: vi.fn(),
}));

import RunningTasks from "@/components/RunningTasks";
import {
    type BulkTask,
    type BulkTaskHost,
    cancelBulkTask,
    getBulkTask,
    getBulkTaskHost,
    listAllBulkTaskHosts,
    listBulkTaskHosts,
    listBulkTasks,
    retryBulkTask,
} from "@/lib/api";
import type { ScopeChange } from "@/lib/api/agents/plugins";
import { onNotify } from "@/lib/notify";
import { useLiveBulkTasks } from "@/lib/queries/bulkTasks";
import { confirmWith } from "@/testing/dialogs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import TaskPage from "./TaskPage";
import TasksPage from "./TasksPage";

const exec: BulkTask = {
    id: "t1",
    project_id: "p1",
    kind: "exec",
    title: "sh -c uptime",
    state: "finished",
    can_retry: true,
    hosts: 4,
    counts: { succeeded: 1, failed: 1, offline: 1, unknown: 1 },
    max_concurrency: 8,
    created_by: "u1",
    created_by_name: "ada",
    created_at_ms: 1_700_000_000_000,
    finished_at_ms: 1_700_000_005_000,
    request: { command: "sh", args: ["-c", "uptime"], timeout_ms: 30_000 },
};
const row = (seq: number, hostname: string, over: Partial<BulkTaskHost>): BulkTaskHost => ({
    seq,
    host_id: `h${seq}`,
    agent_id: `a${seq}`,
    hostname,
    state: "succeeded",
    ...over,
});
const rows = [
    row(0, "alpha", { exit_code: 0, output: "up 3 days\nload 0.1" }),
    row(1, "bravo", { state: "failed", code: "exit_nonzero", exit_code: 2, output: "no such file" }),
    row(2, "charlie", { state: "offline" }),
    row(3, "delta", { state: "unknown", code: "no_reply" }),
];

function Url() {
    const { pathname, search } = useLocation();
    return <output data-testid="url">{pathname + search}</output>;
}

function Live() {
    useLiveBulkTasks("p1");
    return null;
}

function show(url = "/projects/shop/activity/tasks/t1") {
    return renderWithQueryClient(
        <MemoryRouter initialEntries={[url]}>
            <Routes>
                <Route path="/projects/:projectSlug/activity/tasks" element={<TasksPage />} />
                <Route path="/projects/:projectSlug/activity/tasks/:taskId" element={<TaskPage />} />
            </Routes>
            <RunningTasks />
            <Live />
            <Url />
        </MemoryRouter>,
    );
}

beforeEach(() => {
    vi.clearAllMocks();
    role.value = "admin";
    vi.mocked(listBulkTasks).mockResolvedValue({ items: [] });
    vi.mocked(getBulkTask).mockResolvedValue(exec);
    vi.mocked(listBulkTaskHosts).mockResolvedValue({ items: rows });
    vi.mocked(listAllBulkTaskHosts).mockResolvedValue([]);
});

describe("a finished command", () => {
    it("says what became of each host, and that unknown is not failed", async () => {
        show();
        expect(await screen.findByRole("heading", { name: "uptime" })).toBeInTheDocument();
        const counts = await screen.findByTestId("task-counts");
        expect(counts).toHaveTextContent("1 succeeded1 failed1 unknown1 offline");
        expect(screen.getByText("Nobody knows how it ended on 1 host")).toBeInTheDocument();
        expect(await screen.findByText("up 3 days")).toBeInTheDocument();
        expect(screen.getByText("The connection broke before the answer. The command may have run.")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Stop task…" })).toBeNull();
    });

    it("says as which user of the hosts it ran, and why one refused", async () => {
        vi.mocked(getBulkTask).mockResolvedValue({ ...exec, host_user: "deploy" });
        vi.mocked(listBulkTaskHosts).mockResolvedValue({ items: [row(0, "alpha", { state: "failed", code: "no_such_user", error: "english" })] });
        show();
        expect((await screen.findByText("deploy")).parentElement).toHaveTextContent("as deploy");
        expect(await screen.findByText(/the user of the role was not found on this host/)).toBeInTheDocument();
    });

    it("loads the whole output of a host when it is opened", async () => {
        vi.mocked(getBulkTaskHost).mockResolvedValue({
            ...rows[1]!,
            result: { agent_id: "a1", ok: false, stdout: btoa("before"), stderr: btoa("no such file"), stderr_truncated: true, stderr_bytes: 40_960 },
        });
        const user = userEvent.setup();
        show();
        await user.click(await screen.findByRole("link", { name: /bravo/ }));
        expect(screen.getByTestId("url")).toHaveTextContent("?host=1");
        const sheet = await screen.findByTestId("host-result");
        expect(await within(sheet).findByRole("region", { name: "stderr" })).toHaveTextContent("no such file");
        expect(sheet).toHaveTextContent("the first 16 KiB of 40");
        expect(getBulkTaskHost).toHaveBeenCalledWith("p1", "t1", 1);
        await user.click(within(sheet).getByRole("button", { name: "Close" }));
        await waitFor(() => expect(screen.getByTestId("url")).not.toHaveTextContent("host="));
    });

    it("filters by outcome in the address and copies the failed hosts", async () => {
        vi.mocked(listAllBulkTaskHosts).mockResolvedValue([rows[1]!]);
        const writeText = vi.fn().mockResolvedValue(undefined);
        const user = userEvent.setup();
        Object.defineProperty(navigator, "clipboard", { value: { writeText }, configurable: true });
        show("/projects/shop/activity/tasks/t1?state=offline&state=unknown");
        await waitFor(() =>
            expect(listBulkTaskHosts).toHaveBeenCalledWith("p1", "t1", ["offline", "unknown"], { cursor: undefined }),
        );
        await user.click(await screen.findByRole("button", { name: "Copy these hosts" }));
        await waitFor(() => expect(writeText).toHaveBeenCalledWith("bravo"));
        expect(listAllBulkTaskHosts).toHaveBeenCalledWith("p1", "t1", ["offline", "unknown"]);
    });

    it("retries failed and offline hosts; unknown ones only when ticked", async () => {
        vi.mocked(retryBulkTask).mockResolvedValue({ ...exec, id: "t2" });
        const user = userEvent.setup();
        show();
        await user.click(await screen.findByRole("button", { name: "Retry…" }));
        const dialog = await screen.findByTestId("retry-dialog");
        const unknown = within(dialog).getByRole("checkbox", { name: /unknown outcome/ });
        expect(unknown).not.toBeChecked();
        expect(dialog).toHaveTextContent("may have run there already");
        expect(within(dialog).getByRole("button", { name: "Retry on 2 hosts" })).toBeDisabled();
        await user.click(unknown);
        await user.type(within(dialog).getByLabelText(/to confirm/), "3");
        await user.click(within(dialog).getByRole("button", { name: "Retry on 3 hosts" }));
        await waitFor(() => expect(screen.getByTestId("url")).toHaveTextContent("/activity/tasks/t2"));
        expect(retryBulkTask).toHaveBeenCalledWith("p1", "t1", { states: ["failed:!needs_approval", "offline", "unknown"] });
    });
});

it("retries what a removal left, and says how many", async () => {
    const task: BulkTask = { ...exec, kind: "file_delete", title: "30 in /srv/", hostname: "alpha", hosts: 1, counts: { failed: 1 }, request: { paths: ["/srv/a"] } };
    vi.mocked(getBulkTask).mockResolvedValue(task);
    vi.mocked(listBulkTaskHosts).mockResolvedValue({ items: [row(1, "alpha", { state: "failed", code: "some_left", removed: { done: 1, left: 2, total: 30 } })] });
    vi.mocked(retryBulkTask).mockResolvedValue({ ...task, id: "t2" });
    const user = userEvent.setup();
    show();
    await user.click(await screen.findByRole("button", { name: "Retry…" }));
    const dialog = await screen.findByTestId("retry-dialog");
    expect(dialog).toHaveTextContent("for the 29 remaining items only");
    await user.click(within(dialog).getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(retryBulkTask).toHaveBeenCalledWith("p1", "t1", { states: ["failed:!needs_approval"] }));
});

it("cancels what has not started, and says that the rest goes on", async () => {
    vi.mocked(getBulkTask).mockResolvedValue({
        ...exec,
        state: "running",
        can_cancel: true,
        finished_at_ms: undefined,
        counts: { queued: 2, running: 1, succeeded: 1 },
    });
    vi.mocked(cancelBulkTask).mockResolvedValue(exec);
    const user = userEvent.setup();
    show();
    expect(await screen.findByText("1 of 4 hosts")).toBeInTheDocument();
    await user.click(screen.getByRole("button", { name: "Stop task…" }));
    expect(await screen.findByRole("alertdialog")).toHaveTextContent("What is running cannot be stopped, so 1 host will still finish.");
    await confirmWith("Stop task");
    await waitFor(() => expect(cancelBulkTask).toHaveBeenCalledWith("p1", "t1"));
});

it("approves one scope change and retries only the hosts that wait for it", async () => {
    const change = {
        digest: "0123456789abcdef",
        plugin_id: "x",
        from_version: "1",
        to_version: "2",
        to_key_id: "k",
        known: true,
        widens: true,
        scopes: [],
        widened: { "fs.read": ["/etc"] },
        granted_capabilities: ["fs.read"],
    } satisfies ScopeChange;
    vi.mocked(getBulkTask).mockResolvedValue({
        ...exec,
        kind: "plugin_upgrade",
        title: "x@2",
        hosts: 2,
        counts: { succeeded: 1, failed: 1 },
        codes: { needs_approval: 1 },
        request: { plugin_id: "x", version: "2" },
    });
    vi.mocked(listAllBulkTaskHosts).mockResolvedValue([
        row(1, "bravo", { state: "failed", code: "needs_approval", plugin: { agent_id: "a1", status: "needs_approval", scope_change: change } }),
    ]);
    vi.mocked(retryBulkTask).mockResolvedValue({ ...exec, id: "t3" });
    const user = userEvent.setup();
    show();
    expect(await screen.findByTestId("task-counts")).toHaveTextContent("1 succeeded1 needs approval");
    expect(screen.queryByRole("button", { name: "Copy failed hosts" })).toBeNull();
    const go = await screen.findByRole("button", { name: "Approve and upgrade 1 host" });
    expect(go).toBeDisabled();
    await user.click(screen.getByRole("checkbox", { name: /I reviewed this change/ }));
    await user.click(go);
    await waitFor(() => expect(screen.getByTestId("url")).toHaveTextContent("/activity/tasks/t3"));
    expect(retryBulkTask).toHaveBeenCalledWith("p1", "t1", {
        states: ["failed:needs_approval"],
        confirm_scope_change: true,
        scope_digest: change.digest,
    });
    expect(screen.queryByRole("button", { name: "Retry…" })).toBeNull();
});

it("reads a task again when the server says it changed", async () => {
    show();
    await screen.findByRole("heading", { name: "uptime" });
    const calls = vi.mocked(getBulkTask).mock.calls.length;
    const [event, handler] = vi.mocked(onNotify).mock.calls.at(-1)!;
    expect(event).toBe("bulk_task_updated");
    act(() => handler({ project_id: "other", task_id: "t1", kind: "exec" }));
    expect(getBulkTask).toHaveBeenCalledTimes(calls);
    act(() => handler({ project_id: "p1", task_id: "t1", kind: "exec" }));
    await waitFor(() => expect(getBulkTask).toHaveBeenCalledTimes(calls + 1));
});

describe("the list and the status bar", () => {
    const running = { ...exec, id: "t9", state: "running" as const, counts: { queued: 3, succeeded: 1 } };

    it("shows who did what, and offers the kinds the role may see", async () => {
        vi.mocked(listBulkTasks).mockResolvedValue({ items: [exec] });
        show("/projects/shop/activity/tasks");
        expect(await screen.findByRole("link", { name: "uptime" })).toHaveAttribute("href", "/projects/shop/activity/tasks/t1");
        expect(screen.getByText("ada")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: /Kind/ })).toBeInTheDocument();
    });

    it("offers an operator the kinds that it may start", async () => {
        role.value = "operator";
        vi.mocked(listBulkTasks).mockResolvedValue({ items: [exec] });
        show("/projects/shop/activity/tasks?state=running");
        await screen.findByRole("link", { name: "uptime" });
        await userEvent.click(screen.getByRole("button", { name: /Kind/ }));
        expect(screen.getAllByRole("menuitemcheckbox").map((o) => o.textContent)).toEqual(["Command", "Connection check", "Check for updates", "Install updates", "Add SSH keys", "Remove SSH keys", "Restore SSH keys", "Send file", "Restore file", "Delete files", "Move files to Trash", "Security scan", "Configuration audit", "Collect from the host", "Service", "Container"]);
        expect(listBulkTasks).toHaveBeenCalledWith("p1", { kinds: [], active: true }, undefined);
    });

    it("links to the one that runs, or to the list of several", async () => {
        vi.mocked(listBulkTasks).mockResolvedValue({ items: [running] });
        show();
        expect(await screen.findByTestId("running-tasks")).toHaveTextContent("1 taskrunning, 1 of 4");
        expect(screen.getByTestId("running-tasks")).toHaveAttribute("href", "/projects/shop/activity/tasks/t9");
    });

    it("names the host of one that runs on a single host", async () => {
        vi.mocked(listBulkTasks).mockResolvedValue({ items: [{ ...running, kind: "security_scan", title: "", hosts: 1, counts: { running: 1 }, hostname: "db-1", percent: 42 }] });
        show("/projects/shop/activity/tasks");
        const row = (await screen.findByRole("link", { name: "Security scan" })).closest("tr")!;
        expect(row).toHaveTextContent("42%db-1: Running");
        expect(within(row).getByRole("progressbar")).toHaveAttribute("aria-valuenow", "0.42");
        expect(screen.getByTestId("running-tasks")).toHaveTextContent("1 taskrunning on db-1");
    });

    it("says waiting only while every task waits for the server", async () => {
        const waits = { ...running, id: "w1", kind: "inventory_read" as const, title: "hardware", hosts: 1, counts: { queued: 1 }, hostname: "db-1" };
        const shows = async (tasks: BulkTask[], text: string, next?: string) => {
            vi.mocked(listBulkTasks).mockResolvedValue({ items: tasks, next_cursor: next });
            const { unmount } = show();
            expect(await screen.findByTestId("running-tasks")).toHaveTextContent(text);
            unmount();
        };
        await shows([waits], "1 taskwaiting");
        await shows([waits, { ...waits, id: "w2" }], "2 taskswaiting");
        await shows([waits, running], "2 tasksrunning");
        await shows([{ ...waits, counts: { running: 1 } }], "1 taskrunning on db-1");
        await shows([waits, { ...waits, id: "w2" }], "2+ tasksrunning", "more");
    });

    it("shows and asks nothing when nothing runs, or for a viewer", async () => {
        role.value = "viewer";
        show();
        await screen.findByRole("heading", { name: "uptime" });
        expect(listBulkTasks).not.toHaveBeenCalled();
        expect(screen.queryByTestId("running-tasks")).toBeNull();
    });
});
