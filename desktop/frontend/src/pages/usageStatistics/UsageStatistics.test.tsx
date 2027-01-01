import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { getUsageStatistics, shareUsageStatistics, type UsageStatistics } from "@/lib/api/usageStatistics";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { off, on, sent, unanswered } from "@/testing/usageStatistics";
import UsageNotice from "./UsageNotice";
import UsageStatisticsCard from "./UsageStatisticsCard";

vi.mock("@/lib/api/usageStatistics", () => ({ getUsageStatistics: vi.fn(), shareUsageStatistics: vi.fn() }));

beforeEach(() => vi.clearAllMocks());

async function card(state: UsageStatistics) {
    vi.mocked(getUsageStatistics).mockResolvedValue(state);
    renderWithQueryClient(<UsageStatisticsCard />);
    return screen.findByRole("switch", { name: "Share usage statistics" });
}

it("switches on and off at once", async () => {
    vi.mocked(shareUsageStatistics).mockResolvedValueOnce(on).mockResolvedValueOnce(off);
    const control = await card(off);
    expect(control).not.toBeChecked();
    await userEvent.click(control);
    await waitFor(() => expect(control).toBeChecked());
    expect(screen.getByText(/The first message is sent on/)).toBeInTheDocument();
    await userEvent.click(control);
    await waitFor(() => expect(control).not.toBeChecked());
    expect(vi.mocked(shareUsageStatistics).mock.calls.map(([share]) => share)).toEqual([true, false]);
});

it("shows the last message that was sent", async () => {
    await card(sent);
    expect(screen.getByText(/^Last message: .*2027/)).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "The last message" }));
    expect(screen.getByText(/"version": "2.14.9"/)).toBeInTheDocument();
});

it("says that the last one did not arrive", async () => {
    await card({ ...sent, last: { ...sent.last!, arrived: false } });
    expect(screen.getByText(/^The last attempt did not arrive/)).toBeInTheDocument();
});

it("is grey and says why when the configuration switches it off", async () => {
    const control = await card({ ...sent, next: undefined, off_by: "do_not_track" });
    expect(control).toBeDisabled();
    expect(control).not.toBeChecked();
    expect(screen.getByText("DO_NOT_TRACK")).toBeInTheDocument();
    expect(screen.getByText(/^Sharing was agreed to before/)).toBeInTheDocument();
});

it("speaks of no earlier yes where there was none", async () => {
    await card({ ...off, off_by: "usage_statistics" });
    expect(screen.getByText("PLATYPUS_USAGE_STATISTICS")).toBeInTheDocument();
    expect(screen.queryByText(/agreed to before/)).toBeNull();
});

it("has neither card nor notice in a build without a receiver", async () => {
    vi.mocked(getUsageStatistics).mockResolvedValue({ available: false, ask: false, sharing: false });
    const { container } = renderWithQueryClient(
        <>
            <UsageStatisticsCard />
            <UsageNotice />
        </>,
    );
    await waitFor(() => expect(getUsageStatistics).toHaveBeenCalled());
    expect(container).toBeEmptyDOMElement();
});

it.each([
    ["Do not share", false, off],
    ["Share", true, on],
])("the notice goes away with %s", async (name, share, now) => {
    vi.mocked(getUsageStatistics).mockResolvedValue(unanswered);
    vi.mocked(shareUsageStatistics).mockResolvedValue(now);
    renderWithQueryClient(<UsageNotice />);
    await screen.findByText("Share usage statistics?");
    expect(shareUsageStatistics).not.toHaveBeenCalled(); // to look at it is no answer
    await userEvent.click(screen.getByRole("button", { name }));
    await waitFor(() => expect(screen.queryByText("Share usage statistics?")).toBeNull());
    expect(vi.mocked(shareUsageStatistics).mock.calls[0]?.[0]).toBe(share);
});
