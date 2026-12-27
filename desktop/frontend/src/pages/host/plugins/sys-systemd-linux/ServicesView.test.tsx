import { fireEvent, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { loadTexts, setLanguage, t } from "@/i18n";
import type { HostService } from "@/lib/api";
import { invokePluginRPC } from "@/lib/api/agents/plugins";
import { authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import { howItEnded } from "./FailedServices";
import ServicesView from "./ServicesView";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));
vi.mock("@/lib/api/agents/plugins", async (orig) => ({ ...(await orig<typeof import("@/lib/api/agents/plugins")>()), invokePluginRPC: vi.fn() }));
vi.mock("./Services", () => ({ SystemdServices: () => <p>the live table</p> }));

const DB: HostService = {
    type: "service", name: "db.service", load: "loaded", active: "failed", result: "exit-code", exit_code: 203, restarts: 0,
    changed_at_unix: 1_700_000_000, flags: [{ flag: "service_failed", severity: "high" }],
};
const API: HostService = { ...DB, name: "api.service", active: "active", looping_since_unix: 1_700_000_000, flags: [{ flag: "service_looping", severity: "medium" }] };

function show({ items = [], error, collected = true, live = true }: { items?: HostService[]; error?: string; collected?: boolean; live?: boolean }) {
    vi.mocked(authJSON).mockImplementation((path) => {
        if (path.includes("/items")) return Promise.resolve({ items, total: items.length });
        if (path.endsWith("/services")) return Promise.resolve({ collected, findings: items.map((i) => ({ check_id: `services.${nth(i.flags!, 0).flag}`, remediation: "Read `journalctl -u NAME`." })), policy_mode: "full" });
        return Promise.resolve({ online: live, schedule_interval_seconds: 300, reads: [], actions: [], kinds: [{ kind: "services", auto_collect: true, last_error: error, last_attempt_unix: 1, last_success_unix: 0 }] });
    });
    const host = { host: {}, access: accessAs("viewer"), live, installed: null } as unknown as HostContextValue;
    return renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider value={host}>
                <ServicesView projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="com.platypus.sys-systemd-linux" active />
            </HostContextProvider>
        </MemoryRouter>,
    );
}

const open = async (name: string) => fireEvent.click(await screen.findByRole("button", { name: new RegExp(name) }));

beforeEach(() => {
    vi.mocked(authJSON).mockReset();
    vi.mocked(invokePluginRPC).mockReset();
});

describe("ServicesView", () => {
    it("has the failed ones first, and reads the log only of one that is opened", async () => {
        vi.mocked(invokePluginRPC).mockResolvedValue({ entries: [{ timestampUs: 2e15, message: "second" }, { timestampUs: 1e15, message: "first" }] });
        show({ items: [API, DB] });
        const rows = await screen.findAllByRole("button", { expanded: false });
        expect(rows.map((r) => r.textContent)).toEqual([
            expect.stringContaining("Faileddb.serviceExit code 203: the program could not be started"),
            expect.stringContaining("Keeps restartingapi.service"),
        ]);
        expect(invokePluginRPC).not.toHaveBeenCalled();
        await open("db.service");
        expect((await screen.findAllByRole("listitem")).map((l) => l.textContent)).toEqual([expect.stringContaining("first"), expect.stringContaining("second")]);
        expect(invokePluginRPC).toHaveBeenCalledExactlyOnceWith("p1", "a1", "com.platypus.sys-journald-linux", "query", { unit: "db.service", lines: 10 });
        expect(screen.getByText("journalctl -u db.service")).toBeInTheDocument();
    });

    it("quotes the name of a service in what to do", async () => {
        vi.mocked(invokePluginRPC).mockResolvedValue({ entries: [] });
        show({ items: [{ ...DB, name: "disk-by\\x2did.mount" }] });
        await open("disk-by");
        expect(screen.getByText("journalctl -u 'disk-by\\x2did.mount'")).toBeInTheDocument();
    });

    it.each([
        ["the agent is not root", { error: "journalctl exit 1: No journal files were opened due to insufficient permissions." }, /may not read the journal/],
        ["there are no lines", { entries: [] }, /no lines of this service, or the agent may not read them/],
        ["the journal fails", { error: "journalctl exit 1: broken" }, /broken/],
    ])("says why there is no log when %s", async (_, answer, text) => {
        vi.mocked(invokePluginRPC).mockResolvedValue(answer);
        show({ items: [DB] });
        await open("db.service");
        expect(await screen.findByText(text)).toBeInTheDocument();
    });

    it("asks no journal of OpenRC", async () => {
        show({ items: [{ type: "service", name: "crond", active: "crashed", flags: DB.flags }] });
        await open("crond.*It ended by itself");
        expect(screen.getByText(/OpenRC keeps no journal/)).toBeInTheDocument();
        expect(invokePluginRPC).not.toHaveBeenCalled();
    });

    it("does not say that all is well where nothing is known", async () => {
        show({ collected: false, error: "not_available: neither systemd nor OpenRC" });
        expect(await screen.findByText(/neither systemd nor OpenRC, so nothing is known/)).toBeInTheDocument();
        expect(screen.queryByText(/No service has failed/)).toBeNull();
        show({ collected: false, error: "plugin_too_old: x" });
        expect(await screen.findByText(/too old to say which services failed/)).toBeInTheDocument();
    });

    it("shows what is stored while the host is offline", async () => {
        show({ items: [DB], live: false });
        await open("db.service");
        expect(screen.getByText(/The log is read from the host, which is offline/)).toBeInTheDocument();
        expect(screen.queryByText("the live table")).toBeNull();
    });
});

describe("in Chinese", () => {
    afterEach(() => setLanguage("en-US"));

    it("says how a service ended", async () => {
        await loadTexts("services");
        await setLanguage("zh-CN");
        expect(howItEnded(t, DB)).toBe("退出码 203：程序无法启动");
        expect(howItEnded(t, { ...DB, result: "oom-kill", signal: 9 })).toBe("内存不足");
        expect(howItEnded(t, { ...DB, exit_code: undefined, result: "signal", signal: 11 })).toBe("信号 11 (SEGV)");
        expect(howItEnded(t, { ...DB, exit_code: undefined })).toBe("主程序之前或之后的命令执行失败");
    });
});
