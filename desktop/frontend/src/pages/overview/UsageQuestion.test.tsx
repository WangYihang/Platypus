import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { getUsageStatistics, shareUsageStatistics, type UsageStatistics } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import UsageQuestion from "./UsageQuestion";

const caller = vi.hoisted(() => ({ role: "admin" }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(caller.role) };
});
vi.mock("@/lib/api", async (real) => ({
    ...(await real<typeof import("@/lib/api")>()),
    getUsageStatistics: vi.fn(),
    shareUsageStatistics: vi.fn(),
}));

const ask = { available: true, off: false, ask: true, sharing: false, keep_days: 90, document: { id: "" }, fields: [] } as unknown as UsageStatistics;
const show = () =>
    renderWithQueryClient(
        <MemoryRouter>
            <UsageQuestion />
        </MemoryRouter>,
    );

beforeEach(() => {
    vi.clearAllMocks();
    caller.role = "admin";
    vi.mocked(getUsageStatistics).mockResolvedValue(ask);
});

it.each([
    ["Share", true],
    ["No thanks", false],
])("%s is the answer, and the question goes away", async (name, share) => {
    vi.mocked(shareUsageStatistics).mockResolvedValue({ ...ask, ask: false, sharing: share });
    show();
    expect(await screen.findByText(/a random number, which is made when you agree/)).toBeTruthy();
    expect(shareUsageStatistics).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name }));
    await waitFor(() => expect(screen.queryByTestId("usage-question")).toBeNull());
    expect(vi.mocked(shareUsageStatistics).mock.calls[0]![0]).toBe(share);
});

it("says why it asks again after a yes", async () => {
    show();
    expect(await screen.findByText(/Nothing is sent before you agree/)).toBeTruthy();
    vi.mocked(getUsageStatistics).mockResolvedValue({ ...ask, id: "abc" });
    show();
    expect(await screen.findByText(/would send something else/)).toBeTruthy();
    expect(screen.getAllByText(/Nothing is sent before you agree/)).toHaveLength(1);
});

it("does not ask again, nor without an address", async () => {
    vi.mocked(getUsageStatistics).mockResolvedValue({ ...ask, ask: false });
    show();
    await waitFor(() => expect(getUsageStatistics).toHaveBeenCalled());
    expect(screen.queryByTestId("usage-question")).toBeNull();
});

it("does not ask who may not answer for the server", () => {
    caller.role = "operator";
    show();
    expect(getUsageStatistics).not.toHaveBeenCalled();
    expect(screen.queryByTestId("usage-question")).toBeNull();
});
