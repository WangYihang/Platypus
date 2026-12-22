import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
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
    vi.mocked(getHostMetrics).mockResolvedValue({ since: 0, until: 3600, step_seconds: 60, supported: true, recording: true, points, ...more });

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
                    sessions: [],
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
