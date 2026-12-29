import { cleanup, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import type { ReactNode } from "react";
import { toast } from "sonner";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { setLanguage } from "@/i18n";
import { ownZone } from "@/components/ZoneField";
import AdminChannels from "@/pages/admin/AdminChannels";
import { ALL_PROJECTS, type AlertChannel } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { useAccess } from "@/lib/useAccess";
import { permissionsOf } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import AlertChannelDialog from "./AlertChannelDialog";
import ChannelTable from "./ChannelTable";
import { CHANNEL_KINDS } from "./kinds";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authJSON: vi.fn() }));
const send = vi.mocked(authJSON);
// What was sent to be stored, without what the preview asks.
const saves = () => send.mock.calls.filter(([url, init]) => init?.method && !url.endsWith("/preview"));
const sentBody = () => JSON.parse(nth(saves(), 0)[1]!.body as string) as unknown;

const openFold = (name: RegExp) => userEvent.click(screen.getByRole("button", { name }));
const CONTENT = /^What the messages say/;

const stored: AlertChannel = { id: "w1", project_id: "p1", created_at_ms: 1, updated_at_ms: 1, name: "Pager", kind: "json", target: "pager.example", enabled: true, host_events: true, events: [], language: "en-US", time_zone: "Europe/Berlin", settings: ["signing_key", "url"] };

