import { useSyncExternalStore } from "react";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Link, MemoryRouter } from "react-router-dom";
import { toast } from "sonner";

import type { Host } from "@/lib/api";
import type { HostLogEntry, HostLogsQuery } from "@/lib/api/hostLogs";
import { nth } from "@/lib/list";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const host = (over: Partial<Host> = {}): Host => ({
    id: "h1",
    project_id: "p1",
    hostname: "web-1",
    fingerprint: "f",
    fingerprint_fallback: false,
    forwards_ports: false,
    serves_ssh: false,
    takes_files: false,
    look_only: false,
    first_seen_at: "2026-01-01T00:00:00Z",
    last_seen_at: "2026-01-01T00:00:00Z",
    online: true,
    approval_status: "approved",
    agent_id: "a1",
    os: "linux",
    ...over,
});

const state = vi.hoisted(() => ({ role: "admin" as string | string[], hosts: [] as unknown[], server: "s1", line: "connected", onLine: new Set<() => void>(), preparation: undefined as unknown, logs: undefined as unknown as (q: HostLogsQuery) => unknown }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: vi.fn((_: string, id: string) => Promise.resolve(state.hosts.find((h) => (h as Host).id === id) ?? state.hosts[0])),
    listHostPage: vi.fn(() => Promise.resolve({ items: state.hosts, total: state.hosts.length })),
    listProjectMembers: vi.fn(() => Promise.resolve([{ user_id: "u1", role: state.role }])),
    getPreparation: vi.fn(() => Promise.resolve(state.preparation)),
    listPreparations: vi.fn(() => Promise.resolve([{ host_id: "h2", name: "db-1", round: {} }])),
    listRecordings: vi.fn().mockResolvedValue({ items: [], total: 0, recording_enabled: true }),
}));
vi.mock("@/lib/api/hostLogs", () => ({ hostLogs: vi.fn((_p: string, _h: string, q: HostLogsQuery) => Promise.resolve(state.logs(q))) }));
vi.mock("@/lib/api/agents/plugins", () => ({ listPlugins: vi.fn(() => Promise.resolve([{ id: "com.platypus.sys-info", enabled: true }])), listPluginReports: vi.fn() }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(state.role as never) };
});
vi.mock("@/lib/auth", async (original) => ({
    ...(await original<typeof import("@/lib/auth")>()),
    getSessionUser: () => ({ id: "u1", username: "ada", role: state.role }),
}));
vi.mock("@/lib/servers", async (original) => ({
    ...(await original<typeof import("@/lib/servers")>()),
    getActiveServerId: () => state.server,
}));
vi.mock("@/layout/server-switcher/hooks", async (original) => ({
    ...(await original<object>()),
    useConnectionState: () => useSyncExternalStore((fn) => (state.onLine.add(fn), () => state.onLine.delete(fn)), () => state.line),
}));
vi.mock("@/layout/ProjectShell", () => {
    const project = { id: "p1", slug: "x", name: "X" };
    return { useShell: () => ({ project, projects: [project] }) };
});

const OpenTerminal = vi.fn();
const LeaveTerminal = vi.fn();
const AttachTerminal = vi.fn();
const TakeTerminal = vi.fn();
const SendTerminalInput = vi.fn();
vi.mock("@/platform/App.web", () => ({
    OpenTerminal: (...args: unknown[]) => OpenTerminal(...args),
    LeaveTerminal: (...args: unknown[]) => LeaveTerminal(...args),
    AttachTerminal: (...args: unknown[]) => AttachTerminal(...args),
    TakeTerminal: (...args: unknown[]) => TakeTerminal(...args),
    ResizeTerminal: () => Promise.resolve(),
    SendTerminalInput: (...args: unknown[]) => SendTerminalInput(...args),
}));
vi.mock("@/lib/api/terminals", () => ({ listTerminals: vi.fn(), closeTerminal: vi.fn() }));
// What the terminals listen to, so a test can play the server.
const events = new Map<string, (...args: unknown[]) => void>();
vi.mock("@/platform/runtime.web", () => ({
    EventsOn: (name: string, fn: (...args: unknown[]) => void) => {
        events.set(name, fn);
        return () => {};
    },
    EventsOff: () => {},
}));

