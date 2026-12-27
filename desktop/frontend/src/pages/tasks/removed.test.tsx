import { render, screen } from "@testing-library/react";
import { expect, it } from "vitest";

import type { BulkTaskHost } from "@/lib/api";

import { RemovedPaths } from "./removedPaths";
import { hostSentence } from "./tasks";

const host = (over: Partial<BulkTaskHost>): BulkTaskHost => ({ seq: 0, host_id: "h", agent_id: "a", hostname: "web-1", state: "running", ...over });
const removed = { total: 5, done: 3, left: 1 };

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
