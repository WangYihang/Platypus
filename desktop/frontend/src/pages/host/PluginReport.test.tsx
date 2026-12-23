import { screen, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api/agents/plugins", async (original) => ({
    ...(await original<object>()),
    listPlugins: vi.fn().mockResolvedValue([{ id: "io.github.ann.disk", name: "Disk" }]),
    getPluginReport: vi.fn(),
}));

import { getPluginReport } from "@/lib/api/agents/plugins";
import PluginReport from "./PluginReport";

const show = (answer: unknown) => {
    vi.mocked(getPluginReport).mockResolvedValue(answer);
    renderWithQueryClient(
        <MemoryRouter>
            <PluginReport projectID="p1" agentID="a1" pluginID="io.github.ann.disk" />
        </MemoryRouter>,
    );
};

it("shows any answer: lists of objects as tables, the rest as facts", async () => {
    show({
        size_bytes: 2048,
        spare_parts: [],
        sites: [
            { level: "critical", names: ["a", "b"], errors_percent: 1.5, problem: "", odd_key: { x: 1 } },
            { level: "ok", names: [], running: false, problem: "" },
        ],
    });
    expect(await screen.findByRole("heading", { name: "Report of Disk" })).toBeInTheDocument();
    expect(screen.getByText("Size bytes").parentElement).toHaveTextContent("2.0 KiB");
    expect(screen.getByText("Spare parts").parentElement).toHaveTextContent("None");
    const table = screen.getByRole("table");
    // The column without a value in any row is left out.
    expect(within(table).getAllByRole("columnheader").map((h) => h.textContent)).toEqual(["State", "Names", "Share of 5xx", "Odd key", "Running"]);
    expect(within(table).getAllByRole("row").slice(1).map((r) => r.textContent)).toEqual(['Criticalab1.5 %{"x":1}—', "OK———No"]);
});

it("shows text as text", async () => {
    show({ note: '<img src=x onerror="alert(1)">' });
    expect(await screen.findByText('<img src=x onerror="alert(1)">')).toBeInTheDocument();
    expect(document.querySelector("img")).toBeNull();
});