import { type KeptTerminal, closeTerminal, listTerminals } from "@/lib/api/terminals";
import { rememberShell, rememberedShell } from "@/lib/terminalShells";

import { START, milestone, plugin, preparation } from "@/preparation/testing";

import TerminalDock from "./TerminalDock";
import { useTerminals } from "./terminals";

function renderDock(path = "/projects/x/hosts/h1/info") {
    return renderWithQueryClient(
        <MemoryRouter initialEntries={[path]}>
            <Link to="/projects/x/overview">leave</Link>
            <Link to="/projects/x/hosts/h2/info">other host</Link>
            <main id="main" tabIndex={-1} />
            <TerminalDock />
        </MemoryRouter>,
    );
}
const wrote = (more: Partial<HostLogEntry> = {}): HostLogEntry => ({ time: new Date(START + 1000).toISOString(), level: "warn", source: "plugin", message: "cannot read /etc/shadow", ...more });
const logs = (entries: HostLogEntry[], over: object = {}) => ({ entries, counts: { "org.db": 1 }, since: new Date(START).toISOString(), forwarding: { supported: true, streaming: true, level: "warn", ...over } });
const dock = () => screen.queryByTestId("terminal-dock");
const open = (over?: Partial<Host>) => act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(over) }));
const started = async (term: string, shell: string) => {
    await waitFor(() => expect(events.has(`terminal:shell:${term}`)).toBe(true));
    act(() => events.get(`terminal:shell:${term}`)?.(shell));
};
const press = (init: KeyboardEventInit, target: Element = document.body) => fireEvent.keyDown(target, init);

beforeEach(() => {
    localStorage.clear();
    events.clear();
    state.role = "admin";
    state.line = "connected";
    state.hosts = [host()];
    state.preparation = preparation({ state: "none" });
    state.logs = () => logs([]);
    let n = 0;
    OpenTerminal.mockReset().mockImplementation(() => Promise.resolve(`t${++n}`));
    LeaveTerminal.mockReset().mockResolvedValue(undefined);
    AttachTerminal.mockReset().mockImplementation(() => Promise.resolve(`t${++n}`));
    vi.mocked(listTerminals).mockReset().mockResolvedValue([]);
    vi.mocked(closeTerminal).mockReset().mockResolvedValue(undefined);
    sessionStorage.clear();
    SendTerminalInput.mockReset().mockResolvedValue(undefined);
    useTerminals.getState().closeAll();
});

