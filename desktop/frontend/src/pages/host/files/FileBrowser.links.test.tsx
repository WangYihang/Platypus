import { fireEvent, render, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";

// Links and unknown permissions in the listing (#566).
const { PAGE, ListDirBrowse, StatFile } = vi.hoisted(() => {
    const f = (name: string, over = {}) => ({
        name, size: 1, mode: 0o644, modTimeUnix: 0, isDir: false, isSymlink: false, ...over,
    });
    const entries = [
        f("plain"),
        f("old", { mode: null }),
        f("closed", { mode: 0 }),
        f("to-dir", { mode: 0o777, isSymlink: true, symlinkTarget: "docs" }),
    ];
    const PAGE = {
        entries, nextCursor: "", complete: true, paged: true, browse: true, snapshot: "s1",
        total: entries.length, dirTotal: entries.length, offset: 0, hasMore: false, takenAt: 0, tooLarge: false,
    };
    return {
        PAGE,
        ListDirBrowse: vi.fn(async (..._args: unknown[]) => PAGE),
        StatFile: vi.fn(async () => ({ ...entries[0], isDir: true })),
    };
});

vi.mock("@/platform/App.web", () => ({
    ListDirBrowse,
    StatFile,
    ListDirPage: vi.fn(async () => PAGE),
    ReadFile: vi.fn(async () => new Uint8Array()),
}));

vi.mock("../../../components/TransfersDrawer", () => ({
    useTransfersDrawer: () => ({ setOpen: vi.fn() }),
}));

import FileBrowser from "./FileBrowser";

beforeEach(() => {
    window.localStorage.clear();
    window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify("list"));
});

function renderBrowser() {
    return render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <TooltipProvider>
                <FileBrowser active projectID="default" sessionHash="h1" host={null} canWrite canDelete />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

describe("FileBrowser modes and links", () => {
    it("shows real permissions, a dash for unknown ones, and links as links", async () => {
        const { findByText, container } = renderBrowser();
        await findByText("plain");
        const cell = (name: string) =>
            container.querySelector(`[data-entry-name="${name}"]`)!.querySelectorAll("td")[3];
        expect(cell("plain")).toHaveTextContent("-rw-r--r--");
        expect(cell("closed")).toHaveTextContent("----------");
        expect(cell("old")?.textContent).toBe("—");
        expect(cell("to-dir")).toHaveTextContent("lrwxrwxrwx");
        const row = container.querySelector<HTMLElement>('[data-entry-name="to-dir"]')!;
        expect(within(row).getByText("→ docs")).toBeInTheDocument();
    });

    it("opens a link to a directory as that directory", async () => {
        const { findByText } = renderBrowser();
        fireEvent.doubleClick(await findByText("to-dir"));
        await vi.waitFor(() =>
            expect(ListDirBrowse.mock.calls.some((c) => String(c[2]).endsWith("/to-dir"))).toBe(true));
    });
});
