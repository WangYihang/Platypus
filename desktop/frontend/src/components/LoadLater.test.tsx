import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { act, render } from "@testing-library/react";
import { afterEach, expect, it, vi } from "vitest";

import LoadLater from "./LoadLater";

afterEach(() => vi.useRealTimers());

it("waits for what the page asks the server", async () => {
    vi.useFakeTimers();
    const client = new QueryClient();
    const load = vi.fn(async () => {});
    let answer: (text: string) => void = () => {};
    void client.fetchQuery({ queryKey: ["host"], queryFn: () => new Promise<string>((done) => (answer = done)) });
    render(<QueryClientProvider client={client}><LoadLater load={load} /></QueryClientProvider>);
    await act(() => vi.advanceTimersByTimeAsync(5000));
    expect(load).not.toHaveBeenCalled();
    answer("it");
    await act(() => vi.advanceTimersByTimeAsync(1000));
    expect(load).toHaveBeenCalledOnce();
});
