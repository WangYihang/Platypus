import { fireEvent, render, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";

// Paged directory listings (#409): the browser loads the first page,
// "Load more" appends the next, and the listing says when it is
// incomplete.
const ListDirPage = vi.fn();

vi.mock("@wails/go/app/App", () => ({
    ListDirPage: (...args: unknown[]) => ListDirPage(...args),
    ReadFile: vi.fn(async () => new Uint8Array()),
    WriteFile: vi.fn(async () => undefined),
    DeleteFile: vi.fn(async () => undefined),
    RenameFile: vi.fn(async () => undefined),
    Mkdir: vi.fn(async () => undefined),
    Chmod: vi.fn(async () => undefined),
    DownloadFile: vi.fn(async () => undefined),
    DownloadArchive: vi.fn(async () => undefined),
    UploadFile: vi.fn(async () => undefined),
    PickFileToUpload: vi.fn(async () => ""),
    PickSaveLocation: vi.fn(async () => ""),
}));

vi.mock("../../../components/TransfersPill", () => ({
    useTransfersDrawer: () => ({ setOpen: vi.fn() }),
}));

import FileBrowser from "./FileBrowser";

function file(name: string) {
    return { name, size: 1, mode: 0o644, modTimeUnix: 0, isDir: false, isSymlink: false };
}

function renderBrowser() {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={qc}>
            <TooltipProvider>
                <FileBrowser projectID="default" sessionHash="h1" host={null} />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("grid"));
    ListDirPage.mockReset();
});

describe("FileBrowser paged listings", () => {
    it("loads the next page with Load more and drops the notice at the end", async () => {
        ListDirPage.mockImplementation(async (_p: string, _s: string, _path: string, cursor: string) =>
            cursor === ""
                ? { entries: [file("a.txt"), file("b.txt")], nextCursor: "c1", complete: false, paged: true }
                : { entries: [file("c.txt")], nextCursor: "", complete: true, paged: true },
        );
        const { findByTestId, findByText, queryByText, queryByTestId, getByTestId } = renderBrowser();

        const notice = await findByTestId("files-incomplete-notice");
        expect(notice).toHaveTextContent("Showing the first 2 entries; this directory has more.");
        expect(notice).toHaveTextContent("Search, sorting and selection cover only the loaded entries.");
        expect(queryByText("c.txt")).not.toBeInTheDocument();
        expect(ListDirPage).toHaveBeenCalledTimes(1);
        expect(ListDirPage.mock.calls[0][3]).toBe("");

        fireEvent.click(getByTestId("files-load-more"));

        expect(await findByText("c.txt")).toBeInTheDocument();
        expect(queryByText("a.txt")).toBeInTheDocument();
        expect(ListDirPage).toHaveBeenCalledTimes(2);
        expect(ListDirPage.mock.calls[1][3]).toBe("c1");
        await waitFor(() => expect(queryByTestId("files-incomplete-notice")).not.toBeInTheDocument());
    });

    it("says the listing may be incomplete when the agent cannot page", async () => {
        ListDirPage.mockResolvedValue({
            entries: [file("a.txt"), file("b.txt")],
            nextCursor: "",
            complete: false,
            paged: false,
        });
        const { findByTestId, queryByTestId, findByText } = renderBrowser();

        await findByText("a.txt");
        const notice = await findByTestId("files-incomplete-notice");
        expect(notice).toHaveTextContent("may have more, but this agent cannot list past them");
        expect(queryByTestId("files-load-more")).not.toBeInTheDocument();
    });

    it("shows no notice for a complete listing", async () => {
        ListDirPage.mockResolvedValue({ entries: [file("a.txt")], nextCursor: "", complete: true, paged: true });
        const { findByText, queryByTestId } = renderBrowser();
        await findByText("a.txt");
        expect(queryByTestId("files-incomplete-notice")).not.toBeInTheDocument();
    });

    it("keeps the loaded entries when loading more fails", async () => {
        ListDirPage.mockImplementation(async (_p: string, _s: string, _path: string, cursor: string) => {
            if (cursor) throw new Error("agent went away");
            return { entries: [file("a.txt")], nextCursor: "c1", complete: false, paged: true };
        });
        const { findByTestId, findByText, getByTestId, queryByText } = renderBrowser();

        await findByTestId("files-incomplete-notice");
        fireEvent.click(getByTestId("files-load-more"));
        expect(await findByText(/Could not load more: agent went away/)).toBeInTheDocument();
        expect(queryByText("a.txt")).toBeInTheDocument();
        expect(getByTestId("files-load-more")).toHaveTextContent("Retry");
    });
});
