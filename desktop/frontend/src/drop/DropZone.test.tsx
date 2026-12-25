import { act, fireEvent, render, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { UploadContext } from "@/lib/upload-parts";

type Upload = Omit<UploadContext, "serverId">;
const upload = vi.hoisted(() => vi.fn<(c: Upload) => Promise<boolean>>());
const cancelTransfer = vi.hoisted(() => vi.fn(() => Promise.resolve()));
const askReplace = vi.hoisted(() => vi.fn(() => Promise.resolve(true)));
vi.mock("@/lib/file-upload", () => ({ uploadFile: upload }));
vi.mock("@/lib/transfers", () => ({ cancelTransfer }));
vi.mock("@/lib/uploadQuestions", () => ({ askReplace }));
const stat = vi.hoisted(() => vi.fn<(url: string) => Promise<Response>>());
vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authFetch: stat }));

import { ApiError } from "@/lib/apiError";

import DropZone from "./DropZone";
import type { DropPlaces } from "./place";

const sure: DropPlaces = { agent_id: "a1", os: "linux", sure: true, folder: "/srv/app", user: "deploy", drop_ticket: "T" };
const find = vi.fn<() => Promise<DropPlaces>>();

const show = (more: Partial<Parameters<typeof DropZone>[0]> = {}) =>
    render(
        <DropZone id="s1" projectId="p1" host="web-01" find={find} {...more}>
            <div data-testid="screen" />
        </DropZone>,
    );

const data = (...names: string[]) => {
    const files = names.map((n) => new File(["abc"], n));
    return { dataTransfer: { types: ["Files"], files: Object.assign(files, { item: (i: number) => files[i] }) } };
};
const drop = (...names: string[]) => {
    const at = screen.getByTestId("screen");
    fireEvent.dragEnter(at, data(...names));
    fireEvent.drop(at, data(...names));
};
const sent = () => upload.mock.calls.map(([c]) => [c.path, c.place?.drop_ticket]);

beforeEach(() => {
    vi.clearAllMocks();
    find.mockResolvedValue(sure);
    upload.mockResolvedValue(true);
    stat.mockResolvedValue(new Response("{}"));
});

