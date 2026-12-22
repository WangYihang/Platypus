import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

vi.mock("@/lib/api", async (importOriginal) => ({
    ...(await importOriginal<object>()),
    getHostReport: vi.fn(),
    getHostReportContents: vi.fn(),
    readHostLists: vi.fn(),
    refreshHostSSHAudit: vi.fn(),
}));
vi.mock("@/lib/saveBlob", () => ({ saveBlob: vi.fn() }));

import {
    type Host,
    type ReportSection,
    getHostReport,
    getHostReportContents,
    readHostLists,
    refreshHostSSHAudit,
} from "@/lib/api";
import { saveBlob } from "@/lib/saveBlob";
import ReportDialog from "./ReportDialog";

const host = { id: "h1", project_id: "p1", hostname: "web-1" } as Host;
const hoursAgo = (h: number) => Math.floor(Date.now() / 1000) - h * 3600;
const sections: ReportSection[] = [
    { section: "alerts", title: "Alerts", state: "included", collected_at_unix: hoursAgo(0) },
    { section: "ssh", title: "SSH", state: "included", collected_at_unix: hoursAgo(72), old: true, incomplete: true },
    { section: "logins", title: "Logins", state: "not_permitted", needs: "inventory:history" },
    { section: "packages", title: "Packages", state: "not_collected", notes: ["The list was never read from the host."] },
];

const onClose = vi.fn();
async function open(canRefresh = true) {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <QueryClientProvider client={client}>
            <ReportDialog host={host} canRefresh={canRefresh} onClose={onClose} />
        </QueryClientProvider>,
    );
    await screen.findByText("Alerts");
}
const row = (title: string) => within(screen.getByText(title).closest("li")!);
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getHostReportContents).mockResolvedValue(sections);
    vi.mocked(getHostReport).mockResolvedValue({ blob: new Blob(["x"]), filename: "report-web-1.html" });
});

describe("ReportDialog", () => {
    it("says what each section will have", async () => {
        await open();
        expect(row("SSH").getByText(/^3d .*ago$/)).toBeTruthy();
        expect(row("SSH").getByText(", old")).toBeTruthy();
        expect(row("Logins").getByText("You need the permission inventory:history.")).toBeTruthy();
        expect(row("Logins").getByRole("checkbox")).toHaveProperty("disabled", true);
        expect(row("Packages").getByText("No data. The list was never read from the host.")).toBeTruthy();
    });

    it("downloads everything but commands with one click", async () => {
        await open();
        click("Download HTML");
        await waitFor(() => expect(saveBlob).toHaveBeenCalledWith(expect.any(Blob), "report-web-1.html"));
        expect(getHostReport).toHaveBeenCalledWith("p1", "h1", { format: "html", sections: undefined, commands: false });
        expect(onClose).toHaveBeenCalled();
    });

    it("leaves sections out and includes commands when asked to", async () => {
        await open();
        fireEvent.click(row("SSH").getByRole("checkbox"));
        fireEvent.click(screen.getByLabelText("Include commands"));
        click("Download JSON");
        await waitFor(() =>
            expect(getHostReport).toHaveBeenCalledWith("p1", "h1", {
                format: "json",
                sections: ["alerts", "packages"],
                commands: true,
            }),
        );
    });

    it("makes no report without a section, and stays open when it fails", async () => {
        await open();
        vi.mocked(getHostReport).mockRejectedValue(new Error("503: busy"));
        click("Download HTML");
        await screen.findByText(/Server error \(503\)/);
        expect(onClose).not.toHaveBeenCalled();
        for (const title of ["Alerts", "SSH", "Packages"]) fireEvent.click(row(title).getByRole("checkbox"));
        expect(screen.getByRole("button", { name: "Download HTML" })).toHaveProperty("disabled", true);
    });

    it("refreshes a section from the host and reads its age again", async () => {
        await open();
        vi.mocked(readHostLists).mockResolvedValue({ hosts: [{ host_id: "h1" }] });
        click("Refresh Packages");
        await waitFor(() => expect(getHostReportContents).toHaveBeenCalledTimes(2));
        expect(readHostLists).toHaveBeenCalledWith("p1", "packages", ["h1"]);
        click("Refresh SSH");
        await waitFor(() => expect(refreshHostSSHAudit).toHaveBeenCalledWith("p1", "h1", "ssh"));
        expect(screen.queryByRole("button", { name: "Refresh Alerts" })).toBeNull();
        expect(screen.queryByRole("button", { name: "Refresh Logins" })).toBeNull();
    });

    it("offers no refresh for a host that cannot be asked", async () => {
        await open(false);
        expect(screen.queryByRole("button", { name: /^Refresh/ })).toBeNull();
    });
});
