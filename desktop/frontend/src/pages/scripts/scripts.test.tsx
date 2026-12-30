import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { beforeEach, expect, test, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

import type { BulkTask, ReadyScript, Script } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { authJSON } from "@/lib/auth";

import ReadyScriptsPage from "./ReadyScriptsPage";
import ScriptFormPage from "./ScriptFormPage";
import ScriptPage from "./ScriptPage";
import ScriptsPage from "./ScriptsPage";

const script: Script = {
    id: "s1",
    project_id: "p1",
    name: "Clean logs",
    text: "rm -rf /var/log/old",
    interpreter: "bash",
    timeout_sec: 300,
    scope: { tag: "web" },
    schedule: { every: "day", at: "03:00", time_zone: "UTC" },
    next_run_at_ms: Date.UTC(2026, 0, 2, 3),
    revision: 4,
    created_at_ms: 1,
    updated_at_ms: 2,
    updated_by: "u1",
    updated_by_name: "alice",
};

const READY: ReadyScript[] = [
    {
        id: "big",
        name: { en: "Find large files", zh: "查找大文件" },
        about: { en: "It changes nothing.", zh: "不做任何修改。" },
        systems: ["Debian 13", "Alpine 3.23"],
        text: "find /",
    },
];

const PATHS = { list: "/projects/proj/activity/scripts", one: "/projects/proj/activity/scripts/s1" };

let sent: { method: string; path: string; body: unknown }[];

/** Opens a page of a server that has one script. save answers what changes something. */
function show(path: string, over: Partial<Script> = {}, save: () => unknown = () => ({ ...script, id: "s2" })) {
    sent = [];
    vi.mocked(authJSON).mockImplementation(async (url: string, init?: RequestInit) => {
        if (init?.method) {
            sent.push({ method: init.method, path: url.replace("/api/v1/projects/p1", ""), body: JSON.parse(typeof init.body === "string" ? init.body : "null") });
            return save();
        }
        const one = { ...script, ...over };
        if (url.includes("/ready_scripts")) return { scripts: READY };
        if (url.includes("/script_hosts")) return { hosts: 3, left_out: 1, look_only: 2 };
        if (url.includes("/bulk_tasks")) return { tasks: [] };
        if (url.includes("/scripts?")) return { scripts: [one] };
        if (url.includes("/scripts/")) return one;
        return { tag: [] };
    });
    renderWithQueryClient(
        <MemoryRouter initialEntries={[path]}>
            <Routes>
                <Route path={PATHS.list} element={<ScriptsPage />} />
                <Route path={`${PATHS.list}/ready`} element={<ReadyScriptsPage />} />
                <Route path={`${PATHS.list}/new`} element={<ScriptFormPage />} />
                <Route path={`${PATHS.list}/:scriptId`} element={<ScriptPage />} />
                <Route path={`${PATHS.list}/:scriptId/edit`} element={<ScriptFormPage />} />
                <Route path="*" element={<p>somewhere else</p>} />
            </Routes>
        </MemoryRouter>,
    );
}

beforeEach(() => vi.clearAllMocks());

test("a schedule that stopped says whose right is gone", async () => {
    show(PATHS.list, { stopped_at_ms: 5, next_run_at_ms: 0 });
    expect(await screen.findByText("It no longer runs by itself")).toBeInTheDocument();
    expect(screen.getByText("alice may no longer run commands")).toBeInTheDocument();
    expect(screen.queryByText(/Every day/)).toBeNull();
});

test("a run by hand asks for the number of hosts and sends the revision on the page", async () => {
    show(PATHS.one, {}, () => ({ id: "t1" }) as BulkTask);
    await userEvent.click(await screen.findByRole("button", { name: "Run now…" }));
    const run = await screen.findByRole("button", { name: "Run on 3 hosts" });
    expect(screen.getByTestId("script-hosts")).toHaveTextContent("3 hosts now. 1 Windows host does not run it.");
    expect(run).toBeDisabled();
    await userEvent.type(screen.getByRole("textbox"), "3");
    await userEvent.click(run);
    expect(await screen.findByText("somewhere else")).toBeInTheDocument();
    expect(sent).toEqual([{ method: "POST", path: "/scripts/s1/run", body: { revision: 4 } }]);
});

test("a run that was left out is said", async () => {
    show(PATHS.one, { skipped: "overlap", skipped_at_ms: Date.UTC(2026, 0, 1, 3) });
    expect(await screen.findByText("The run before it had not ended.")).toBeInTheDocument();
});

test("saving an outdated script keeps what was typed and says why", async () => {
    show(`${PATHS.one}/edit`, {}, () => {
        throw new ApiError(409, `{"error":"changed"}`);
    });
    const text = await screen.findByLabelText(/^Text/);
    await userEvent.type(text, " x");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    expect(await screen.findByText(/Someone else saved this script meanwhile/)).toBeInTheDocument();
    expect(text).toHaveValue("rm -rf /var/log/old x");
    expect(sent[0]).toMatchObject({ method: "PATCH", path: "/scripts/s1", body: { revision: 4, text: "rm -rf /var/log/old x", schedule: script.schedule } });
});

test("a script that is set to run on new hosts says so and is saved with that", async () => {
    show(`${PATHS.one}/edit`, { schedule: undefined, next_run_at_ms: 0 });
    await userEvent.click(await screen.findByRole("checkbox", { name: "Also run it once on each new host" }));
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ method: "PATCH", body: { schedule: {}, new_hosts: true } });
});

test("a copy runs only by hand at first", async () => {
    show(`${PATHS.list}/new?from=s1`, { new_hosts: true });
    expect(await screen.findByLabelText(/^Name/)).toHaveValue("Clean logs (copy)");
    await userEvent.click(screen.getByRole("button", { name: "Save" }));
    await waitFor(() => expect(sent).toHaveLength(1));
    expect(sent[0]).toMatchObject({ method: "POST", path: "/scripts", body: { text: script.text, scope: script.scope, schedule: {}, new_hosts: false } });
});

test("one click copies a ready-made script, which does not run by itself", async () => {
    show(`${PATHS.list}/ready`);
    expect(await screen.findByText("Tried in containers of Debian 13 and Alpine 3.23.")).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "Add “Find large files”" }));
    expect(await screen.findByRole("heading", { name: "Clean logs" })).toBeInTheDocument(); // the page of the script
    expect(sent).toEqual([
        {
            method: "POST",
            path: "/scripts",
            body: { name: "Find large files", text: "find /", interpreter: "sh", timeout_sec: 300, scope: {}, schedule: {}, new_hosts: false },
        },
    ]);
});

test("whoever sees only some hosts runs scripts, but saves none", async () => {
    show(PATHS.one);
    const answer = vi.mocked(authJSON).getMockImplementation()!;
    vi.mocked(authJSON).mockImplementation(async (url, init) => (url.includes("/account/access") ? { permissions: [], host_tags: ["role=web"] } : answer(url, init)));
    expect(await screen.findByRole("button", { name: "Run now…" })).toBeEnabled();
    await waitFor(() => expect(screen.queryByRole("button", { name: "Delete" })).toBeNull());
    expect(screen.queryByRole("link", { name: "Edit" })).toBeNull();
});
