import { beforeEach, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { type Location, MemoryRouter, useLocation } from "react-router-dom";

import { type Host, type LogSearchHost, getHost, listHostFilters, listMatchingHosts, searchLogs } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: vi.fn(),
    listHostFilters: vi.fn(),
    listMatchingHosts: vi.fn(),
    searchLogs: vi.fn(),
}));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));

import LogSearchPage from "./LogSearchPage";

const host = (id: string) => ({ id, agent_id: `a-${id}`, hostname: id }) as Host;
const found = (id: string, rest: Partial<LogSearchHost>): LogSearchHost => ({ host_id: id, agent_id: `a-${id}`, hostname: id, state: "done", entries: [], ...rest });

const web = found("web", { entries: [
    { time: "2026-01-02T10:00:03Z", source: "nginx", text: "third A-1" },
    { time: "2026-01-02T10:00:01Z", source: "nginx", text: "first a-1" },
] });
const db = found("db", { state: "partial", stopped: "time", from: "2026-01-02T10:00:02Z", entries: [
    { time: "2026-01-02T10:00:02Z", source: "postgres", text: "second a-1", cut: true },
    { source: "postgres", text: "no time a-1" },
] });
const off = found("off", { state: "failed", code: "offline" });

beforeEach(() => {
    vi.clearAllMocks();
    vi.mocked(listHostFilters).mockResolvedValue({ tag: [{ value: "env=prod", count: 3 }] } as Awaited<ReturnType<typeof listHostFilters>>);
    vi.mocked(listMatchingHosts).mockResolvedValue(["web", "db", "off"].map(host));
    vi.mocked(getHost).mockImplementation((_, id) => Promise.resolve(host(id)));
});

const open = (path = "/") => renderWithQueryClient(<MemoryRouter initialEntries={[path]}><LogSearchPage /></MemoryRouter>);
const texts = () => screen.getAllByRole("article").map((a) => a.lastElementChild!.textContent);

it("shows what all hosts have in one list, and which were not done", async () => {
    vi.mocked(searchLogs).mockImplementation((_, __, { onHost }) => {
        [web, db, off].forEach(onHost);
        return Promise.resolve({ hosts: 3, entries: 4, masked_values: 2 });
    });
    const user = userEvent.setup();
    open();
    await user.type(screen.getByLabelText("Text"), "a-1");
    await user.click(screen.getByRole("button", { name: "Search" }));
    await waitFor(() => expect(texts()).toEqual(["third A-1", "second a-1cut", "first a-1", "no time a-1"]));
    const alert = screen.getByRole("alert");
    expect(alert).toHaveTextContent("2 of 3 hosts were not searched to the end");
    expect(alert).toHaveTextContent(/db: Not done within 30 seconds\. Searched back to/);
    expect(alert).toHaveTextContent("off: Offline, not searched.");
    expect(screen.getByText(/2 secrets are masked/)).toBeInTheDocument();
    const [, asked] = vi.mocked(searchLogs).mock.calls[0]!;
    expect(asked).toMatchObject({ agent_ids: ["a-web", "a-db", "a-off"], text: "a-1", source: "journal", name: "" });
    expect(Date.parse(asked.until) - Date.parse(asked.since)).toBeCloseTo(3_600_000, -2);
});

it("keeps what was found when it is stopped, and leaves out the list until then", async () => {
    vi.mocked(searchLogs).mockImplementation((_, __, { signal, onHost }) => {
        onHost(web);
        return new Promise((_, reject) => signal.addEventListener("abort", () => reject(new DOMException("", "AbortError"))));
    });
    const user = userEvent.setup();
    // The hosts chosen in the list of hosts.
    open("/?host=web&host=db");
    await user.type(screen.getByLabelText("Text"), "a-1{Enter}");
    const table = await screen.findByRole("table");
    expect(within(table).getAllByRole("row").slice(1).map((r) => r.textContent)).toEqual(["webDone2", "dbSearching—"]);
    expect(screen.queryByRole("article")).toBeNull();
    await user.click(screen.getByRole("button", { name: "Stop" }));
    await waitFor(() => expect(texts()).toEqual(["third A-1", "first a-1"]));
    expect(screen.getByRole("alert")).toHaveTextContent("Stopped: 1 of 2 hosts were not searched to the end");
});

it("offers a search that broke off again, and keeps the form over a reload", async () => {
    vi.mocked(searchLogs).mockRejectedValueOnce(new TypeError("network error")).mockResolvedValue({ hosts: 3, entries: 0, masked_values: 0 });
    const user = userEvent.setup();
    let at: Partial<Location> = {};
    const Address = () => {
        at = useLocation();
        return null;
    };
    const page = renderWithQueryClient(<MemoryRouter initialEntries={["/?host=web"]}><LogSearchPage /><Address /></MemoryRouter>);
    await user.type(screen.getByLabelText("Text"), "a-1 & b{Enter}");
    const alert = await screen.findByRole("alert");
    expect(alert).toHaveTextContent("Cannot reach the server. Check your connection.");
    await user.click(within(alert).getByRole("button", { name: "Retry" }));
    await waitFor(() => expect(screen.queryByText("Cannot reach the server. Check your connection.")).toBeNull());
    const [first, second] = vi.mocked(searchLogs).mock.calls;
    expect(second![1]).toEqual(first![1]);
    page.unmount();
    // The text stays out of the address, which proxies and the browser keep.
    expect(at.search).toBe("?host=web");
    renderWithQueryClient(<MemoryRouter initialEntries={[at]}><LogSearchPage /></MemoryRouter>);
    expect(screen.getByLabelText("Text")).toHaveValue("a-1 & b");
    expect(screen.getAllByRole("combobox")[0]).toHaveTextContent("Chosen hosts (1)");
});

it("leaves look-only hosts out, and says how many", async () => {
    const lookOnly = (id: string) => ({ ...host(id), look_only: true });
    vi.mocked(listMatchingHosts).mockResolvedValue([host("web"), lookOnly("db")]);
    vi.mocked(searchLogs).mockImplementation((_, __, { onHost }) => {
        onHost(web);
        return Promise.resolve({ hosts: 1, entries: 2, masked_values: 0 });
    });
    const user = userEvent.setup();
    open();
    await user.type(screen.getByLabelText("Text"), "a-1");
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText(/^1 host is look only and was not searched\./)).toBeInTheDocument();
    expect(vi.mocked(searchLogs).mock.calls[0]?.[1]).toMatchObject({ agent_ids: ["a-web"] });

    vi.mocked(listMatchingHosts).mockResolvedValue([lookOnly("db")]);
    await user.click(screen.getByRole("button", { name: "Search" }));
    expect(await screen.findByText(/^These hosts are look only and cannot be searched\./)).toBeInTheDocument();
    expect(searchLogs).toHaveBeenCalledTimes(1);
});
