import { expect, it, vi } from "vitest";
import { render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "p", name: "P" }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), listStoppedInventory: vi.fn() }));

import { listStoppedInventory } from "@/lib/api";
import NotUpdated from "./NotUpdated";

const list = vi.mocked(listStoppedInventory);

const show = () =>
    render(
        <QueryClientProvider client={new QueryClient()}>
            <MemoryRouter>
                <NotUpdated kinds={["environment"]} />
            </MemoryRouter>
        </QueryClientProvider>,
    );

it("names the look-only hosts and from when their data is", async () => {
    const at = new Date(2026, 11, 29, 12);
    list.mockResolvedValue(Array.from({ length: 7 }, (_, i) => ({ host_id: `h${i}`, hostname: `web-${i}`, collected_at_unix: at.getTime() / 1000 })));
    show();
    const note = await screen.findByRole("note");
    expect(note).toHaveTextContent("The data of 7 look-only hosts is no longer updated:");
    expect(note).toHaveTextContent(`web-0 (from ${at.toLocaleDateString("en-US")})`);
    expect(note).not.toHaveTextContent("web-5");
    expect(note).toHaveTextContent("and 2 more");
    expect(list).toHaveBeenCalledWith("p1", ["environment"]);
});

it("says nothing without one", async () => {
    list.mockResolvedValue([]);
    show();
    await waitFor(() => expect(list).toHaveBeenCalled());
    expect(screen.queryByRole("note")).toBeNull();
});
