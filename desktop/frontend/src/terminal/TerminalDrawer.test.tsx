import { describe, expect, it, vi, beforeEach } from "vitest";
import { act, waitFor } from "@testing-library/react";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";
import {
    MemoryRouter,
    Outlet,
    Route,
    Routes,
    useNavigate,
} from "react-router-dom";
import { useEffect } from "react";

vi.mock("../lib/api", () => ({
    listHosts: vi.fn().mockResolvedValue([]),
}));

vi.mock("../lib/auth", () => ({
    onActiveChange: () => () => {},
}));

// The active server scopes the remembered shell; null disables it.
const activeServer: { id: string | null } = { id: null };
vi.mock("../lib/servers", () => ({
    getActiveServerId: () => activeServer.id,
}));

const OpenTerminal = vi.fn().mockResolvedValue("term-id");
const CloseTerminal = vi.fn().mockResolvedValue(undefined);
const ResizeTerminal = vi.fn().mockResolvedValue(undefined);
const SendTerminalInput = vi.fn().mockResolvedValue(undefined);

vi.mock("@wails/go/app/App", () => ({
    OpenTerminal: (...args: unknown[]) => OpenTerminal(...args),
    CloseTerminal: (...args: unknown[]) => CloseTerminal(...args),
    ResizeTerminal: (...args: unknown[]) => ResizeTerminal(...args),
    SendTerminalInput: (...args: unknown[]) => SendTerminalInput(...args),
}));

// Event handlers the terminal registers, so a test can play the
// server's side (e.g. the started-shell frame).
const eventHandlers = new Map<string, (...args: unknown[]) => void>();
vi.mock("@wails/runtime/runtime", () => ({
    EventsOn: (name: string, fn: (...args: unknown[]) => void) => {
        eventHandlers.set(name, fn);
        return () => {};
    },
    EventsOff: () => {},
}));

vi.mock("../layout/ProjectShell", () => ({
    useShell: () => ({
        projects: [],
        project: { id: "p1", slug: "x", name: "X" },
        refresh: vi.fn(),
        loading: false,
    }),
}));

import TerminalDrawer from "./TerminalDrawer";
import { rememberShell, rememberedShell } from "@/lib/terminalShells";
import { GlobalTerminalProvider, useGlobalTerminal } from "./GlobalTerminalContext";

// TerminalDrawer is host-scoped *visually* — it only reveals on the
// host detail page whose hostId is in the URL — but the underlying
// <Terminal> components must stay mounted across route changes and
// host switches so the xterm/WebSocket (and the operator's tmux
// client on the agent) survive. The contract pinned here:
//
//   1. With zero shells anywhere, the drawer renders nothing.
//
//   2. Off any host detail page (overview / hosts list / activity …),
//      the drawer container stays in the DOM — so <Terminal>
//      children stay mounted — but it is visually hidden
//      (data-active="false", height 0, visibility:hidden) so the
//      bottom of the screen is free for the page itself.
//
//   3. On a host detail page, the drawer is active (data-active=
//      "true") and the tab bar lists only that host's shells.
//      Shells on other hosts are still mounted (display:none)
//      so they survive a host switch.

interface SeedShell {
    hostId: string;
    projectID: string;
    projectSlug: string;
    sessionHash: string;
    label: string;
    shell?: string;
}

// Harness mirrors the real ProjectShell layout: the drawer is mounted
// in a layout Route alongside the page <Outlet />, so route changes
// only swap the Outlet's content while the drawer instance survives.
// That's load-bearing for the persistence guarantee — if the drawer
// itself were re-mounted on every route change, the bug we're fixing
// here would still happen. Wrapping in a layout Route also gives
// useParams() inside <TerminalDrawer> the same matched-route context
// it has in production (the inner :hostId route).
function Harness({
    initialEntries,
    seedShells,
    navigateRef,
}: {
    initialEntries: string[];
    seedShells: SeedShell[];
    navigateRef?: { current: ((to: string) => void) | null };
}) {
    return (
        <MemoryRouter initialEntries={initialEntries}>
            <GlobalTerminalProvider>
                <ShellSeeder shells={seedShells} />
                <Routes>
                    <Route element={<ShellLayout />}>
                        <Route
                            path="/projects/:projectSlug/hosts/:hostId/:tab"
                            element={<NavigateProbe target={navigateRef} label="host" />}
                        />
                        <Route
                            path="*"
                            element={<NavigateProbe target={navigateRef} label="other" />}
                        />
                    </Route>
                </Routes>
            </GlobalTerminalProvider>
        </MemoryRouter>
    );
}

