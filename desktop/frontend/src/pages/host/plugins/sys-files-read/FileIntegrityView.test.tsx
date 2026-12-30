import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import type { FileState, FileVersion } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { toAccess } from "@/lib/permissions";
import FileChangesPage from "@/pages/inventory/FileChangesPage";
import FileWatchCard from "@/pages/settings/FileWatchCard";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import FileIntegrityView from "./FileIntegrityView";
import { stateItems, whatChanged } from "./fileStates";

const as = vi.hoisted(() => ({ role: "operator" }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }) }));
vi.mock("@/lib/useAccess", async () => {
    const access = await import("@/testing/access");
    return { useAccess: () => access.accessAs(as.role) };
});
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

const file = (over: Partial<FileState> = {}): FileState => ({ type: "file", sha256: "aa", size: 10, mode: 0o644, uid: 0, gid: 0, ...over });
const change = (over: Partial<FileVersion> = {}): FileVersion => ({
    id: "v2",
    host_id: "h1",
    path: "/etc/sudoers",
    severity: "high",
    change: "changed",
    seen_at_unix: 1_700_003_600,
    after_at_unix: 1_700_000_000,
    state: file({ sha256: "bb", size: 20 }),
    accepted: file(),
    review: "open",
    ...over,
});
const GROUP = {
    path: "/etc/sudoers",
    state_hash: "s1",
    severity: "high",
    state: file({ sha256: "bb" }),
    hosts_total: 3,
    hosts: [{ host_id: "h1", hostname: "web-1" }],
    first_seen_unix: 1,
    last_seen_unix: 2,
};
const WATCH = {
    entries: [{ path: "/srv/app.yml", severity: "medium" }],
    disabled: ["/etc/crontab"],
    defaults: [
        { path: "/etc/passwd", severity: "high" },
        { path: "/etc/crontab", severity: "high" },
    ],
    max_entries: 2,
};

let changes: FileVersion[];
let diff: object;
const sent = (method: string) =>
    vi
        .mocked(authJSON)
        .mock.calls.filter(([, init]) => init?.method === method)
        .map(([url, init]) => ({ url, body: init?.body ? (JSON.parse(init.body as string) as unknown) : undefined }));
const read = (part: string) => vi.mocked(authJSON).mock.calls.filter(([url]) => String(url).includes(part));

beforeEach(() => {
    as.role = "operator";
    changes = [change()];
    diff = { lines: [{ op: "-", old: 1, text: "root ALL" }, { op: "+", new: 1, text: "eve ALL" }] };
    vi.mocked(authJSON).mockReset();
    vi.mocked(authJSON).mockImplementation((url, init) => {
        const answer = () => {
            if (init?.method === "POST") return { accepted: 1 };
            if (url.includes("/file-watch")) return WATCH;
            if (url.includes("/file-changes")) return { groups: [GROUP], total: 5 };
            if (url.includes("/diff")) return diff;
            if (url.includes("/changes")) return { changes };
            if (url.includes("/file-integrity/files")) return { files: [change({ id: "f1", path: "/etc/hosts", review: "baseline", change: "" })] };
            if (url.includes("/file-integrity"))
                return {
                    collected: true,
                    collected_at_unix: 1_700_003_600,
                    incomplete: false,
                    files: 7,
                    open: {},
                    not_reviewed: 2,
                    unread: [{ path: "/etc/secret", reason: "permission denied" }],
                    warnings: [],
                    policy_mode: "full",
                };
            return { kinds: [], reads: [], actions: [] };
        };
        return Promise.resolve(answer() as never);
    });
});

const show = (ui: React.ReactElement) => renderWithQueryClient(<MemoryRouter>{ui}</MemoryRouter>);
const showHost = () => {
    const held = as.role === "operator";
    const access = toAccess(["inventory:accept", "files:read"].map((slug) => ({ slug, description: slug, held })));
    return show(
        <HostContextProvider value={{ hostID: "h1", host: { look_only: false }, access, live: true } as unknown as HostContextValue}>
            <FileIntegrityView projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="x" active />
        </HostContextProvider>,
    );
};
const openRow = async (table: string) =>
    userEvent.click((await within(await screen.findByTestId(`${table}-table`)).findAllByRole("button", { name: "Details" }))[0]!);

