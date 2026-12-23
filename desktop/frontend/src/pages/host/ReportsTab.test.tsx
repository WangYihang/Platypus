import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/lib/api", async (importOriginal) => ({
    ...(await importOriginal<object>()),
    deleteHostReport: vi.fn(),
    downloadHostReport: vi.fn(),
    getHostReportPage: vi.fn(),
    listHostReports: vi.fn(),
}));
vi.mock("@/lib/saveBlob", () => ({ saveBlob: vi.fn() }));

import { type HostReport, deleteHostReport, downloadHostReport, getHostReportPage, listHostReports } from "@/lib/api";
import { nth } from "@/lib/list";
import { saveBlob } from "@/lib/saveBlob";
import ReportsTab from "./ReportsTab";

const report = (id: string, more: Partial<HostReport> = {}): HostReport => ({
    id,
    host_id: "h1",
    created_at_ms: Date.now() - 3 * 86_400_000,
    created_by: "u1",
    created_by_name: `author-${id}`,
    commands: false,
    values: false,
    sections: ["Alerts", "SSH"],
    size_bytes: 2048,
    can_delete: false,
    ...more,
});

function open(url = "/") {
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <MemoryRouter initialEntries={[url]}>
                <ReportsTab projectID="p1" hostID="h1" active />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listHostReports).mockResolvedValue({
        items: [report("r1", { commands: true, values: true, can_delete: true }), report("r2")],
        total: 2,
        retention_days: 30,
    });
    vi.mocked(getHostReportPage).mockResolvedValue("<p>the report</p>");
});

describe("ReportsTab", () => {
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
        expect(getHostReportPage).toHaveBeenCalledWith("p1", "h1", "r2");
        const blob = new Blob(["x"]);
        vi.mocked(downloadHostReport).mockResolvedValue({ blob, filename: "report-web.json" });
        fireEvent.click(screen.getByRole("button", { name: "Download JSON" }));
        await waitFor(() => expect(saveBlob).toHaveBeenCalledWith(blob, "report-web.json"));
        expect(downloadHostReport).toHaveBeenCalledWith("p1", "h1", "r2", "json");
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
