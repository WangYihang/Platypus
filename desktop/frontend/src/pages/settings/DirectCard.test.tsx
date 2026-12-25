import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { setLanguage } from "@/i18n";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const api = vi.hoisted(() => ({ getDirectPolicy: vi.fn(), setDirectPolicy: vi.fn() }));
vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), ...api }));
const as = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("sonner", () => ({ toast: { success: vi.fn(), error: vi.fn() } }));

import DirectCard from "./DirectCard";

const card = () => renderWithQueryClient(<MemoryRouter><DirectCard project={{ id: "p1" }} /></MemoryRouter>);
const button = () => screen.findByRole("switch", { name: "Copy large files directly" });

beforeEach(async () => {
    vi.clearAllMocks();
    as.role = "admin";
    await setLanguage("en-US");
    api.setDirectPolicy.mockImplementation(async (_: string, enabled: boolean) => ({ server_enabled: true, enabled }));
});

it("turns on and off", async () => {
    api.getDirectPolicy.mockResolvedValue({ server_enabled: true, enabled: false });
    card();
    await userEvent.click(await button());
    expect(api.setDirectPolicy).toHaveBeenLastCalledWith("p1", true);
    await waitFor(async () => expect(await button()).toBeChecked());
    await userEvent.click(await button());
    expect(api.setDirectPolicy).toHaveBeenLastCalledWith("p1", false);
});

it("says that the server has it off, and lets a viewer change nothing", async () => {
    as.role = "viewer";
    api.getDirectPolicy.mockResolvedValue({ server_enabled: false, enabled: true });
    card();
    expect(await button()).toBeDisabled();
    expect(screen.getByText(/off on this server/)).toBeInTheDocument();
});
