import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { deleteUsageStatistics, getUsageStatistics, shareUsageStatistics, type UsageStatistics } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import UsageStatisticsCard from "./UsageStatisticsCard";

vi.mock("@/lib/api", async (real) => ({
    ...(await real<typeof import("@/lib/api")>()),
    getUsageStatistics: vi.fn(),
    shareUsageStatistics: vi.fn(),
    deleteUsageStatistics: vi.fn(),
}));

const texts = (name: string) => ({ name, what: { en: `what ${name}`, zh: "" }, why: { en: `why ${name}`, zh: "" } });
const document = { id: "", hosts: "1-10", features: [], agent_systems: ["linux/amd64", "other"] };
const off = {
    available: true, off: false, ask: false, sharing: false, keep_days: 90, document,
    fields: ["id", "hosts", "features", "agent_systems"].map(texts),
} as unknown as UsageStatistics;
const sent = { at: "2027-01-05T10:00:00Z", ok: true, document: { ...document, id: "abc", hosts: "11-50" } };
const on = { ...off, sharing: true, id: "abc", next: "2027-01-12T10:00:00Z", last: sent } as unknown as UsageStatistics;

async function open(state: UsageStatistics) {
    vi.mocked(getUsageStatistics).mockResolvedValue(state);
    renderWithQueryClient(<UsageStatisticsCard />);
    await waitFor(() => expect(getUsageStatistics).toHaveBeenCalled());
    await screen.findByRole("switch");
    return userEvent.setup();
}
const click = async (user: ReturnType<typeof userEvent.setup>, role: string, name: string | RegExp) =>
    user.click(await screen.findByRole(role, { name }));

beforeEach(() => vi.clearAllMocks());

it("shows every field with its value and what it is for", async () => {
    const user = await open(off);
    await click(user, "button", "What would be sent now");
    for (const text of ["made when you agree", "1-10", "none", "linux/amd64, other", "what hosts", "Purpose: why hosts"]) {
        expect(screen.getByText(text)).toBeTruthy();
    }
    expect(screen.queryByText("Random number of this server")).toBeNull();
});

it("switches on, and shows the number and the next document", async () => {
    vi.mocked(shareUsageStatistics).mockResolvedValue({ ...on, last: undefined });
    const user = await open(off);
    await click(user, "switch", "Share usage statistics");
    expect(shareUsageStatistics).toHaveBeenCalledWith(true);
    expect(await screen.findByText("abc")).toBeTruthy();
    expect(screen.getByText(/The next document is sent on/)).toBeTruthy();
});

it("asks before it stops, and deletes only when asked to", async () => {
    vi.mocked(shareUsageStatistics).mockResolvedValue({ ...on, sharing: false, next: undefined });
    const user = await open(on);
    await click(user, "switch", "Share usage statistics");
    expect(shareUsageStatistics).not.toHaveBeenCalled();
    await click(user, "button", "Stop sharing");
    expect(await screen.findByRole("button", { name: "Delete what was sent" })).toBeTruthy();
    expect(shareUsageStatistics).toHaveBeenCalledWith(false);
    expect(deleteUsageStatistics).not.toHaveBeenCalled();
});

it("says plainly that nothing was deleted, and offers it again", async () => {
    vi.mocked(shareUsageStatistics).mockResolvedValue({ ...on, sharing: false, next: undefined });
    vi.mocked(deleteUsageStatistics).mockRejectedValue(new ApiError(502, "no answer"));
    const user = await open(on);
    await click(user, "switch", "Share usage statistics");
    await click(user, "checkbox", "Also delete what was sent");
    await click(user, "button", "Stop sharing");
    expect(await screen.findByText(/What was sent is not deleted/)).toBeTruthy();
    expect(screen.getByText("abc")).toBeTruthy();

    vi.mocked(deleteUsageStatistics).mockResolvedValue(off);
    await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
    await click(user, "button", "Delete what was sent");
    await user.click(within(await screen.findByRole("alertdialog")).getByRole("button", { name: "Delete what was sent" }));
    await waitFor(() => expect(screen.queryByText("abc")).toBeNull());
    expect(screen.queryByText(/What was sent is not deleted/)).toBeNull();
});

it("shows why the last attempt failed", async () => {
    await open({ ...on, last: { ...sent, ok: false, error: "no such host" } } as unknown as UsageStatistics);
    expect(screen.getByText(/The last attempt failed on .*no such host/)).toBeTruthy();
    expect(screen.queryByText("What was sent last")).toBeNull();
});

it("cannot be switched on against the configuration", async () => {
    await open({ ...off, off: true });
    expect(screen.getByRole("switch")).toHaveProperty("disabled", true);
    expect(screen.getByText(/Switched off in the configuration/)).toBeTruthy();
});

it("is not there without an address to send to", async () => {
    vi.mocked(getUsageStatistics).mockResolvedValue({ ...off, available: false });
    renderWithQueryClient(<UsageStatisticsCard />);
    await waitFor(() => expect(getUsageStatistics).toHaveBeenCalled());
    expect(screen.queryByTestId("usage-statistics")).toBeNull();
});
