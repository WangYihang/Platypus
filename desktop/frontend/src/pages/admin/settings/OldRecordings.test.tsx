import { beforeEach, expect, it, vi } from "vitest";
import { screen } from "@testing-library/react";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const countOldRecordings = vi.hoisted(() => vi.fn());
vi.mock("@/lib/api", () => ({ countOldRecordings }));

import OldRecordings from "./OldRecordings";

beforeEach(() => countOldRecordings.mockReset());

it("says how many recordings a shorter time deletes", async () => {
    countOldRecordings.mockResolvedValue(214);
    renderWithQueryClient(<OldRecordings chosen="180" saved="0" />);
    expect(await screen.findByText("Saving deletes 214 recordings older than 180 days within an hour. They cannot be restored.")).toBeInTheDocument();
    expect(countOldRecordings).toHaveBeenCalledWith(180);
});

it("says that there are none", async () => {
    countOldRecordings.mockResolvedValue(0);
    renderWithQueryClient(<OldRecordings chosen="30" saved="90" />);
    expect(await screen.findByText("No recording is older than 30 days.")).toBeInTheDocument();
});

it.each([["0", "90"], ["180", "90"], ["", "90"], ["-1", "0"], ["1.5", "0"]])("has nothing to say for %s in place of %s", (chosen, saved) => {
    const { container } = renderWithQueryClient(<OldRecordings chosen={chosen} saved={saved} />);
    expect(container).toBeEmptyDOMElement();
    expect(countOldRecordings).not.toHaveBeenCalled();
});
