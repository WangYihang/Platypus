import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import dayjs from "dayjs";
import type { ReactElement } from "react";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "operator" }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));

import type { AlertMute, Host } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import HostMuted from "./HostMuted";
import MuteDialog from "./MuteDialog";
import { MutedNow } from "./MutedNow";
import MutesPage from "./MutesPage";

const HOUR = 3_600_000;
const send = vi.mocked(authJSON);
const mute = (id: string, startsIn: number, endsIn: number, over: Partial<AlertMute> = {}): AlertMute => ({
    id,
    starts_at_ms: Date.now() + startsIn,
    ends_at_ms: Date.now() + endsIn,
    created_at_ms: 1,
    created_by: "u1",
    created_by_name: "ada",
    ...over,
});
const running = mute("on", -HOUR, 80 * 60_000, { host_id: "h1", hostname: "web-01", reason: "New memory" });
const offline = { rule_id: "r1", rule_name: "Host offline", rule_kind: "host_offline", default_name: true };

function show(page: ReactElement, mutes: AlertMute[] = []) {
    send.mockImplementation(async (path: string, init?: RequestInit) => {
        if (init?.method === "POST") return { ...running, ...(JSON.parse(init.body as string) as object) };
        if (init?.method) return {};
        if (path.includes("/alert_rules")) return { rules: [{ id: "r1", kind: "host_offline", name: "Host offline" }], collection_interval_sec: 3600 };
        if (path.includes("/alert_mutes")) return { mutes };
        if (path.includes("/hosts/h1")) return { id: "h1", hostname: "web-01" };
        return { hosts: [], tag: [] };
    });
    renderWithQueryClient(<MemoryRouter>{page}</MemoryRouter>);
}
const sent = (method: string) =>
    send.mock.calls.filter(([, init]) => init?.method === method).map(([path, init]) => ({ path, body: init?.body ? JSON.parse(init.body as string) : undefined }));

beforeEach(() => {
    as.role = "operator";
    send.mockReset();
});

describe("<MuteDialog>", () => {
    it("mutes the host and rule it is opened for, for two hours from now", async () => {
        const close = vi.fn();
        show(<MuteDialog projectID="p1" hostID="h1" ruleID="r1" onClose={close} />);
        expect(await screen.findByRole("button", { name: "web-01" })).toBeInTheDocument();
        expect(screen.queryByText(/is still sent/)).toBeNull();
        const before = Date.now();
        await userEvent.click(screen.getByRole("button", { name: "Mute for 2 hours" }));
        await waitFor(() => expect(close).toHaveBeenCalled());
        const body = sent("POST")[0]!.body as { ends_at_ms: number };
        expect(body).toEqual({ host_id: "h1", rule_id: "r1", ends_at_ms: expect.any(Number) });
        expect(body.ends_at_ms - before).toBeGreaterThanOrEqual(2 * HOUR);
        expect(body.ends_at_ms - Date.now()).toBeLessThanOrEqual(2 * HOUR);
    });

    it("plans one for the hosts with a tag, and says what is sent all the same", async () => {
        show(<MuteDialog projectID="p1" onClose={() => {}} />);
        expect(screen.getByRole("button", { name: "Mute for 2 hours" })).toBeDisabled();
        expect(screen.getByText("“Login after failed attempts” is still sent, unless you choose that rule here.")).toBeInTheDocument();
        await userEvent.click(screen.getByRole("radio", { name: "Hosts with a tag" }));
        await userEvent.type(screen.getByRole("combobox", { name: "Tag" }), "env=staging");
        await userEvent.click(screen.getByRole("radio", { name: "Choose a time…" }));
        const start = dayjs().add(2, "day").startOf("hour");
        fireEvent.change(screen.getByLabelText("Start"), { target: { value: start.format("YYYY-MM-DDTHH:mm") } });
        await userEvent.click(screen.getByRole("radio", { name: "8 hours" }));
        await userEvent.click(screen.getByRole("button", { name: "Mute for 8 hours" }));
        await waitFor(() => expect(sent("POST")).toHaveLength(1));
        expect(sent("POST")[0]!.body).toEqual({ tag: "env=staging", starts_at_ms: start.valueOf(), ends_at_ms: start.valueOf() + 8 * HOUR });
    });
});

