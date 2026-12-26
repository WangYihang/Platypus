import { fireEvent, render, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

const would = vi.hoisted(() => vi.fn<() => string | undefined>());
vi.mock("@/lib/staleCode", () => ({ reloadWould: would }));

import NewBuild from "./NewBuild";

const reload = vi.fn();
beforeEach(() => {
    reload.mockClear();
    vi.stubGlobal("location", { reload });
});
afterEach(() => vi.unstubAllGlobals());

const offer = () => screen.queryByRole("button", { name: "Server updated to v2.8.0 (Example 1) Reload" });

function updated() {
    const { rerender } = render(<NewBuild build={{ version: "v2.8.0" }} />);
    expect(offer()).toBeNull();
    rerender(<NewBuild build={{ version: "v2.8.0", edition: "example.1" }} />);
    fireEvent.click(offer()!);
}

it("loads the page again where that costs nothing", () => {
    would.mockReturnValue(undefined);
    updated();
    expect(reload).toHaveBeenCalledTimes(1);
});

it("asks first where work would be lost", async () => {
    would.mockReturnValue("closes the open terminal");
    updated();
    expect(await screen.findByText(/Reloading closes the open terminal\./)).toBeInTheDocument();
    expect(reload).not.toHaveBeenCalled();
    fireEvent.click(screen.getByRole("button", { name: "Reload page" }));
    await vi.waitFor(() => expect(reload).toHaveBeenCalledTimes(1));
});
