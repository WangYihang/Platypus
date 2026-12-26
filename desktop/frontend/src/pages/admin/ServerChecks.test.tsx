import { screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import source from "../../../../../internal/server/status_checks.go?raw";
import list from "../../../../../internal/checks/list.go?raw";
import hidden from "../../../../../internal/operations/ops_server_checks.go?raw";
import AdminNotices from "@/components/AdminNotices";
import en from "@/i18n/locales/en-US/admin.json";
import zh from "@/i18n/locales/zh-CN/admin.json";
import { type ServerCheck, getServerChecks } from "@/lib/api";
import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", () => ({ getNewVersion: vi.fn().mockResolvedValue({ version: "", security: false }), getServerChecks: vi.fn() }));
const can = vi.fn();
vi.mock("@/lib/useAccess", () => ({ useAccess: () => ({ can }) }));

import ServerChecks from "./ServerChecks";

const show = () => render(<MemoryRouter><ServerChecks /><AdminNotices /></MemoryRouter>);
const now = () => new Date().toISOString();
const database: ServerCheck = { name: "database", state: "ok", reason: { code: "database_ok", values: { backend: "SQLite" } }, as_of: now() };
const disk: ServerCheck = {
    name: "disk", about: "/data", replica: "platypus-1", state: "problem", since: "2026-01-02T03:04:00Z", as_of: now(), link: "/admin/settings",
    reason: { code: "disk_low_part", values: { free_bytes: 148 * 2 ** 20, total_bytes: 80 * 2 ** 30, largest_part: "recordings", largest_bytes: 71 * 2 ** 30 } },
    fix: { code: "disk_recordings" },
};
const backup: ServerCheck = { name: "backup", state: "unknown", reason: { code: "backup_postgres" }, fix: { code: "backup_postgres" }, link: "/admin/settings", as_of: now() };

describe("ServerChecks", () => {
    beforeEach(() => can.mockReturnValue(true));

    it.each([
        ["well", [database], 0, 0, "The server runs normally"],
        ["not known", [backup, database], 0, 1, "No problem found, 1 check is not known"],
        ["a problem", [disk, database], 1, 0, "1 problem needs attention"],
        ["both", [disk, backup, database], 1, 1, "1 problem needs attention, 1 not known"],
    ])("says %s", async (_, checks, problems, unknown, sentence) => {
        vi.mocked(getServerChecks).mockResolvedValue({ checks, problems, unknown });
        show();
        expect(screen.getByRole("heading", { name: "Checking the server…" })).toBeInTheDocument();
        expect(await screen.findByRole("heading", { name: sentence })).toBeInTheDocument();
        await waitFor(() => expect(screen.queryByRole("link", { name: "1 server problem" }) !== null).toBe(problems > 0));
        expect(screen.getAllByRole("listitem")).toHaveLength(checks.length);
    });

    it("says what is wrong, since when, and what to do", async () => {
        vi.mocked(getServerChecks).mockResolvedValue({ checks: [disk], problems: 1, unknown: 0 });
        show();
        const row = within(await screen.findByRole("listitem"));
        expect(row.getByText("Disk /data (platypus-1)")).toBeInTheDocument();
        expect(row.getByText(/148\.0 MiB free of 80\.0 GiB\. Most of it is taken by: Recordings, 71\.0 GiB\./)).toBeInTheDocument();
        expect(row.getByText(/^since 2 Jan/)).toBeInTheDocument();
        expect(row.getByRole("link", { name: "how long they are kept" })).toHaveAttribute("href", "/admin/settings");
        expect(row.getByRole("link", { name: "how to make room safely" })).toBeInTheDocument();
    });

    it.each([[30, "just now"], [12 * 60 + 47, "12m ago"], [4 * 3600 + 300, "4h ago"], [9 * 86_400 + 3600, "9d ago"]])("has one unit in the age of %i s", async (secs, age) => {
        vi.mocked(getServerChecks).mockResolvedValue({ checks: [{ ...database, as_of: new Date(Date.now() - secs * 1000).toISOString() }], problems: 0, unknown: 0 });
        show();
        expect(await screen.findByText(age)).toBeInTheDocument();
    });

    it("is not known when the server does not tell", async () => {
        vi.mocked(getServerChecks).mockRejectedValue(new Error("no"));
        show();
        expect(await screen.findByRole("link", { name: "Server status not known" })).toBeInTheDocument();
        expect(await screen.findByRole("heading", { name: "Server status not known" })).toBeInTheDocument();
    });

    it("asks nothing in the status bar for who is not an administrator", () => {
        can.mockReturnValue(false);
        vi.mocked(getServerChecks).mockClear();
        render(<MemoryRouter><AdminNotices /></MemoryRouter>);
        expect(getServerChecks).not.toHaveBeenCalled();
    });
});

// The codes of the server have words in both languages.
it.each([["en-US", en.checks], ["zh-CN", zh.checks]])("has the words of all codes in %s", (_, { reason, fix, name }) => {
    const codes = (of: RegExp) => new Set([source, list, hidden].flatMap((s) => [...s.matchAll(of)].map((m) => m[1]!)));
    const words = (group: object) => new Set(Object.keys(group).map((k) => k.replace(/_(one|other)$/, "")));
    expect([...codes(/(?:text\(|Reason\.Code = |Reason\.Code, c\.Fix(?:, c\.Since)? = \w+(?:\.\w+)?, |Reason: +(?:checks\.)?Text\{Code: )"(\w+)"/g)].filter((c) => !words(reason).has(c))).toEqual([]);
    expect([...codes(/(?:fix\(|Fix: &Text\{Code: |how(?: :=|, how :=.*,| =.*,) )"(\w+)"/g)].filter((c) => !words(fix).has(c))).toEqual([]);
    expect([...codes(/Name: "(\w+)"/g)].filter((c) => !words(name).has(c))).toEqual([]);
});
