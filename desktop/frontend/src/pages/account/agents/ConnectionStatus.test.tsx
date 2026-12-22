import { act, screen } from "@testing-library/react";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { renderWithQueryClient as render } from "@/testing/renderWithQueryClient";

const getAccountPAT = vi.fn();
vi.mock("@/lib/api", () => ({ getAccountPAT: (id: string) => getAccountPAT(id) }));

import ConnectionStatus from "./ConnectionStatus";

beforeEach(() => void vi.useFakeTimers());
afterEach(() => void vi.useRealTimers());

it.each([
    ["nothing connects", () => Promise.resolve({ mcp_client: "" })],
    ["the server does not answer", () => Promise.reject(new Error("away"))],
])("stops asking after ten minutes when %s", async (_, answer) => {
    getAccountPAT.mockReset().mockImplementation(answer);
    render(<ConnectionStatus tokenID="pat_1" />);
    await act(() => vi.advanceTimersByTimeAsync(9 * 60_000));
    expect(screen.getByText("Waiting for the first connection")).toBeInTheDocument();
    await act(() => vi.advanceTimersByTimeAsync(2 * 60_000));
    expect(screen.getByText("No connection yet")).toBeInTheDocument();
    const asked = getAccountPAT.mock.calls.length;
    await act(() => vi.advanceTimersByTimeAsync(5 * 60_000));
    expect(getAccountPAT.mock.calls.length).toBe(asked);
});
