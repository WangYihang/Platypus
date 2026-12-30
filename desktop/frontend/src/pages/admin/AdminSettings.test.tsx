import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import { type SettingDescriptor, listSettings } from "@/lib/api";
import { refreshPage } from "@/lib/refreshPage";
import { unsavedNow } from "@/components/unsaved";

import AdminSettings from "./AdminSettings";

vi.mock("@/lib/api", async (real) => ({
    ...(await real<typeof import("@/lib/api")>()),
    listSettings: vi.fn(),
}));

const setting = (key: string, value: number) =>
    ({ key, label: key, section: "auth", type: "int", effective: value, default: 1, source: "db", description: "" }) as unknown as SettingDescriptor;

it("keeps what is typed when the settings load again", async () => {
    const client = new QueryClient();
    vi.mocked(listSettings).mockResolvedValue([setting("a", 5), setting("b", 5)]);
    render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <AdminSettings />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    const field = (key: string) => screen.getByTestId(`setting-${key}`).querySelector("input")!;
    await screen.findByTestId("setting-a");
    fireEvent.change(field("a"), { target: { value: "42" } });

    vi.mocked(listSettings).mockResolvedValue([setting("a", 6), setting("b", 6)]);
    await refreshPage(client);
    await waitFor(() => expect(field("b").value).toBe("6"));
    expect(field("a").value).toBe("42");
});

it("asks before a typed value is lost, but not before a choice is", async () => {
    vi.mocked(listSettings).mockResolvedValue([setting("a", 5), { ...setting("on", 0), type: "bool", effective: false }]);
    render(
        <QueryClientProvider client={new QueryClient()}>
            <MemoryRouter>
                <AdminSettings />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    fireEvent.click((await screen.findByTestId("setting-on")).querySelector("[role=switch]")!);
    expect(screen.getByRole("switch")).toBeChecked();
    expect(unsavedNow()).toHaveLength(0);
    fireEvent.change(screen.getByTestId("setting-a").querySelector("input")!, { target: { value: "42" } });
    expect(unsavedNow()).toHaveLength(1);
});

it("goes to the setting that the address names", async () => {
    vi.mocked(listSettings).mockResolvedValue([setting("a", 5), setting("auth.min_password_length", 8)]);
    const scroll = vi.fn();
    Element.prototype.scrollIntoView = scroll;
    render(
        <QueryClientProvider client={new QueryClient()}>
            <MemoryRouter initialEntries={["/admin/settings#auth.min_password_length"]}>
                <AdminSettings />
            </MemoryRouter>
        </QueryClientProvider>,
    );
    await waitFor(() => expect(document.activeElement).toHaveAttribute("id", "auth.min_password_length"));
    expect(scroll).toHaveBeenCalledTimes(1);
});
