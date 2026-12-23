import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { ReactNode } from "react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("../lib/api/resumable_jobs", async (importOriginal) => {
    const real = await importOriginal<typeof import("../lib/api/resumable_jobs")>();
    return {
        ...real,
        listResumableJobs: vi.fn(),
        getResumableJob: vi.fn(),
        startResumableJob: vi.fn(),
        cancelResumableJob: vi.fn(),
        listResumableSchedules: vi.fn(),
        createResumableSchedule: vi.fn(),
        deleteResumableSchedule: vi.fn(),
    };
});

import {
    ResumableJob,
    cancelResumableJob,
    createResumableSchedule,
    deleteResumableSchedule,
    getResumableJob,
    listResumableJobs,
    listResumableSchedules,
    progressPercent,
    startResumableJob,
} from "../lib/api/resumable_jobs";
import ResumableJobsPanel from "./ResumableJobsPanel";
import { pickOption } from "@/testing/dialogs";

const mocked = {
    list: vi.mocked(listResumableJobs),
    get: vi.mocked(getResumableJob),
    start: vi.mocked(startResumableJob),
    cancel: vi.mocked(cancelResumableJob),
    listSchedules: vi.mocked(listResumableSchedules),
    createSchedule: vi.mocked(createResumableSchedule),
    deleteSchedule: vi.mocked(deleteResumableSchedule),
};

function job(over: Partial<ResumableJob> = {}): ResumableJob {
    return {
        id: "j1",
        project_id: "p1",
        host_id: "h1",
        agent_id: "a1",
        plugin_id: "com.platypus.sys-config-audit",
        method: "config_audit",
        request: {},
        state: "running",
        progress: { done: 40, total: 100, note: "/srv" },
        segments: 2,
        pause_ms: 5000,
        created_at_ms: Date.now() - 60_000,
        updated_at_ms: Date.now(),
        next_run_at_ms: Date.now(),
        ...over,
    };
}

function renderPanel(onJobDone = vi.fn(), why: { whyNotRun?: string; whyNotStop?: string } = {}) {
    const client = new QueryClient({
        defaultOptions: {
            queries: { retry: false, refetchOnWindowFocus: false },
            mutations: { retry: false },
        },
    });
    function Wrapper({ children }: { children: ReactNode }) {
        return <QueryClientProvider client={client}>{children}</QueryClientProvider>;
    }
    const utils = render(
        <ResumableJobsPanel
            projectID="p1"
            agentID="a1"
            pluginID="com.platypus.sys-config-audit"
            method="config_audit"
            active
            onJobDone={onJobDone}
            {...why}
        />,
        { wrapper: Wrapper },
    );
    return { ...utils, client, onJobDone };
}

beforeEach(() => {
    vi.clearAllMocks();
    mocked.listSchedules.mockResolvedValue([]);
});

describe("progressPercent", () => {
    it("handles known, unknown and finished totals", () => {
        expect(progressPercent({ state: "running", progress: { done: 1, total: 4 } })).toBe(25);
        expect(progressPercent({ state: "running", progress: { done: 7, total: 0 } })).toBeNull();
        expect(progressPercent({ state: "done", progress: { done: 0, total: 0 } })).toBe(100);
        expect(progressPercent({ state: "paused", progress: { done: 9, total: 4 } })).toBe(100);
    });
});