describe("<TerminalDock>", () => {
    it("is a closed bar on a host's page and absent elsewhere", async () => {
        const { unmount } = renderDock();
        expect(await screen.findByText("No open sessions")).toBeInTheDocument();
        expect(dock()).toHaveAttribute("data-open", "false");
        unmount();
        renderDock("/projects/x/overview");
        await act(async () => {});
        expect(dock()).toBeNull();
    });

    it("is not offered to a viewer, nor for a host that waits for approval", async () => {
        state.role = "viewer";
        const { unmount } = renderDock();
        await act(async () => {});
        expect(dock()).toBeNull();
        unmount();
        state.role = "operator";
        state.hosts = [host({ approval_status: "pending", online: false })];
        renderDock();
        await act(async () => {});
        expect(dock()).toBeNull();
    });

    it("opens empty without starting a shell, by key or by click", async () => {
        renderDock();
        await screen.findByText("No open sessions");
        press({ key: "`", ctrlKey: true });
        expect(dock()).toHaveAttribute("data-open", "true");
        expect(OpenTerminal).not.toHaveBeenCalled();
        press({ key: "`", ctrlKey: true });
        expect(dock()).toHaveAttribute("data-open", "false");
        await userEvent.click(screen.getByRole("button", { name: "Expand the panel" }));
        expect(OpenTerminal).not.toHaveBeenCalled();

        await userEvent.click(await screen.findByRole("button", { name: "Open terminal on web-1" }));
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(1));
    });

    it("takes only its own key from the page and the shell", async () => {
        renderDock();
        await screen.findByText("No open sessions");
        const seen = vi.fn();
        document.body.addEventListener("keydown", seen);
        for (const key of [
            { key: "`" },
            { key: "`", metaKey: true },
            { key: "`", ctrlKey: true, altKey: true },
            { key: "^", ctrlKey: true, code: "Backquote" },
            { key: "k", ctrlKey: true },
            { key: "c", ctrlKey: true },
        ]) {
            press(key);
        }
        expect(seen).toHaveBeenCalledTimes(6);
        expect(dock()).toHaveAttribute("data-open", "false");
        press({ key: "`", ctrlKey: true });
        expect(seen).toHaveBeenCalledTimes(6);
        expect(dock()).toHaveAttribute("data-open", "true");
        document.body.removeEventListener("keydown", seen);
    });

    it("keeps every terminal running through navigation and collapsing", async () => {
        const { container } = renderDock();
        open();
        open({ id: "h2", hostname: "db-1", agent_id: "a2" });
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(2));
        const before = [...container.querySelectorAll(".xterm")];
        expect(before).toHaveLength(2);
        fireEvent.click(screen.getByText("leave"));
        press({ key: "`", ctrlKey: true });
        expect(dock()).toHaveAttribute("data-open", "false");
        expect(within(screen.getByRole("tablist", { name: "Terminals" })).getAllByRole("tab")).toHaveLength(2);
        press({ key: "`", ctrlKey: true });
        expect([...container.querySelectorAll(".xterm")]).toEqual(before);
        expect(LeaveTerminal).not.toHaveBeenCalled();
        expect(OpenTerminal).toHaveBeenCalledTimes(2);
    });

    it("keeps the tab of a terminal that a restart ended, for a new one once the server is back", async () => {
        const line = (is: string) =>
            act(() => {
                state.line = is;
                for (const fn of state.onLine) fn();
            });
        renderDock();
        open();
        await started("t1", "/bin/bash");
        line("disconnected");
        act(() => events.get("terminal:closed:t1")?.("connection_moved"));
        const strip = screen.getByRole("status");
        expect(strip).toHaveTextContent("The server restarted, which ended this terminal. You can open a new one once the server and the host are back.");
        const again = within(strip).getByRole("button", { name: "Open a new terminal" });
        expect(again).toBeDisabled();
        line("connected");
        expect(strip).not.toHaveTextContent("once the server");

        fireEvent.click(again);
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(2));
        expect(screen.getAllByRole("tab", { name: /web-1/ })).toHaveLength(1);
        expect(screen.queryByRole("status")).toBeNull();
        // This one breaks without a word, and has nothing to ask about when it is closed.
        await started("t2", "/bin/bash");
        act(() => events.get("terminal:closed:t2")?.("connection_lost"));
        expect(screen.getByRole("status")).toHaveTextContent("The terminal ended while the connection was lost.");
        await userEvent.click(screen.getByRole("button", { name: "Close terminal web-1" }));
        expect(useTerminals.getState().shells).toHaveLength(0);
    });

    it("offers no new terminal to somebody whose right was taken away meanwhile", async () => {
        renderDock();
        open();
        await started("t1", "/bin/bash");
        state.role = "viewer";
        act(() => events.get("terminal:closed:t1")?.("connection_moved"));
        const strip = screen.getByRole("status");
        expect(strip).toHaveTextContent(/ended this terminal\. You cannot open a new one\. You need .*permission/);
        expect(within(strip).queryByRole("button")).toBeNull();
        expect(OpenTerminal).toHaveBeenCalledOnce();
    });

    it("offers another try when a terminal did not open, and closes the tab of one that ended by itself", async () => {
        OpenTerminal.mockRejectedValueOnce(new Error("no server"));
        renderDock();
        open();
        fireEvent.click(await screen.findByRole("button", { name: "Open a new terminal" }));
        await started("t1", "/bin/bash");
        act(() => events.get("terminal:closed:t1")?.(""));
        expect(useTerminals.getState().shells).toHaveLength(0);
    });

    it("asks before it closes a running shell, and closes when the last one goes", async () => {
        renderDock();
        open();
        await started("t1", "/bin/bash");
        expect(await screen.findByText("bash")).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: "Close terminal web-1" }));
        const dialog = await screen.findByRole("alertdialog");
        expect(LeaveTerminal).not.toHaveBeenCalled();
        await userEvent.click(within(dialog).getByRole("button", { name: "Close terminal" }));
        await waitFor(() => expect(LeaveTerminal).toHaveBeenCalledWith("t1"));
        expect(dock()).toHaveAttribute("data-open", "false");
        expect(await screen.findByText("No open sessions")).toBeInTheDocument();
    });

    it.each([
        ["on", "This session is recorded, with all you type"],
        ["off", "This session is not recorded: recording is turned off"],
        ["failed", "This session is not recorded: the server cannot write the recording"],
        [undefined, "This session is recorded, with all you type"], // an older server: the setting
    ])("says whether the session is recorded: %s", async (recording, text) => {
        renderDock();
        open();
        await waitFor(() => expect(events.has("terminal:recording:t1")).toBe(true));
        expect(screen.queryByText(/This session is/)).toBeNull();
        await started("t1", "/bin/bash");
        if (recording) act(() => events.get("terminal:recording:t1")?.(recording));
        expect(await screen.findByText(text)).toBeInTheDocument();
    });

    it("says as which user of the host a terminal runs", async () => {
        renderDock();
        open();
        await waitFor(() => expect(events.has("terminal:hostUser:t1")).toBe(true));
        await started("t1", "/bin/bash");
        act(() => events.get("terminal:hostUser:t1")?.("deploy"));
        expect(await screen.findByTitle(/Runs as the user deploy of the host/)).toHaveTextContent("deploy");
    });

    it("numbers the terminals of a host and never twice the same", async () => {
        renderDock();
        open();
        open();
        open();
        const labels = () => useTerminals.getState().shells.map((s) => s.label);
        expect(labels()).toEqual(["web-1", "web-1 (2)", "web-1 (3)"]);
        act(() => useTerminals.getState().closeShell(nth(useTerminals.getState().shells, 1).id));
        open();
        expect(labels()).toEqual(["web-1", "web-1 (3)", "web-1 (2)"]);
    });

    it("changes height by key and remembers it", async () => {
        renderDock();
        open();
        const seam = await screen.findByRole("separator", { name: "Terminal height" });
        const before = Number(seam.getAttribute("aria-valuenow"));
        fireEvent.keyDown(seam, { key: "ArrowUp" });
        expect(Number(seam.getAttribute("aria-valuenow"))).toBeGreaterThan(before);
        expect(localStorage.getItem("platypus.pref.terminal.dockHeight")).toBe(seam.getAttribute("aria-valuenow"));
    });

    const typed = () => SendTerminalInput.mock.calls.map(([, bytes]) => new TextDecoder().decode(new Uint8Array(bytes as number[])));

    it("goes to its directory once, in the words of the shell that started", async () => {
        renderDock();
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host({ os: "windows" }), initialDir: "C:\\a & b" }));
        await waitFor(() => expect(events.has("terminal:shell:t1")).toBe(true));
        expect(typed()).toEqual([]);
        // The default has no PowerShell here.
        await started("t1", "cmd.exe");
        await started("t1", "cmd.exe");
        expect(typed()).toEqual(['cd /d "C:\\a & b"\r']);
    });

    // Fires what xterm gets from the browser for a paste.
    const paste = (text: string, n = 0) =>
        fireEvent.paste(nth([...document.querySelectorAll(".xterm-helper-textarea")], n), { clipboardData: { getData: () => text } });

    it("sends what was typed before the connection, once there is one", async () => {
        let connect = (_id: string) => {};
        OpenTerminal.mockImplementationOnce(() => new Promise<string>((resolve) => (connect = resolve)));
        renderDock();
        open();
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalled());
        paste("first ");
        paste("second");
        expect(typed()).toEqual([]);
        await act(async () => connect("t1"));
        expect(typed()).toEqual(["first ", "second"]);
        await started("t1", "/bin/bash");
        paste("third");
        expect(typed()).toEqual(["first ", "second", "third"]);
    });

    it("goes to its directory before it sends what was typed", async () => {
        renderDock();
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(), initialDir: "/srv" }));
        await waitFor(() => expect(events.has("terminal:shell:t1")).toBe(true));
        paste("ls");
        expect(typed()).toEqual([]);
        await started("t1", "/bin/bash");
        expect(typed()).toEqual([expect.stringContaining("/srv"), "ls"]);
    });

    it("does not wait for a server that never names the shell", async () => {
        renderDock();
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(), initialDir: "/srv" }));
        await waitFor(() => expect(events.has("terminal:output:t1")).toBe(true));
        paste("ls");
        act(() => events.get("terminal:output:t1")?.(btoa("$ ")));
        expect(typed()).toEqual(["ls"]);
    });

    it("sends nothing that was typed for a connection that failed, or a terminal that was closed", async () => {
        let fail = (_err: Error) => {};
        let connect = (_id: string) => {};
        OpenTerminal.mockImplementationOnce(() => new Promise<string>((_, reject) => (fail = reject)));
        OpenTerminal.mockImplementationOnce(() => new Promise<string>((resolve) => (connect = resolve)));
        renderDock();
        open();
        open();
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(2));
        paste("for the failed one", 0);
        paste("for the closed one", 1);
        await act(async () => fail(new Error("no connection")));
        act(() => useTerminals.getState().closeShell(nth(useTerminals.getState().shells, 1).id));
        await act(async () => connect("t2"));
        expect(LeaveTerminal).toHaveBeenCalledWith("t2");
        open();
        await started("t1", "/bin/bash");
        paste("for the new one", 1);
        expect(typed()).toEqual(["for the new one"]);
    });

    it("types nothing for a directory whose name cannot be typed, and says so", async () => {
        const warning = vi.spyOn(toast, "warning");
        renderDock();
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(), initialDir: "/tmp/a\x15id #" }));
        await started("t1", "/bin/bash");
        expect(typed()).toEqual([]);
        expect(warning.mock.calls).toEqual([
            ["The terminal opened in its usual folder: the name of this folder has characters that cannot be typed into bash."],
        ]);
    });

    it("ends every shell when it goes away, so none starts again by itself", async () => {
        const { unmount } = renderDock();
        open();
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(1));
        unmount();
        expect(useTerminals.getState().shells).toEqual([]);
    });
});

