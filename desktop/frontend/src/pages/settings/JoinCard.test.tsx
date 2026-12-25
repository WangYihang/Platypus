import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { setLanguage } from "@/i18n";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ getJoinPolicy: vi.fn(), setJoinPolicy: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), ...api }));
const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import JoinCard from "./JoinCard";

beforeEach(async () => {
    vi.clearAllMocks();
    as.role = "admin";
    await setLanguage("en-US");
    api.getJoinPolicy.mockResolvedValue({ enabled: false, search: true });
    api.setJoinPolicy.mockImplementation(async (_: string, enabled: boolean) => ({ enabled, search: true }));
});

const show = () => renderWithQueryClient(<MemoryRouter><JoinCard project={{ id: "p1", slug: "shop" }} /></MemoryRouter>);
const button = () => screen.findByRole("switch", { name: "Let hosts join with a key" });

it("turns on at once and leads to the keys, and off only after a question", async () => {
    show();
    await userEvent.click(await button());
    expect(api.setJoinPolicy).toHaveBeenLastCalledWith("p1", true);
    await waitFor(async () => expect(await button()).toBeChecked());
    expect(screen.getByRole("link", { name: "Manage keys" })).toHaveAttribute("href", "/projects/shop/hosts/enrollment/join-keys");
    await userEvent.click(await button());
    expect(api.setJoinPolicy).toHaveBeenCalledTimes(1);
    await userEvent.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Turn off" }));
    expect(api.setJoinPolicy).toHaveBeenLastCalledWith("p1", false);
});

it("lets a viewer change nothing", async () => {
    as.role = "viewer";
    show();
    expect(await button()).toBeDisabled();
});
