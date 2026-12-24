import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { expect, test, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

import type { InspectionCounts, InspectionRunDetail } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { scheduleText } from "@/lib/schedule";

import InspectionRunPage from "./InspectionRunPage";
import RunSummary from "./RunSummary";
import { CHECK_IDS, NOT_PASSED, baseline, newCheck } from "./inspections";

const NONE: InspectionCounts = { passed: 0, failed: 0, warning: 0, unknown: 0, not_applicable: 0, newly_failed: 0, fixed: 0 };

const run = (counts: Partial<InspectionCounts>, over: Partial<InspectionRunDetail> = {}): InspectionRunDetail => ({
    id: "r1",
    inspection_id: "i1",
    name: "Baseline",
    scope: {},
    state: "finished",
    started_at_ms: Date.UTC(2026, 0, 2),
    hosts: 5,
    hosts_failed: counts.failed ?? 0,
    checks: [{ check: "sudo", severity: "high", counts: { ...NONE, ...counts } }],
    hidden_checks: 0,
    ...over,
});

const summary = (r: InspectionRunDetail) => renderWithQueryClient(<RunSummary run={r} />).container.textContent;

test("a run has passed only when everything is known", () => {
    expect(summary(run({ passed: 5 }))).toBe("All passed");
    expect(summary(run({ passed: 3, unknown: 2 }))).toBe("2 unknown");
    expect(summary(run({ passed: 5 }, { state: "failed" }))).toBe("Given up");
    expect(summary(run({}, { hosts: 0 }))).toBe("No hosts");
});

test("the number of failed hosts is not made up when checks are hidden", () => {
    expect(summary(run({ failed: 2 }))).toBe("2 of 5 hosts failed");
    expect(summary(run({ failed: 2 }, { hosts_failed: undefined, hidden_checks: 1 }))).toBe("2 checks failed");
});

test("a new inspection has every check but those that need something first", () => {
    expect(baseline().map((c) => c.check)).toEqual(CHECK_IDS.filter((id) => id !== "allowed_ports" && id !== "changed_files"));
    expect(baseline()[0]).toEqual({ check: "ssh_logins", max_age_hours: 48, severity: "medium" });
    expect(newCheck("changed_files").max_age_hours).toBe(720);
});

test("schedules in words", () => {
    expect(scheduleText()).toBe("By hand only");
    expect(scheduleText({ every: "day", at: "03:00", time_zone: "UTC" })).toBe("Every day at 03:00 (UTC)");
    expect(scheduleText({ every: "week", weekday: "sunday", at: "03:00", time_zone: "UTC" })).toBe("Every Sunday at 03:00 (UTC)");
});

// show opens the page of a run; the server has results only without a filter.
function show(r: InspectionRunDetail, query = "") {
    vi.mocked(authJSON).mockImplementation(async (path: string) => {
        if (!path.includes("/results")) return r;
        const row = { host_id: "h1", hostname: "web-1", check: "sudo", result: "passed", findings: [], findings_total: 0 };
        return { results: path.includes("result=") ? [] : [row], hidden_checks: r.hidden_checks };
    });
    renderWithQueryClient(
        <MemoryRouter initialEntries={[`/runs/r1${query}`]}>
            <Routes>
                <Route path="/runs/:runId" element={<InspectionRunPage />} />
            </Routes>
        </MemoryRouter>,
    );
}
const notPassed = `?${new URLSearchParams(NOT_PASSED.map((q) => [...q]))}`;

test("a run in which nothing failed says so and shows the rest on request", async () => {
    show(run({ passed: 5 }), notPassed);
    expect(await screen.findByText("Nothing failed")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Show all results" }));
    expect((await screen.findAllByText("web-1")).length).toBeGreaterThan(0);
});

test("a run that was given up never says that nothing failed", async () => {
    show(run({ passed: 5 }, { state: "failed", error: "Out of time." }), notPassed);
    expect(await screen.findByText(/Only the hosts below have results. Out of time./)).toBeInTheDocument();
    expect(await screen.findByText(/No results? match/)).toBeInTheDocument();
    expect(screen.queryByText("Nothing failed")).toBeNull();
});

test("what is left out is said", async () => {
    show(
        run({ passed: 5 }, {
            hidden_checks: 2,
            previous_run_id: "r0",
            previous_started_at_ms: Date.UTC(2026, 0, 1),
            gone_checks: ["disk"],
            gone_hosts: ["db-1"],
            gone_hosts_total: 30,
        }),
    );
    expect(await screen.findByText(/^2 checks are not shown/)).toBeInTheDocument();
    expect(screen.getByText(/Checks that only that run had: Disk space\. Hosts that only that run had: db-1 and 29 more\./)).toBeInTheDocument();
});