describe("a terminal that goes on without the page (#695)", () => {
    const kept = (id: string, more: Partial<KeptTerminal> = {}): KeptTerminal => ({ id, project_id: "p1", host_id: "h1", host: "web-1", mine: false, shell: "/bin/bash", started_at_ms: 1, ...more });
    const tab = (name: RegExp) => screen.findByRole("tab", { name });

    it("is a tab, and is attached to when somebody opens it", async () => {
        state.hosts = [host(), host({ id: "h2", hostname: "db-1" })];
        vi.mocked(listTerminals).mockResolvedValue([kept("k1"), kept("k2", { host_id: "h2", container_id: "c1", container: "redis" })]);
        renderDock("/projects/x/overview");
        await tab(/web-1/);
        expect(dock()).toHaveAttribute("data-open", "false");
        await userEvent.click(await tab(/redis · db-1/));
        await waitFor(() => expect(AttachTerminal).toHaveBeenCalledWith("p1", "k2", true));
        expect(AttachTerminal).toHaveBeenCalledOnce();
        expect(OpenTerminal).not.toHaveBeenCalled();
        await waitFor(() => expect(sessionStorage.getItem("platypus.terminal")).toContain("k2"));
    });

    it("is in front again after a reload, without taking it from another device", async () => {
        sessionStorage.setItem("platypus.terminal", JSON.stringify({ terminal: "k2", maximized: true }));
        vi.mocked(listTerminals).mockResolvedValue([kept("k1"), kept("k2")]);
        renderDock("/projects/x/overview");
        await waitFor(() => expect(AttachTerminal).toHaveBeenCalledWith("p1", "k2", false));
        expect(dock()).toHaveAttribute("data-open", "true");

        await waitFor(() => expect(events.has("terminal:elsewhere:t1")).toBe(true));
        act(() => events.get("terminal:elsewhere:t1")?.());
        expect(screen.getByRole("status")).toHaveTextContent("This terminal is open on another device");
        await userEvent.click(screen.getByRole("button", { name: "Continue here" }));
        expect(TakeTerminal).toHaveBeenCalledWith("t1");
        act(() => events.get("terminal:back:t1")?.());
        expect(screen.queryByRole("status")).toBeNull();
    });

    it("ends with the x, and its tab comes back if it did not", async () => {
        vi.mocked(closeTerminal).mockRejectedValueOnce(new Error("no connection"));
        vi.mocked(listTerminals).mockResolvedValue([kept("k1")]);
        renderDock("/projects/x/overview");
        await userEvent.click(await screen.findByRole("button", { name: "Close terminal web-1" }));
        await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Close terminal" }));
        expect(closeTerminal).toHaveBeenCalledWith("p1", "k1");
        await waitFor(() => expect(listTerminals).toHaveBeenCalledTimes(2));
        await tab(/web-1/);
    });
});

