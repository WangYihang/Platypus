import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "x", name: "X" }) }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<object>()), getHostMetrics: vi.fn() }));

import { type Host, type HostMetrics, type HostMetricsPoint, getHostMetrics } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { HostContextProvider } from "./HostContext";
import UsageTab from "./UsageTab";

const answer = (points: HostMetricsPoint[], more: Partial<HostMetrics> = {}) =>
    vi.mocked(getHostMetrics).mockResolvedValue({ host_id: "h1", since: 0, until: 3600, step_seconds: 60, supported: true, recording: true, points, oom_kills: [], disk_forecasts: [], ...more });

function show(host: Partial<Host> = {}) {
    renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider
                value={{
                    host: { id: "h1", project_id: "p1", ...host } as Host,
                    hostID: "h1",
                    access: accessAs("viewer"),
                    live: true,
                    installed: null,
                    sysInfo: null,
                    sysInfoError: null,
                    sysInfoAt: 0,
                    refreshSysInfo: () => {},
                }}
            >
                <UsageTab active />
            </HostContextProvider>
        </MemoryRouter>,
    );
}

const value = (v: number) => ({ avg: v, max: v + 10 });

beforeEach(() => vi.clearAllMocks());

describe("<UsageTab>", () => {
    it("has a chart for what the host reports, and none for what it does not", async () => {
        answer([{ at: 60, cpu: value(0), memory: value(50) }, { at: 120, cpu: value(20) }]);
        show();
        expect(await screen.findByRole("figure", { name: "CPU: CPU last 20%, highest 30%" })).toBeInTheDocument();
        expect(screen.getByRole("figure", { name: "Memory: Memory last 50%, highest 60%" })).toBeInTheDocument();
        expect(screen.getAllByRole("figure")).toHaveLength(2);
    });

    it("draws the four fullest file systems and names the rest", async () => {
        answer([{ at: 60, disks: { "/a": 10, "/b": 90, "/c": 50, "/d": 40, "/e": 30 } }]);
        show();
        expect(await screen.findByRole("figure", { name: /^Disks: \/b last 90%, \/c last 50%, \/d last 40%, \/e last 30%/ })).toBeInTheDocument();
        expect(screen.getByText(/^Less full/)).toHaveTextContent("Less full: /a 10%");
        expect(screen.queryByTestId("disk-forecast")).not.toBeInTheDocument();
    });

    it("shows the disks of an older server, which sends no forecasts", async () => {
        answer([{ at: 60, disks: { "/b": 90 } }], { disk_forecasts: undefined });
        show();
        expect(await screen.findByRole("figure", { name: /^Disks/ })).toBeInTheDocument();
    });

    it("says of each disk that fills up when it will be full", async () => {
        const of = (mountpoint: string) => ({ mountpoint, full_on: "2099-12-31", used_percent: 90, growth_per_day: 1.8 });
        answer([{ at: 60, disks: { "/b": 90 } }], { disk_forecasts: [of("/b"), of("/hidden")] });
        show();
        expect((await screen.findAllByTestId("disk-forecast")).map((p) => p.textContent)).toEqual([
            expect.stringMatching(/^At the rate of the last 17 days, \/b will be full in about \d+ days \(around December 31\)\.$/),
            expect.stringContaining("/hidden"),
        ]);
    });

    it("shows what the host waited for", async () => {
        answer([{ at: 60, cpu: value(1), cpu_pressure: value(80), memory_pressure: value(0) }]);
        show();
        expect(await screen.findByRole("figure", { name: "Waiting for: CPU last 80%, Memory last 0%, highest 90%" })).toBeInTheDocument();
    });

    it("says when a Linux host does not report what it waits for", async () => {
        answer([{ at: 60, cpu: value(1) }]);
        show({ os: "linux" });
        expect(await screen.findByText(/does not say what it waits for/)).toBeInTheDocument();
    });

    it("lists the processes ended for lack of memory", async () => {
        const kill = { at: 90, process: "perl", pid: 8, memory_bytes: 64 * 1024 ** 2, count: 1 };
        answer([{ at: 60, memory: value(50) }], {
            oom_kills: [
                { ...kill, service: "62729cb76f98", container: true, service_limit: true },
                { ...kill, service: "db.service" },
                { at: 80, count: 3 },
                ...Array.from({ length: 9 }, () => kill),
            ],
        });
        show();
        const list = await screen.findByRole("region", { name: "Ended for lack of memory" });
        const rows = within(list).getAllByRole("listitem");
        expect(rows).toHaveLength(10);
        expect(rows[0]).toHaveTextContent("perl with 64.0 MB in container 62729cb76f98, at the memory limit of the container");
        expect(rows[1]).toHaveTextContent("perl with 64.0 MB in service db.service, the host was out of memory");
        expect(rows[2]).toHaveTextContent("3 processes. The agent may not read the kernel's log");
        expect(list).toHaveTextContent("And 2 earlier.");
        expect(screen.getByRole("figure")).toHaveTextContent("Process ended");
    });

    it("asks for the time chosen", async () => {
        answer([]);
        show();
        expect(await screen.findByText("No usage recorded")).toBeInTheDocument();
        expect(getHostMetrics).toHaveBeenLastCalledWith("p1", "h1", 86_400);
        await userEvent.click(screen.getByRole("tab", { name: "7 days" }));
        expect(getHostMetrics).toHaveBeenLastCalledWith("p1", "h1", 604_800);
    });

    it("says why nothing is recorded", async () => {
        answer([], { supported: false });
        show();
        expect(await screen.findByText("Recording usage needs a newer agent")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "Info" })).toHaveAttribute("href", "/projects/x/hosts/h1/info");
    });

    it("says when an admin switched it off, and what a container shows", async () => {
        answer([{ at: 60, cpu: value(1) }], { recording: false });
        show({ machine_type: "container" });
        expect(await screen.findByText("Recording is off")).toBeInTheDocument();
        expect(screen.getByText(/those of the whole machine/)).toBeInTheDocument();
        expect(screen.getByRole("figure")).toBeInTheDocument();
    });
});
