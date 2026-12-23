import { fireEvent, render, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import RefreshButton from "@/components/RefreshButton";
import { TooltipProvider } from "@/components/ui/tooltip";

// Paged directory listings. With browse snapshots (#414) the browser
// shows one page at a time with first / previous / next / last, page
// jumps, a total and "as of", and sends sort and search to the agent.
// A directory too large to snapshot pages in filesystem order, and an
// agent without snapshots falls back to #409 cursor paging: previous /
// next only, no total, with a notice saying so.
const ListDirBrowse = vi.fn();
const ListDirPage = vi.fn();

vi.mock("@/platform/App.web", () => ({
    ListDirBrowse: (...args: unknown[]) => ListDirBrowse(...args),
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

vi.mock("../../../components/TransfersDrawer", () => ({
    useTransfersDrawer: () => ({ setOpen: vi.fn() }),
}));

import FileBrowser from "./FileBrowser";

interface Opts {
    snapshot?: string;
    offset?: number;
    limit?: number;
    sort?: string;
    desc?: boolean;
    q?: string;
    fsOrder?: boolean;
}

function file(name: string) {
    return { name, size: 1, mode: 0o644, modTimeUnix: 0, isDir: false, isSymlink: false };
}

const names = (from: number, n: number) => Array.from({ length: n }, (_, i) => file(`f${String(from + i).padStart(4, "0")}`));

// snapshotDir answers browse requests for a directory of `total`
// entries from snapshot "s1".
function snapshotDir(total: number, takenAt = Date.UTC(2026, 0, 2, 3, 4, 5)) {
    return async (_p: string, _s: string, _path: string, o: Opts) => {
        const offset = o.offset ?? 0;
        const limit = o.limit ?? 200;
        const n = Math.max(0, Math.min(limit, total - offset));
        return {
            entries: names(offset, n),
            nextCursor: "",
            complete: offset + n >= total,
            paged: true,
            browse: true,
            snapshot: "s1",
            total,
            dirTotal: total,
            offset,
            hasMore: offset + n < total,
            takenAt,
            tooLarge: false,
        };
    };
}

function legacyPage(entries: ReturnType<typeof file>[], nextCursor: string, complete: boolean, paged = true) {
    return {
        entries,
        nextCursor,
        complete,
        paged,
        browse: false,
        snapshot: "",
        total: null,
        dirTotal: null,
        offset: 0,
        hasMore: false,
        takenAt: null,
        tooLarge: false,
    };
}

function renderBrowser(file?: string) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={qc}>
            <TooltipProvider>
                <RefreshButton />
                <FileBrowser active projectID="default" sessionHash="h1" host={null} canWrite canDelete file={file} />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

const lastOpts = (): Opts => ListDirBrowse.mock.calls[ListDirBrowse.mock.calls.length - 1][3] as Opts;

beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("grid"));
    ListDirBrowse.mockReset();
    ListDirPage.mockReset();
});

describe("FileBrowser with browse snapshots", () => {
    it("shows one page with a total and moves between pages", async () => {
        ListDirBrowse.mockImplementation(snapshotDir(450));
        const { findByText, getByTestId, queryByText, queryByTestId } = renderBrowser();

        await findByText("f0000");
        expect(queryByText("f0200")).not.toBeInTheDocument();
        expect(getByTestId("files-page-summary")).toHaveTextContent("Page 1 of 3 (450 items)");
        expect(getByTestId("files-taken-at")).toHaveTextContent(/^as of \d\d:\d\d:\d\d$/);
        expect(queryByTestId("files-incomplete-notice")).not.toBeInTheDocument();
        expect(lastOpts()).toMatchObject({ snapshot: "", offset: 0, limit: 200, sort: "name", q: "" });

        fireEvent.click(getByTestId("files-page-next"));
        await findByText("f0200");
        expect(queryByText("f0000")).not.toBeInTheDocument();
        expect(lastOpts()).toMatchObject({ snapshot: "s1", offset: 200 });

        const jump = getByTestId("files-page-input");
        fireEvent.change(jump, { target: { value: "3" } });
        fireEvent.keyDown(jump, { key: "Enter" });
        await findByText("f0449");
        expect(lastOpts()).toMatchObject({ snapshot: "s1", offset: 400 });
        expect(getByTestId("files-page-next")).toBeDisabled();
        expect(getByTestId("files-page-last")).toBeDisabled();

        fireEvent.click(getByTestId("files-page-first"));
        await findByText("f0000");
        expect(getByTestId("files-page-prev")).toBeDisabled();

        fireEvent.click(getByTestId("files-page-last"));
        await findByText("f0400");
    });

    it("changes the page size and starts again from the first page", async () => {
        ListDirBrowse.mockImplementation(snapshotDir(450));
        const { findByText, getByTestId } = renderBrowser();
        await findByText("f0000");
        fireEvent.click(getByTestId("files-page-next"));
        await findByText("f0200");

        fireEvent.change(getByTestId("files-page-size"), { target: { value: "500" } });
        await findByText("f0449");
        expect(lastOpts()).toMatchObject({ offset: 0, limit: 500 });
        expect(getByTestId("files-page-summary")).toHaveTextContent("Page 1 of 1 (450 items)");
    });

    it("sends the search to the agent once typing stops", async () => {
        ListDirBrowse.mockImplementation(snapshotDir(450));
        const { findByText, getByTestId } = renderBrowser();
        await findByText("f0000");
        fireEvent.click(getByTestId("files-page-next"));
        await findByText("f0200");

        const box = getByTestId("files-filter");
        fireEvent.change(box, { target: { value: "f" } });
        fireEvent.change(box, { target: { value: "f0" } });
        fireEvent.change(box, { target: { value: "f04" } });
        await waitFor(() => expect(lastOpts().q).toBe("f04"));
        // One request for the settled text, from the first page.
        const qs = ListDirBrowse.mock.calls.map((c) => (c[3] as Opts).q);
        expect(qs).not.toContain("f");
        expect(qs).not.toContain("f0");
        expect(lastOpts()).toMatchObject({ offset: 0, snapshot: "s1" });
    });

    it("starts at a file asked for, a hidden one too", async () => {
        window.localStorage.setItem("platypus:lastDir:h1", "/var/log");
        ListDirBrowse.mockImplementation(async (...args: Parameters<ReturnType<typeof snapshotDir>>) => ({
            ...(await snapshotDir(1)(...args)),
            entries: [file(".bashrc")],
        }));
        const { findAllByText, getByTestId } = renderBrowser("/home/ada/.bashrc");
        // Selected, so its preview names it too.
        expect((await findAllByText(".bashrc")).length).toBeGreaterThan(1);
        expect(getByTestId("files-filter")).toHaveValue(".bashrc");
        expect(ListDirBrowse.mock.calls.every((c) => c[2] === "/home/ada")).toBe(true);
        expect(lastOpts()).toMatchObject({ q: ".bashrc", hideHidden: false });
    });

    it("sends a column sort to the agent", async () => {
        window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("list"));
        ListDirBrowse.mockImplementation(snapshotDir(3));
        const { findByText, getByText } = renderBrowser();
        await findByText("f0000");

        fireEvent.click(getByText("Size"));
        await waitFor(() => expect(lastOpts().sort).toBe("size"));
    });

    it("drops the snapshot on Refresh so the agent reads the directory again", async () => {
        ListDirBrowse.mockImplementation(snapshotDir(3));
        const { findByText, getByRole } = renderBrowser();
        await findByText("f0000");
        const calls = ListDirBrowse.mock.calls.length;

        fireEvent.click(getByRole("button", { name: "Refresh" }));
        await waitFor(() => expect(ListDirBrowse.mock.calls.length).toBeGreaterThan(calls));
        expect(lastOpts().snapshot).toBe("");
        expect(ListDirBrowse.mock.calls.length).toBe(calls + 1);
    });

    it("pages a directory too large to snapshot in filesystem order, and says so", async () => {
        ListDirBrowse.mockImplementation(async (_p: string, _s: string, _path: string, o: Opts) => ({
            ...legacyPage([file(o.offset ? "second" : "first")], "", !o.offset),
            browse: true,
            offset: o.offset ?? 0,
            hasMore: !o.offset,
            tooLarge: true,
        }));
        const { findByText, getByTestId, queryByTestId } = renderBrowser();

        await findByText("first");
        expect(getByTestId("files-too-large")).toHaveTextContent("too large to sort, search or count");
        expect(queryByTestId("files-page-summary")).not.toBeInTheDocument();
        expect(queryByTestId("files-taken-at")).not.toBeInTheDocument();
        expect(getByTestId("files-page-label")).toHaveTextContent("Page 1");

        fireEvent.click(getByTestId("files-page-next"));
        await findByText("second");
        expect(lastOpts()).toMatchObject({ fsOrder: true, offset: 200 });
    });
});

