import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/lib/api", async (importOriginal) => ({
    ...(await importOriginal<object>()),
    deleteHostReport: vi.fn(),
    downloadHostReport: vi.fn(),
    getHostReportPage: vi.fn(),
    listBulkTasks: vi.fn(),
    listHostReports: vi.fn(),
    retryBulkTask: vi.fn(),
}));
vi.mock("@/lib/saveBlob", () => ({ saveBlob: vi.fn() }));

import {
    type BulkTask,
    type HostReport,
    deleteHostReport,
    downloadHostReport,
    getHostReportPage,
    listBulkTasks,
    listHostReports,
    retryBulkTask,
} from "@/lib/api";
import { loadTexts, setLanguage } from "@/i18n";
import { nth } from "@/lib/list";
import { saveBlob } from "@/lib/saveBlob";
import ReportsTab from "./ReportsTab";

const blob = new Blob(["x"]);
const report = (id: string, more: Partial<HostReport> = {}): HostReport => ({
    id,
    host_id: "h1",
    created_at_ms: Date.now() - 3 * 86_400_000,
    created_by: "u1",
    created_by_name: `author-${id}`,
    commands: false,
    values: false,
    sections: ["Alerts", "SSH"],
    section_ids: ["alerts", "ssh"],
    size_bytes: 2048,
    can_delete: false,
    ...more,
});

const task = (id: string, more: Partial<BulkTask> = {}) =>
    ({ id, kind: "host_report", state: "running", counts: { running: 1 }, created_at_ms: Date.now(), created_by_name: `asker-${id}`, ...more }) as BulkTask;
const done = (id: string) => task(id, { state: "finished", counts: { succeeded: 1 } });
const tasks = (...items: BulkTask[]) => vi.mocked(listBulkTasks).mockResolvedValue({ items });
const reports = (...items: HostReport[]) => vi.mocked(listHostReports).mockResolvedValue({ items, total: items.length, retention_days: 0 });

function open(url = "/", state?: object) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[{ pathname: "/", search: url.slice(1), state }]}>
                <ReportsTab projectID="p1" hostID="h1" active />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    return client;
}

const names = () => screen.getAllByRole("button", { name: /^(Download|下载) / }).map((b) => b.getAttribute("aria-label") ?? b.textContent?.trim());

afterEach(() => setLanguage("en-US"));
beforeEach(async () => {
    await loadTexts("tasks");
    vi.clearAllMocks();
    tasks();
    vi.mocked(downloadHostReport).mockResolvedValue({ blob, filename: "report-web.pdf" });
    vi.mocked(listHostReports).mockResolvedValue({
        items: [report("r1", { commands: true, values: true, can_delete: true }), report("r2")],
        total: 2,
        retention_days: 30,
    });
    vi.mocked(getHostReportPage).mockResolvedValue("<p>the report</p>");
});

describe("ReportsTab", () => {
    it("shows a report that is being made, and opens it for who waited here", async () => {
        tasks(task("new"));
        reports(report("old"));
        const client = open("/", { report: "new" });
        await screen.findByText("Being made");
        expect(screen.getByText("asker-new")).toBeTruthy();
        expect(listBulkTasks).toHaveBeenCalledWith("p1", { kinds: ["host_report"], host: "h1" }, undefined);
        tasks(done("new"));
        reports(report("new"), report("old"));
        void client.invalidateQueries({ queryKey: ["bulkTasks"] });
        await screen.findByTitle("Report");
        expect(getHostReportPage).toHaveBeenCalledWith("p1", "h1", "new", "en-US");
    });

    it("opens nothing for who came later", async () => {
        tasks(done("new"));
        reports(report("new"));
        open();
        await screen.findByText("author-new");
        expect(screen.queryByText("Being made")).toBeNull();
        expect(getHostReportPage).not.toHaveBeenCalled();
    });

    it("says why the last report was not made, and makes it again", async () => {
        const stopped = task("lost", { state: "finished", counts: { unknown: 1 }, codes: { server_stopped: 1 } });
        tasks(stopped, task("older", { state: "finished", counts: { failed: 1 }, codes: { report_failed: 1 } }));
        reports();
        vi.mocked(retryBulkTask).mockResolvedValue(task("again"));
        open();
        await screen.findByText(/^The server stopped meanwhile/);
        expect(screen.getAllByText("Not made")).toHaveLength(1);
        tasks(task("again"), stopped);
        fireEvent.click(screen.getByRole("button", { name: "Try again" }));
        await screen.findByText("Being made");
        expect(retryBulkTask).toHaveBeenCalledWith("p1", "lost", { states: ["failed", "cancelled", "unknown"] });
        expect(screen.queryByText("Not made")).toBeNull();
    });

    it("lists the reports and what is in them", async () => {
        open();
        await screen.findByText("author-r1");
        expect(screen.getByText("Alerts, SSH; with commands and environment values")).toBeTruthy();
        expect(screen.getByText("Alerts, SSH")).toBeTruthy();
        expect(screen.getByText("Reports are deleted after 30 days.")).toBeTruthy();
        expect(getHostReportPage).not.toHaveBeenCalled();
    });

    it("opens the report of the URL in a frame that may do nothing", async () => {
        open("/?report=r2");
        const frame = await screen.findByTitle("Report");
        expect(frame.getAttribute("sandbox")).toBe("");
        expect(frame.getAttribute("srcdoc")).toBe("<p>the report</p>");
        expect(getHostReportPage).toHaveBeenCalledWith("p1", "h1", "r2", "en-US");
        expect(names()).toEqual(["Download PDF", "Download HTML", "Download JSON"]);
        fireEvent.click(screen.getByRole("button", { name: "Download JSON" }));
        await waitFor(() => expect(saveBlob).toHaveBeenCalledWith(blob, "report-web.pdf"));
        expect(downloadHostReport).toHaveBeenCalledWith("p1", "h1", "r2", "json", "en-US");
    });

    it("gives the PDF of a report from the list", async () => {
        open();
        await screen.findByText("author-r1");
        fireEvent.click(nth(screen.getAllByRole("button", { name: "Download PDF" }), 1));
        await waitFor(() => expect(saveBlob).toHaveBeenCalledWith(blob, "report-web.pdf"));
        expect(downloadHostReport).toHaveBeenCalledWith("p1", "h1", "r2", "pdf", "en-US");
    });

    it("has the list, the report and its files in the user's language", async () => {
        await setLanguage("zh-CN");
        open();
        await screen.findByText("告警，SSH；包含命令和环境变量的值");
        fireEvent.click(nth(screen.getAllByRole("button", { name: "打开" }), 1));
        await screen.findByTitle("报告");
        expect(getHostReportPage).toHaveBeenCalledWith("p1", "h1", "r2", "zh-CN");
        fireEvent.click(screen.getByRole("button", { name: "下载 PDF" }));
        await waitFor(() => expect(downloadHostReport).toHaveBeenCalledWith("p1", "h1", "r2", "pdf", "zh-CN"));
    });

    it("deletes a report the user may delete, after asking", async () => {
        open();
        await screen.findByText("author-r1");
        const buttons = screen.getAllByRole("button", { name: "Delete" });
        expect(buttons).toHaveLength(1);
        fireEvent.click(nth(buttons, 0));
        fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
        await waitFor(() => expect(deleteHostReport).toHaveBeenCalledWith("p1", "h1", "r1"));
        await waitFor(() => expect(listHostReports).toHaveBeenCalledTimes(2));
    });
});
