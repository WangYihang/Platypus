import { fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, expect, it, vi } from "vitest";

import { Toaster } from "@/components/ui/sonner";
import { TooltipProvider } from "@/components/ui/tooltip";
import type { TransferItem } from "@/lib/transfers";

// What the page says after a folder was downloaded (#581).
const { PAGE, setOpen } = vi.hoisted(() => {
    const entries = [{ name: "docs", size: 0, mode: 0o755, modTimeUnix: 0, isDir: true, isSymlink: false }];
    return {
        setOpen: vi.fn(),
        PAGE: {
            entries, nextCursor: "", complete: true, paged: true, browse: true, snapshot: "s1",
            total: 1, dirTotal: 1, offset: 0, hasMore: false, takenAt: 0, tooLarge: false,
        },
    };
});

vi.mock("@/platform/App.web", async (orig) => ({
    ...(await orig<typeof import("@/platform/App.web")>()),
    ListDirBrowse: vi.fn(async () => PAGE),
    ListDirPage: vi.fn(async () => PAGE),
}));
vi.mock("@/lib/archive-download", () => ({ downloadArchive: vi.fn(async () => ({ transferId: "t1", bytesWritten: 1 })) }));
vi.mock("@/lib/transfers", async (orig) => ({ ...(await orig<typeof import("@/lib/transfers")>()), listTransfers: vi.fn() }));
vi.mock("../../../components/TransfersDrawer", () => ({ useTransfersDrawer: () => ({ setOpen }) }));

import { listTransfers } from "@/lib/transfers";
import FileBrowser from "./FileBrowser";

const MISSING = "incomplete: /docs/key: permission denied, and 1 more";

beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("list"));
    setOpen.mockClear();
});

async function download(answer: () => Promise<{ items: Partial<TransferItem>[] }>) {
    vi.mocked(listTransfers).mockImplementation(answer as typeof listTransfers);
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <TooltipProvider>
                <FileBrowser active projectID="default" sessionHash="h1" host={null} canWrite canDelete />
                <Toaster />
            </TooltipProvider>
        </QueryClientProvider>,
    );
    fireEvent.contextMenu(await screen.findByText("docs"));
    fireEvent.click(await screen.findByRole("menuitem", { name: /^Download/ }));
    fireEvent.click(await screen.findByRole("button", { name: "Download" }));
}

it("says that a download is incomplete until it is closed, and leads to what is missing", async () => {
    await download(() => Promise.resolve({ items: [{ id: "t0" }, { id: "t1", error_message: MISSING }] }));
    expect(await screen.findByText(/^The download docs.* is incomplete$/)).toBeInTheDocument();
    expect(screen.getByText(/permission denied, and 1 more\. The file PLATYPUS-INCOMPLETE\.txt in it lists all/)).toBeInTheDocument();
    expect(screen.queryByText(/^Downloaded/)).not.toBeInTheDocument();
    // Longer than a message that goes by itself.
    await new Promise((r) => setTimeout(r, 4500));
    expect(screen.getByRole("button", { name: /close toast/i })).toBeInTheDocument();
    setOpen.mockClear();
    fireEvent.click(screen.getByRole("button", { name: "Show transfer" }));
    expect(setOpen).toHaveBeenCalledWith(true);
}, 15_000);

it("says that a complete one is downloaded", async () => {
    await download(() => Promise.resolve({ items: [{ id: "t1" }] }));
    expect(await screen.findByText(/^Downloaded 1 item/)).toBeInTheDocument();
});

it("does not call it complete when the server cannot be asked", async () => {
    await download(() => Promise.reject(new Error("offline")));
    expect(await screen.findByText(/did not say whether it is complete/)).toBeInTheDocument();
});
