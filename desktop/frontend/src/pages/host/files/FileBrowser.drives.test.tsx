import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";
import type { Host } from "@/lib/api";

const { ListDirBrowse } = vi.hoisted(() => ({
    ListDirBrowse: vi.fn(async (..._args: unknown[]) => ({
        entries: [{ name: "Users", size: 0, mode: 0o777, modTimeUnix: 0, isDir: true, isSymlink: false }],
        nextCursor: "", complete: true, paged: true, browse: true, snapshot: "s1",
        total: 1, dirTotal: 1, offset: 0, hasMore: false, takenAt: 0, tooLarge: false,
    })),
}));

vi.mock("@/platform/App.web", () => ({ ListDirBrowse }));
vi.mock("../../../components/TransfersDrawer", () => ({ useTransfersDrawer: () => ({ setOpen: vi.fn() }) }));

import { HostContextProvider, type HostContextValue } from "../HostContext";
import FileBrowser from "./FileBrowser";

const GB = 1024 ** 3;
const disks = [
    { mountpoint: "D:", fstype: "NTFS", total_bytes: 10 * GB, used_bytes: 9 * GB, label: "Data" },
    { mountpoint: "C:", fstype: "NTFS", total_bytes: 100 * GB, used_bytes: 25 * GB },
    { mountpoint: "C:\\mnt", fstype: "NTFS", total_bytes: GB, used_bytes: 0 },
];

function renderBrowser(over: Partial<HostContextValue> = {}, file?: string) {
    const host = { id: "h1", os: "windows" } as Host;
    return render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <TooltipProvider>
                <HostContextProvider value={{ host, sysInfo: { disks }, ...over } as HostContextValue}>
                    <FileBrowser active projectID="default" sessionHash="h1" host={host} canWrite canDelete file={file} />
                </HostContextProvider>
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

const asked = () => ListDirBrowse.mock.calls.map((c) => c[2]);

beforeEach(() => {
    localStorage.clear();
    sessionStorage.clear();
    localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("list"));
    ListDirBrowse.mockClear();
});

describe("files of a host with drives", () => {
    it("starts at the drives, also after a visit in another tab, and asks for no directory", () => {
        localStorage.setItem("platypus:lastDir:h1", "C:\\");
        renderBrowser();
        const drives = screen.getAllByRole("listitem");
        expect(drives).toHaveLength(2);
        expect(drives[0]).toHaveTextContent("C:");
        expect(drives[0]).toHaveTextContent("25.0 GB of 100 GB used");
        expect(drives[1]).toHaveTextContent("Data");
        expect(screen.getByRole("progressbar", { name: "Usage of D:" })).toHaveAttribute("aria-valuenow", "90");
        expect(asked()).toEqual([]);
        // Nothing to add, sort or search there.
        expect(screen.queryByTestId("files-filter")).toBeNull();
        expect(screen.queryByTestId("files-sort")).toBeNull();
    });

    it("opens a drive with a click and comes back with Up", async () => {
        renderBrowser();
        fireEvent.click(screen.getByRole("button", { name: /C:/ }));
        await screen.findByText("Users");
        expect(asked()).toEqual(["C:\\"]);
        expect(screen.queryByText("Mode")).toBeNull();
        fireEvent.click(screen.getByTitle("Up (Backspace)"));
        expect(screen.getAllByRole("listitem")).toHaveLength(2);
        expect(screen.queryByText("Users")).toBeNull();
    });

    it("stays in the folder when the page is built again, until one goes back to the drives", async () => {
        const first = renderBrowser();
        fireEvent.click(screen.getByRole("button", { name: /C:/ }));
        await screen.findByText("Users");
        first.unmount();
        const second = renderBrowser();
        await screen.findByText("Users");
        fireEvent.click(screen.getByTitle("Up (Backspace)"));
        second.unmount();
        renderBrowser();
        expect(screen.getAllByRole("listitem")).toHaveLength(2);
    });

    it("goes to a linked file at once", async () => {
        renderBrowser({}, "D:\\logs\\a.log");
        await vi.waitFor(() => expect(asked()).toEqual(["D:\\logs"]));
    });

    it("says so when no drives are known, and still takes a path", async () => {
        renderBrowser({ sysInfo: {} });
        expect(screen.getByText("No drives")).toBeInTheDocument();
        fireEvent.click(screen.getByTestId("files-edit-path"));
        const input = screen.getByTestId("files-path-input");
        fireEvent.change(input, { target: { value: "c:" } });
        fireEvent.submit(input);
        await screen.findByText("Users");
        expect(asked()).toEqual(["c:\\"]);
    });
});
