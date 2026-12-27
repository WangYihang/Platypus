import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, useLocation } from "react-router-dom";

vi.mock("@/lib/api", async (importOriginal) => ({
    ...(await importOriginal<object>()),
    createHostReport: vi.fn(),
    getHostReportContents: vi.fn(),
    readHostLists: vi.fn(),
    refreshHostSSHAudit: vi.fn(),
}));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod" }) }));

import {
    type Host,
    type BulkTask,
    type ReportSection,
    createHostReport,
    getHostReportContents,
    readHostLists,
    refreshHostSSHAudit,
} from "@/lib/api";
import { loadTexts, setLanguage } from "@/i18n";
import { ApiError } from "@/lib/apiError";
import ReportDialog from "./ReportDialog";

const host = { id: "h1", project_id: "p1", hostname: "web-1" } as Host;
const hoursAgo = (h: number) => Math.floor(Date.now() / 1000) - h * 3600;
const sections: ReportSection[] = [
    { section: "alerts", title: "Alerts", state: "included", collected_at_unix: hoursAgo(0) },
    { section: "ssh", title: "SSH", state: "included", collected_at_unix: hoursAgo(72), old: true, incomplete: true },
    { section: "logins", title: "Logins", state: "not_permitted", needs: "inventory:history" },
    { section: "packages", title: "Packages", state: "not_collected", notes: ["The list was never read from the host."], note_texts: [[{ code: "report_never_read" }]] },
];

const onClose = vi.fn();
function Where() {
    const { pathname, state } = useLocation();
    return <output>{`${pathname} ${JSON.stringify(state)}`}</output>;
}
async function open(canRefresh = true, firstSection = "Alerts") {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <ReportDialog host={host} canRefresh={canRefresh} onClose={onClose} />
                <Where />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    await screen.findByText(firstSection);
}
const row = (title: string) => within(screen.getByText(title).closest("li")!);
const sentID = (call: number) => vi.mocked(createHostReport).mock.calls[call]![2].id;
const click = (name: string) => fireEvent.click(screen.getByRole("button", { name }));

afterEach(() => setLanguage("en-US"));
beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getHostReportContents).mockResolvedValue({ sections, online: true, can_see_values: true });
    vi.mocked(createHostReport).mockResolvedValue({ id: "r1" } as BulkTask);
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

    it("says it in the user's language, what the server wrote too", async () => {
        await loadTexts("findings");
        await setLanguage("zh-CN");
        await open(true, "告警");
        expect(row("软件包").getByText(/^没有数据。[^A-Za-z ]+$/)).toBeTruthy();
    });

    it("asks for a report of everything but commands and values, and leads to it", async () => {
        await open();
        click("Create report");
        await waitFor(() => expect(onClose).toHaveBeenCalled());
        expect(createHostReport).toHaveBeenCalledWith("p1", "h1", { id: expect.stringMatching(/^[0-9a-f-]{36}$/), sections: undefined, commands: false, values: false });
        await waitFor(() =>
            expect(document.querySelector("output")!.textContent).toBe(`/projects/prod/hosts/h1/reports {"report":"${sentID(0)}"}`),
        );
    });

    it("says that no answer came, and asks for the same report again", async () => {
        await open();
        vi.mocked(createHostReport).mockRejectedValueOnce(new DOMException("signal timed out", "TimeoutError"));
        click("Create report");
        await screen.findByText("The server did not answer. Try again: this does not make a second report.");
        expect(onClose).not.toHaveBeenCalled();
        click("Create report");
        await waitFor(() => expect(onClose).toHaveBeenCalled());
        expect(sentID(1)).toBe(sentID(0));
    });

    it("asks for another report once the choice is another", async () => {
        await open();
        vi.mocked(createHostReport).mockRejectedValueOnce(new TypeError("Failed to fetch"));
        click("Create report");
        await screen.findByText(/^The server did not answer/);
        fireEvent.click(screen.getByLabelText("Include commands"));
        click("Create report");
        await waitFor(() => expect(onClose).toHaveBeenCalled());
        expect(sentID(1)).not.toBe(sentID(0));
    });

    it("leaves sections out and includes commands and values when asked to", async () => {
        await open();
        fireEvent.click(row("SSH").getByRole("checkbox"));
        fireEvent.click(screen.getByLabelText("Include commands"));
        fireEvent.click(screen.getByLabelText("Include environment values"));
        click("Create report");
        await waitFor(() =>
            expect(createHostReport).toHaveBeenCalledWith("p1", "h1", {
                id: sentID(0),
                sections: ["alerts", "packages"],
                commands: true,
                values: true,
            }),
        );
        expect(screen.getByText(/masked by pattern, which can miss one/)).toBeTruthy();
    });

    it("says why values cannot be included", async () => {
        vi.mocked(getHostReportContents).mockResolvedValue({ sections, online: true, can_see_values: false });
        await open();
        expect(screen.getByLabelText("Include environment values")).toHaveProperty("disabled", true);
        expect(screen.getByText("Environment values need the permission inventory:secrets.")).toBeTruthy();
    });

    it("makes no report without a section, and stays open when it fails", async () => {
        await open();
        vi.mocked(createHostReport).mockRejectedValue(new ApiError(429, '{"error":"rate limited"}'));
        click("Create report");
        await screen.findByText(/^Too many/);
        expect(onClose).not.toHaveBeenCalled();
        for (const title of ["Alerts", "SSH", "Packages"]) fireEvent.click(row(title).getByRole("checkbox"));
        expect(screen.getByRole("button", { name: "Create report" })).toHaveProperty("disabled", true);
    });

    it("refreshes a section from the host and reads its age again", async () => {
        await open();
        vi.mocked(readHostLists).mockResolvedValue({ hosts: [{ host_id: "h1" }] });
        click("Collect Packages now");
        await waitFor(() => expect(getHostReportContents).toHaveBeenCalledTimes(2));
        expect(readHostLists).toHaveBeenCalledWith("p1", "packages", ["h1"]);
        click("Collect SSH now");
        await waitFor(() => expect(refreshHostSSHAudit).toHaveBeenCalledWith("p1", "h1", "ssh"));
        expect(screen.queryByRole("button", { name: "Collect Alerts now" })).toBeNull();
        expect(screen.queryByRole("button", { name: "Collect Logins now" })).toBeNull();
    });

    it("offers no refresh for a host that cannot be asked", async () => {
        await open(false);
        expect(screen.queryByRole("button", { name: /^Collect/ })).toBeNull();
    });
});