function ShellLayout() {
    return (
        <>
            <Outlet />
            <TerminalDrawer />
        </>
    );
}

function NavigateProbe({
    target,
    label,
}: {
    target?: { current: ((to: string) => void) | null };
    label: string;
}) {
    const navigate = useNavigate();
    useEffect(() => {
        // Writing through a caller-supplied box so the test can drive
        // navigation from outside the router. It is a ref in all but
        // name; the rule sees a prop being mutated.
        // oxlint-disable-next-line react/immutability
        if (target) target.current = (to) => navigate(to);
    }, [navigate, target]);
    return <div data-testid={`page-${label}`}>{label}</div>;
}

function ShellSeeder({ shells }: { shells: SeedShell[] }) {
    const ctx = useGlobalTerminal();
    if (ctx.shells.length === 0 && shells.length > 0) {
        // Single-shot seeding — useGlobalTerminal's openShell sets
        // drawerOpen=true which is fine for the test fixture.
        for (const s of shells) {
            ctx.openShell(s);
        }
    }
    return null;
}

beforeEach(() => {
    localStorage.clear();
    eventHandlers.clear();
    activeServer.id = null;
    OpenTerminal.mockClear();
    CloseTerminal.mockClear();
    ResizeTerminal.mockClear();
    SendTerminalInput.mockClear();
});

describe("<TerminalDrawer> host scoping", () => {
    it("renders nothing when there are no shells anywhere", () => {
        const { container } = render(
            <Harness
                initialEntries={["/projects/x/hosts/h1/info"]}
                seedShells={[]}
            />,
        );
        expect(container.querySelector('[data-testid="terminal-drawer"]')).toBeNull();
    });

    it("keeps the drawer mounted but visually hidden on a non-host route so terminals survive", () => {
        const { container } = render(
            <Harness
                initialEntries={["/projects/x/overview"]}
                seedShells={[
                    {
                        hostId: "h1",
                        projectID: "p1",
                        projectSlug: "x",
                        sessionHash: "agent-h1",
                        label: "host-1",
                    },
                ]}
            />,
        );
        const drawer = container.querySelector(
            '[data-testid="terminal-drawer"]',
        ) as HTMLElement | null;
        // Container stays in the DOM — that's how <Terminal>
        // children survive a route change away from the host page.
        expect(drawer).not.toBeNull();
        // …but it is visually hidden so the bottom of the screen
        // is free for the page itself. Height is owned by the
        // parent ResizablePanel now (collapsed to 0 by ShellChrome's
        // imperative effect when drawerActive=false), so the test
        // checks the visible-state markers the drawer still owns:
        // the data-active flag and the visibility lock.
        expect(drawer!.dataset.active).toBe("false");
        expect(drawer!.style.visibility).toBe("hidden");
        // Tab bar is suppressed so off-host shells don't leak into
        // the chrome of an unrelated page.
        expect(drawer!.textContent).not.toContain("host-1");
    });

    // Regression for the bug where navigating off the host page
    // disposed the xterm + WebSocket, which kicked the operator's
    // tmux client on the agent. Pin: navigate host → overview →
    // host MUST NOT close and reopen the underlying terminal.
    it("does not tear down or recreate the terminal when navigating away and back", async () => {
        const navigateRef: { current: ((to: string) => void) | null } = {
            current: null,
        };
        render(
            <Harness
                initialEntries={["/projects/x/hosts/h1/info"]}
                navigateRef={navigateRef}
                seedShells={[
                    {
                        hostId: "h1",
                        projectID: "p1",
                        projectSlug: "x",
                        sessionHash: "agent-h1",
                        label: "host-1",
                    },
                ]}
            />,
        );

        // Initial mount on the host page opens exactly one terminal.
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(1));
        expect(CloseTerminal).not.toHaveBeenCalled();

        // Navigate to a non-host route — the drawer hides but the
        // <Terminal> stays mounted, so no Close + no second Open.
        await act(async () => {
            navigateRef.current!("/projects/x/overview");
        });

        // Navigate back. If the bug were still here, this is when
        // a fresh OpenTerminal call would happen.
        await act(async () => {
            navigateRef.current!("/projects/x/hosts/h1/info");
        });

        expect(OpenTerminal).toHaveBeenCalledTimes(1);
        expect(CloseTerminal).not.toHaveBeenCalled();
    });

    it("renders only the current host's shells on a host detail page", () => {
        const { container } = render(
            <Harness
                initialEntries={["/projects/x/hosts/h1/info"]}
                seedShells={[
                    {
                        hostId: "h1",
                        projectID: "p1",
                        projectSlug: "x",
                        sessionHash: "agent-h1",
                        label: "host-1",
                    },
                    {
                        hostId: "h2",
                        projectID: "p1",
                        projectSlug: "x",
                        sessionHash: "agent-h2",
                        label: "host-2",
                    },
                ]}
            />,
        );
        const drawer = container.querySelector(
            '[data-testid="terminal-drawer"]',
        ) as HTMLElement | null;
        expect(drawer).not.toBeNull();
        expect(drawer!.dataset.active).toBe("true");
        // Tab labels — only host-1 should be visible in the tab bar.
        expect(drawer!.textContent).toContain("host-1");
        expect(drawer!.textContent).not.toContain("host-2");
    });
});

