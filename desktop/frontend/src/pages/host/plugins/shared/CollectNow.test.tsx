import { act, fireEvent, screen } from "@testing-library/react";
import { toast } from "sonner";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { cancelBulkTask, packageAudit } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import CollectNow from "./CollectNow";
import CollectionStatus from "./CollectionStatus";

vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));
vi.mock("@/lib/api/bulk", async (orig) => ({ ...(await orig<typeof import("@/lib/api/bulk")>()), cancelBulkTask: vi.fn() }));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

const KIND = { kind: "package_audit", auto_collect: true, interval_seconds: 0, last_attempt_unix: 50, last_success_unix: 50, next_run_unix: 0, consecutive_failures: 0 };
// What the host's status says of the reading.
let status: { reading_since_unix?: number; waiting_task_id?: string; last_attempt_unix: number; last_error?: string };
const reload = vi.fn();
const asked = () => vi.mocked(authJSON).mock.calls.filter(([, init]) => init?.method === "POST").length;

function show() {
    vi.mocked(authJSON).mockImplementation((_, init) =>
        Promise.resolve(
            init?.method === "POST"
                ? { reading: { read: "package_audit", reading_since_unix: 100 } }
                : { online: true, schedule_interval_seconds: 0, kinds: [{ ...KIND, ...status }], reads: [], actions: [] },
        ),
    );
    const host = { host: {}, access: accessAs("operator"), live: true, installed: null } as unknown as HostContextValue;
    const ids = { projectID: "p1", hostID: "h1" };
    return renderWithQueryClient(
        <HostContextProvider value={host}>
            <CollectionStatus {...ids} kind="package_audit" active />
            <CollectNow {...ids} read="package_audit" collect={() => packageAudit.refresh("p1", "h1")} reload={reload} said={() => "said"} />
        </HostContextProvider>,
    );
}

const later = (ms = 0) => act(() => vi.advanceTimersByTimeAsync(ms));
const button = () => screen.getByRole("button", { name: "Collect now" });

describe("<CollectNow>", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        vi.clearAllMocks();
        status = { last_attempt_unix: 50 };
    });
    afterEach(() => vi.useRealTimers());

    it("shows a long one in the status, and says how it ended after the page was left", async () => {
        const page = show();
        await later();
        fireEvent.click(button());
        status = { last_attempt_unix: 50, reading_since_unix: 100 };
        await later(2100);
        expect(screen.getByText(/^Being collected since/)).toBeInTheDocument();
        expect(button()).toBeDisabled();
        page.unmount();
        status = { last_attempt_unix: 130 };
        await later(2100);
        expect(toast.success).toHaveBeenCalledWith("Done. The page shows what was read.");
        expect(asked()).toBe(1);
    });

    it.each([
        ["what the host said", { last_attempt_unix: 130, last_error: "broken" }, "Broken"],
        ["that it did not end", { last_attempt_unix: 50 }, expect.stringMatching(/did not finish/)],
    ])("says %s", async (_, end, text) => {
        show();
        await later();
        fireEvent.click(button());
        status = end;
        await later(2100);
        expect(toast.error).toHaveBeenCalledWith(text);
    });

    it("waits for one that was begun before, and loads what it brought", async () => {
        status = { last_attempt_unix: 50, reading_since_unix: 100 };
        show();
        await later();
        expect(button()).toBeDisabled();
        status = { last_attempt_unix: 130 };
        await later(2100);
        expect(button()).toBeEnabled();
        expect(reload).toHaveBeenCalledOnce();
        expect(asked()).toBe(0);
    });

    it("says that it waits for the server, and cancels it", async () => {
        vi.mocked(cancelBulkTask).mockImplementation(() => {
            status = { last_attempt_unix: 50 };
            return Promise.resolve({} as never);
        });
        show();
        await later();
        expect(screen.queryByRole("button", { name: "Cancel" })).toBeNull();
        fireEvent.click(button());
        status = { last_attempt_unix: 50, reading_since_unix: 100, waiting_task_id: "t1" };
        await later(2100);
        expect(screen.getByText(/^Waiting since .*the server is busy/)).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Cancel" }));
        await later(2100);
        expect(cancelBulkTask).toHaveBeenCalledWith("p1", "t1");
        expect(button()).toBeEnabled();
        expect(toast.error).not.toHaveBeenCalled();
        expect(toast.success).not.toHaveBeenCalled();
    });

    it("says where the reason is when what waited did not start", async () => {
        show();
        await later();
        fireEvent.click(button());
        status = { last_attempt_unix: 50, reading_since_unix: 100, waiting_task_id: "t1" };
        await later(2100);
        status = { last_attempt_unix: 50 };
        await later(2100);
        expect(toast.error).toHaveBeenCalledWith("This was not started. The list of tasks says why.");
    });
});
