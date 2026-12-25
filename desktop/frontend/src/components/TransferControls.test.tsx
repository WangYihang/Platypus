import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { asSender, endDownload, senderOf, startDownload } from "@/lib/upload-senders";
import type { TransferItem, TransferUpload } from "@/lib/transfers";

const m = vi.hoisted(() => ({
    pickFile: vi.fn(), continueUpload: vi.fn(), uploadFile: vi.fn(), cancelTransfer: vi.fn(), success: vi.fn(), error: vi.fn(),
}));
vi.mock("@/lib/pickFile", () => ({ pickFile: m.pickFile }));
vi.mock("@/lib/upload-parts", () => ({ continueUpload: m.continueUpload }));
vi.mock("@/lib/file-upload", () => ({ uploadFile: m.uploadFile }));
vi.mock("@/lib/api/hosts", () => ({ getHost: async () => ({ agent_id: "agent" }) }));
vi.mock("@/lib/servers", async (orig) => ({ ...(await orig<object>()), getActiveServerId: () => "s1" }));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<object>()), getSession: () => ({ user: { id: "me" } }) }));
vi.mock("@/lib/transfers", async (orig) => ({ ...(await orig<object>()), cancelTransfer: m.cancelTransfer }));
vi.mock("sonner", () => ({ toast: { success: m.success, error: m.error } }));

import { TransferActions, TransferBadge, TransferNow } from "./TransferControls";
import { useKnownHere, useMoving } from "@/lib/useMoving";

const row = (over: Partial<TransferItem> = {}, upload: Partial<TransferUpload> = {}) =>
    ({
        id: "t", project_id: "p", host_id: "h", user_id: "me", direction: "upload", status: "running", paths: ["/d/f.bin"],
        total_bytes: 100, bytes_transferred: 50, started_at: "2026-01-01T00:00:00Z",
        upload: {
            file_name: "local.bin", state: "open", received: 50, last_active_at: "2026-01-01T00:00:00Z", expires_at: "2026-12-29T12:00:00Z", ...upload,
        },
        ...over,
    }) as TransferItem;

function Row({ it }: { it: TransferItem }) {
    return (
        <>
            <TransferBadge it={it} />
            <TransferNow it={it} />
            <TransferActions it={it} />
            <i>{useMoving([it]).length} moving</i>
        </>
    );
}
const buttons = () => screen.queryAllByRole("button").map((b) => b.textContent);
const file = new File(["x"], "local.bin");

beforeEach(() => {
    vi.clearAllMocks();
    sessionStorage.clear();
});

