import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, describe, expect, it, vi } from "vitest";

import type { AlertWebhook } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import AlertWebhookDialog from "./AlertWebhookDialog";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authJSON: vi.fn() }));
const send = vi.mocked(authJSON);
const sentBody = () => JSON.parse(send.mock.calls[0][1]!.body as string) as unknown;

const stored: AlertWebhook = { id: "w1", name: "Pager", format: "generic", host: "pager.example", enabled: true, signed: true };

describe("<AlertWebhookDialog>", () => {
    beforeEach(() => send.mockReset().mockResolvedValue({}));

    it("keeps the stored URL and key when their fields stay empty", async () => {
        renderWithQueryClient(<AlertWebhookDialog projectID="p1" webhook={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        expect(screen.getByText("Leave empty to keep the one at pager.example.")).toBeInTheDocument();
        await userEvent.type(screen.getByLabelText(/Name/), " 2");
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager 2" });
    });

    it("removes the signing key when asked to", async () => {
        renderWithQueryClient(<AlertWebhookDialog projectID="p1" webhook={stored} onClose={vi.fn()} onSaved={vi.fn()} />);
        await userEvent.click(screen.getByRole("checkbox", { name: "Remove the signing key" }));
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Pager", signing_key: "" });
    });

    it("asks for a URL of a new one, and for no key in the Slack format", async () => {
        renderWithQueryClient(<AlertWebhookDialog projectID="p1" webhook={null} onClose={vi.fn()} onSaved={vi.fn()} />);
        const add = screen.getByRole("button", { name: "Add webhook" });
        await userEvent.type(screen.getByLabelText(/Name/), "Chat");
        expect(add).toBeDisabled();
        expect(screen.queryByLabelText("Signing key")).toBeNull();
        await userEvent.type(screen.getByLabelText(/URL/), "https://hooks.example/x");
        await userEvent.click(add);
        await waitFor(() => expect(send).toHaveBeenCalled());
        expect(sentBody()).toEqual({ name: "Chat", url: "https://hooks.example/x", format: "slack" });
    });
});
