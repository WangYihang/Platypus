import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import type { BulkTask, BulkTaskHost } from "@/lib/api";

import { removalTitle } from "./removed";
import { RemovedPaths } from "./removedPaths";
import TaskProgress from "./TaskProgress";
import { hostSentence } from "./tasks";

const host = (over: Partial<BulkTaskHost>): BulkTaskHost => ({ seq: 0, host_id: "h", agent_id: "a", hostname: "web-1", state: "running", ...over });
const removed = { total: 5, done: 3, left: 1 };

it("is named by how many go and from where", () => {
    expect(removalTitle("file_delete", "/srv/a")).toBe("Delete /srv/a");
    expect(removalTitle("file_trash", "100 in /srv/uploads/")).toBe("Move 100 items to Trash: /srv/uploads/…");
});

it("shows how far one got that was stopped", () => {
    const task = { hosts: 1, hostname: "web-1", counts: { cancelled: 1 }, percent: 40 } as unknown as BulkTask;
    render(<TaskProgress task={task} />);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuenow", "0.4");
    expect(screen.getByRole("progressbar").querySelector("span > span > span")).toHaveStyle({ width: "40%" });
});

it("says how far it got, and how it ended", () => {
    expect(hostSentence("file_delete", host({ removed }))).toBe("4 of 5 items done");
    expect(hostSentence("file_delete", host({ state: "failed", code: "some_left", error: "…", removed }))).toBe("Deleted 3 of 5 items");
    expect(hostSentence("file_trash", host({ state: "succeeded", removed: { total: 5, done: 5, left: 0 } }))).toBe("Moved 5 of 5 items to Trash");
    expect(hostSentence("file_delete", host({ state: "failed", code: "forbidden", error: "no" }))).toBe("Not started: whoever started the task may no longer do this here.");
});

it("names what stayed, and why", () => {
    render(<RemovedPaths removed={{ ...removed, trash: "/tmp/.platypus-trash", failures: [{ path: "/srv/a", error: "permission denied" }] }} />);
    expect(screen.getByRole("region", { name: "Left as they were" })).toHaveTextContent("/srv/apermission denied");
    expect(screen.getByText("/tmp/.platypus-trash")).toBeInTheDocument();
});