describe("DropZone", () => {
    it("says where the files go, and starts at once if that is sure", async () => {
        show();
        fireEvent.dragEnter(screen.getByTestId("screen"), data("a"));
        expect(await screen.findByText("/srv/app")).toBeInTheDocument();
        expect(screen.getByText("The files will belong to deploy")).toBeInTheDocument();
        fireEvent.drop(screen.getByTestId("screen"), data("a", "b"));
        expect(await screen.findByText(/Uploaded to/)).toBeInTheDocument();
        expect(find).toHaveBeenCalledOnce();
        expect(sent()).toEqual([["/srv/app/a", "T"], ["/srv/app/b", "T"]]);
    });

    it("asks for the folder if it is not, and keeps the one that was typed", async () => {
        find.mockResolvedValue({ ...sure, os: "windows", folder: "", sure: false, why: "windows" });
        show();
        for (const typed of ["C:\\data", ""]) {
            drop("a");
            const field = await screen.findByLabelText("Folder on web-01");
            expect(upload).toHaveBeenCalledTimes(typed ? 0 : 1);
            if (typed) fireEvent.change(field, { target: { value: typed } });
            fireEvent.click(screen.getByRole("button", { name: "Upload 1 file" }));
            fireEvent.click(await screen.findByRole("button", { name: "Close" }));
        }
        expect(sent()).toEqual([["C:\\data\\a", "T"], ["C:\\data\\a", "T"]]);
    });

    it.each([
        ["not_found", /There is no folder C:\\typo on web-01/, "Create folder and upload"],
        ["forbidden", /could not check whether this folder exists/, "Upload 1 file"],
    ])("says before the upload that a folder is new: %s", async (code, says, button) => {
        find.mockResolvedValue({ ...sure, os: "windows", folder: "C:\\typo", sure: false, why: "windows" });
        stat.mockRejectedValue(new ApiError(404, JSON.stringify({ error: "no", code })));
        show();
        drop("a");
        const first = await screen.findByRole("button", { name: "Upload 1 file" });
        fireEvent.click(first);
        expect(await screen.findByRole("alert")).toHaveTextContent(says);
        expect(stat.mock.lastCall![0]).toBe("/api/v1/projects/p1/agents/a1/fs/stat?path=C%3A%5Ctypo");
        expect(upload).not.toHaveBeenCalled();

        // Another folder is looked at again.
        fireEvent.change(screen.getByLabelText("Folder on web-01"), { target: { value: "C:\\typed" } });
        expect(screen.queryByRole("alert")).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "Upload 1 file" }));
        await screen.findByRole("alert");
        expect(stat).toHaveBeenCalledTimes(2);
        fireEvent.click(screen.getByRole("button", { name: button }));
        await waitFor(() => expect(sent()).toEqual([["C:\\typed\\a", "T"]]));
    });

    it("uploads nothing when it is closed while it looks for the folder", async () => {
        find.mockResolvedValue({ ...sure, sure: false, why: "unknown" });
        let found: (r: Response) => void = () => {};
        stat.mockReturnValue(new Promise((yes) => (found = yes)));
        show();
        drop("a");
        fireEvent.click(await screen.findByRole("button", { name: "Upload 1 file" }));
        fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
        await act(async () => found(new Response("{}")));
        expect(upload).not.toHaveBeenCalled();
    });

    it("asks whose desktop it is, and proposes the account that signed in", async () => {
        const people = [
            { folder: "/home/bo/dl", user: "bo", drop_ticket: "B" },
            { folder: "/home/anna/dl", user: "anna", drop_ticket: "A" },
        ];
        find.mockResolvedValue({ ...sure, folder: "", user: "", sure: false, why: "server_of_system", people });
        const { unmount } = show({ desktop: true, account: "WIN\\Anna" });
        drop("a");
        expect(await screen.findByRole("radio", { name: /anna/ })).toBeChecked();
        fireEvent.click(screen.getByRole("button", { name: "Upload 1 file" }));
        await waitFor(() => expect(sent()).toEqual([["/home/anna/dl/a", "A"]]));
        unmount();
        show({ desktop: true });
        drop("a");
        expect(await screen.findByRole("button", { name: "Upload 1 file" })).toBeDisabled();
    });

    it("asks once for all names that exist, and an error stops only its own file", async () => {
        const answers: boolean[] = [];
        upload.mockImplementation(async (c) => {
            if (c.path.endsWith("bad")) throw new Error("disk full");
            const yes = await c.confirmReplace!({ path: c.path, changed: false });
            answers.push(yes);
            return yes;
        });
        show();
        drop("a", "bad", "b", "c");
        expect(await screen.findByText("a already exists")).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Replace" }));
        expect(await screen.findByText("b already exists")).toBeInTheDocument();
        fireEvent.click(screen.getByRole("checkbox"));
        fireEvent.click(screen.getByRole("button", { name: "Skip" }));
        expect(await screen.findByText("Finished: 1 of 4 uploaded")).toBeInTheDocument();
        expect(screen.getByText("Disk full")).toBeInTheDocument();
        expect(answers).toEqual([true, false, false]);
    });

    it("cancels the file under way and all after it", async () => {
        let end: (e: Error) => void = () => {};
        upload.mockImplementation((c) => {
            c.onProgress!("t1", 1);
            return new Promise((_, no) => (end = no));
        });
        show();
        drop("a", "b");
        fireEvent.click(await screen.findByRole("button", { name: "Cancel" }));
        expect(cancelTransfer).toHaveBeenCalledWith({ projectId: "p1", transferId: "t1" });
        await act(async () => end(new Error("canceled")));
        expect(screen.getAllByText("Canceled")).toHaveLength(2);
        expect(upload).toHaveBeenCalledOnce();
    });

    it("goes on when the terminal is gone: the page asks then", async () => {
        const answered = vi.fn();
        upload.mockImplementation(async (c) => {
            const yes = await c.confirmReplace!({ path: c.path, changed: false });
            answered(yes);
            return yes;
        });
        const { unmount } = show();
        drop("a", "b");
        await screen.findByText("a already exists");
        unmount();
        await waitFor(() => expect(answered).toHaveBeenCalledTimes(2));
        expect(askReplace).toHaveBeenCalledTimes(2);
    });

    it("gives the files to rz if it waits, and says why nothing can be uploaded", async () => {
        const give = vi.fn();
        const { unmount } = show({ give });
        drop("a");
        expect(give).toHaveBeenCalledOnce();
        expect(find).not.toHaveBeenCalled();
        unmount();
        find.mockRejectedValue(new Error("no permission"));
        show();
        drop("a");
        expect(await screen.findByRole("alert")).toHaveTextContent("No permission");
        expect(upload).not.toHaveBeenCalled();
    });
});
