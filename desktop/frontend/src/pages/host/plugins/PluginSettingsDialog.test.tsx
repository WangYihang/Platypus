import { beforeEach, describe, expect, it, vi } from "vitest";
import { render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";

const toasts = vi.hoisted(() => ({ success: vi.fn(), warning: vi.fn(), error: vi.fn() }));
vi.mock("sonner", () => ({ toast: toasts }));
vi.mock("@/lib/api/agents/plugins", () => ({ getPluginSettings: vi.fn(), savePluginSettings: vi.fn() }));
vi.mock("@/lib/api", () => ({ listProjectSecrets: vi.fn(), createProjectSecret: vi.fn() }));

import { createProjectSecret, listProjectSecrets } from "@/lib/api";
import { type InstalledPlugin, type PluginSettings, getPluginSettings, savePluginSettings } from "@/lib/api/agents/plugins";
import { ApiError } from "@/lib/apiError";
import PluginSettingsDialog from "./PluginSettingsDialog";

const secret = (secret_id: string, name: string, revoked = false) => ({ secret_id, name, revoked, project_id: "p", created_at: "2026-01-01T00:00:00Z" });
const saved: PluginSettings = {
    plugin_id: "com.example.mailer",
    version: "1.2.0",
    schema: { type: "object", required: ["url"], properties: { url: { type: "string", description: "Address" }, password: { type: "string", description: "Password" } } },
    schema_version: 1,
    secret_fields: ["/password"],
    settings: {},
    digest: "d1",
    publisher_key_id: "0123456789abcdef",
    granted_capabilities: ["log", "net.http"],
    declared_scopes: [{ family: "net.http", hosts: ["mail.example.com"] }, { family: "exec", commands: ["sendmail"] }],
};
const plugin = {
    id: "com.example.mailer",
    name: "Mailer",
    version: "1.2.0",
    granted_capabilities: ["log"],
} as unknown as InstalledPlugin;

function open(settings: Partial<PluginSettings> = {}, mayNotChoose = "") {
    vi.mocked(getPluginSettings).mockResolvedValue({ ...saved, ...settings });
    const onSaved = vi.fn();
    render(
        <QueryClientProvider client={new QueryClient()}>
            <PluginSettingsDialog open projectID="p" agentID="a" plugin={plugin} mayNotSave="" mayNotChoose={mayNotChoose} onClose={vi.fn()} onSaved={onSaved} />
        </QueryClientProvider>,
    );
    return onSaved;
}

const sent = () => vi.mocked(savePluginSettings).mock.calls[0]?.[3];

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listProjectSecrets).mockResolvedValue([secret("sec_1", "smtp", true), secret("sec_2", "smtp"), secret("sec_3", "old", true)]);
    vi.mocked(savePluginSettings).mockResolvedValue({ ...saved });
});

describe("<PluginSettingsDialog>", () => {
    it("sends a secret that was just made, and never its value", async () => {
        vi.mocked(createProjectSecret).mockResolvedValue(secret("sec_9", "token"));
        const user = userEvent.setup();
        const onSaved = open();
        await user.type(await screen.findByLabelText(/Address/), "https://mail.example.com");
        await user.click(screen.getByRole("button", { name: "New secret" }));
        const form = within(screen.getByRole("group", { name: "New secret" }));
        await user.type(form.getByLabelText("Name"), "token");
        await user.type(form.getByLabelText("Value"), "hunter2{Enter}");
        await waitFor(() => expect(createProjectSecret).toHaveBeenCalledWith("p", { name: "token", value: "hunter2" }));
        await waitFor(() => expect(screen.queryByRole("group", { name: "New secret" })).toBeNull());
        expect(savePluginSettings).not.toHaveBeenCalled();
        await user.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(onSaved).toHaveBeenCalled());
        expect(sent()).toEqual({ digest: "d1", settings: { url: "https://mail.example.com", password: { $secret: "sec_9" } } });
        expect(toasts.success).toHaveBeenCalled();
    });

    it("says what the plugin may reach, not what it was not given", async () => {
        open();
        expect(await screen.findByText("mail.example.com")).toBeVisible();
        expect(screen.queryByText("sendmail")).toBeNull();
    });

    it("shows what the plugin may do now if it has changed, and keeps what was entered", async () => {
        vi.mocked(savePluginSettings).mockRejectedValueOnce(new ApiError(409, '{"error":"x","code":"changed_meanwhile"}'));
        const user = userEvent.setup();
        const onSaved = open();
        await user.type(await screen.findByLabelText(/Address/), "x");
        vi.mocked(getPluginSettings).mockResolvedValue({ ...saved, digest: "d2", declared_scopes: [{ family: "net.http", hosts: ["elsewhere.example"] }] });
        await user.click(screen.getByRole("button", { name: "Save" }));
        expect(await screen.findByText(/The plugin has changed, look again/)).toBeVisible();
        expect(screen.getByText("elsewhere.example")).toBeVisible();
        expect(onSaved).not.toHaveBeenCalled();
        await user.click(screen.getByRole("button", { name: "Save" }));
        await waitFor(() => expect(onSaved).toHaveBeenCalled());
        expect(vi.mocked(savePluginSettings).mock.calls[1]?.[3]).toEqual({ digest: "d2", settings: { url: "x" } });
    });

    it("shows a replaced secret by its name, and one that is gone as revoked", async () => {
        open({ settings: { password: { $secret: "sec_1" } } });
        await waitFor(() => expect(screen.getByLabelText(/Password/)).toHaveTextContent("smtp"));
        expect(screen.getByLabelText(/Password/)).not.toHaveTextContent("revoked");
    });

    it("says why the plugin works without its settings", async () => {
        open({ settings: { password: { $secret: "sec_3" } }, need: "secret_gone" });
        await waitFor(() => expect(screen.getByLabelText(/Password/)).toHaveTextContent("old (revoked)"));
        expect(screen.getByText("The plugin works without its settings")).toBeVisible();
    });

    it("lets nobody save a secret who may not choose one", async () => {
        open({ settings: { url: "x", password: { $secret: "sec_2" } } }, "You need permission");
        expect(await screen.findByLabelText(/Password/)).toBeDisabled();
        await userEvent.click(screen.getByRole("button", { name: "Save" }));
        expect(savePluginSettings).not.toHaveBeenCalled();
        expect(listProjectSecrets).not.toHaveBeenCalled();
    });

    it("says that the host does not have the settings yet", async () => {
        vi.mocked(savePluginSettings).mockResolvedValue({ ...saved, not_sent: "it is offline" });
        open({ settings: { url: "x" } });
        await userEvent.click(await screen.findByRole("button", { name: "Save" }));
        await waitFor(() => expect(toasts.warning).toHaveBeenCalledWith(expect.stringContaining("it is offline")));
    });
});