it("pauses and continues what this page sends", async () => {
    let end = () => {};
    const done = asSender("t", () => new Promise<void>((r) => (end = r)));
    render(<Row it={row()} />);
    expect(buttons()).toEqual(["Pause", "Cancel"]);
    await userEvent.click(screen.getByRole("button", { name: "Pause" }));
    expect(screen.getByText("Pausing after this part")).toBeInTheDocument();
    act(() => senderOf("t")!.show("paused"));
    expect(screen.getByText("Paused")).toBeInTheDocument();
    expect(screen.getByText("0 moving")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Continue" }));
    act(() => senderOf("t")!.show("no-host"));
    expect(screen.getByText("Waiting for the host")).toBeInTheDocument();
    expect(buttons()).toEqual(["Try now", "Cancel"]);
    await act(async () => {
        end();
        await done;
    });
    expect(buttons()).toEqual(["Choose file", "Cancel"]);
});

it("continues an upload that was left with its file", async () => {
    render(<Row it={row()} />);
    expect(screen.getByText("waiting")).toBeInTheDocument();
    expect(screen.getByText(/Choose the file again to continue/)).toHaveTextContent("kept until 29 Dec");
    expect(screen.getByText("0 moving")).toBeInTheDocument();
    const choose = screen.getByRole("button", { name: "Choose file" });

    m.pickFile.mockResolvedValue(null);
    await userEvent.click(choose);
    expect(m.continueUpload).not.toHaveBeenCalled();

    m.pickFile.mockResolvedValue(file);
    m.continueUpload.mockRejectedValueOnce(new Error("This is not the same file, or it has changed."));
    await userEvent.click(choose);
    expect(m.error).toHaveBeenCalledWith(expect.stringContaining("not the same file"));
    expect(m.success).not.toHaveBeenCalled();

    m.continueUpload.mockResolvedValueOnce(true);
    await userEvent.click(choose);
    expect(m.continueUpload).toHaveBeenLastCalledWith(
        expect.objectContaining({ serverId: "s1", projectId: "p", agentId: "agent", path: "/d/f.bin", file }), "t",
    );
    expect(m.success).toHaveBeenCalledWith("Uploaded local.bin");
});

it.each([
    ["Finish", row({}, { received: 100, error: "read-only file system" })],
    ["Replace", row({}, { state: "target_changed" })],
])("%s needs no file", async (name, it_) => {
    render(<Row it={it_} />);
    await userEvent.click(screen.getByRole("button", { name }));
    expect(m.pickFile).not.toHaveBeenCalled();
    expect(m.continueUpload).toHaveBeenCalledWith(expect.objectContaining({ file: undefined }), "t");
});

it("offers no Replace to others, nor while this page asks by itself", async () => {
    const changed = { state: "target_changed" } as const;
    const { unmount } = render(<Row it={row({ user_id: "you" }, changed)} />);
    expect(buttons()).toEqual(["Cancel"]);
    unmount();
    await asSender("t", async () => {
        render(<Row it={row({}, changed)} />);
        expect(buttons()).toEqual(["Cancel"]);
    });
});

it("shows why it could not be finished", () => {
    render(<Row it={row({}, { received: 100, error: "read-only file system" })} />);
    expect(screen.getByText("read-only file system")).toBeInTheDocument();
});

it("starts a failed upload again", async () => {
    render(<Row it={row({ status: "failed", upload: undefined })} />);
    expect(buttons()).toEqual(["Start again"]);
    m.pickFile.mockResolvedValue(file);
    m.uploadFile.mockResolvedValue(true);
    await userEvent.click(screen.getByRole("button", { name: "Start again" }));
    expect(m.uploadFile).toHaveBeenCalledWith(expect.objectContaining({ path: "/d/f.bin", file }));
    expect(m.success).toHaveBeenCalledWith("Uploaded f.bin");
});

it.each([
    ["another user's upload", row({ user_id: "you" })],
    ["a download", row({ direction: "download", upload: undefined })],
    ["a file being checked", row({}, { state: "finishing" })],
])("only cancels %s, and says if that failed", async (_, it_) => {
    render(<Row it={it_} />);
    expect(buttons()).toEqual(["Cancel"]);
    m.cancelTransfer.mockRejectedValue(new Error("nope"));
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(m.cancelTransfer).toHaveBeenCalledWith({ projectId: "p", transferId: "t" });
    expect(m.error).toHaveBeenCalledWith(expect.stringMatching(/^Could not cancel/));
});

it("a paused upload learns at once that it was canceled", async () => {
    m.cancelTransfer.mockResolvedValue(undefined);
    let woken = false;
    const done = asSender("t", async (s) => {
        s.pause();
        s.show("paused");
        await s.sleep(60_000);
        woken = true;
    });
    render(<Row it={row()} />);
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    await act(() => done);
    expect(woken).toBe(true);
});

function KnownRow({ it }: { it: TransferItem }) {
    return <Row it={useKnownHere([it])[0]!} />;
}

it("shows a download that waits here as waiting, though the server calls it failed", async () => {
    const failed = row({ direction: "download", status: "failed", error_message: "gone", upload: undefined });
    render(<KnownRow it={failed} />);
    expect(screen.getByText("failed")).toBeInTheDocument();
    const download = startDownload("t");
    act(() => download.show("no-connection"));
    expect(screen.getByText("Waiting for the connection")).toBeInTheDocument();
    expect(screen.queryByText("failed")).toBeNull();
    expect(buttons()).toEqual(["Try now", "Cancel"]);
    act(() => download.show("sending"));
    expect(screen.getByText("running")).toBeInTheDocument();
    expect(buttons()).toEqual(["Cancel"]);
    // Canceled here: what the server says counts at once.
    await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
    expect(screen.getByText("failed")).toBeInTheDocument();
    act(() => endDownload("t"));
});
