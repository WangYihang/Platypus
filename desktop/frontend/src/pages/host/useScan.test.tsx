import { beforeEach, expect, it, vi } from "vitest";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

vi.mock("@/lib/api/resumable_jobs", async (original) => ({
    ...(await original<typeof import("@/lib/api/resumable_jobs")>()),
    listResumableJobs: vi.fn(),
}));

import { ApiError } from "@/lib/apiError";
import { type ResumableJob, listResumableJobs } from "@/lib/api/resumable_jobs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { ScanRunning, useScan } from "./useScan";

const list = vi.mocked(listResumableJobs);
const start = vi.fn<(opts: { ids?: string[] }) => Promise<ResumableJob>>();
const onDone = vi.fn();
const OF = { projectID: "p1", agentID: "a1", pluginID: "x", method: "scan", active: true };

const job = (over: Partial<ResumableJob> = {}): ResumableJob => ({
    id: "j1", project_id: "p1", host_id: "h1", agent_id: "a1", plugin_id: "x", method: "scan", request: {}, state: "running",
    progress: { done: 0, total: 0 }, segments: 0, pause_ms: 0, created_at_ms: Date.now(), updated_at_ms: 0, next_run_at_ms: 0, ...over,
});

function Tab() {
    const scan = useScan(OF, "ids", start, onDone);
    return (
        <>
            <button disabled={scan.busy} onClick={() => scan.start({ ids: ["one"] })}>scan</button>
            <p>only: {[...scan.only].join()}</p>
            <p>{scan.error?.message}</p>
            <ScanRunning job={scan.running} />
        </>
    );
}

beforeEach(() => vi.resetAllMocks());

it("follows the scan of somebody else, and one that ran before the page was opened", async () => {
    list.mockResolvedValue([job({ request: { ids: ["one", "two"] } })]);
    const client = new QueryClient();
    renderWithQueryClient(<QueryClientProvider client={client}><Tab /></QueryClientProvider>);
    expect(await screen.findByText(/Running on the server/)).toBeInTheDocument();
    expect(screen.getByRole("button")).toBeDisabled();
    expect(screen.getByText("only: one,two")).toBeInTheDocument();
    expect(onDone).not.toHaveBeenCalled();

    list.mockResolvedValue([job({ state: "done" })]);
    await client.invalidateQueries();
    await waitFor(() => expect(screen.getByRole("button")).toBeEnabled());
    await client.invalidateQueries();
    expect(onDone).toHaveBeenCalledTimes(1);
});

it("shows the scan that runs already in place of an error", async () => {
    list.mockResolvedValueOnce([]);
    renderWithQueryClient(<Tab />);
    await waitFor(() => expect(list).toHaveBeenCalled());
    start.mockRejectedValue(new ApiError(409, JSON.stringify({ error: "exists", code: "already_running" })));
    list.mockResolvedValue([job()]);
    await userEvent.click(screen.getByRole("button"));
    expect(await screen.findByText(/Running on the server/)).toBeInTheDocument();
    expect(screen.queryByText("exists")).toBeNull();
});

it("says why the last one failed", async () => {
    list.mockResolvedValue([job({ state: "failed", error: "no disk" }), job({ id: "j0", state: "done" })]);
    renderWithQueryClient(<Tab />);
    expect(await screen.findByText("no disk")).toBeInTheDocument();
    expect(screen.getByRole("button")).toBeEnabled();
});
