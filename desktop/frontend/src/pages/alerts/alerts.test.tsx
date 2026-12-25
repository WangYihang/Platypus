import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "operator", listeners: new Set<(data: unknown) => void>() }));
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }),
}));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));
vi.mock("@/lib/notify", () => ({
    NotifyEvent: { AlertsChanged: "alerts_changed" },
    connectionState: () => "idle",
    onConnectionStateChange: () => () => {},
    onNotify: (_: string, fn: (data: unknown) => void) => {
        as.listeners.add(fn);
        return () => as.listeners.delete(fn);
    },
}));

import { loadTexts, setLanguage } from "@/i18n";
import type { Alert, AlertRule } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { clockTime } from "@/lib/time";
import { useLiveAlerts } from "@/lib/queries/alerts";
import AlertRuleDialog from "./AlertRuleDialog";
import AlertRulePreview from "./AlertRulePreview";
import AlertRulesPage from "./AlertRulesPage";
import AlertsPage from "./AlertsPage";
import { ALERT_KINDS, METRICS } from "./kinds";

const send = vi.mocked(authJSON);
const alert = (id: string, over: Partial<Alert> = {}): Alert => ({
    id,
    project_id: "p1",
    rule_id: "r",
    rule_name: "New SSH key",
    kind: "ssh_key_added",
    host_id: "h1",
    hostname: "web-1",
    state: "open",
    severity: "high",
    title: `Key ${id}`,
    count: 1,
    opened_at_ms: 1,
    last_seen_at_ms: 1,
    ...over,
});
const rule = (kind: AlertRule["kind"], over: Partial<AlertRule> = {}): AlertRule => ({
    id: kind,
    project_id: "p1",
    active_from_ms: 1,
    updated_at_ms: 1,
    cooldown_sec: 0,
    kind,
    builtin: true,
    name: kind,
    enabled: true,
    severity: "high",
    params: {},
    scope: {},
    channels: [],
    ...over,
});

function Live() {
    useLiveAlerts("p1");
    return null;
}

// show opens url with the alerts, all of which the server returns.
function show(url: string, alerts: Alert[], page = <AlertsPage />) {
    send.mockImplementation(async (path: string, init?: RequestInit) => {
        if (init?.method === "POST") return { acknowledged: JSON.parse(init.body as string).ids.length };
        if (path.includes("/alert_rules")) {
            return { rules: [rule("login_failures", { params: { failures: 50, window_min: 10 } }), rule("host_offline", { enabled: false, params: { offline_min: 15 }, scope: { not_tag: "alerts=off" } })], collection_interval_sec: 7200 };
        }
        return { alerts };
    });
    return renderWithQueryClient(
        <MemoryRouter initialEntries={[url]}>
            <Live />
            {page}
        </MemoryRouter>,
    );
}
const asked = (method?: string) => send.mock.calls.filter(([, init]) => init?.method === method);

beforeEach(() => {
    as.role = "operator";
    send.mockReset();
});

describe("<AlertsPage>", () => {
    it("asks the server for what the URL filters by", async () => {
        show("/?state=open&state=resolved&severity=high&host_id=h1", [alert("a")]);
        await screen.findByText("Key a");
        const url = asked().map(([p]) => String(p)).find((p) => p.includes("/alerts?"));
        expect(new URLSearchParams(url!.split("?")[1]).toString()).toBe("state=open%2Cresolved&severity=high&host_id=h1");
    });

    it("acknowledges only what is open, 200 at a time", async () => {
        show("/", [...Array.from({ length: 201 }, (_, i) => alert(`a${i}`)), alert("done", { state: "resolved" })]);
        await screen.findByText("Key a0");
        await userEvent.click(screen.getByRole("checkbox", { name: "Select all loaded rows" }));
        await userEvent.click(within(screen.getByTestId("selection-bar")).getByRole("button", { name: "Acknowledge 201 open" }));
        await waitFor(() => expect(asked("POST")).toHaveLength(2));
        const sizes = asked("POST").map(([, init]) => JSON.parse(init!.body as string).ids.length);
        expect(sizes).toEqual([200, 1]);
        await waitFor(() => expect(screen.queryByTestId("selection-bar")).toBeNull());
    }, 20_000);

    it("says what is collected every hour because of a login, and until when", async () => {
        const until = Date.now() + 3_600_000;
        show("/", [alert("a", { kind: "login_after_failures", collecting: { kinds: ["command_history", "autostart"], until_ms: until } }), alert("b")]);
        for (const button of await screen.findAllByRole("button", { name: "Details" })) await userEvent.click(button);
        const said = screen.getAllByText(/every hour until/);
        expect(said).toHaveLength(1);
        expect(said[0]).toHaveTextContent(`Command history, Autostart: every hour until ${clockTime(until)}, or until the alert is acknowledged.`);
    });

    it("offers a viewer nothing to change", async () => {
        as.role = "viewer";
        show("/", [alert("a")]);
        await screen.findByText("Key a");
        expect(screen.queryByRole("checkbox")).toBeNull();
        expect(screen.queryByRole("button", { name: "Acknowledge" })).toBeNull();
    });

    it("tells no open alerts from none ever and from none that match", async () => {
        const open = show("/?state=open", []);
        expect(await screen.findByText("No open alerts")).toBeInTheDocument();
        open.unmount();
        const ever = show("/", []);
        expect(await screen.findByText("No alerts yet")).toBeInTheDocument();
        ever.unmount();
        show("/?state=open&severity=low", []);
        expect(await screen.findByText("No alerts match")).toBeInTheDocument();
    });

    it("reads again when the server says that this project's alerts changed", async () => {
        show("/", [alert("a")]);
        await screen.findByText("Key a");
        const tell = (project_id: string) => act(async () => as.listeners.forEach((fn) => fn({ project_id })));
        const before = asked().length;
        await tell("other");
        expect(asked()).toHaveLength(before);
        await tell("p1");
        await waitFor(() => expect(asked().length).toBeGreaterThan(before));
    });
});

