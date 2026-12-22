import { describe, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "x", name: "X" }) }));
vi.mock("./HostTags", () => ({ default: () => null }));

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

const show = (role: string | Permission[]) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostHeader host={host} access={accessAs(role)} live />
        </MemoryRouter>,
    );
const terminal = () => screen.queryByRole("button", { name: "Open terminal" });
const archive = async () => {
    const more = screen.queryByRole("button", { name: "More actions" });
    if (!more) return null;
    await userEvent.click(more);
    return screen.queryByRole("menuitem", { name: /Archive/ });
};

describe("<HostHeader>", () => {
    it("offers an admin the terminal and archiving", async () => {
        show("admin");
        expect(terminal()).toBeEnabled();
        expect(await archive()).toBeInTheDocument();
    });

    it.each<[string, string | Permission[]]>([
        ["an operator", "operator"],
        ["a custom role with hosts:exec", ["hosts:exec"]],
    ])("offers %s the terminal only", async (_, role) => {
        show(role);
        expect(terminal()).toBeEnabled();
        expect(await archive()).toBeNull();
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
