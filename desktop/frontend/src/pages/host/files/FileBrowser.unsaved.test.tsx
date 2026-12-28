import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { RouterProvider, createMemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";
import LeaveGuard from "@/layout/LeaveGuard";

const f = (name: string, isDir = false) => ({ name, size: 1, mode: 0o644, modTimeUnix: 0, isDir, isSymlink: false, mime: isDir ? "" : "text/plain" });
const listing = (...entries: ReturnType<typeof f>[]) => ({
    entries, nextCursor: "", complete: true, paged: true, browse: true, snapshot: "s", total: entries.length, dirTotal: entries.length, offset: 0, hasMore: false, takenAt: 0, tooLarge: false,
});
const WriteFile = vi.hoisted(() => vi.fn());
vi.mock("@/platform/App.web", () => ({
    ListDirBrowse: vi.fn(async (_p: string, _a: string, path: string) => (path === "/" ? listing(f("docs", true), f("a.txt"), f("b.txt")) : listing(f("c.txt")))),
    WriteFile,
}));
vi.mock("./remoteFile", async (original) => ({ ...(await original<object>()), useRemoteFileText: ({ path }: { path: string }) => ({ text: `text of ${path}`, isFetching: false, error: null, refetch: vi.fn() }) }));
vi.mock("@uiw/react-codemirror", () => ({
    default: ({ value, onChange }: { value: string; onChange: (v: string) => void }) => <textarea aria-label="text" value={value} onChange={(e) => onChange(e.target.value)} />,
}));
vi.mock("../../../components/TransfersDrawer", () => ({ useTransfersDrawer: () => ({ setOpen: vi.fn() }) }));

import FileBrowser from "./FileBrowser";

const TITLE = "Discard unsaved text?";
const row = (name: string) => document.querySelector<HTMLElement>(`[data-entry-name="${name}"]`)!;
const text = () => screen.getByLabelText<HTMLTextAreaElement>("text").value;
const press = (name: string) => act(async () => fireEvent.click(screen.getByRole("button", { name })));

async function browse() {
    const router = createMemoryRouter([{ path: "/", element: <><FileBrowser active projectID="p" sessionHash="h" host={null} canWrite canDelete /><LeaveGuard /></> }]);
    render(<QueryClientProvider client={new QueryClient()}><TooltipProvider><RouterProvider router={router} /></TooltipProvider></QueryClientProvider>);
    await screen.findByText("a.txt");
}

async function edit() {
    await browse();
    fireEvent.click(row("a.txt"));
    fireEvent.change(await screen.findByLabelText("text"), { target: { value: "changed" } });
}

beforeEach(() => {
    window.localStorage.clear();
    window.sessionStorage.clear();
    window.localStorage.setItem("platypus.pref.ui.files.viewMode", '"list"');
    WriteFile.mockReset();
});

it("asks before another file, another folder and the x, and keeps the text", async () => {
    await edit();
    for (const leave of [
        () => fireEvent.click(row("b.txt")),
        () => fireEvent.doubleClick(row("docs")),
        () => fireEvent.click(screen.getByRole("button", { name: "Close preview" })),
    ]) {
        leave();
        expect(await screen.findAllByText(TITLE)).toHaveLength(1);
        await press("Keep editing");
        expect(text()).toBe("changed");
    }
    fireEvent.click(row("b.txt"));
    await press("Discard");
    expect(text()).toBe("text of /b.txt");
    fireEvent.click(row("a.txt"));
    expect(screen.queryByText(TITLE)).toBeNull();
    expect(text()).toBe("text of /a.txt");
});

it("stays on the file while others are ticked or have their menu open", async () => {
    await edit();
    fireEvent.click(screen.getByRole("checkbox", { name: /b\.txt/ }));
    expect(text()).toBe("changed");
    fireEvent.contextMenu(row("docs"));
    await screen.findByRole("menuitem", { name: /^Rename/ });
    expect(text()).toBe("changed");
    expect(screen.queryByText(TITLE)).toBeNull();
});

it("keeps the text when saving fails, and does not ask after it is saved", async () => {
    WriteFile.mockRejectedValueOnce(new Error("disk full")).mockResolvedValue(undefined);
    await edit();
    await press("Save");
    expect(screen.getByRole("alert")).toHaveTextContent("Disk full");
    expect(text()).toBe("changed");
    await press("Retry");
    expect(WriteFile).toHaveBeenCalledTimes(2);
    fireEvent.click(row("b.txt"));
    expect(screen.queryByText(TITLE)).toBeNull();
    expect(text()).toBe("text of /b.txt");
});

it("opens a file on a phone only when it is asked for, and leads back", async () => {
    const media = vi.spyOn(window, "matchMedia").mockImplementation((query) => Object.assign(new EventTarget(), { matches: query.includes("max-width"), media: query }) as MediaQueryList);
    await browse();
    fireEvent.click(screen.getByRole("checkbox", { name: /a\.txt/ }));
    expect(screen.queryByTestId("preview-pane")).toBeNull();
    fireEvent.doubleClick(row("a.txt"));
    fireEvent.change(await screen.findByLabelText("text"), { target: { value: "changed" } });
    await press("Files");
    await press("Discard");
    expect(screen.queryByTestId("preview-pane")).toBeNull();
    expect(row("a.txt")).toHaveAttribute("data-selected", "true");
    media.mockRestore();
});