describe("<AlertRulePreview>", () => {
    const preview = (over: object) => ({ found: 1, hosts: 1, hosts_in_scope: 9, hosts_checked: 9, examples: [], ...over });
    it.each([
        ["host_offline", {}, "1 host offline that long now"],
        ["usage_high", {}, "1 alert now on 1 host"],
        ["disk_filling", { found: 2 }, "2 disks that will be full by then on 1 host"],
        ["finding_new", { found: 4, hosts: 2 }, "4 findings of that severity now on 2 hosts"],
        ["host_health", {}, "1 problem of that severity now on 1 host"],
        ["backup_problem", { found: 1 }, "1 problem of that severity now on 1 host"],
        ["vulnerability_new", { found: 2 }, "2 vulnerabilities of that severity with a repair now on 1 host"],
        ["service_failed", { found: 2 }, "2 problems of that severity now on 1 host"],
        ["file_changed", { found: 3 }, "3 open changes of that severity now on 1 host"],
        ["ssh_key_added", { found: 0, hosts: 0 }, "0 SSH keys known now"],
        ["login_failures", {}, "1 alert in the last 7 days on 1 host"],
        ["oom_kill", {}, "1 alert in the last 7 days on 1 host"],
        ["item_new", { found: 4, hosts: 2 }, "4 new in the last 7 days on 2 hosts"],
    ] as const)("says what %s counts", (kind, over, title) => {
        renderWithQueryClient(<AlertRulePreview kind={kind} preview={preview(over)} />);
        expect(screen.getByText(title)).toBeInTheDocument();
        expect(screen.queryByText(/too many/)).toBeNull();
    });
});

describe("a rule on usage", () => {
    const when = ALERT_KINDS.usage_high.when;
    it("says what it watches", () => {
        expect(when({ metric: "memory", limit_percent: 95, high_min: 1 })).toBe("The memory of a host is 95% used or more for a minute. The alert ends below 93%.");
        expect(when({ metric: "memory_pressure", ...METRICS.memory_pressure.limits })).toBe(
            "A Linux host waits for memory 10% of the time or more for 5 minutes. The alert ends below 8%.",
        );
    });
});

describe("a rule on new items", () => {
    const when = ALERT_KINDS.item_new.when;
    it("says what it tells of", () => {
        expect(when(ALERT_KINDS.item_new.params)).toMatch(/^A collection finds a new autostart entry, container, or port on a host\./);
        expect(when({ items: ["program"] })).toMatch(/^A collection finds a new program on a host\./);
    });
});

describe("<AlertRulesPage>", () => {
    it("says what each rule watches and how late it may be", async () => {
        show("/", [], <AlertRulesPage />);
        expect(await screen.findByText("50 logins or more fail on a host within 10 minutes, over all addresses.")).toBeInTheDocument();
        expect(screen.getByText(/collected every 2h/)).toBeInTheDocument();
        expect(screen.getByText("alerts=off")).toBeInTheDocument();
        expect(screen.getByText(/only a baseline/)).toBeInTheDocument();
        expect(screen.getByRole("switch", { name: "login_failures" })).toBeDisabled();
    });

    it("asks before turning a rule off, not before turning one on", async () => {
        as.role = "admin";
        show("/", [], <AlertRulesPage />);
        await userEvent.click(await screen.findByRole("switch", { name: "host_offline" }));
        await waitFor(() => expect(asked("PATCH")).toHaveLength(1));
        await userEvent.click(screen.getByRole("switch", { name: "login_failures" }));
        expect(asked("PATCH")).toHaveLength(1);
        await userEvent.click(screen.getByRole("button", { name: "Turn off" }));
        await waitFor(() => expect(asked("PATCH").map(([, init]) => init!.body)).toEqual(['{"enabled":true}', '{"enabled":false}']));
    });

    it("keeps the stored name of a rule that is edited in Chinese, unless it is changed", async () => {
        await loadTexts("alerts", "findings", "inventory", "inspections");
        await setLanguage("zh-CN");
        try {
            const offline = rule("host_offline", { name: "Host offline", default_name: true, params: { offline_min: 15 } });
            send.mockResolvedValue({ channels: [] });
            renderWithQueryClient(<AlertRuleDialog projectID="p1" rule={offline} onClose={() => {}} onSaved={() => {}} />);
            expect(screen.getByLabelText(/^名称/)).toHaveValue("主机离线");
            await userEvent.click(screen.getByRole("button", { name: "保存" }));
            await waitFor(() => expect(asked("PATCH")).toHaveLength(1));
            expect(JSON.parse(nth(asked("PATCH"), 0)[1]!.body as string)).toMatchObject({ name: "Host offline" });
        } finally {
            await setLanguage("en-US");
        }
    });
});
