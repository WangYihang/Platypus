import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AlertChannel } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import AlertChannelDialog from "./AlertChannelDialog";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authJSON: vi.fn() }));
const send = vi.mocked(authJSON);
const sentBody = () => JSON.parse(send.mock.calls[0][1]!.body as string) as unknown;

const stored: AlertChannel = { id: "w1", name: "Pager", kind: "json", target: "pager.example", enabled: true, host_events: true, settings: ["signing_key", "url"] };

describe("<AlertChannelDialog>", () => {
    beforeEach(() => send.mockReset().mockResolvedValue({}));

    it("keeps the stored URL and key when their fields stay empty", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.getByText("Leave empty to keep pager.example.")).toBeInTheDocument();
        await userEvent.type(screen.getByLabelText(/Name/), " 2");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager 2", host_events: true, settings: {} });
    });

    it("removes the signing key when asked to", async () => {
        renderWithQueryClient(<AlertChannelDialog projectID="p1" channel={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Remove the signing key" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager", host_events: true, settings: { signing_key: "" } });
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
        expect(sentBody()).toEqual({ name: "Ops", host_events: false, settings: { bot_token: "1:a", chat_id: "@ops" }, kind: "telegram" });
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
        expect(sentBody()).toEqual({ name: "Chat", host_events: true, settings: { url: "https://hooks.example/x" }, kind: "slack" });
    });
});
