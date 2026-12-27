import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { toast } from "sonner";
import { beforeEach, expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";

const { api, file } = vi.hoisted(() => {
    const entry = (name: string, isDir = false) => ({ name, size: 1, mode: 0o644, modTimeUnix: 0, isDir, isSymlink: false });
    const entries = [entry("logs", true), entry("a.txt"), entry("b.txt")];
    const page = { entries, nextCursor: "", complete: true, paged: true, browse: true, snapshot: "s1", total: 3, dirTotal: 3, offset: 0, hasMore: false, takenAt: 0, tooLarge: false };
    return {
        api: { post: vi.fn(), ended: vi.fn() },
        file: { ListDirBrowse: vi.fn(async () => page), DeleteFile: vi.fn(async () => undefined), RenameFile: vi.fn(async () => undefined), Mkdir: vi.fn(async () => undefined) },
    };
});
vi.mock("@/lib/api/bulk", () => ({ postJSON: api.post, taskOfOneEnded: api.ended }));
vi.mock("@/platform/App.web", () => ({ ...file, ReadFile: vi.fn(async () => new Uint8Array()) }));
vi.mock("../../../components/TransfersDrawer", () => ({ useTransfersDrawer: () => ({ setOpen: vi.fn() }) }));

import FileBrowser from "./FileBrowser";

const browser = () =>
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <TooltipProvider>
                <FileBrowser active projectID="p" sessionHash="agent-1" host={null} canWrite canDelete />
            </TooltipProvider>
        </QueryClientProvider>,
    );

async function remove(names: string[]) {
    for (const [i, name] of names.entries()) fireEvent.click(await screen.findByText(name), { ctrlKey: i > 0 });
    fireEvent.keyDown(document.body, { key: "Delete" });
    fireEvent.click(await screen.findByRole("button", { name: "Delete" }));
}

beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    localStorage.setItem("platypus.pref.ui.files.useTrash", "false");
    localStorage.setItem("platypus.pref.ui.files.viewMode", '"list"');
    api.post.mockResolvedValue({ id: "t1" });
});

it("asks once for many, closes at once, and says the end also when the page was left", async () => {
    const [info, error] = [vi.spyOn(toast, "info"), vi.spyOn(toast, "error")];
    let end: (h: object) => void = () => {};
    api.ended.mockReturnValue(new Promise((resolve) => (end = resolve)));
    const page = browser();
    await remove(["a.txt", "b.txt"]);
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    expect(api.post.mock.calls).toEqual([["/api/v1/projects/p/agents/agent-1/fs/delete", { paths: ["/a.txt", "/b.txt"], recursive: true }]]);
    expect(info).toHaveBeenCalledWith("Deleting 2 items. You can leave this page.", { id: "t1" });
    page.unmount();
    await act(async () => end({ state: "failed", removed: { total: 2, done: 1, left: 1 } }));
    expect(error).toHaveBeenCalledWith("1 of 2 items were deleted. Activity → Tasks shows the others and why.", { id: "t1" });
    expect(file.DeleteFile).not.toHaveBeenCalled();
});

it("selects a range, and all", async () => {
    browser();
    const row = async (name: string) => (await screen.findByText(name)).closest("tr")!;
    const selected = () => [...document.querySelectorAll("tr[data-selected]")].map((r) => r.getAttribute("data-row"));
    fireEvent.click(await row("b.txt"));
    fireEvent.click(await row("logs"), { shiftKey: true });
    expect(selected()).toEqual(["logs", "a.txt", "b.txt"]);
    fireEvent.click(await row("a.txt"), { shiftKey: true });
    expect(selected()).toEqual(["a.txt", "b.txt"]);
    const all = screen.getByRole("checkbox", { name: "Select all on this page" });
    fireEvent.click(all);
    expect(selected()).toHaveLength(3);
    fireEvent.click(all);
    expect(selected()).toEqual([]);
    expect(fireEvent.keyDown(document.body, { key: "a", ctrlKey: true })).toBe(true);
    fireEvent.keyDown(await row("a.txt"), { key: "a", ctrlKey: true });
    expect(selected()).toHaveLength(3);
});

it("leaves a folder to a task too, and deletes one file by itself", async () => {
    const success = vi.spyOn(toast, "success");
    api.ended.mockResolvedValue({ state: "succeeded", removed: { total: 1, done: 1, left: 0 } });
    browser();
    await remove(["logs"]);
    await waitFor(() => expect(success).toHaveBeenCalledWith("Deleted 1 item", { id: "t1" }));
    await remove(["a.txt"]);
    await waitFor(() => expect(file.DeleteFile).toHaveBeenCalledWith("p", "agent-1", "/a.txt", false));
    expect(api.post).toHaveBeenCalledTimes(1);
});

it("moves many to the trash with one call", async () => {
    localStorage.setItem("platypus.pref.ui.files.useTrash", "true");
    api.ended.mockResolvedValue({ state: "succeeded" });
    browser();
    await remove(["a.txt", "b.txt"]);
    await waitFor(() => expect(api.post).toHaveBeenCalledWith("/api/v1/projects/p/agents/agent-1/fs/trash", { paths: ["/a.txt", "/b.txt"] }));
    expect(file.RenameFile).not.toHaveBeenCalled();
});
