import { describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "x", name: "X" }) }));
vi.mock("./HostTags", () => ({ default: () => null }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getRelayPolicy: async () => ({ enabled: false, server_enabled: false, never_hosts: [], refusing_hosts: [] }),
}));

import type { Host } from "@/lib/api";
import type { Permission } from "@/lib/permissions";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import HostHeader from "./HostHeader";

const host = {
    id: "h1",
    project_id: "p1",
    agent_id: "a1",
    hostname: "web-1",
    os: "linux",
    online: true,
    approval_status: "approved",
    first_seen_at: new Date().toISOString(),
    last_seen_at: new Date().toISOString(),
} as Host;

const show = (role: string | Permission[], live = true, look_only = false) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostHeader host={{ ...host, look_only }} access={accessAs(role)} live={live} />
        </MemoryRouter>,
    );
const terminal = () => screen.queryByRole("button", { name: "Open terminal" });
const menu = async () => {
    const more = screen.queryByRole("button", { name: "More actions" });
    if (!more) return [];
    await userEvent.click(more);
    await waitFor(() => expect(screen.queryByText("Loading…")).toBeNull());
    return screen.getAllByRole("menuitem").map((item) => item.textContent);
};

describe("<HostHeader>", () => {
    it("offers an admin the terminal, and to stop or remove what is online", async () => {
        show("admin");
        expect(terminal()).toBeEnabled();
        expect(await menu()).toEqual(["Mute alerts…", "Stop agent…", "Remove host…"]);
    });

    it("offers no terminal and no stop on a look-only host, and says what it is", async () => {
        show("admin", true, true);
        expect(terminal()).toBeNull();
        await userEvent.click(await screen.findByRole("button", { name: "Look only" }));
        const dialog = await screen.findByRole("dialog", { name: "Look only" });
        expect(dialog).toHaveTextContent("sudo platypus-agent look-only off");
        await userEvent.click(within(dialog).getAllByRole("button", { name: "Close" })[0]!);
        expect(await menu()).toEqual(["Mute alerts…", "Remove host…"]);
    });

    it("offers an admin to archive or remove what is offline", async () => {
        show("admin", false);
        expect(await menu()).toEqual(["Mute alerts…", "Archive host…", "Remove host…"]);
    });

    it.each<[string, string | Permission[], string[]]>([
        ["an operator the terminal and to mute", "operator", ["Mute alerts…"]],
        ["a custom role with hosts:exec the terminal only", ["hosts:exec"], []],
    ])("offers %s", async (_, role, more) => {
        show(role);
        expect(terminal()).toBeEnabled();
        expect(await menu()).toEqual(more);
    });

    it("tells a viewer that there is nothing to change", () => {
        show("viewer");
        expect(terminal()).toBeNull();
        expect(screen.getByText("Your role lets you look but not change anything.")).toBeInTheDocument();
    });

    it("says which permission the terminal needs", () => {
        show(["hosts:manage"]);
        expect(terminal()).toBeDisabled();
        expect(screen.getByTitle("You need permission to use hosts:exec")).toBeInTheDocument();
    });
});
