import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listAllBulkTaskHosts: vi.fn(),
    removeSSHKeys: vi.fn(),
    restoreBulkTask: vi.fn(),
}));

import { type BulkTask, type BulkTaskHost, type SSHKeyChanges, listAllBulkTaskHosts, removeSSHKeys, restoreBulkTask } from "@/lib/api";
import { confirmWith } from "@/testing/dialogs";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import LastWayIn from "./LastWayIn";
import RestoreDialog from "./RestoreDialog";
import SSHKeyFiles from "./SSHKeyFiles";
import { canRestore } from "./restore";
import { keyNames } from "./sshKeys";
import { hostSentence, taskTitle } from "./tasks";

const file = { user: "ada", path: "/home/ada/.ssh/authorized_keys", state: "changed", keys: 2, copy: "/home/ada/.ssh/.copy~" } as const;
const host = (ssh_keys: SSHKeyChanges, over: Partial<BulkTaskHost> = {}): BulkTaskHost =>
    ({ seq: 0, host_id: "h", agent_id: "a", hostname: "web-1", state: "succeeded", ssh_keys, ...over });
const task = {
    id: "t1", kind: "ssh_key_remove", title: "alice@laptop", state: "finished", hosts: 2, counts: { failed: 1, succeeded: 1 },
    codes: { needs_approval: 1 }, request: { fingerprints: ["SHA256:a", "SHA256:b"], names: ["alice@laptop", ""] },
} as unknown as BulkTask;
const next = { id: "t2" } as BulkTask;
const waits = host({ files: [{ ...file, state: "waiting", code: "no_admin" }] }, { hostname: "web-3", state: "failed", code: "needs_approval" });

beforeEach(() => vi.resetAllMocks());

describe("what is said of a host", () => {
    it.each([
        ["ssh_key_remove", host({ files: [file], last_key: ["ada"], unseen: ["authorizedkeyscommand"] }), "Removed from 1 file · No key left for: ada · Not every source of keys was looked at"],
        ["ssh_key_remove", host({}), "The keys were not on this host"],
        ["ssh_key_remove", host({ files: [file], unchecked: true }), "Removed from 1 file · Not checked afterwards"],
        ["ssh_key_remove", waits, "Not changed: only users who cannot become root could sign in by SSH afterwards."],
        ["ssh_key_remove", host({ files: [file, { ...file, state: "failed" }] }, { state: "failed", code: "not_writable" }), "A file could not be changed. It is as it was. · Removed from 1 file"],
        ["ssh_key_remove", host({}, { state: "failed", code: "exit_nonzero", error: "exit status 2: x" }), "exit status 2: x"],
        ["ssh_key_add", host({ files: [{ ...file, state: "there" }] }), "It was there already"],
        ["ssh_key_restore", host({ files: [file] }), "1 file restored"],
        ["ssh_key_add", host({}, { state: "cancelled", code: "cancelled" }), "Cancelled before it started."],
    ] as const)("%s", (kind, h, want) => {
        expect(hostSentence(kind, h)).toBe(want);
    });

    it("names the task by its keys", () => {
        expect(taskTitle(task)).toBe("Remove SSH key: alice@laptop");
        expect(keyNames(task)).toBe("alice@laptop, SHA256:b");
        expect(canRestore(task)).toBe(true);
        expect(canRestore({ ...task, kind: "ssh_key_restore" })).toBe(false);
    });
});

it("lists each file with its copy, and what nobody looked at", () => {
    renderWithQueryClient(<SSHKeyFiles changes={{ files: [file], unseen: ["trustedusercakeys"] }} />);
    expect(screen.getByRole("listitem")).toHaveTextContent("ada changed, 2 key lines/home/ada/.ssh/authorized_keysCopy of the old file: /home/ada/.ssh/.copy~");
    expect(screen.getByText(/not looked at: trustedusercakeys/)).toBeInTheDocument();
});

it("removes the last way in only when told so", async () => {
    vi.mocked(listAllBulkTaskHosts).mockResolvedValue([host({}, { state: "failed", code: "needs_approval" }), waits]);
    vi.mocked(removeSSHKeys).mockResolvedValue(next);
    const started = vi.fn();
    renderWithQueryClient(<LastWayIn projectID="p1" task={task} onStarted={started} />);
    await userEvent.click(await screen.findByRole("button", { name: "Remove there too…" }));
    expect(screen.getByText(/Without the keys nobody could sign in by SSH on: web-1\./)).toBeInTheDocument();
    expect(screen.getByText(/only users who cannot become root could sign in by SSH on: web-3\./)).toBeInTheDocument();
    expect(removeSSHKeys).not.toHaveBeenCalled();
    await confirmWith("Remove on 2 hosts");
    await waitFor(() => expect(started).toHaveBeenCalledWith(next));
    expect(removeSSHKeys).toHaveBeenCalledWith("p1", { agent_ids: ["a", "a"], fingerprints: ["SHA256:a", "SHA256:b"], last_way_in: true });
});

it("restores on the hosts that have a copy", async () => {
    vi.mocked(listAllBulkTaskHosts).mockResolvedValue([host({ files: [file] }), host({}, { hostname: "web-2" })]);
    vi.mocked(restoreBulkTask).mockResolvedValue(next);
    const started = vi.fn();
    renderWithQueryClient(<RestoreDialog projectID="p1" task={task} onClose={vi.fn()} onStarted={started} />);
    await userEvent.click(await screen.findByRole("button", { name: "Restore on 1 host" }));
    await waitFor(() => expect(started).toHaveBeenCalledWith(next));
    expect(screen.queryByText(/web-2/)).toBeNull();
    expect(restoreBulkTask).toHaveBeenCalledWith("p1", "t1");
});
