import { fireEvent, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { describe, expect, it, vi } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import type { HostBackups } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import BackupsView from "./BackupsView";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

const access = vi.hoisted(() => ({ may: true }));
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can: () => access.may }) }));

const check = { max_age_sec: 48 * 3600, updated_at_unix: 1 };
const BACKUPS: HostBackups["backups"] = [
    {
        check: { ...check, id: "c1", name: "Files", path: "/b/*" }, state: "good",
        result: { target: "/b/*", state: "good", since_unix: 1, newest_unix: 1_700_000_000, matched: 1234, files: [{ path: "/b/new", size: 5 * 1024, mtime_unix: 1_700_000_000 }] },
    },
    { check: { ...check, id: "c2", name: "New", path: "/n/*" } },
    {
        check: { ...check, id: "c3", name: "Job", unit: "backup.timer" }, state: "problem",
        result: { target: "backup.timer", state: "problem", since_unix: 1, problem: "backup_old", title: "Backup too old", description: "It is older than the check allows.", detail: "The last good run was long ago.", newest_unix: 1_600_000_000 },
    },
];

function show(backups: HostBackups["backups"]) {
    vi.mocked(authJSON).mockImplementation((path) => {
        if (path.endsWith("/backups")) return Promise.resolve({ collected: true, backups, policy_mode: "full" });
        if (path.includes("/backups/")) return Promise.resolve({ files: [{ path: "/b/gone", size: 1024, made_at_unix: 1_690_000_000 }] });
        return Promise.resolve({ online: true, schedule_interval_seconds: 3600, kinds: [], reads: [], actions: [], hosts: [], tag: [] });
    });
    const host = { host: {}, access: accessAs("viewer"), live: true, installed: null } as unknown as HostContextValue;
    return renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider value={host}>
                <BackupsView projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="com.platypus.sys-files-read" active />
            </HostContextProvider>
        </MemoryRouter>,
    );
}

describe("BackupsView", () => {
    it("has the problem first, and calls nothing good that was not looked at", async () => {
        show(BACKUPS);
        const rows = await screen.findAllByRole("button", { expanded: false });
        expect(rows.map((r) => r.textContent)).toEqual([
            expect.stringMatching(/^ProblemJobBackup too oldLast good run: /),
            expect.stringMatching(/^Not looked at yetNew/),
            expect.stringMatching(/^GoodFilesNewest: .*, 5\.0 KiB$/),
        ]);
        expect(screen.getByText(/not that it can be restored/)).toBeInTheDocument();
        fireEvent.click(nth(rows, 0));
        expect(screen.getByText("The last good run was long ago.")).toBeInTheDocument();
        expect(screen.getByText(/older than the check allows/)).toBeInTheDocument();
        fireEvent.click(nth(rows, 2));
        expect(await screen.findByText("/b/gone")).toBeInTheDocument();
        expect(screen.getByText("1,234")).toBeInTheDocument();
    });

    it("says without a check that nothing is known, and who may add one", async () => {
        show([]);
        expect(await screen.findByText("No backup check applies to this host")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "All checks of the project" })).toHaveAttribute("href", "/projects/prod/inventory/backups");
        expect(screen.getByRole("button", { name: "Add check" })).toBeInTheDocument();
        access.may = false;
        show([]);
        await screen.findAllByText("No backup check applies to this host");
        expect(screen.getAllByRole("button", { name: "Add check" })).toHaveLength(1);
    });

    it("is there in Chinese", async () => {
        await loadTexts("backups", "findings", "problems");
        await setLanguage("zh-CN");
        show(BACKUPS);
        expect(await screen.findByText("备份过旧")).toBeInTheDocument();
        expect(screen.getByText(/不代表能恢复/)).toBeInTheDocument();
        await setLanguage("en-US");
    });
});