describe("<AlertChannelDialog>", () => {
    beforeEach(() => send.mockReset().mockResolvedValue({}));

    it("keeps the stored URL and key when their fields stay empty", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.getByText("Leave empty to keep pager.example.")).toBeInTheDocument();
        await userEvent.type(screen.getByLabelText(/Name/), " 2");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toEqual({ name: "Pager 2", host_events: true, events: [], time_zone: "Europe/Berlin", weekly_summary: {}, settings: {} });
    });

    it("removes the signing key when asked to", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Remove the signing key" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toEqual({ name: "Pager", host_events: true, events: [], time_zone: "Europe/Berlin", weekly_summary: {}, settings: { signing_key: "" } });
    });

    it("keeps the details of hosts on, and turns them off", async () => {
        const channel: AlertChannel = { ...stored, settings: ["host_details", "signing_key", "url"] };
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={channel} onClose={vi.fn()} onSaved={vi.fn()} />);
        await openFold(CONTENT);
        const details = screen.getByRole("checkbox", { name: "Include details of the host" });
        expect(details).toBeChecked();
        expect(screen.getByRole("checkbox", { name: "Include the note of the host" })).not.toBeChecked();
        await userEvent.click(details);
        expect(screen.queryByRole("checkbox", { name: "Include the note of the host" })).toBeNull();
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ settings: { host_details: "" } });
    });

    it("shows the message that a webhook gets with these switches", async () => {
        renderWithQueryClient(<MemoryRouter><AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} /></MemoryRouter>);
        await userEvent.click(screen.getByRole("button", { name: "Example of a message" }));
        const example = () => JSON.parse(screen.getByLabelText("Example of a message").textContent) as { event: string; hosts?: { details?: object }[] };
        expect(example().hosts).toHaveLength(1);
        expect(example().hosts?.[0]?.details).toBeUndefined();
        await openFold(CONTENT);
        await userEvent.click(screen.getByRole("checkbox", { name: "Include details of the host" }));
        expect(example().hosts?.[0]?.details).toMatchObject({ primary_ip: "10.0.5.21" });
        await userEvent.click(screen.getByRole("checkbox", { name: "Tell when a host goes online or offline" }));
        expect(example().event).toBe("alerts");
    });

    it("turns the weekly summary on, and off again", async () => {
        const { unmount } = renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Send a weekly summary" }));
        await userEvent.click(screen.getByLabelText("Time zone"));
        await userEvent.type(screen.getByLabelText("Find a time zone"), "shanghai{Enter}");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        const weekly_summary = { every: "week", weekday: "monday", at: "09:00" } as const;
        expect(sentBody()).toMatchObject({ time_zone: "Asia/Shanghai", weekly_summary });
        unmount();
        send.mockClear();
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={{ ...stored, weekly_summary }} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Send a weekly summary" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ weekly_summary: {} });
    });

    it("adds and removes other events", async () => {
        const channel: AlertChannel = { ...stored, events: ["host.pending", "host.approved"] };
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={channel} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("button", { name: "Tell also when A host waits for approval, A host is approved" }));
        await userEvent.click(screen.getByRole("checkbox", { name: "A host is approved" }));
        await userEvent.click(screen.getByRole("checkbox", { name: "A terminal is opened" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ events: ["host.pending", "terminal.opened"] });
    });

    it("asks for the settings of the kind, and sends no others", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.type(screen.getByLabelText(/Name/), "Ops");
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
        await userEvent.click(await screen.findByRole("option", { name: "Telegram" }));
        expect(screen.queryByLabelText(/URL/)).toBeNull();
        await userEvent.type(screen.getByLabelText(/Bot token/), " 1:a ");
        const add = screen.getByRole("button", { name: "Add channel" });
        expect(add).toBeDisabled();
        await userEvent.type(screen.getByLabelText(/Chat id/), "@ops");
        await userEvent.click(add);
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toEqual({ name: "Ops", host_events: false, events: [], time_zone: ownZone(), weekly_summary: {}, settings: { bot_token: "1:a", chat_id: "@ops" }, language: "en-US", kind: "telegram" });
    });

    it("changes the language of the messages, which JSON does not have", async () => {
        const slack: AlertChannel = { ...stored, kind: "slack", settings: ["url"] };
        const { unmount } = renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={slack} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("combobox", { name: "Language of the messages" }));
        await userEvent.click(await screen.findByRole("option", { name: "简体中文" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ language: "zh-CN" });
        unmount();
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.queryByRole("combobox", { name: "Language of the messages" })).toBeNull();
    });

    it("suggests Chinese for a new channel in the Chinese UI", async () => {
        await setLanguage("zh-CN");
        try {
            renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
            expect(screen.getByRole("combobox", { name: "消息语言" })).toHaveTextContent("简体中文");
        } finally {
            cleanup();
            await setLanguage("en-US");
        }
    });

    it("says why a kind is not available, and adds none", async () => {
        const reason = "this server has no mail server set";
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} unavailableKinds={{ email: reason }} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.type(screen.getByLabelText(/Name/), "Ops");
        await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
        await userEvent.click(await screen.findByRole("option", { name: "Email" }));
        await userEvent.type(screen.getByLabelText(/Recipients/), "a@example.com");
        expect(screen.getByText(new RegExp(reason))).toBeVisible();
        expect(screen.getByRole("button", { name: "Add channel" })).toBeDisabled();
    });

    it("edits the recipients of mails in place", async () => {
        const mail = { ...stored, kind: "email" as const, target: "a@example.com, b@example.com", settings: ["recipients"] };
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={mail} onClose={vi.fn()} onSaved={vi.fn()} />);
        const field = screen.getByLabelText(/Recipients/);
        expect(field).toHaveValue("a@example.com, b@example.com");
        await userEvent.clear(field);
        expect(screen.getByRole("button", { name: "Save" })).toBeDisabled();
        await userEvent.type(field, "b@example.com");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ settings: { recipients: "b@example.com" } });
    });

    it("suggests a PDF with the weekly summary of a mail", async () => {
        const mail = { ...stored, kind: "email" as const, target: "a@example.com", settings: ["recipients"] };
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={mail} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.queryByRole("checkbox", { name: "Attach a PDF report" })).toBeNull();
        await userEvent.click(screen.getByRole("checkbox", { name: "Send a weekly summary" }));
        expect(screen.getByRole("checkbox", { name: "Attach a PDF report" })).toBeChecked();
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ settings: { weekly_report: "true" }, weekly_summary: { every: "week" } });
    });

    it("has the fields of every kind", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        for (const { label, settings } of Object.values(CHANNEL_KINDS)) {
            await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
            await userEvent.click(await screen.findByRole("option", { name: label }));
            for (const s of settings.filter((s) => !s.onOff)) expect(screen.getByLabelText(new RegExp(`^${s.label}`))).toBeVisible();
        }
    });

    it("asks for a URL of a new one, and for no key for Slack", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} serverZone="Asia/Tokyo" onClose={vi.fn()} onSaved={vi.fn()} />);
        const add = screen.getByRole("button", { name: "Add channel" });
        await userEvent.type(screen.getByLabelText(/Name/), "Chat");
        expect(add).toBeDisabled();
        expect(screen.queryByLabelText("Signing key")).toBeNull();
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        expect(screen.queryByRole("button", { name: CONTENT })).toBeNull();
        await userEvent.click(screen.getByRole("checkbox", { name: "Tell when a host goes online or offline" }));
        await openFold(CONTENT);
        await userEvent.click(screen.getByRole("checkbox", { name: "Include names of people" }));
        expect(screen.getByRole("button", { name: CONTENT })).toHaveTextContent("Names of people");
        await userEvent.click(add);
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toEqual({ name: "Chat", host_events: true, events: [], time_zone: "Asia/Tokyo", weekly_summary: {}, settings: { url: "https://hooks.example/x", people: "true" }, language: "en-US", kind: "slack" });
    });
});