describe("ResumableJobsPanel", () => {
    it("says why the caller may not start or cancel a job", async () => {
        mocked.list.mockResolvedValue([job()]);
        renderPanel(undefined, { whyNotRun: "No scans", whyNotStop: "No calls" });
        const cancel = await screen.findByRole("button", { name: "Cancel" });
        expect(cancel).toBeDisabled();
        expect(cancel.parentElement).toHaveAttribute("title", "No calls");
        for (const name of ["Run in background", "Schedule"]) {
            const button = screen.getByRole("button", { name });
            expect(button).toBeDisabled();
            expect(button.parentElement).toHaveAttribute("title", "No scans");
        }
        expect(screen.getByRole("button", { name: "Show result" })).toBeEnabled();
    });

    it("shows progress of a running job and disables a second start", async () => {
        mocked.list.mockResolvedValue([job()]);
        renderPanel();
        expect(await screen.findByText("running")).toBeTruthy();
        expect(screen.getByText(/40 \/ 100 · \/srv/)).toBeTruthy();
        expect(screen.getByRole("progressbar").getAttribute("aria-valuenow")).toBe("40");
        expect(
            (screen.getByRole("button", { name: /Run in background/ }) as HTMLButtonElement).disabled,
        ).toBe(true);
        expect(mocked.list).toHaveBeenCalledWith("p1", {
            agent_id: "a1",
            plugin_id: "com.platypus.sys-config-audit",
            method: "config_audit",
            limit: 5,
        });
    });

    it("follows a job that waits for its host, which can be cancelled", async () => {
        mocked.list.mockResolvedValue([job({ state: "waiting", error: "agent offline" })]);
        renderPanel();
        expect(await screen.findByText("waiting for the host")).toBeInTheDocument();
        expect(screen.getByRole("progressbar")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Cancel" })).toBeEnabled();
        expect(screen.getByRole("button", { name: /Run in background/ })).toBeDisabled();
    });

    it("starts and cancels jobs", async () => {
        // Empty first, then the started job once the list refetches.
        mocked.list.mockResolvedValueOnce([]).mockResolvedValue([job()]);
        mocked.start.mockResolvedValue(job());
        renderPanel();
        await screen.findByText("No background jobs yet.");
        await userEvent.click(screen.getByRole("button", { name: /Run in background/ }));
        await waitFor(() =>
            expect(mocked.start).toHaveBeenCalledWith("p1", {
                agent_id: "a1",
                plugin_id: "com.platypus.sys-config-audit",
                method: "config_audit",
                request: undefined,
            }),
        );

        mocked.cancel.mockResolvedValue(job({ state: "cancelled" }));
        await userEvent.click(await screen.findByRole("button", { name: /Cancel/ }));
        await waitFor(() => expect(mocked.cancel).toHaveBeenCalledWith("p1", "j1"));
    });

    it("shows the latest result and errors of a failed job", async () => {
        mocked.list.mockResolvedValue([
            job({ state: "failed", error: "wasm error: unreachable" }),
        ]);
        mocked.get.mockResolvedValue(job({ state: "failed", result: { leaks: [{ id: "l1" }] } }));
        renderPanel();
        expect(await screen.findByText("wasm error: unreachable")).toBeTruthy();
        expect(screen.queryByRole("button", { name: /Cancel/ })).toBeNull();
        await userEvent.click(screen.getByRole("button", { name: "Show result" }));
        const pre = await screen.findByLabelText("Latest result");
        expect(pre.textContent).toContain('"id": "l1"');
    });

    it("calls onJobDone once when a watched job finishes", async () => {
        mocked.list.mockResolvedValue([job()]);
        const { client, onJobDone } = renderPanel();
        await screen.findByText("running");
        mocked.list.mockResolvedValue([job({ state: "done", segments: 3 })]);
        await client.invalidateQueries();
        await screen.findByText("done");
        expect(onJobDone).toHaveBeenCalledTimes(1);
        await client.invalidateQueries();
        expect(onJobDone).toHaveBeenCalledTimes(1);
    });

    it("creates and deletes schedules for this plugin only", async () => {
        mocked.list.mockResolvedValue([]);
        mocked.listSchedules.mockResolvedValue([
            {
                id: "s1",
                project_id: "p1",
                agent_id: "a1",
                plugin_id: "com.platypus.sys-config-audit",
                method: "config_audit",
                request: {},
                pause_ms: 5000,
                every: "weekly",
                enabled: true,
                next_run_at_ms: Date.now() + 3_600_000,
                created_at_ms: Date.now(),
            },
            {
                id: "s2",
                project_id: "p1",
                agent_id: "a1",
                plugin_id: "other",
                method: "x",
                request: {},
                pause_ms: 5000,
                every: "daily",
                enabled: true,
                next_run_at_ms: Date.now(),
                created_at_ms: Date.now(),
            },
        ]);
        mocked.createSchedule.mockResolvedValue({} as never);
        mocked.deleteSchedule.mockResolvedValue();
        renderPanel();
        expect(await screen.findByText(/Runs weekly/)).toBeTruthy();
        expect(screen.queryByText(/Runs daily/)).toBeNull();

        await pickOption(screen.getByLabelText("Schedule cadence"), /hour/i);
        await userEvent.click(screen.getByRole("button", { name: /Schedule$/ }));
        await waitFor(() =>
            expect(mocked.createSchedule).toHaveBeenCalledWith(
                "p1",
                expect.objectContaining({ agent_id: "a1", every: "hourly", method: "config_audit" }),
            ),
        );
        await userEvent.click(screen.getByRole("button", { name: "Delete weekly schedule" }));
        await waitFor(() => expect(mocked.deleteSchedule).toHaveBeenCalledWith("p1", "s1"));
    });
    it("shows why the server stopped a schedule", async () => {
        mocked.list.mockResolvedValue([]);
        mocked.listSchedules.mockResolvedValue([
            {
                id: "s3",
                project_id: "p1",
                agent_id: "a1",
                plugin_id: "com.platypus.sys-config-audit",
                method: "config_audit",
                request: {},
                pause_ms: 5000,
                every: "daily",
                enabled: false,
                disabled_reason: "schedule creator not allowed: insufficient project role",
                next_run_at_ms: Date.now(),
                created_at_ms: Date.now(),
            },
        ]);
        mocked.deleteSchedule.mockResolvedValue();
        renderPanel();
        expect(await screen.findByText(/daily schedule stopped: schedule creator not allowed/)).toBeTruthy();
        expect(screen.queryByText(/Runs daily/)).toBeNull();
        await userEvent.click(screen.getByRole("button", { name: "Delete daily schedule" }));
        await waitFor(() => expect(mocked.deleteSchedule).toHaveBeenCalledWith("p1", "s3"));
    });
});
