import { act, fireEvent, render } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";
import { copyText } from "@/lib/clipboard";

// The file listing has one context menu (#414), not one per row: a
// right-click is resolved to the row or tile under the pointer through
// its data-entry-name attribute, and anywhere else in the listing
// opens the empty-area menu. The preview pane is open (its default),
// so selecting a file on right-click also shows the preview; the menu
// must survive that.
const { PAGE } = vi.hoisted(() => {
    const f = (name: string, isDir = false) => ({
        name,
        size: 1,
        mode: 0o644,
        modTimeUnix: 0,
        isDir,
        isSymlink: false,
    });
    const entries = [f("docs", true), f("a.txt"), f("b.txt"), f("c\x15id")];
    return {
        PAGE: {
            entries,
            nextCursor: "",
            complete: true,
            paged: true,
            browse: true,
            snapshot: "s1",
            total: entries.length,
            dirTotal: entries.length,
            offset: 0,
            hasMore: false,
            takenAt: 0,
            tooLarge: false,
        },
    };
});

vi.mock("@/platform/App.web", () => ({
    ListDirBrowse: vi.fn(async () => PAGE),
    ListDirPage: vi.fn(async () => PAGE),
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

vi.mock("@/lib/clipboard", () => ({ copyText: vi.fn() }));

vi.mock("../../../components/TransfersDrawer", () => ({
    useTransfersDrawer: () => ({ setOpen: vi.fn() }),
}));

import FileBrowser from "./FileBrowser";

function renderBrowser(may = { canWrite: true, canDelete: true }) {
    const qc = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={qc}>
            <TooltipProvider>
                <FileBrowser active projectID="default" sessionHash="h1" host={null} {...may} />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

beforeEach(() => {
    window.localStorage.clear();
});

describe.each(["grid", "list"])("FileBrowser context menu (%s view)", (viewMode) => {
    beforeEach(() => {
        window.localStorage.setItem("platypus.pref.ui.files.viewMode", JSON.stringify(viewMode));
    });

    it("opens the row menu over an entry and selects it", async () => {
        const { findByText, findByRole, container } = renderBrowser();
        const name = await findByText("a.txt");
        fireEvent.contextMenu(name);

        expect(await findByRole("menuitem", { name: /^Rename/ })).toBeInTheDocument();
        const row = container.querySelector('[data-entry-name="a.txt"]');
        expect(row).toHaveAttribute("data-selected", "true");
    });

    it("copies a name, but none with control characters", async () => {
        const warning = vi.spyOn(toast, "warning");
        const { findByText, findByRole, container } = renderBrowser();
        await findByText("a.txt");
        for (const name of ["a.txt", "c\x15id"]) {
            const entry = [...container.querySelectorAll("[data-entry-name]")].find((e) => e.getAttribute("data-entry-name") === name)!;
            for (const item of ["Copy path", "Copy name"]) {
                fireEvent.contextMenu(entry);
                fireEvent.click(await findByRole("menuitem", { name: item }));
            }
        }
        expect(vi.mocked(copyText).mock.calls).toEqual([["/a.txt", "Copied path"], ["a.txt", "Copied name"]]);
        vi.mocked(copyText).mockClear();
        expect(warning).toHaveBeenCalledTimes(2);
        warning.mockRestore();
    });

    it("offers no change the caller may not make", async () => {
        const { findByText, findByRole, queryByRole } = renderBrowser({ canWrite: false, canDelete: false });
        const name = await findByText("a.txt");
        fireEvent.contextMenu(name);
        expect(await findByRole("menuitem", { name: "Download" })).toBeInTheDocument();
        for (const item of [/^Delete/, /^Rename/, /^Chmod/, /^Edit/]) {
            expect(queryByRole("menuitem", { name: item })).toBeNull();
        }
        fireEvent.keyDown(document.body, { key: "Escape" });
        fireEvent.keyDown(document.body, { key: "Delete" });
        expect(queryByRole("alertdialog")).toBeNull();
        expect(queryByRole("dialog")).toBeNull();
    });

    it("opens the empty-area menu off the entries", async () => {
        const { findByText, findByRole, queryByRole, container } = renderBrowser();
        await findByText("a.txt");
        const listing = container.querySelector('[data-entry-name="a.txt"]')!.closest(".overflow-auto")!;
        fireEvent.contextMenu(listing);

        expect(await findByRole("menuitem", { name: /^New file/ })).toBeInTheDocument();
        expect(queryByRole("menuitem", { name: /^Rename/ })).not.toBeInTheDocument();
    });

    it("acts on the entry of a long press without a contextmenu event", async () => {
        const { findByText, findByRole } = renderBrowser();
        fireEvent.click(await findByText("a.txt"));
        const b = await findByText("b.txt");
        vi.useFakeTimers();
        try {
            // jsdom has no pointerType of its own.
            fireEvent(b, Object.assign(new MouseEvent("pointerdown", { bubbles: true }), { pointerType: "touch" }));
            act(() => void vi.runOnlyPendingTimers());
        } finally {
            vi.useRealTimers();
        }
        fireEvent.click(await findByRole("menuitem", { name: /^Delete/ }));
        const asks = await findByRole("alertdialog");
        expect(asks).toHaveTextContent("b.txt");
        expect(asks).not.toHaveTextContent("a.txt");
    });

    it("keeps a multi-selection when right-clicking inside it", async () => {
        const { findByText, findByRole, container } = renderBrowser();
        fireEvent.click(await findByText("a.txt"));
        fireEvent.click(await findByText("b.txt"), { ctrlKey: true });
        fireEvent.contextMenu(await findByText("b.txt"));

        await findByRole("menuitem", { name: /^Download/ });
        // Rename is single-entry only, so it is absent for two targets.
        expect(container.querySelectorAll("[data-selected]")).toHaveLength(2);
    });
});