describe("the log in the dock (#677)", () => {
    const tab = (name: string) => screen.getByRole("tab", { name });
    const lines = () => [...document.querySelectorAll("[data-line]")].map((l) => l.textContent);

    it("is that of the page's host, without a choice, and follows the page", async () => {
        state.hosts = [host(), host({ id: "h2", hostname: "db-1" })];
        state.preparation = preparation({ state: "done", plugins: [plugin("com.platypus.sys-files-read")] });
        renderDock();
        await screen.findByText("No open sessions");
        await userEvent.click(tab("Log"));
        await screen.findByRole("log", { name: "Log of web-1" });
        expect(lines()).toHaveLength(3);
        expect(lines()[2]).toMatch(/Installed.*1\.0\.0.*Files.*0\.2s/);
        expect(screen.queryByRole("combobox", { name: "Host" })).toBeNull();
        fireEvent.click(screen.getByText("other host"));
        expect(await screen.findByRole("log", { name: "Log of db-1" })).toBeInTheDocument();
        // Only where the panel covers the page does it name the host.
        expect(screen.queryByText("db-1")).toBeNull();
        await userEvent.click(screen.getByRole("button", { name: "Maximize the panel" }));
        expect(screen.getByText("db-1")).toBeInTheDocument();
    });

    it("has a choice of the host on other pages, first the one seen last", async () => {
        state.preparation = preparation({ state: "done" });
        renderDock();
        await screen.findByText("No open sessions");
        fireEvent.click(screen.getByText("leave"));
        await userEvent.click(tab("Log"));
        expect(await screen.findByRole("log", { name: "Log of web-1" })).toBeInTheDocument();
        await userEvent.click(screen.getByRole("combobox", { name: "Host" }));
        await userEvent.click(await screen.findByRole("option", { name: "db-1" }));
        expect(await screen.findByRole("log", { name: "Log of db-1" })).toBeInTheDocument();
    });

    const choose = async (name: string | RegExp) => {
        await userEvent.click(screen.getByRole("combobox", { name: "Log" }));
        await userEvent.click(await screen.findByRole("option", { name }));
    };

    it("has a log of the agent and of each plugin, those that wrote something first", async () => {
        state.preparation = preparation({ state: "done", plugins: [plugin("org.db"), plugin("com.platypus.sys-files-read")] });
        state.logs = ({ plugin: id }) => logs(id === "org.db" ? [wrote({ plugin: id })] : []);
        renderDock();
        await screen.findByText("No open sessions");
        await userEvent.click(tab("Log"));
        await screen.findByRole("log", { name: "Log of web-1" });
        await userEvent.click(screen.getByRole("combobox", { name: "Log" }));
        await screen.findByRole("option", { name: "org.db 1 line" });
        const [prepare, agent, db, ...others] = screen.getAllByRole("option").map((o) => o.textContent);
        expect([prepare, agent, db]).toEqual(["Host preparation", "Agent", "org.db 1 line"]);
        // Also one that no round has, as it was installed before.
        expect(others).toHaveLength(2);
        await userEvent.click(screen.getByRole("option", { name: "org.db 1 line" }));
        // What was done with it, and what it wrote, by time.
        await screen.findByText("cannot read /etc/shadow");
        expect(lines()).toHaveLength(3);
        expect(lines()[2]).toMatch(/Warning.*cannot read/);

        await choose("Agent");
        expect(await screen.findByText(/^The agent wrote nothing at the level Warning or above\. The server has only lines since/)).toBeInTheDocument();
    });

    it("keeps the channel on the next host that has it, or else shows the preparation", async () => {
        state.hosts = [host(), host({ id: "h2", hostname: "db-1", agent_id: "" })];
        state.preparation = preparation({ state: "done", plugins: [plugin("org.db")] });
        renderDock();
        await screen.findByText("No open sessions");
        act(() => useTerminals.getState().showLog({ host: useTerminals.getState().log.host, channel: "org.db" }));
        const shown = () => screen.getByRole("combobox", { name: "Log" });
        await waitFor(() => expect(shown()).toHaveTextContent("org.db"));
        fireEvent.click(screen.getByText("other host"));
        await screen.findByRole("log", { name: "Log of db-1" });
        expect(shown()).toHaveTextContent("org.db");
        act(() => useTerminals.getState().showLog({ host: useTerminals.getState().log.host, channel: "org.gone" }));
        await waitFor(() => expect(shown()).toHaveTextContent("Host preparation"));
    });

    it("says why a plugin has no lines, and offers no logs to who may not read them", async () => {
        state.preparation = preparation({ state: "done", plugins: [plugin("org.db")] });
        state.logs = () => logs([], { level: "off" });
        const { unmount } = renderDock();
        await screen.findByText("No open sessions");
        act(() => useTerminals.getState().showLog({ channel: "org.db" }));
        expect(await screen.findByText("Log forwarding is off for this project. It is in the project's settings.")).toBeInTheDocument();
        unmount();

        state.role = ["plugins:read"];
        renderDock();
        await userEvent.click(await screen.findByRole("tab", { name: "Log" }));
        await screen.findByRole("log");
        await userEvent.click(screen.getByRole("combobox", { name: "Log" }));
        expect(screen.getAllByRole("option").map((o) => o.textContent)).toEqual(["Host preparation"]);
    });

    it("leaves the terminals running, and the shortcut leads back to them", async () => {
        renderDock();
        open();
        await started("t1", "/bin/bash");
        await userEvent.click(tab("Log"));
        expect(await screen.findByText("There is no record of this host's preparation.")).toBeInTheDocument();
        expect(LeaveTerminal).not.toHaveBeenCalled();
        press({ key: "`", ctrlKey: true });
        expect(tab("Terminal")).toHaveAttribute("aria-selected", "true");
        expect(dock()).toHaveAttribute("data-open", "true");
        press({ key: "`", ctrlKey: true });
        expect(dock()).toHaveAttribute("data-open", "false");
        expect(OpenTerminal).toHaveBeenCalledTimes(1);
    });

    it("moves between its parts with the arrow keys", async () => {
        renderDock();
        await screen.findByText("No open sessions");
        act(() => tab("Terminal").focus());
        await userEvent.keyboard("{ArrowRight}");
        expect(tab("Log")).toHaveFocus();
        await userEvent.keyboard("{ArrowRight}");
        expect(tab("Terminal")).toHaveFocus();
    });

    it("is there for who may read plugins but open no terminal", async () => {
        state.role = ["plugins:read"];
        renderDock();
        await userEvent.click(await screen.findByRole("tab", { name: "Log" }));
        expect(screen.queryByRole("tab", { name: "Terminal" })).toBeNull();
        expect(await screen.findByText("No log")).toBeInTheDocument();
    });

    it("begins at the round that an entry of the timeline is of, or says that it is gone", async () => {
        state.preparation = preparation({ state: "done" });
        renderDock();
        await screen.findByText("No open sessions");
        act(() => useTerminals.getState().showLog({ host: { id: "h1", projectID: "p1", name: "web-1" }, round: "r0" }));
        expect(await screen.findByText(/those of the last 5 rounds are kept/)).toBeInTheDocument();
        act(() => useTerminals.getState().showLog({ host: { id: "h1", projectID: "p1", name: "web-1" }, round: "r1" }));
        await waitFor(() => expect(document.querySelector("[data-from]")).toHaveTextContent(/Started/));
        expect(document.querySelector("time")).toHaveAttribute("datetime", new Date(START).toISOString());
    });
});