describe("<FileIntegrityView>", () => {
    it("shows the lines of a change only when it is opened, and accepts it with a note", async () => {
        showHost();
        expect(await screen.findByText("Changed: content")).toBeInTheDocument();
        expect(read("/diff")).toHaveLength(0);
        await openRow("file-changes");
        const lines = await screen.findByRole("region", { name: "Changed lines" });
        expect(lines).toHaveTextContent("Removed: root ALL");
        expect(lines).toHaveTextContent("Added: eve ALL");
        expect(read("/changes/v2/diff?against=accepted")).toHaveLength(1);

        await userEvent.click(screen.getByRole("checkbox", { name: /\/etc\/sudoers/ }));
        await userEvent.click(screen.getByRole("button", { name: "Accept" }));
        const dialog = await screen.findByRole("dialog", { name: "Accept /etc/sudoers" });
        await userEvent.type(within(dialog).getByLabelText("Note"), "OPS-1");
        await userEvent.click(within(dialog).getByRole("button", { name: "Accept" }));
        await waitFor(() => expect(sent("POST")).toEqual([{ url: "/api/v1/projects/p1/hosts/h1/file-integrity/accept", body: { ids: ["v2"], note: "OPS-1" } }]));
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        expect(read("/diff")).toHaveLength(1);
    });

    it("asks for no lines of a private file", async () => {
        changes = [change({ path: "/etc/shadow", state: file({ sha256: undefined, private: "path" }) })];
        showHost();
        await openRow("file-changes");
        expect(await screen.findByText(/Its content stays on the host/)).toBeInTheDocument();
        expect(read("/diff")).toHaveLength(0);
    });

    it("lets a viewer see that a file changed, not how, and accept nothing", async () => {
        as.role = "viewer";
        showHost();
        await openRow("file-changes");
        expect(await screen.findByText(/need permission to read files/)).toBeInTheDocument();
        expect(read("/diff")).toHaveLength(0);
        expect(screen.queryByRole("checkbox")).toBeNull();
    });

    it("says why there are no lines", async () => {
        diff = { reason: "too_large", lines: [] };
        showHost();
        await openRow("file-changes");
        expect(await screen.findByText(/larger than 256 KB/)).toBeInTheDocument();
    });

    it("has the versions of a watched file, and what could not be read", async () => {
        showHost();
        expect(await screen.findByText("7 files, 2 from no package and never reviewed")).toBeInTheDocument();
        expect(screen.getByText("1 path could not be read or understood")).toBeInTheDocument();
        await openRow("watched-files");
        await waitFor(() => expect(read("changes?path=%2Fetc%2Fhosts")).toHaveLength(1));
    });
});

describe("a state of a file", () => {
    const what = (state: FileState, accepted?: FileState) => whatChanged({ change: "changed", state, accepted });
    it("is told in a few words", () => {
        expect(what(file({ mode: 0o666, uid: 5 }), file())).toBe("Changed: owner, mode");
        expect(what(file({ sha256: undefined }), file({ sha256: undefined }))).toBe("Changed: content");
        expect(what({ type: "missing" }, file())).toBe("Removed");
        expect(what(file(), { type: "missing" })).toBe("Added");
        expect(what(file())).toBe("Added");
        expect(what({ type: "link", target: "/tmp/x" }, { type: "link", target: "/x" })).toBe("Changed: target");
    });

    it("has both values where they differ", () => {
        const items = stateItems({ state: file({ mode: 0o666 }), accepted: file() });
        expect(items.find((i) => i.label === "Mode")?.value).toBe("-rw-r--r-- (644) → -rw-rw-rw- (666)");
        expect(items.find((i) => i.label === "SHA-256")?.value).toBe("aa");
        expect(stateItems({ state: { type: "missing" } })).toEqual([{ label: "File", value: "Does not exist" }]);
    });
});

describe("<FileChangesPage>", () => {
    it("accepts one change on all its hosts", async () => {
        show(<FileChangesPage />);
        expect(await screen.findByText(/The 1 on the most hosts are shown, of 5/)).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: "Accept" }));
        const dialog = await screen.findByRole("dialog", { name: "Accept /etc/sudoers on 3 hosts" });
        await userEvent.click(within(dialog).getByRole("button", { name: "Accept" }));
        await waitFor(() =>
            expect(sent("POST")).toEqual([
                { url: "/api/v1/projects/p1/inventory/file-changes/accept", body: { path: "/etc/sudoers", state_hash: "s1", note: "" } },
            ]),
        );
    });

    it("says to a viewer why nothing can be accepted", async () => {
        as.role = "viewer";
        show(<FileChangesPage />);
        expect(await screen.findByRole("button", { name: "Accept" })).toBeDisabled();
    });
});

describe("<FileWatchCard>", () => {
    it("adds a path and turns a default off", async () => {
        show(<FileWatchCard projectID="p1" />);
        const add = await screen.findByRole("button", { name: "Add path" });
        expect(screen.getByRole("checkbox", { name: /crontab/ })).not.toBeChecked();
        await userEvent.click(add);
        expect(add).toBeDisabled();
        await userEvent.type(screen.getByLabelText("Path 2"), " /opt/x ");
        await userEvent.click(screen.getByRole("checkbox", { name: /passwd/ }));
        await userEvent.click(screen.getByRole("button", { name: "Remove path 1" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() =>
            expect(sent("PUT")).toEqual([
                {
                    url: "/api/v1/projects/p1/inventory/file-watch",
                    body: { entries: [{ path: "/opt/x", severity: "high" }], disabled: ["/etc/crontab", "/etc/passwd"] },
                },
            ]),
        );
    });
});
