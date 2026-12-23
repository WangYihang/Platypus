import { fireEvent, screen, waitFor } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { getUsageStatistics, type UsageStatistics } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import UsageStatisticsCard from "./UsageStatisticsCard";

vi.mock("@/lib/api", async (real) => ({
    ...(await real<typeof import("@/lib/api")>()),
    getUsageStatistics: vi.fn(),
}));

const texts = (name: string) => ({ name, what: { en: `what ${name}`, zh: "" }, why: { en: `why ${name}`, zh: "" } });
const statistics = {
    available: true,
    keep_days: 90,
    document: { id: "", hosts: "1-10", features: [], agent_systems: ["linux/amd64", "other"] },
    fields: ["id", "hosts", "features", "agent_systems"].map(texts),
} as unknown as UsageStatistics;

it("shows every field with its value and what it is for", async () => {
    vi.mocked(getUsageStatistics).mockResolvedValue(statistics);
    renderWithQueryClient(<UsageStatisticsCard />);
    fireEvent.click(await screen.findByRole("button", { name: "What would be sent" }));
    for (const text of ["made when you agree", "1-10", "none", "linux/amd64, other", "what hosts", "why hosts"]) {
        expect(screen.getByText(text)).toBeTruthy();
    }
});

it("is not there without an address to send to", async () => {
    vi.mocked(getUsageStatistics).mockResolvedValue({ available: false, keep_days: 90 });
    renderWithQueryClient(<UsageStatisticsCard />);
    await waitFor(() => expect(getUsageStatistics).toHaveBeenCalled());
    expect(screen.queryByTestId("usage-statistics")).toBeNull();
});
