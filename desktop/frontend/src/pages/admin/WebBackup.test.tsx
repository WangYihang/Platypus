import { fireEvent, screen, waitFor } from "@testing-library/react";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { type ServerBackupFile, type ServerBackupJob, getServerBackupFile, linkServerBackup, startServerBackup } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getServerBackupFile: vi.fn(), startServerBackup: vi.fn(), linkServerBackup: vi.fn(), deleteServerBackup: vi.fn() }));

import WebBackup from "./WebBackup";

const file = (job?: Partial<ServerBackupJob>, supported = true): ServerBackupFile => ({
    supported,
    min_password: 12,
    keep_hours: 24,
    job: job
        ? { state: "running", username: "ada", recordings: false, started_at: "2026-01-01T00:00:00Z", packed: 0, total: 200, ended_at: null, expires_at: null, bytes: 0, no_space: false, ...job }
        : null,
});

function show(answer: ServerBackupFile | null) {
    vi.mocked(getServerBackupFile).mockResolvedValue(answer);
    return render(<WebBackup guide={<a href="/guide">guide</a>} />);
}

const type = (label: RegExp, value: string) => fireEvent.change(screen.getByLabelText(label), { target: { value } });
const button = (name: string) => screen.getByRole("button", { name });

describe("WebBackup", () => {
    beforeEach(() => vi.clearAllMocks());

    it.each<[string, ServerBackupFile, RegExp, string[]]>([
        ["nothing yet", file(), /does not replace/, ["Back up now"]],
        ["the copy of the database", file({}), /Copying the database/, ["Stop"]],
        ["the packing", file({ packed: 100 }), /50%/, ["Stop"]],
        ["a file", file({ state: "done", bytes: 2048, ended_at: "2026-01-01T00:00:00Z", expires_at: "2026-01-02T00:00:00Z" }), /ready: 2(\.0)? KiB.*replaces the backup of .*\d\d:\d\d/, ["Download", "Make a new one", "Delete"]],
        ["a full disk", file({ state: "failed", no_space: true, error: "write /data/x: no space" }), /disk is full/, ["Back up now"]],
        ["another failure", file({ state: "failed", error: "the KEK is gone" }), /the KEK is gone/, ["Back up now"]],
        ["a stopped server", file({ state: "interrupted" }), /The server stopped/, ["Back up now"]],
        ["PostgreSQL", file(undefined, false), /pg_dump/, []],
    ])("shows %s", async (_, answer, text, buttons) => {
        const { container } = show(answer);
        await waitFor(() => expect(container.textContent).toMatch(text));
        expect(screen.queryAllByRole("button").map((b) => b.textContent)).toEqual(buttons);
    });

    it("shows nothing to who is no full administrator", async () => {
        const { container } = show(null);
        await waitFor(() => expect(getServerBackupFile).toHaveBeenCalled());
        await waitFor(() => expect(container.textContent).toBe(""));
    });

    it("starts a backup once both passwords are there", async () => {
        show(file());
        fireEvent.click(await screen.findByRole("button", { name: "Back up now" }));
        type(/^Password for the backup/, "elevenchars");
        type(/^Repeat/, "elevenchars");
        type(/^Password of your account/, "mine");
        expect(button("Back up")).toHaveProperty("disabled", true);
        type(/^Password for the backup/, "twelve chars");
        type(/^Repeat/, "twelve char!");
        expect(screen.getByText("The passwords do not match.")).toBeTruthy();
        expect(button("Back up")).toHaveProperty("disabled", true);
        type(/^Repeat/, "twelve chars");

        vi.mocked(startServerBackup).mockRejectedValueOnce(new ApiError(507, '{"error":"x","code":"no_space"}'));
        fireEvent.click(button("Back up"));
        await screen.findByText(/server's disk is full/);

        vi.mocked(startServerBackup).mockResolvedValue(file({}));
        fireEvent.click(button("Back up"));
        await screen.findByText(/Copying the database/);
        expect(startServerBackup).toHaveBeenLastCalledWith({ account_password: "mine", password: "twelve chars", recordings: false });
        expect(screen.queryByRole("dialog")).toBeNull();
    });

    it("downloads by a link that it gets for the password", async () => {
        const opened: string[] = [];
        vi.spyOn(HTMLAnchorElement.prototype, "click").mockImplementation(function (this: HTMLAnchorElement) {
            opened.push(this.href);
        });
        vi.mocked(linkServerBackup).mockResolvedValue("https://p.example/download/k");
        show(file({ state: "done" }));
        fireEvent.click(await screen.findByRole("button", { name: "Download" }));
        type(/^Password of your account/, "mine");
        fireEvent.submit(screen.getByRole("dialog").querySelector("form")!);
        await waitFor(() => expect(opened).toEqual(["https://p.example/download/k"]));
        expect(linkServerBackup).toHaveBeenCalledWith("mine");
    });
});
