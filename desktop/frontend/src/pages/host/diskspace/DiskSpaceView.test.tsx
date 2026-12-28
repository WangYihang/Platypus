import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authFetch: vi.fn(), authJSON: vi.fn() }));

import type { DiskSpaceResult, FileSystemSpace, Host } from "@/lib/api";
import { authFetch, authJSON } from "@/lib/auth";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { HostContextProvider } from "../HostContext";
import DiskSpaceView from "./DiskSpaceView";

const GB = 1024 ** 3;
const root: FileSystemSpace = { mountpoint: "/", device: "/dev/sda1", type: "ext4", total_bytes: 100 * GB, used_bytes: 96 * GB, inodes: 1000, inodes_used: 900 };
const data: FileSystemSpace = { ...root, mountpoint: "/data", device: "/dev/sdb1", used_bytes: 10 * GB };
const result: DiskSpaceResult = {
    searched_at_unix: 1_700_000_000, duration_ms: 11_000, file_system: root, files: 1_000_000, directories: 91_000, unreadable_directories: 0, agent_is_root: true,
    shared_blocks: false, found_bytes: 80 * GB, unexplained_bytes: 4 * GB, deleted_files: 1, deleted_bytes: 12 * GB,
    largest_files: [{ path: "/var/log/debug.log", bytes: 40 * GB }],
    deleted: [{ path: "/var/log/old.log", bytes: 12 * GB, pid: 812, process: "java", service: "tomcat.service", processes: 1 }],
    known: [{ kind: "logs", path: "/var/log", bytes: 41 * GB }], most_entries: [{ path: "/var/spool", entries: 700 }],
    tree: { name: "/", bytes: 80 * GB, directory: true, entries: [{ name: "var", bytes: 50 * GB, directory: true, entries: [{ name: "log", bytes: 41 * GB, directory: true, cut: true }], others: 3, others_bytes: GB }] },
};

/** What the server answers: the list, and the last result of a mount point. */
function server(file_systems: FileSystemSpace[], more: object = {}, found = result) {
    vi.mocked(authJSON).mockImplementation((path) => Promise.resolve(path.includes("mountpoint=") ? { result: found } : { file_systems, ...more }));
}

function show(live = true) {
    renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider
                value={{ host: { id: "h1", project_id: "p1" } as Host, hostID: "h1", access: { ...accessAs("operator"), can: () => true }, live, installed: null, sysInfo: null, sysInfoError: null, sysInfoAt: 0, refreshSysInfo: () => {} }}
            >
                <DiskSpaceView projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="" active />
            </HostContextProvider>
        </MemoryRouter>,
    );
}

/** An answer that sends lines and stays open until it is aborted. */
function answer(lines: object[], signal?: AbortSignal | null) {
    return new Response(
        new ReadableStream({
            start(c) {
                // Lines do not end where the chunks do.
                const text = lines.map((l) => `${JSON.stringify(l)}\n`).join("");
                for (const part of [text.slice(0, 7), text.slice(7)]) c.enqueue(new TextEncoder().encode(part));
                signal?.addEventListener("abort", () => c.error(new DOMException("aborted", "AbortError")));
            },
        }),
    );
}

beforeEach(() => vi.clearAllMocks());

describe("<DiskSpaceView>", () => {
    it("starts at the fullest file system, says what a search does, and searches nothing by itself", async () => {
        // Most of / is kept for root. An older agent sent /data, without a percentage.
        server([{ ...data, used_bytes: 90 * GB }, { ...root, used_bytes: 26 * GB, used_percent: 96 }]);
        show();
        expect(await screen.findByText(/Reads the names and sizes of all files on/)).toHaveTextContent("Not searched yet");
        expect(screen.getByRole("combobox", { name: "File system" })).toHaveTextContent("/ 96%");
        expect(authFetch).not.toHaveBeenCalled();
        expect(screen.queryByTestId("disk-forecast")).not.toBeInTheDocument();
    });

    it("says when the chosen file system will be full", async () => {
        server([{ ...root, forecast: { mountpoint: "/", full_on: "2099-12-31", used_percent: 96, growth_per_day: 0.5 } }, data]);
        show();
        expect(await screen.findByTestId("disk-forecast")).toHaveTextContent("/ will be full in about");
    });

    it("shows the last result with how long it took, and opens directories", async () => {
        server([{ ...root, last_search: result }]);
        show();
        expect(await screen.findByText(/The last search was .* and took 11s/)).toBeInTheDocument();
        await userEvent.click(await screen.findByRole("button", { name: "Entries of var" }));
        expect(screen.getByRole("link", { name: "log" })).toHaveAttribute("href", expect.stringContaining("file=%2Fvar%2Flog"));
        expect(screen.getByText("contents not kept")).toBeInTheDocument();
        expect(screen.getByText("3 smaller entries")).toBeInTheDocument();
        const deleted = within(screen.getByRole("region", { name: "Deleted, but still open" }));
        expect(deleted.getByText("tomcat.service")).toBeInTheDocument();
        expect(screen.getByText(/Not explained: 4.0 GiB/)).toBeInTheDocument();
    });

    it("shows the progress of a search, then what it found", async () => {
        server([root]);
        const stopped: DiskSpaceResult = { ...result, stopped_after: "time" };
        vi.mocked(authFetch).mockResolvedValue(answer([{ progress: { files: 5, directories: 1, bytes: 0, elapsed_ms: 1000 } }, { result: stopped }]));
        show();
        const press = await screen.findByRole("button", { name: "Search what uses the space" });
        server([{ ...root, last_search: stopped }], {}, stopped);
        await userEvent.click(press);
        expect(await screen.findByText("Stopped after 10 minutes")).toBeInTheDocument();
        expect(vi.mocked(authFetch).mock.calls[0]?.[1]?.body).toBe('{"mountpoint":"/"}');
        expect(await screen.findByRole("button", { name: "Search again" })).toBeEnabled();
    });

    it("cancels a search and keeps the result before", async () => {
        server([{ ...root, last_search: result }]);
        vi.mocked(authFetch).mockImplementation((_, init) => Promise.resolve(answer([{ progress: { files: 1234, directories: 1, bytes: 0, elapsed_ms: 2000 } }], init?.signal)));
        show();
        await userEvent.click(await screen.findByRole("button", { name: "Search again" }));
        expect(await screen.findByText(/1,234 files/)).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: "Cancel" }));
        expect(await screen.findByRole("button", { name: "Search again" })).toBeEnabled();
        expect(vi.mocked(authFetch).mock.calls[0]?.[1]?.signal?.aborted).toBe(true);
        expect(screen.queryByText("The search did not finish")).not.toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Entries of var" })).toBeInTheDocument();
    });

    it("says why a search failed", async () => {
        server([root]);
        vi.mocked(authFetch).mockResolvedValue(answer([{ error: "the agent did not answer in time", code: "timeout" }]));
        show();
        await userEvent.click(await screen.findByRole("button", { name: "Search what uses the space" }));
        expect(await screen.findByText("The search did not finish")).toBeInTheDocument();
    });

    it("shows the last result of a host that is offline, and searches nothing there", async () => {
        server([{ ...root, last_search: result }], { unavailable: { error: "agent a1 not connected", code: "offline" } });
        show(false);
        expect(await screen.findByText("This host cannot be searched now")).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Search again" })).toBeDisabled();
        expect(await screen.findByText("/var/log/debug.log")).toBeInTheDocument();
    });
});
