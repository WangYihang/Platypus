import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listAllBulkTaskHosts: vi.fn(),
    installPackageUpdates: vi.fn(),
}));

import { type BulkTask, type BulkTaskHost, type PackageUpdates, installPackageUpdates, listAllBulkTaskHosts } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import InstallUpdatesDialog from "./InstallUpdatesDialog";
import PackageChanges from "./PackageChanges";
import { checkIsOld } from "./packageUpdates";
import { hostSentence, taskTitle } from "./tasks";

const host = (packages: Partial<PackageUpdates>, over: Partial<BulkTaskHost> = {}): BulkTaskHost => ({
    seq: 0,
    host_id: "h",
    agent_id: "a",
    hostname: "web-1",
    state: "succeeded",
    packages: { updated: 0, added: 0, removed: 0, ...packages },
    ...over,
});
const check = { id: "c1", kind: "package_check", title: "security updates", state: "finished", finished_at_ms: 1000 } as BulkTask;

describe("what is said of a host", () => {
    it.each([
        ["package_check", host({ updated: 12, added: 1, removed: 1, held: ["nginx"] }), "12 updates · 1 new package · 1 package would be removed · Held back: nginx"],
        ["package_check", host({ lists_failed: true }), "No updates · A repository did not answer, so updates may be missing"],
        ["package_install", host({ updated: 1, restart: "needed", kept_files: ["/etc/a"] }), "1 package updated · The host needs a restart · 1 changed configuration file kept"],
        ["package_install", host({ updated: 2, restart: "not_needed" }), "2 packages updated"],
        ["package_install", host({ phase: "waiting" }, { state: "running" }), "Waiting for another program that installs packages"],
        ["package_install", host({}, { state: "failed", code: "busy", error: "x" }), "Another program is installing packages on the host. Try again later."],
        ["package_install", host({}, { state: "failed", code: "exit_nonzero", error: "exit status 100: E: x" }), "exit status 100: E: x"],
        ["package_install", host({}, { state: "cancelled", code: "stopped" }), "Not started, because other hosts failed."],
    ] as const)("%s", (kind, h, want) => {
        expect(hostSentence(kind, h)).toBe(want);
    });

    it("says that an update goes on without the server", () => {
        expect(hostSentence("package_install", host({}, { state: "unknown", code: "server_stopped" }))).toMatch(/starts no second one/);
    });

    it("tells security updates from all", () => {
        expect(taskTitle(check)).toBe("Security updates that would be installed");
        expect(taskTitle({ ...check, kind: "package_install", title: "all updates" })).toBe("Install all updates");
    });

    it("lets a check be used for a day", () => {
        expect(checkIsOld(check, 1000 + 23 * 3_600_000)).toBe(false);
        expect(checkIsOld(check, 1000 + 25 * 3_600_000)).toBe(true);
    });
});

it("lists each package with its versions", () => {
    renderWithQueryClient(
        <PackageChanges
            updates={{ updated: 1, added: 1, removed: 0, changes: [{ name: "openssl", from: "3.0.11", to: "3.0.15" }, { name: "linux-image", to: "6.1" }], log: "Done" }}
        />,
    );
    expect(screen.getByRole("row", { name: "openssl 3.0.11 3.0.15" })).toBeInTheDocument();
    expect(screen.getByRole("row", { name: "linux-image New 6.1" })).toBeInTheDocument();
    expect(screen.getByRole("region", { name: "Log" })).toHaveTextContent("Done");
});

describe("installing", () => {
    beforeEach(() => vi.resetAllMocks());

    it("goes to the hosts with updates, and restarts none unless ticked", async () => {
        vi.mocked(listAllBulkTaskHosts).mockResolvedValue([
            host({ updated: 3 }),
            host({}, { hostname: "idle" }),
            host({ added: 1 }, { hostname: "web-2" }),
        ]);
        vi.mocked(installPackageUpdates).mockResolvedValue({ id: "t2" } as BulkTask);
        const started = vi.fn();
        const user = userEvent.setup();
        renderWithQueryClient(<InstallUpdatesDialog projectID="p1" check={check} onClose={vi.fn()} onStarted={started} />);
        expect(await screen.findByText("web-1, web-2")).toBeInTheDocument();
        const submit = screen.getByRole("button", { name: "Install on 2 hosts" });
        expect(submit).toBeDisabled();
        await user.type(screen.getByRole("textbox"), "2");
        await user.click(submit);
        expect(installPackageUpdates).toHaveBeenCalledWith("p1", { check_id: "c1", restart: false });
        expect(started).toHaveBeenCalledWith({ id: "t2" });
    });
});