describe("a terminal on a host that is being prepared (#677)", () => {
    const at = (done: number, state: "running" | "failed" = "running") => preparation({ state, milestones: [{ ...milestone("terminal", 2, 1), done }] });
    const preparing = { kind: "first", state: "running", total: 31, done: 0, failed: 0 } as const;

    it("waits, keeps what is typed, and goes on by itself", async () => {
        vi.useFakeTimers({ shouldAdvanceTime: true });
        state.hosts = [host({ preparing })];
        state.preparation = at(0);
        renderDock();
        open({ preparing });
        expect(await screen.findByText("The terminal opens when the host can start one.")).toBeInTheDocument();
        await waitFor(() => expect(document.querySelector(".xterm-helper-textarea")).not.toBeNull());
        fireEvent.paste(document.querySelector(".xterm-helper-textarea")!, { clipboardData: { getData: () => "ls" } });
        expect(OpenTerminal).not.toHaveBeenCalled();
        state.preparation = at(1);
        await act(() => vi.advanceTimersByTimeAsync(1100));
        vi.useRealTimers();
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(1));
        await started("t1", "/bin/bash");
        expect(screen.queryByText("The terminal opens when the host can start one.")).toBeNull();
        expect(SendTerminalInput).toHaveBeenCalledTimes(1);
    });
});

describe("the shell of a terminal (#500)", () => {
    it("asks for none by default, and remembers a picked one once it started", async () => {
        renderDock();
        open();
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "a1", "", ""));
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(), shell: "/bin/zsh" }));
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "a1", "/bin/zsh", ""));
        expect(rememberedShell("h1")).toBe("");
        await started("t2", "/bin/zsh");
        expect(rememberedShell("h1")).toBe("/bin/zsh");
        open();
        await waitFor(() => expect(OpenTerminal).toHaveBeenLastCalledWith("p1", "a1", "/bin/zsh", ""));
    });

    it("opens the one in a container, not that of the host (#648)", async () => {
        renderDock();
        act(() => useTerminals.getState().openShell({ projectID: "p1", host: host(), container: { id: "c1", name: "web" } }));
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "a1", "", "c1"));
    });

    it("forgets a remembered shell the host no longer has", async () => {
        rememberShell("h1", "/usr/bin/fish");
        renderDock();
        open();
        await waitFor(() => expect(events.has("terminal:closed:t1")).toBe(true));
        act(() => events.get("terminal:closed:t1")?.("shell_failed: no such file"));
        expect(rememberedShell("h1")).toBe("");
        expect(useTerminals.getState().shells).toEqual([]);
    });
});
