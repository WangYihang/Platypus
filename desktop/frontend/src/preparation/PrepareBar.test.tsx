import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { type Preparation, retryPreparation } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import PrepareBar from "./PrepareBar";
import { milestone, plugin, preparation, round } from "./testing";
import type { Phase } from "./usePhase";

vi.mock("@/lib/api", async (original) => ({ ...(await original<typeof import("@/lib/api")>()), retryPreparation: vi.fn(() => Promise.resolve()) }));

const onLog = vi.fn();
const show = (p: Preparation, phase: Phase, role = "admin") =>
    renderWithQueryClient(<PrepareBar projectID="p1" hostID="h1" p={p} phase={phase} access={accessAs(role)} onLog={onLog} />);
const stones = [
    { ...milestone("terminal", 2, 1), done: 1 },
    { ...milestone("files", 9, 2), done: 1 },
];
const states = () => screen.getAllByRole("listitem").map((li) => [li.textContent, li.getAttribute("data-state")]);

it("says how far a host is and what is done now", async () => {
    show(preparation({ milestones: stones, seconds_left: 6, current: plugin("com.platypus.sys-files-read", { state: "downloading", bytes: 1_100_000 }) }), "running");
    expect(screen.getByRole("heading", { name: "Preparing the host" })).toBeInTheDocument();
    expect(screen.getByText("15 / 31 · about 6 s left")).toBeInTheDocument();
    expect(screen.getByText(/^Downloading .* 1\.0\.0 1\.0 MiB$/)).toBeInTheDocument();
    expect(states()).toEqual([["Connected", "done"], ["Terminal", "done"], ["Files", "running"]]);
    expect(screen.getByRole("progressbar")).toHaveAttribute("aria-valuetext", "15 / 31");
    await userEvent.click(screen.getByRole("button", { name: "View log" }));
    expect(onLog).toHaveBeenCalled();
    expect(screen.queryByRole("button", { name: "Retry" })).toBeNull();
});

it("names what failed, why, and lets who may try again", async () => {
    const p = preparation({
        state: "failed",
        round: round({ state: "failed", done: 30, failed: 1, elapsed_ms: 9200 }),
        milestones: [stones[0]!, { ...stones[1]!, failed: 1 }],
        failures: [plugin("other.audit", { state: "failed", code: "extract_failed", error: "no space left on device" })],
    });
    const { unmount } = show(p, "failed");
    expect(screen.getByRole("heading", { name: "1 plugin could not be installed" })).toBeInTheDocument();
    expect(screen.getByText("“other.audit” could not be installed: the host has no free disk space.")).toBeInTheDocument();
    expect(screen.getByText("30 / 31 · took 9.2s")).toBeInTheDocument();
    expect(states().at(-1)).toEqual(["Files · 1 missing", "failed"]);
    await userEvent.click(screen.getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(retryPreparation).toHaveBeenCalledWith("p1", "h1"));
    unmount();
    show(p, "failed", "viewer");
    expect(screen.getByRole("button", { name: "Retry" })).toBeDisabled();
});

it("shows only the numbers to who may not read plugins, and no marks on an upgrade", () => {
    show(preparation({ details: false, milestones: [], round: round({ kind: "upgrade" }) }), "running");
    expect(screen.getByRole("heading", { name: "Updating the host's plugins" })).toBeInTheDocument();
    expect(screen.queryByRole("button")).toBeNull();
    expect(screen.queryAllByRole("listitem")).toEqual([]);
});
