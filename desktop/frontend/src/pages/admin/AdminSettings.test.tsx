import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { expect, it, vi } from "vitest";

import { type SettingDescriptor, listSettings } from "@/lib/api";
import { refreshPage } from "@/lib/refreshPage";

import AdminSettings from "./AdminSettings";

vi.mock("@/lib/api", async (real) => ({
    ...(await real<typeof import("@/lib/api")>()),
    listSettings: vi.fn(),
    getUsageStatistics: () => Promise.resolve({ available: false, keep_days: 90 }),
}));

const setting = (key: string, value: number) =>
    ({ key, label: key, section: "auth", type: "int", effective: value, default: 1, source: "db", description: "" }) as unknown as SettingDescriptor;

it("keeps what is typed when the settings load again", async () => {
    const client = new QueryClient();
    vi.mocked(listSettings).mockResolvedValue([setting("a", 5), setting("b", 5)]);
    render(
        <QueryClientProvider client={client}>
            <AdminSettings />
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
