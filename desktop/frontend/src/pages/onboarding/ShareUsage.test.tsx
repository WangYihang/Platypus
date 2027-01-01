import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { beforeEach, expect, it, vi } from "vitest";

import { getUsageStatistics, shareUsageStatistics } from "@/lib/api/usageStatistics";
import { off, on, unanswered } from "@/testing/usageStatistics";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import ShareUsage from "./ShareUsage";

vi.mock("@/lib/api/usageStatistics", () => ({ getUsageStatistics: vi.fn(), shareUsageStatistics: vi.fn() }));

const onDone = vi.fn();
const answers = () => vi.mocked(shareUsageStatistics).mock.calls.map(([share]) => share);

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(getUsageStatistics).mockResolvedValue(unanswered);
    vi.mocked(shareUsageStatistics).mockImplementation((share) => Promise.resolve(share ? on : off));
});

it("has answered no before anybody does anything, and goes on without another answer", async () => {
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    await screen.findByRole("heading", { name: "Share usage statistics?" });
    await waitFor(() => expect(answers()).toEqual([false]));
    expect(onDone).not.toHaveBeenCalled();
    await userEvent.click(screen.getByRole("button", { name: "Do not share" }));
    expect(onDone).toHaveBeenCalledOnce();
    expect(answers()).toEqual([false]);
});

it("says yes after the no, however slow that one is", async () => {
    let noted = () => {};
    vi.mocked(shareUsageStatistics).mockImplementationOnce(() => new Promise((done) => (noted = () => done(off))));
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    await userEvent.click(await screen.findByRole("button", { name: "Share" }));
    expect(answers()).toEqual([false]);
    noted();
    await waitFor(() => expect(onDone).toHaveBeenCalledOnce());
    expect(answers()).toEqual([false, true]);
});

it("stays when the yes could not be stored", async () => {
    vi.mocked(shareUsageStatistics).mockImplementation((share) => (share ? Promise.reject(new Error("no answer")) : Promise.resolve(off)));
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    await userEvent.click(await screen.findByRole("button", { name: "Share" }));
    await waitFor(() => expect(answers()).toEqual([false, true]));
    expect(onDone).not.toHaveBeenCalled();
});

it("prefers no answer: both buttons look the same, and neither has the focus", async () => {
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    const [no, yes] = [await screen.findByRole("button", { name: "Do not share" }), screen.getByRole("button", { name: "Share" })];
    expect(no.className).toBe(yes.className);
    expect(no).not.toHaveFocus();
    expect(yes).not.toHaveFocus();
});

it("shows the message and what each field is for", async () => {
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    await userEvent.click(await screen.findByRole("button", { name: "Show the message" }));
    expect(screen.getByText(/"host_systems": \["linux", "windows"\]/)).toBeInTheDocument();
    expect(screen.getByText(/Sent to usage\.example\.com/)).toBeInTheDocument();
    expect(screen.getByText("Which database gets the work")).toBeInTheDocument();
});

it.each([
    ["a build without a receiver", () => Promise.resolve({ available: false, ask: false, sharing: false })],
    ["a server that has an answer", () => Promise.resolve(off)],
    ["one that is switched off for good", () => Promise.resolve({ ...off, off_by: "do_not_track" as const })],
    ["an error", () => Promise.reject(new Error("no answer"))],
])("asks nothing with %s", async (_, get) => {
    vi.mocked(getUsageStatistics).mockImplementation(get);
    renderWithQueryClient(<ShareUsage onDone={onDone} />);
    await waitFor(() => expect(onDone).toHaveBeenCalled());
    expect(screen.queryByRole("button")).toBeNull();
    expect(answers()).toEqual([]);
});