describe("<MutesPage>", () => {
    const planned = mute("later", HOUR, 3 * HOUR);
    const over = mute("over", -3 * HOUR, -HOUR, { tag: "env=prod", ...offline, ended_by: "u2", ended_by_name: "lin" });

    it("says what is muted, until when, and by whom", async () => {
        show(<MutesPage />, [planned, running, over]);
        const row = async (text: string) => within((await screen.findByText(text)).closest("tr")!);
        const on = await row("web-01");
        expect(on.getByText("Running")).toBeInTheDocument();
        expect(on.getByText(/^until .*, 1h 20m left$/)).toBeInTheDocument();
        expect(on.getByText("New memory")).toBeInTheDocument();
        expect((await row("All hosts")).getByText("Planned")).toBeInTheDocument();
        const ended = await row("env=prod");
        expect(ended.getByText("Host offline")).toBeInTheDocument();
        expect(ended.getByText(/ended early by lin$/)).toBeInTheDocument();
        expect(ended.queryByRole("button")).toBeNull();
    });

    it("ends one now, takes back one that has not begun, and moves an end", async () => {
        show(<MutesPage />, [planned, running]);
        await userEvent.click(await screen.findByRole("button", { name: "End now" }));
        await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "End now" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        await userEvent.click(screen.getByRole("button", { name: "Cancel mute" }));
        await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Cancel mute" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        expect(sent("DELETE").map(({ path }) => path)).toEqual(["/api/v1/projects/p1/alert_mutes/on", "/api/v1/projects/p1/alert_mutes/later"]);
        await userEvent.click(screen.getAllByRole("button", { name: "Change end" })[0]!);
        await userEvent.click(await screen.findByRole("radio", { name: "1 day" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        // A planned one is as long as asked, from its start.
        await waitFor(() => expect(sent("PATCH")).toEqual([{ path: "/api/v1/projects/p1/alert_mutes/later", body: { ends_at_ms: planned.starts_at_ms + 24 * HOUR } }]));
    });

    it("offers to mute where nothing was muted yet", async () => {
        show(<MutesPage />);
        await screen.findByText("No mutes");
        await userEvent.click(screen.getByRole("button", { name: "Mute alerts" }));
        expect(await screen.findByTestId("mute-dialog")).toBeInTheDocument();
    });

    it("offers a viewer nothing to change", async () => {
        as.role = "viewer";
        show(<MutesPage />, [running]);
        await screen.findByText("web-01");
        expect(screen.queryByRole("button", { name: /Mute alerts|End now|Change end/ })).toBeNull();
    });
});

describe("the line about what is muted", () => {
    it("names the last to end over the alerts, and leaves out what has not begun", async () => {
        show(<MutedNow />, [mute("later", HOUR, 9 * HOUR), running, mute("also", -HOUR, HOUR)]);
        expect(await screen.findByTestId("muted-now")).toHaveTextContent(/Muted now: web-01, All rules, until .*ada: New memory · and 1 more mute/);
    });

    it("lets the mute of a host be ended on its page, and one of all hosts only in the list", async () => {
        show(<HostMuted host={{ id: "h1" } as Host} />, [running, mute("all", -HOUR, HOUR, offline)]);
        expect(send.mock.calls.some(([path]) => path.endsWith("/alert_mutes?current=true&host_id=h1"))).toBe(true);
        const [own, all] = await screen.findAllByTestId("host-muted");
        expect(own).toHaveTextContent(/^Alerts are muted until/);
        expect(within(own!).getByRole("button", { name: "End now" })).toBeInTheDocument();
        expect(all).toHaveTextContent(/^Alerts of “Host offline” are muted until/);
        expect(within(all!).queryByRole("button")).toBeNull();
        expect(within(all!).getByRole("link", { name: "Show mutes" })).toHaveAttribute("href", expect.stringMatching(/alerts\/mutes$/));
    });
});