describe("FileBrowser on agents without browse snapshots", () => {
    it("pages by cursor, previous / next only, with a notice", async () => {
        ListDirBrowse.mockResolvedValue(legacyPage([file("b.txt"), file("a.txt")], "c1", false));
        ListDirPage.mockResolvedValue({ entries: [file("c.txt")], nextCursor: "", complete: true, paged: true });
        const { findByText, findByTestId, getByTestId, queryByTestId, queryByText, container } = renderBrowser();

        await findByText("a.txt");
        const notice = await findByTestId("files-incomplete-notice");
        expect(notice).toHaveTextContent("forward and back only");
        expect(notice).toHaveTextContent("cover only this page");
        expect(queryByTestId("files-page-summary")).not.toBeInTheDocument();
        expect(queryByTestId("files-page-last")).not.toBeInTheDocument();
        // Sorted here, over the page.
        const tiles = within(container).getAllByRole("button", { name: /\.txt$/ });
        expect(tiles.map((b) => b.getAttribute("aria-label"))).toEqual(["a.txt", "b.txt"]);

        fireEvent.click(getByTestId("files-page-next"));
        await findByText("c.txt");
        expect(ListDirPage).toHaveBeenCalledWith("default", "h1", "/", "c1", 200);
        expect(queryByText("a.txt")).not.toBeInTheDocument();
        expect(getByTestId("files-page-label")).toHaveTextContent("Page 2");

        fireEvent.click(getByTestId("files-page-prev"));
        await findByText("a.txt");
    });

    it("filters the page locally, without asking the agent", async () => {
        ListDirBrowse.mockResolvedValue(legacyPage([file("a.txt"), file("b.txt")], "c1", false));
        const { findByText, getByTestId, queryByText } = renderBrowser();
        await findByText("a.txt");
        const calls = ListDirBrowse.mock.calls.length;

        fireEvent.change(getByTestId("files-filter"), { target: { value: "b" } });
        await waitFor(() => expect(queryByText("a.txt")).not.toBeInTheDocument());
        expect(queryByText("b.txt")).toBeInTheDocument();
        await new Promise((r) => setTimeout(r, 400));
        expect(ListDirBrowse.mock.calls.length).toBe(calls);
    });

    it("says the listing may be cut when the agent cannot page", async () => {
        ListDirBrowse.mockResolvedValue(legacyPage([file("a.txt"), file("b.txt")], "", false, false));
        const { findByTestId, findByText, getByTestId } = renderBrowser();

        await findByText("a.txt");
        const notice = await findByTestId("files-incomplete-notice");
        expect(notice).toHaveTextContent("may have more, but this agent cannot list past them");
        expect(getByTestId("files-page-next")).toBeDisabled();
    });

    it("shows no notice for a complete listing", async () => {
        ListDirBrowse.mockResolvedValue(legacyPage([file("a.txt")], "", true));
        const { findByText, queryByTestId } = renderBrowser();
        await findByText("a.txt");
        expect(queryByTestId("files-incomplete-notice")).not.toBeInTheDocument();
    });
});
