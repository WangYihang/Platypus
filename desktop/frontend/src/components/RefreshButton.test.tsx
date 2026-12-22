import { QueryClient, QueryClientProvider, useQuery } from "@tanstack/react-query";
import { act, render, screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { expect, it, vi } from "vitest";

import { TooltipProvider } from "@/components/ui/tooltip";
import { usePagedList } from "@/lib/queries/paged";
import { NO_AGE, NOT_OF_PAGE } from "@/lib/refreshPage";

import RefreshButton from "./RefreshButton";

const api = { list: vi.fn(), search: vi.fn(), hidden: vi.fn(), frame: vi.fn() };

function Page() {
    const list = useQuery({ queryKey: ["list"], queryFn: api.list });
    usePagedList(["search"], api.search, { once: true });
    useQuery({ queryKey: ["hidden"], queryFn: api.hidden, enabled: false });
    useQuery({ queryKey: ["frame"], queryFn: api.frame, meta: NOT_OF_PAGE });
    // Loaded long ago, and nothing the user looks at.
    useQuery({ queryKey: ["may"], queryFn: () => true, initialData: true, initialDataUpdatedAt: 1, staleTime: Infinity, meta: NO_AGE });
    return <p>{String(list.data)}</p>;
}

const calls = () => Object.values(api).map((f) => f.mock.calls.length);
const button = () => screen.getByRole("button", { name: "Refresh" });

function show() {
    for (const f of Object.values(api)) f.mockReset().mockResolvedValue("old");
    api.search.mockResolvedValue({ items: [] });
    render(
        <QueryClientProvider client={new QueryClient({ defaultOptions: { queries: { retry: false } } })}>
            <TooltipProvider>
                <RefreshButton />
                <Page />
            </TooltipProvider>
        </QueryClientProvider>,
    );
}

it("loads what the page shows again, also what is loaded only once, and nothing else", async () => {
    show();
    await screen.findByText("old");
    expect(calls()).toEqual([1, 1, 0, 1]);
    api.list.mockResolvedValue("new");
    await userEvent.click(button());
    await screen.findByText("new");
    expect(calls()).toEqual([2, 2, 0, 1]);
    await waitFor(() => expect(screen.getByRole("status")).toHaveTextContent("Refreshed"));
});

it("is busy while something loads, keeps the focus, and does not ask twice", async () => {
    show();
    await screen.findByText("old");
    expect(button()).not.toHaveAttribute("aria-busy");
    let answer: (v: string) => void = () => {};
    api.list.mockReturnValue(new Promise((resolve) => (answer = resolve)));
    button().focus();
    await userEvent.keyboard("{Enter}{Enter}");
    await waitFor(() => expect(button()).toHaveAttribute("aria-busy", "true"));
    expect(button()).toHaveFocus();
    expect(api.list).toHaveBeenCalledTimes(2);
    act(() => answer("new"));
    await waitFor(() => expect(button()).not.toHaveAttribute("aria-busy"));
});

it("says how old the page is", async () => {
    show();
    await screen.findByText("old");
    await userEvent.hover(button());
    const tooltip = await screen.findByRole("tooltip");
    expect(tooltip).toHaveTextContent(/^Refresh this page\. Loaded at .*\d.* or later$/);
    expect(tooltip).not.toHaveTextContent(new Date(1).toLocaleTimeString());
});
