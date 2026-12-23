import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AlertChannel } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { nth } from "@/lib/list";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import AlertChannelDialog from "./AlertChannelDialog";
import { CHANNEL_KINDS } from "./kinds";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authJSON: vi.fn() }));
const send = vi.mocked(authJSON);
const sentBody = () => JSON.parse(nth(send.mock.calls, 0)[1]!.body as string) as unknown;

const stored: AlertChannel = { id: "w1", project_id: "p1", created_at_ms: 1, updated_at_ms: 1, name: "Pager", kind: "json", target: "pager.example", enabled: true, host_events: true, events: [], settings: ["signing_key", "url"] };

describe("<AlertChannelDialog>", () => {
    beforeEach(() => send.mockReset().mockResolvedValue({}));

    it("keeps the stored URL and key when their fields stay empty", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.getByText("Leave empty to keep pager.example.")).toBeInTheDocument();
        await userEvent.type(screen.getByLabelText(/Name/), " 2");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager 2", host_events: true, events: [], settings: {} });
    });

    it("removes the signing key when asked to", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Remove the signing key" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager", host_events: true, events: [], settings: { signing_key: "" } });
    });

    it("adds and removes other events", async () => {
        const channel: AlertChannel = { ...stored, events: ["host.pending", "host.approved"] };
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={channel} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "A host is approved" }));
        await userEvent.click(screen.getByRole("checkbox", { name: "A terminal is opened" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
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
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Ops", host_events: false, events: [], settings: { bot_token: "1:a", chat_id: "@ops" }, kind: "telegram" });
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
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toMatchObject({ settings: { recipients: "b@example.com" } });
    });

    it("has the fields of every kind", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        for (const { label, settings } of Object.values(CHANNEL_KINDS)) {
            await userEvent.click(screen.getByRole("combobox", { name: "Kind" }));
            await userEvent.click(await screen.findByRole("option", { name: label }));
            for (const s of settings) expect(screen.getByLabelText(new RegExp(`^${s.label}`))).toBeVisible();
        }
    });

    it("asks for a URL of a new one, and for no key for Slack", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        const add = screen.getByRole("button", { name: "Add channel" });
        await userEvent.type(screen.getByLabelText(/Name/), "Chat");
        expect(add).toBeDisabled();
        expect(screen.queryByLabelText("Signing key")).toBeNull();
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        await userEvent.click(screen.getByRole("checkbox", { name: "Tell when a host goes online or offline" }));
        await userEvent.click(add);
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Chat", host_events: true, events: [], settings: { url: "https://hooks.example/x" }, kind: "slack" });
    });
});
