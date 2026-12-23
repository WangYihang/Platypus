import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { BackupCheckView, BackupChecks } from "@/lib/api";
import { authFetch, authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import BackupsPage from "./BackupsPage";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn(), authFetch: vi.fn() }));

const DUMP: BackupCheckView = {
    id: "c1", name: "Dump", path: "/backup/*.gz", tag: "role=db", max_age_sec: 26 * 3600, min_size: 1 << 20, updated_at_unix: 1, hosts: 3,
    states: { problem: 1, good: 2 },
};
const REPO: BackupCheckView = { ...DUMP, id: "c2", name: "Repository", path: "/srv/r/snapshots/*", tag: "", min_size: 0, age_only: true, states: { good: 3 } };

let saved: { path: string; method?: string; body: unknown }[];

function show(checks: BackupCheckView[], over: Partial<BackupChecks> = {}, hosts = ["db-01", "db-02"]) {
    vi.mocked(authJSON).mockImplementation((path, init) => {
        if (init?.body) {
            saved.push({ path, method: init.method, body: JSON.parse(init.body as string) });
            return Promise.resolve({});
        }
        if (path.endsWith("/hosts")) {
            return Promise.resolve({
                hosts: [
                    { host_id: "h1", hostname: "db-01", state: "problem", result: { target: "x", problem: "backup_old", title: "Backup too old", newest_unix: 1_700_000_000 } },
                    { host_id: "h2", hostname: "db-02", state: "unchecked", result: { target: "x", why: "plugin" } },
                    { host_id: "h3", hostname: "db-03" },
                ],
            });
        }
        if (path.includes("check-preview")) return Promise.resolve({ hosts_total: hosts.length, hosts: hosts.slice(0, 20).map((h) => ({ host_id: h, hostname: h })) });
        if (path.endsWith("/backup-checks")) return Promise.resolve({ checks, max_checks: 50, can_edit: true, ...over });
        return Promise.resolve({ tag: [] });
    });
    return renderWithQueryClient(
        <MemoryRouter>
            <BackupsPage />
        </MemoryRouter>,
    );
}

const dialog = async () => within(await screen.findByRole("dialog"));

describe("BackupsPage", () => {
    beforeEach(() => {
        saved = [];
        vi.mocked(authFetch).mockReset().mockResolvedValue(new Response());
    });

    it("explains itself without checks, and offers one only to who may add it", async () => {
        const { unmount } = show([]);
        expect(await screen.findByText(/no password is asked for.*not that it can be restored/)).toBeInTheDocument();
        expect(screen.getByRole("button", { name: "Add check" })).toBeInTheDocument();
        unmount();
        show([], { can_edit: false });
        expect(await screen.findByText(/permission inventory:policy/)).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Add check" })).toBeNull();
    });

    it("has what needs attention first, and says how it is on each host", async () => {
        show([REPO, DUMP]);
        const rows = await screen.findAllByRole("button", { expanded: false });
        expect(rows.map((r) => r.textContent)).toEqual([expect.stringMatching(/^Dump.*Problem: 1Good: 2$/), expect.stringMatching(/^Repository.*Good: 3$/)]);
        expect(screen.getByText(/not that it can be restored/)).toBeInTheDocument();
        fireEvent.click(nth(rows, 0));
        const hosts = await screen.findByRole("region", { name: "Hosts" });
        expect(within(hosts).getAllByRole("listitem").map((l) => l.textContent)).toEqual([
            expect.stringMatching(/^Problemdb-01Backup too oldNewest: /),
            expect.stringMatching(/^Not checkeddb-02The plugin sys-files-read is missing or older than 1\.2\.0\. Update it/),
            expect.stringMatching(/^Not looked at yetdb-03/),
        ]);
        expect(within(hosts).getByRole("link", { name: "db-01" })).toHaveAttribute("href", "/projects/prod/hosts/h1/backups");
        expect(screen.getByText("3 hosts with the tag role=db")).toBeInTheDocument();
        expect(screen.getByText("26 hours")).toBeInTheDocument();
    });

    it("says which hosts a new check applies to before it is saved", async () => {
        show([], {}, ["a", "b", "c", "d", "e", "f", "g"]);
        fireEvent.click(await screen.findByRole("button", { name: "Add check" }));
        const d = await dialog();
        expect(await d.findByText("Applies to 7 hosts: a, b, c, d, e and 2 more")).toBeInTheDocument();
        expect(d.getByRole("button", { name: "Save check" })).toBeDisabled();
        fireEvent.change(d.getByLabelText(/^Name/), { target: { value: " Dump " } });
        fireEvent.change(d.getByLabelText(/^Path/), { target: { value: "/backup/*" } });
        fireEvent.change(d.getByLabelText("Minimum size"), { target: { value: "1.5" } });
        fireEvent.change(d.getByLabelText("Only hosts with the tag"), { target: { value: "role=db" } });
        await waitFor(() => expect(vi.mocked(authJSON).mock.calls.map(([p]) => p)).toContainEqual(expect.stringMatching(/preview\?tag=role%3Ddb$/)));
        fireEvent.click(d.getByRole("button", { name: "Save check" }));
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        expect(saved).toEqual([
            {
                path: "/api/v1/projects/p1/inventory/backup-checks", method: "POST",
                body: { name: "Dump", tag: "role=db", max_age_sec: 26 * 3600, path: "/backup/*", age_only: false, min_size: 1.5 * 2 ** 20 },
            },
        ]);
    });

    it("warns when no host has the tag", async () => {
        show([], {}, []);
        fireEvent.click(await screen.findByRole("button", { name: "Add check" }));
        expect(await (await dialog()).findByText(/No host has this tag now/)).toBeInTheDocument();
    });

    it("changes a check without rounding it, and deletes it after a question", async () => {
        show([REPO]);
        fireEvent.click(await screen.findByRole("button", { name: /Repository/ }));
        fireEvent.click(screen.getByRole("button", { name: "Edit" }));
        const d = await dialog();
        expect(d.getByText(/adds a small file to its directory snapshots/)).toBeInTheDocument();
        fireEvent.click(d.getByRole("button", { name: "Save check" }));
        await waitFor(() => expect(saved).toHaveLength(1));
        expect(saved[0]).toEqual({
            path: "/api/v1/projects/p1/inventory/backup-checks/c2", method: "PUT",
            body: { name: "Repository", tag: "", max_age_sec: 26 * 3600, path: REPO.path, age_only: true, min_size: 0 },
        });
        await waitFor(() => expect(screen.queryByRole("dialog")).toBeNull());
        fireEvent.click(screen.getByRole("button", { name: "Delete" }));
        expect(authFetch).not.toHaveBeenCalled();
        fireEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Delete" }));
        await waitFor(() => expect(authFetch).toHaveBeenCalledWith("/api/v1/projects/p1/inventory/backup-checks/c2", { method: "DELETE" }));
    });
});
