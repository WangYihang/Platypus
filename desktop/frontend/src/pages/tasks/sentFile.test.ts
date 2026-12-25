import { describe, expect, it } from "vitest";

import type { BulkTask, BulkTaskHost, FileChange } from "@/lib/api";

import { canRestore, hasCopy } from "./restore";
import { hostSentence, noRetryReason, taskTitle } from "./tasks";

const change = (over: Partial<FileChange>): FileChange => ({ state: "replaced", path: "/etc/nginx/nginx.conf", sha256: "ab", ...over });
const host = (over: Partial<BulkTaskHost>): BulkTaskHost =>
    ({ seq: 0, host_id: "h", agent_id: "a", hostname: "web-1", state: "succeeded", ...over });
const task = {
    id: "t1", kind: "file_send", title: "nginx.conf → /etc/nginx/nginx.conf", state: "finished", hosts: 1, counts: { failed: 1 },
} as unknown as BulkTask;
const copy = "/etc/nginx/.platypus/nginx.conf.20261225-0110~";

describe("what is said of a host", () => {
    it.each([
        [host({ file: change({ copy }) }), "Replaced · Old file: .platypus/nginx.conf.20261225-0110~"],
        [host({ file: change({ state: "same" }) }), "Already the same, not changed"],
        [host({ state: "failed", code: "no_folder" }), "The folder does not exist. Nothing was changed."],
        [host({ state: "failed", code: "owner_not_set", file: change({ copy }) }), "The file was sent, but its owner and mode may not be set. · Old file: .platypus/nginx.conf.20261225-0110~"],
        [host({ state: "failed", code: "exit_nonzero", error: "mv: failed" }), "mv: failed"],
        [host({ state: "cancelled", code: "cancelled" }), "Cancelled before it started."],
    ])("%#", (h, want) => {
        expect(hostSentence("file_send", h)).toBe(want);
    });
});

it("names the task by its file and path", () => {
    expect(taskTitle(task)).toBe("Send nginx.conf to /etc/nginx/nginx.conf");
    expect(taskTitle({ ...task, title: "a → b → /srv/a → b" })).toBe("Send a → b to /srv/a → b");
    expect(taskTitle({ ...task, kind: "file_restore" })).toBe("Restore /etc/nginx/nginx.conf");
});

it("goes back where a copy is kept, and sends again while the server has the file", () => {
    expect(canRestore(task)).toBe(true);
    expect(canRestore({ ...task, kind: "file_restore" })).toBe(false);
    expect([host({ file: change({ copy }) }), host({ file: change({ state: "new" }) })].map(hasCopy)).toEqual([true, false]);
    expect(noRetryReason({ ...task, file_until_ms: Date.now() + 60_000 })).toBeUndefined();
    expect(noRetryReason({ ...task, file_until_ms: Date.now() - 1 })).toMatch(/no longer keeps the file/);
});