describe("<TerminalDrawer> shell choice (#500)", () => {
    const seed = (shell?: string): SeedShell[] => [
        { hostId: "h1", projectID: "p1", projectSlug: "x", sessionHash: "agent-h1", label: "host-1", shell },
    ];

    it("opens the default shell by sending no shell to the server", async () => {
        render(<Harness initialEntries={["/projects/x/hosts/h1/info"]} seedShells={seed()} />);
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "agent-h1", ""));
    });

    it("opens the chosen shell and shows the shell the server started", async () => {
        const { container } = render(
            <Harness initialEntries={["/projects/x/hosts/h1/info"]} seedShells={seed("/bin/sh")} />,
        );
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "agent-h1", "/bin/sh"));
        await waitFor(() => expect(eventHandlers.has("terminal:shell:term-id")).toBe(true));
        await act(async () => {
            eventHandlers.get("terminal:shell:term-id")!("/bin/sh");
        });
        const started = container.querySelector('[data-testid="terminal-started-shell"]');
        expect(started?.textContent).toBe("sh");
        expect(started?.getAttribute("title")).toBe("Shell: /bin/sh (asked for /bin/sh)");
    });
});

describe("<TerminalDrawer> remembered shell (#500)", () => {
    const seed = (shell?: string): SeedShell[] => [
        { hostId: "h1", projectID: "p1", projectSlug: "x", sessionHash: "agent-h1", label: "host-1", shell },
    ];
    const fire = async (name: string, arg: string) => {
        await waitFor(() => expect(eventHandlers.has(name)).toBe(true));
        await act(async () => {
            eventHandlers.get(name)!(arg);
        });
    };

    it("remembers a picked shell only once it has started", async () => {
        activeServer.id = "srv1";
        render(<Harness initialEntries={["/projects/x/hosts/h1/info"]} seedShells={seed("/bin/zsh")} />);
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "agent-h1", "/bin/zsh"));
        expect(rememberedShell("h1")).toBe("");
        await fire("terminal:shell:term-id", "/bin/zsh");
        expect(rememberedShell("h1")).toBe("/bin/zsh");
    });

    it("opens the remembered shell and forgets it when it fails", async () => {
        activeServer.id = "srv1";
        rememberShell("h1", "/bin/zsh");
        render(<Harness initialEntries={["/projects/x/hosts/h1/info"]} seedShells={seed()} />);
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledWith("p1", "agent-h1", "/bin/zsh"));
        await fire("terminal:closed:term-id", "shell_failed: spawn_pty: fork/exec /bin/zsh: no such file or directory");
        expect(rememberedShell("h1")).toBe("");
        // The failed tab closed; the harness reseeds a shell without
        // a pick, which now opens the host's default.
        await waitFor(() => expect(OpenTerminal).toHaveBeenCalledTimes(2));
        expect(OpenTerminal).toHaveBeenLastCalledWith("p1", "agent-h1", "");
    });
});
