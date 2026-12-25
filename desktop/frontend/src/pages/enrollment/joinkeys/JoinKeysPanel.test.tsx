import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { setLanguage } from "@/i18n";
import type { JoinKey } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ getJoinPolicy: vi.fn(), listJoinKeys: vi.fn(), createJoinKey: vi.fn(), revokeJoinKey: vi.fn(), getServerInfo: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), ...api }));
const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }) }));

import JoinKeysPanel from "./JoinKeysPanel";

const key: JoinKey = {
    key_id: "plt_one", created_by_user: "u1", created_at: "2026-01-01T00:00:00Z", expires_at: "2030-01-01T00:00:00Z", description: "Web image",
    max_uses: 20, uses: 3, status: "pending", server_endpoint: "p.example:443", includes_server: true, hosts: [], networks: ["10.0.0.0/8"], tags: [{ key: "env", value: "prod" }],
};

beforeEach(async () => {
    vi.clearAllMocks();
    as.role = "admin";
    await setLanguage("en-US");
    api.getJoinPolicy.mockResolvedValue({ enabled: true, search: true });
    api.listJoinKeys.mockResolvedValue({ items: [key] });
    api.getServerInfo.mockResolvedValue({ public_addr: "p.example:443" });
    api.createJoinKey.mockResolvedValue({ text: "pjoin_abc", key });
    api.revokeJoinKey.mockResolvedValue(undefined);
});

const show = () => renderWithQueryClient(<MemoryRouter><JoinKeysPanel /></MemoryRouter>);
const open = async () => {
    const button = await screen.findByRole("button", { name: "New join key" });
    await waitFor(() => expect(button).toBeEnabled());
    await userEvent.click(button);
    const dialog = await screen.findByRole("dialog");
    await waitFor(() => expect(within(dialog).getByLabelText("Agent should dial")).toHaveValue("p.example:443"));
    return dialog;
};

it("makes a key without an end and a limit only when both are chosen, with a warning", async () => {
    show();
    const dialog = await open();
    expect(within(dialog).queryByRole("alert")).toBeNull();
    await userEvent.click(within(dialog).getByRole("checkbox", { name: "No limit" }));
    await userEvent.click(within(dialog).getByRole("checkbox", { name: "No end date" }));
    expect(within(dialog).getByRole("alert")).toHaveTextContent(/until you revoke it/);
    await userEvent.click(within(dialog).getByRole("button", { name: "Create key" }));
    await waitFor(() => expect(api.createJoinKey).toHaveBeenCalled());
    const [, asked] = api.createJoinKey.mock.calls[0]!;
    expect(asked).toMatchObject({ no_end: true, no_limit: true });
    expect(asked).not.toHaveProperty("ttl_seconds");
    expect(asked).not.toHaveProperty("max_uses");
});

it("warns of keys that will soon stop working", async () => {
    api.listJoinKeys.mockResolvedValue({ items: [{ ...key, uses: 19 }, { ...key, key_id: "plt_two", description: "Endless", expires_at: undefined, max_uses: undefined }] });
    show();
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Web image");
    expect(alert).not.toHaveTextContent("Endless");
    expect(screen.getByText("plt_two").closest("tr")).toHaveTextContent("3/∞");
    expect(screen.getByText("Never")).toBeInTheDocument();
});

it("makes a key with its limits, and shows it until it is saved", async () => {
    show();
    const dialog = await open();
    await userEvent.type(within(dialog).getByLabelText("Hosts"), "20");
    await userEvent.type(within(dialog).getByLabelText("Valid for (days)"), "2");
    await userEvent.click(within(dialog).getByRole("switch"));
    await userEvent.click(within(dialog).getByRole("button", { name: /Networks, tags/ }));
    await userEvent.type(within(dialog).getByLabelText(/Allowed networks/), "10.0.0.0/8, 192.0.2.1");
    await userEvent.type(within(dialog).getByLabelText(/Tags/), "env=a=b web");
    await userEvent.type(within(dialog).getByLabelText(/Hosts to ask/), "10.0.0.5");
    await userEvent.click(within(dialog).getByRole("button", { name: "Create key" }));
    const secret = await screen.findByText("platypus-agent join pjoin_abc");
    expect(api.createJoinKey).toHaveBeenCalledWith("p1", {
        description: "", server_endpoint: "p.example:443", include_server: false, ttl_seconds: 172800, max_uses: 20,
        hosts: ["10.0.0.5"], networks: ["10.0.0.0/8", "192.0.2.1"], tags: [{ key: "env", value: "a=b" }, { key: "web" }],
    });
    await userEvent.keyboard("{Escape}");
    expect(secret).toBeInTheDocument();
});

it("always has the server's address in the key where hosts do not answer", async () => {
    api.getJoinPolicy.mockResolvedValue({ enabled: true, search: false });
    show();
    const dialog = await open();
    expect(within(dialog).queryByRole("switch")).toBeNull();
    await userEvent.click(within(dialog).getByRole("button", { name: "Create key" }));
    await waitFor(() => expect(api.createJoinKey).toHaveBeenCalledWith("p1", expect.objectContaining({ include_server: true, max_uses: undefined, ttl_seconds: undefined })));
});

it("lists keys, and revokes one after a question", async () => {
    show();
    const row = (await screen.findByText("plt_one")).closest("tr")!;
    expect(row).toHaveTextContent("Active3/20");
    expect(row).toHaveTextContent("10.0.0.0/8 env=prod");
    await userEvent.click(within(row).getByRole("button", { name: "Revoke plt_one" }));
    expect(api.revokeJoinKey).not.toHaveBeenCalled();
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Revoke" }));
    expect(api.revokeJoinKey).toHaveBeenCalledWith("p1", "plt_one");
});

it("says that the project has it off, and who may change that gets the way", async () => {
    api.getJoinPolicy.mockResolvedValue({ enabled: false, search: true });
    show();
    expect(await screen.findByText(/off in this project/)).toBeInTheDocument();
    expect(screen.getByRole("button", { name: "New join key" })).toBeDisabled();
    expect(screen.getByRole("link", { name: "Project settings" })).toHaveAttribute("href", "/projects/shop/settings/general");
});
