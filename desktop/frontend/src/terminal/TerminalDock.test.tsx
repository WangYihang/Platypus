import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Link, MemoryRouter } from "react-router-dom";
import { toast } from "sonner";

import type { Host } from "@/lib/api";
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
    first_seen_at: "2026-01-01T00:00:00Z",
    last_seen_at: "2026-01-01T00:00:00Z",
    online: true,
    approval_status: "approved",
    agent_id: "a1",
    os: "linux",
    ...over,
});

const state = vi.hoisted(() => ({ role: "admin", hosts: [] as unknown[], server: "s1" }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: vi.fn(() => Promise.resolve(state.hosts[0])),
    listHostPage: vi.fn(() => Promise.resolve({ items: state.hosts, total: state.hosts.length })),
    listProjectMembers: vi.fn(() => Promise.resolve([{ user_id: "u1", role: state.role }])),
    listRecordings: vi.fn().mockResolvedValue({ items: [], total: 0, recording_enabled: true }),
}));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(state.role) };
});
vi.mock("@/lib/auth", async (original) => ({
    ...(await original<typeof import("@/lib/auth")>()),
    getSessionUser: () => ({ id: "u1", username: "ada", role: state.role }),
}));
vi.mock("@/lib/servers", async (original) => ({
    ...(await original<typeof import("@/lib/servers")>()),
    getActiveServerId: () => state.server,
}));
vi.mock("@/layout/ProjectShell", () => {
    const project = { id: "p1", slug: "x", name: "X" };
    return { useShell: () => ({ project, projects: [project] }) };
});

const OpenTerminal = vi.fn();
const CloseTerminal = vi.fn();
const SendTerminalInput = vi.fn();
vi.mock("@/platform/App.web", () => ({
    OpenTerminal: (...args: unknown[]) => OpenTerminal(...args),
    CloseTerminal: (...args: unknown[]) => CloseTerminal(...args),
    ResizeTerminal: () => Promise.resolve(),
    SendTerminalInput: (...args: unknown[]) => SendTerminalInput(...args),
}));
// What the terminals listen to, so a test can play the server.
const events = new Map<string, (...args: unknown[]) => void>();
vi.mock("@/platform/runtime.web", () => ({
    EventsOn: (name: string, fn: (...args: unknown[]) => void) => {
        events.set(name, fn);
        return () => {};
    },
    EventsOff: () => {},
}));

import { rememberShell, rememberedShell } from "@/lib/terminalShells";

import TerminalDock from "./TerminalDock";
import { useTerminals } from "./terminals";

function renderDock(path = "/projects/x/hosts/h1/info") {
    return renderWithQueryClient(
        <MemoryRouter initialEntries={[path]}>
            <Link to="/projects/x/overview">leave</Link>
            <main id="main" tabIndex={-1} />
            <TerminalDock />
        </MemoryRouter>,
    );
}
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
    state.hosts = [host()];
    let n = 0;
    OpenTerminal.mockReset().mockImplementation(() => Promise.resolve(`t${++n}`));
    CloseTerminal.mockReset().mockResolvedValue(undefined);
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
        await userEvent.click(screen.getByRole("button", { name: /^Terminal/ }));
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
        expect(screen.getAllByRole("tab")).toHaveLength(2);
        press({ key: "`", ctrlKey: true });
        expect([...container.querySelectorAll(".xterm")]).toEqual(before);
        expect(CloseTerminal).not.toHaveBeenCalled();
        expect(OpenTerminal).toHaveBeenCalledTimes(2);
    });

    it("asks before it closes a running shell, and closes when the last one goes", async () => {
        renderDock();
        open();
        await started("t1", "/bin/bash");
        expect(await screen.findByText("bash")).toBeInTheDocument();
        await userEvent.click(screen.getByRole("button", { name: "Close terminal web-1" }));
        const dialog = await screen.findByRole("alertdialog");
        expect(CloseTerminal).not.toHaveBeenCalled();
        await userEvent.click(within(dialog).getByRole("button", { name: "Close terminal" }));
        await waitFor(() => expect(CloseTerminal).toHaveBeenCalledWith("t1"));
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
        expect(CloseTerminal).toHaveBeenCalledWith("t2");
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