describe("a template of one's own", () => {
    const slack: AlertChannel = { ...stored, kind: "slack", settings: ["url"] };
    const answer = { title: "web-01 is offline", top: "Example", bad: ["Disk /var is 96% full"], fields: ["Host", "Online"], default: { title: "{{.Host}}", text: "Bad: " } };

    it("starts with the built-in one, takes a field and is saved", async () => {
        send.mockReset().mockResolvedValue(answer);
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={slack} onClose={vi.fn()} onSaved={vi.fn()} />);
        await openFold(CONTENT);
        expect(await screen.findByTestId("host-message-preview")).toHaveTextContent("web-01 is offline");
        await userEvent.click(screen.getByRole("checkbox", { name: "Use a template of your own" }));
        expect(screen.getByLabelText("Title")).toHaveValue("{{.Host}}");
        await userEvent.click(screen.getByLabelText("Text"));
        await userEvent.click(screen.getByRole("button", { name: "Insert a field" }));
        await userEvent.click(screen.getByRole("menuitem", { name: /Name of the host/ }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ host_template: { title: "{{.Host}}", text: "Bad: {{.Host}}" } });
    });

    it("says what is wrong with it, and is removed", async () => {
        send.mockReset().mockResolvedValue({ ...answer, title: "", text: "", problem: { part: "text", line: 3, reason: "field_off", what: ".Note", setting: "note" } });
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={{ ...slack, host_template: { title: "", text: "{{.Note}}" } }} onClose={vi.fn()} onSaved={vi.fn()} />);
        await openFold(CONTENT);
        expect(await screen.findByRole("alert")).toHaveTextContent("Text, line 3: the field .Note needs “Include the note of the host”.");
        await userEvent.click(screen.getByRole("checkbox", { name: "Use a template of your own" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({ host_template: { title: "", text: "" } });
    });
});

// As behind the page, which asks first what the caller may do.
const Known = ({ children }: { children: ReactNode }) => (useAccess().known ? children : null);

describe("a channel of the server", () => {
    const { project_id: _, ...ofServer } = { ...stored, kind: "slack" as const, settings: ["url"], least_severity: "high" as const };
    beforeEach(() => send.mockReset().mockResolvedValue({ channels: [ofServer], unavailable: {} }));

    it("is listed with the severity of its alerts", async () => {
        renderWithQueryClient(<MemoryRouter><ChannelTable projectID={ALL_PROJECTS} /></MemoryRouter>);
        expect(await screen.findByText(/Alerts from high on/)).toBeVisible();
        expect(nth(send.mock.calls, 0)[0]).toMatch(/^\/api\/v1\/admin\/alert_channels/);
    });

    it("says that settings of the removed bot are still there", async () => {
        send.mockResolvedValue({ channels: [], unavailable: {}, old_bot_settings: ["--feishu-webhook", "--notify-language"] });
        renderWithQueryClient(<MemoryRouter><AdminChannels /></MemoryRouter>);
        expect(await screen.findByRole("alert")).toHaveTextContent("does not send through the settings --feishu-webhook and --notify-language any more");
    });

    it("has a severity and no weekly summary", async () => {
        send.mockResolvedValue({});
        renderWithQueryClient(<AlertChannelDialog projectID={ALL_PROJECTS} channel={ofServer} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.queryByRole("checkbox", { name: "Send a weekly summary" })).toBeNull();
        await userEvent.click(screen.getByRole("combobox", { name: "Alerts" }));
        await userEvent.click(await screen.findByRole("option", { name: "No alerts" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(nth(saves(), 0)[0]).toBe("/api/v1/admin/alert_channels/w1");
        expect(sentBody()).toEqual({ name: "Pager", least_severity: "", host_events: true, events: [], time_zone: "Europe/Berlin", language: "en-US", settings: {} });
    });

    it("tells at first of hosts that go online or offline, and of the disk of the server", async () => {
        send.mockResolvedValue({});
        renderWithQueryClient(<AlertChannelDialog projectID={ALL_PROJECTS} channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.type(screen.getByLabelText(/Name/), "Ops");
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        await userEvent.click(screen.getByRole("button", { name: "Add channel" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toEqual({ name: "Ops", kind: "slack", least_severity: "", host_events: true, events: ["server.disk_low"], time_zone: ownZone(), language: "en-US", settings: { url: "https://hooks.example/x" } });
    });

    it("tells a new one of accounts and rights, if its maker may read those", async () => {
        send.mockImplementation((url = "") => Promise.resolve(url.includes("/access") ? { permissions: permissionsOf(["admin:settings", "activity:read"]) } : {}));
        renderWithQueryClient(<Known><AlertChannelDialog projectID={ALL_PROJECTS} channel={null} onClose={vi.fn()} onSaved={vi.fn()} /></Known>);
        await userEvent.type(await screen.findByLabelText(/Name/), "Ops");
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        await openFold(/^Accounts and rights All/);
        await userEvent.click(screen.getByRole("checkbox", { name: "Many failed sign-ins" }));
        expect(screen.queryByRole("checkbox", { name: "Include IP addresses" })).toBeNull();
        await userEvent.click(screen.getByRole("checkbox", { name: "Tell when a host goes online or offline" }));
        await userEvent.click(screen.getByRole("checkbox", { name: "Include IP addresses" }));
        await userEvent.click(screen.getByRole("button", { name: "Add channel" }));
        await waitFor(() => expect(saves()).toHaveLength(1));
        expect(sentBody()).toMatchObject({
            events: ["server.disk_low", "account.new_admin", "account.protection_removed", "account.wide_token", "account.new_network"],
            settings: { addresses: "true" },
        });
    });

    it.each([["Turn on for the channel", true], ["Leave off", false]])("asks once whether to tell of accounts and rights: %s", async (button, on) => {
        let asks = true;
        send.mockImplementation((url = "", init?: RequestInit) => {
            if (init?.method) asks = false;
            return Promise.resolve(url.includes("/access") ? { permissions: permissionsOf(["admin:settings", "activity:read"]) } : { channels: [ofServer], unavailable: {}, ask_account_events: asks });
        });
        renderWithQueryClient(<MemoryRouter><AdminChannels /></MemoryRouter>);
        await userEvent.click(await screen.findByRole("button", { name: button }));
        await waitFor(() => expect(screen.queryByText("No channel is told when accounts or rights change")).toBeNull());
        expect(nth(saves(), 0)[0]).toBe("/api/v1/admin/alert_channels/account_events");
        expect(sentBody()).toEqual({ on });
    });

    it("does not ask who may not read the activity log", async () => {
        send.mockImplementation((url = "") => Promise.resolve(url.includes("/access") ? { permissions: permissionsOf(["admin:settings"]) } : { channels: [ofServer], unavailable: {}, ask_account_events: true }));
        renderWithQueryClient(<MemoryRouter><AdminChannels /></MemoryRouter>);
        await screen.findByText(/Alerts from high on/);
        expect(screen.queryByText("No channel is told when accounts or rights change")).toBeNull();
    });

    it("tells of others with the same address", async () => {
        const warn = vi.spyOn(toast, "warning");
        send.mockResolvedValue({ same_address: [{ name: "Chat", project: "Shop" }, { name: "Ops" }] });
        renderWithQueryClient(<AlertChannelDialog projectID={ALL_PROJECTS} channel={ofServer} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(warn).toHaveBeenCalledWith("The same address also gets the messages of “Chat” in the project Shop, “Ops”, a channel of the server. Both are sent."));
    });
});
