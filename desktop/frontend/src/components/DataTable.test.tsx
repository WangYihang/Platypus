import { ApiError } from "@/lib/apiError";
import { nth } from "@/lib/list";
import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, render, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter, useLocation } from "react-router-dom";

import DataTable, { type CompleteColumn, type DataTableProps, type ServerColumn } from "@/components/DataTable";
import type { PagedList, PartialRows } from "@/lib/queries/paged";
import { FIXED_TABLE, useTableState } from "@/lib/useTableState";
import type { Noun } from "@/lib/nouns";

interface Pet {
    id: string;
    name: string;
    kind: string;
    age?: number;
}

const PETS: Pet[] = [
    { id: "1", name: "Rex", kind: "dog", age: 10 },
    { id: "2", name: "Tom", kind: "cat", age: 9 },
    { id: "3", name: "ada", kind: "dog" },
];
const FILTERS = ["kind"] as const;
const petID = (p: Pet) => p.id;

const completeColumns: CompleteColumn<Pet>[] = [
    { id: "name", header: "Name", primary: true, sort: (p) => p.name, search: (p) => p.name, cell: (p) => p.name },
    {
        id: "kind",
        header: "Kind",
        phone: "beside",
        cell: (p) => p.kind,
        filter: { values: (p) => [p.kind], label: (v) => v.toUpperCase() },
    },
    { id: "age", header: "Age", sort: (p) => p.age, cell: (p) => p.age ?? "—" },
    { id: "id", header: "ID", hidden: true, cell: (p) => `#${p.id}` },
];
const serverColumns: ServerColumn<Pet>[] = [
    { id: "name", header: "Name", primary: true, sort: true, cell: (p) => p.name },
    { id: "kind", header: "Kind", cell: (p) => p.kind, filter: { options: [{ value: "dog", count: 7 }] } },
];

const page = (over: Partial<PagedList<Pet>> = {}): PagedList<Pet> => ({
    items: PETS as PartialRows<Pet>,
    hasMore: false,
    loadMore: vi.fn(),
    loadingMore: false,
    isPlaceholderData: false,
    error: null,
    refetch: vi.fn(),
    isFetching: false,
    ...over,
});

type Mode =
    | Pick<Extract<DataTableProps<Pet>, { mode: "complete" }>, "mode" | "rows" | "error" | "refetch">
    | Omit<Extract<DataTableProps<Pet>, { mode: "server" }>, "id" | "noun" | "state" | "rowID" | "empty" | "columns">;

function Pets({ mode, bar }: { mode: Mode; bar?: (rows: Pet[]) => void }) {
    const state = useTableState(FILTERS);
    const common = {
        id: "pets",
        noun: "pet" as Noun,
        state,
        rowID: petID,
        rowHref: (p: Pet) => `/pets/${p.id}`,
        search: "Search pets",
        empty: <p>No pets yet</p>,
        selection: bar && {
            label: (p: Pet) => p.name,
            actions: (rows: Pet[]) => <button onClick={() => bar(rows)}>Feed</button>,
        },
    };
    const { pathname, search } = useLocation();
    return (
        <>
            <output data-testid="url">{pathname + search}</output>
            {mode.mode === "complete" ? (
                <DataTable<Pet> {...common} {...mode} columns={completeColumns} />
            ) : (
                <DataTable<Pet> {...common} {...mode} columns={serverColumns} />
            )}
        </>
    );
}

function show(mode: Mode, { url = "/pets", bar }: { url?: string; bar?: (rows: Pet[]) => void } = {}) {
    const ui = (m: Mode) => (
        <MemoryRouter initialEntries={[url]}>
            <Pets mode={m} bar={bar} />
        </MemoryRouter>
    );
    const view = render(ui(mode));
    return { user: userEvent.setup(), again: (m: Mode) => view.rerender(ui(m)) };
}

const complete: Mode = { mode: "complete", rows: PETS };
const names = () => screen.getAllByRole("link").map((a) => a.textContent);
const url = () => screen.getByTestId("url").textContent;

beforeEach(() => {
    localStorage.clear();
    vi.restoreAllMocks();
});

describe("the modes", () => {
    it("are told apart by the types", () => {
        const partial = page().items;
        const common = { id: "p", noun: "pet" as Noun, state: {} as never, rowID: petID, empty: null };
        const elements = [
            // @ts-expect-error a table must say what the browser has
            <DataTable<Pet> key="1" {...common} columns={completeColumns} rows={PETS} />,
            // @ts-expect-error a partly loaded list is not a complete one
            <DataTable<Pet> key="2" {...common} mode="complete" columns={completeColumns} rows={partial} />,
            // @ts-expect-error nothing sorts or filters by a row's value in server mode
            <DataTable<Pet> key="3" {...common} mode="server" columns={completeColumns} page={page()} />,
            <DataTable<Pet> key="4" {...common} mode="complete" columns={completeColumns} rows={PETS} />,
            <DataTable<Pet> key="5" {...common} mode="server" columns={serverColumns} page={page()} />,
        ];
        // tsc is the test: it fails on a missing error above too.
        expect(elements).toHaveLength(5);
    });

    it("complete sorts, searches and filters the rows itself", async () => {
        const { user } = show(complete);
        expect(names()).toEqual(["Rex", "Tom", "ada"]);
        await user.click(screen.getByRole("button", { name: "Name" }));
        expect(names()).toEqual(["ada", "Rex", "Tom"]);
        await user.click(screen.getByRole("button", { name: "Age" }));
        expect(names()).toEqual(["Tom", "Rex", "ada"]);
        await user.click(screen.getByRole("button", { name: "Age" }));
        expect(names()).toEqual(["Rex", "Tom", "ada"]); // no age stays last

        await user.type(screen.getByRole("searchbox", { name: "Search pets" }), "A");
        await waitFor(() => expect(names()).toEqual(["ada"]));
        expect(screen.getByText("1 of 3 pets")).toBeInTheDocument();
        await user.clear(screen.getByRole("searchbox"));
        await waitFor(() => expect(names()).toHaveLength(3));

        await user.click(screen.getByRole("button", { name: "Kind" }));
        await user.click(screen.getByRole("menuitemcheckbox", { name: /DOG\s*2/ }));
        expect(document.querySelectorAll("tbody tr")).toHaveLength(2);
    });

    it("server leaves the rows as they came and only changes the URL", async () => {
        const { user } = show({ mode: "server", page: page(), total: 3, totalUnfiltered: 9 }, { url: "/pets?q=zzz&kind=dog" });
        expect(names()).toEqual(["Rex", "Tom", "ada"]);
        expect(screen.getByText("3 of 9 pets")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Name" }));
        expect(names()).toEqual(["Rex", "Tom", "ada"]);
        expect(url()).toBe("/pets?q=zzz&kind=dog&sort=name");
    });

    it("server loads the next page", async () => {
        const p = page({ hasMore: true });
        const { user } = show({ mode: "server", page: p, total: 9 });
        await user.click(screen.getByTestId("load-more"));
        expect(p.loadMore).toHaveBeenCalled();
    });
});

describe("the URL", () => {
    it("restores search, filters and order", () => {
        show(complete, { url: "/pets?kind=dog&sort=name&desc=true" });
        expect(names()).toEqual(["Rex", "ada"]);
        expect(screen.getByRole("columnheader", { name: "Name" })).toHaveAttribute("aria-sort", "descending");
        expect(screen.getByRole("columnheader", { name: "Age" })).toHaveAttribute("aria-sort", "none");
        expect(screen.getByRole("columnheader", { name: "Kind" })).not.toHaveAttribute("aria-sort");
    });

    it("drops a filter with its chip, and all with Clear all, keeping the rest", async () => {
        const { user } = show(complete, { url: "/pets?enroll=1&kind=dog&kind=fish&q=e&sort=age" });
        const chips = screen.getByRole("list", { name: "Active filters" });
        expect(within(chips).getByText("DOG")).toBeInTheDocument();
        await user.click(within(chips).getByRole("button", { name: "Remove filter Kind fish" }));
        expect(url()).toBe("/pets?enroll=1&q=e&sort=age&kind=dog");
        await user.click(within(chips).getByRole("button", { name: "Clear all" }));
        expect(url()).toBe("/pets?enroll=1&sort=age");
        expect(screen.getByRole("searchbox")).toHaveValue("");
    });

    it("keeps what is typed while the search settles", async () => {
        const { user } = show(complete);
        const box = screen.getByRole("searchbox");
        await user.type(box, "re");
        await waitFor(() => expect(url()).toBe("/pets?q=re"));
        await user.type(box, "x");
        expect(box).toHaveValue("rex");
        await waitFor(() => expect(url()).toBe("/pets?q=rex"));
        expect(box).toHaveValue("rex");
    });
});

describe("columns", () => {
    it("are chosen in a menu and remembered per table", async () => {
        const { user } = show(complete);
        expect(screen.queryByRole("columnheader", { name: "ID" })).toBeNull();
        await user.click(screen.getByRole("button", { name: "Columns" }));
        expect(screen.queryByRole("menuitemcheckbox", { name: "Name" })).toBeNull(); // cannot be hidden
        await user.click(screen.getByRole("menuitemcheckbox", { name: "ID" }));
        await user.click(screen.getByRole("menuitemcheckbox", { name: "Age" }));
        await user.keyboard("{Escape}");
        expect(screen.getByRole("columnheader", { name: "ID" })).toBeInTheDocument();
        expect(screen.queryByRole("columnheader", { name: "Age" })).toBeNull();
        expect(JSON.parse(localStorage.getItem("platypus.pref.ui.tables.columns")!)).toEqual({
            pets: { id: true, age: false },
        });
    });
});

describe("drawing", () => {
    it("draws again only the row that changed", async () => {
        const cell = vi.spyOn(nth(completeColumns, 0), "cell");
        const drawn = () => cell.mock.calls.splice(0).map(([p]) => p.name);
        const { user, again } = show(complete, { bar: vi.fn() });
        // The row that has the keyboard is the one that Tab reaches.
        act(() => screen.getByRole("row", { name: /Tom/ }).focus());
        drawn();
        await user.click(screen.getByRole("checkbox", { name: "Select Tom" }));
        expect(drawn()).toEqual(["Tom"]);
        // The row's button does what the latest render says.
        await user.click(screen.getByRole("checkbox", { name: "Select Rex" }));
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("2 selected");
        drawn();
        again({ mode: "complete", rows: [nth(PETS, 0), nth(PETS, 1), { ...nth(PETS, 2), name: "Ada" }] });
        expect(drawn()).toEqual(["Ada"]);
    });
});

describe("selection", () => {
    it("shows the bar in place of the toolbar and hands over the rows", async () => {
        const feed = vi.fn();
        const { user } = show(complete, { bar: feed });
        const head = screen.getByRole("checkbox", { name: "Select all loaded rows" });
        await user.click(screen.getByRole("checkbox", { name: "Select Tom" }));
        expect(head).toHaveAttribute("aria-checked", "mixed");
        expect(screen.queryByRole("searchbox")).toBeNull();
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("1 selected");
        await user.click(screen.getByRole("button", { name: "Feed" }));
        expect(feed).toHaveBeenCalledWith([PETS[1]]);
        await user.click(head);
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("3 selected");
        await user.click(screen.getByRole("button", { name: "Clear" }));
        expect(screen.getByRole("searchbox")).toBeInTheDocument();
    });

    it("says how many are selected and loads the rest only when asked", async () => {
        const all = [...PETS, { id: "4", name: "Zoe", kind: "dog" }];
        const loadAll = vi.fn().mockResolvedValue(all);
        const feed = vi.fn();
        const { user } = show({ mode: "server", page: page({ hasMore: true }), total: 4, loadAll }, { bar: feed });
        await user.click(screen.getByRole("checkbox", { name: "Select all loaded rows" }));
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("3 selected");
        await user.click(screen.getByRole("button", { name: "Select all 4 pets" }));
        await waitFor(() => expect(screen.getByTestId("selection-bar")).toHaveTextContent("4 selected"));
        expect(screen.queryByRole("button", { name: /Select all 4/ })).toBeNull();
        await user.click(screen.getByRole("button", { name: "Feed" }));
        expect(feed).toHaveBeenCalledWith(all);
    });

    it("keeps the selection and says why when the rest cannot be loaded", async () => {
        const loadAll = vi.fn().mockRejectedValue(new Error("boom"));
        const { user } = show({ mode: "server", page: page({ hasMore: true }), total: 4, loadAll }, { bar: vi.fn() });
        await user.click(screen.getByRole("checkbox", { name: "Select all loaded rows" }));
        await user.click(screen.getByRole("button", { name: "Select all 4 pets" }));
        expect(await screen.findByText(/Boom/)).toBeInTheDocument();
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("3 selected");
    });

    it("drops a row that is gone", async () => {
        const { user, again } = show(complete, { bar: vi.fn() });
        await user.click(screen.getByRole("checkbox", { name: "Select all loaded rows" }));
        again({ mode: "complete", rows: PETS.slice(1) });
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("2 selected");
    });
});

describe("rows", () => {
    it("open from anywhere but their controls", async () => {
        const { user } = show(complete, { bar: vi.fn() });
        await user.click(screen.getByRole("checkbox", { name: "Select Tom" }));
        expect(url()).toBe("/pets");
        await user.click(screen.getByText("cat"));
        expect(url()).toBe("/pets/2");
    });

    it("are stacked on a phone, with order and filters behind a button", async () => {
        vi.spyOn(window, "matchMedia").mockImplementation(
            (q) => ({ matches: true, media: q, addEventListener: () => {}, removeEventListener: () => {} }) as never,
        );
        const { user } = show(complete, { bar: vi.fn() });
        expect(screen.queryByRole("table")).toBeNull();
        const rows = screen.getAllByRole("listitem");
        expect(rows).toHaveLength(3);
        expect(rows[0]).toHaveTextContent("Rexdog"); // Age has no place on a phone
        await user.click(screen.getByRole("button", { name: "Filters" }));
        await user.click(screen.getByRole("checkbox", { name: "CAT" }));
        expect(names()).toEqual(["Tom"]);
        await user.click(screen.getByRole("checkbox", { name: "Select Tom" }));
        expect(screen.getByTestId("selection-bar")).toHaveTextContent("1 selected");
    });
});

describe("states", () => {
    it("has a skeleton under the real header while loading", () => {
        show({ mode: "complete", rows: null });
        expect(screen.getByRole("columnheader", { name: "Name" })).toBeInTheDocument();
        expect(screen.getAllByTestId("pets-row-skeleton").length).toBeGreaterThan(5);
        expect(screen.getByText("Loading pets…")).toBeInTheDocument();
    });

    it("tells no rows from no match", async () => {
        const { user, again } = show(complete, { url: "/pets?kind=fish" });
        expect(screen.getByText("No pets match")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Clear filters" }));
        expect(names()).toHaveLength(3);
        again({ mode: "complete", rows: [] });
        expect(screen.getByText("No pets yet")).toBeInTheDocument();
        expect(screen.queryByRole("searchbox")).toBeNull();
    });

    it("shows an error alone, or above the rows it has", async () => {
        const refetch = vi.fn();
        const { user, again } = show({ mode: "complete", rows: null, error: new ApiError(500, "down"), refetch });
        expect(screen.getByText("Could not load pets")).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Retry" }));
        expect(refetch).toHaveBeenCalled();
        act(() => again({ mode: "complete", rows: PETS, error: new ApiError(500, "down"), refetch }));
        expect(names()).toHaveLength(3);
        expect(screen.getByRole("button", { name: "Retry" })).toBeInTheDocument();
    });

    it("says so when the caller may not see them", () => {
        show({ mode: "complete", rows: null, error: new ApiError(403, '{"error":"forbidden"}') });
        expect(screen.getByText("You cannot see pets")).toBeInTheDocument();
    });

    it("dims the old rows while the new ones load", () => {
        show({ mode: "server", page: page({ isPlaceholderData: true, hasMore: true }), total: 9 });
        expect(document.querySelector('[aria-busy="true"]')).not.toBeNull();
        expect(screen.queryByTestId("load-more")).toBeNull();
    });
});

describe("a list whose filters take what is typed", () => {
    interface Event {
        id: string;
        who: string;
    }
    const EVENTS: Event[] = [{ id: "e1", who: "ada" }];
    const TYPED = ["who", "host", "state"] as const;
    const find = vi.fn((text: string) => ({
        queryKey: ["find", text],
        queryFn: () => Promise.resolve(text === "we" ? [{ value: "h1", label: "web-1" }] : []),
    }));
    const columns: ServerColumn<Event>[] = [
        { id: "who", header: "User", primary: true, cell: (e) => e.who, filter: { text: "User name", single: true } },
        { id: "host", header: "Host", cell: () => "—", filter: { find, single: true } },
        {
            id: "state",
            header: "State",
            cell: () => "—",
            filter: { single: true, options: [{ value: "live" }, { value: "closed" }] },
        },
    ];

    function Events({ more = false, capped = false }) {
        const state = useTableState(TYPED);
        return (
            <>
                <output data-testid="url">{useLocation().search}</output>
                <DataTable<Event>
                    mode="server"
                    id="events"
                    noun="activity"
                    state={state}
                    columns={columns}
                    page={{ ...page({ hasMore: more }), items: EVENTS } as unknown as PagedList<Event>}
                    total={capped ? 10_000 : undefined}
                    totalCapped={capped}
                    rowID={(e) => e.id}
                    detail={(e) => <p>Details of {e.id}</p>}
                    empty="None"
                />
            </>
        );
    }
    const showEvents = (props = {}) =>
        render(
            <QueryClientProvider client={new QueryClient()}>
                <MemoryRouter>
                    <Events {...props} />
                </MemoryRouter>
            </QueryClientProvider>,
        );

    it("puts the typed value in the URL, one at a time", async () => {
        const user = userEvent.setup();
        showEvents();
        await user.click(screen.getByRole("button", { name: "User" }));
        await user.type(screen.getByRole("textbox", { name: "User name" }), "ada{Enter}bob{Enter}");
        expect(screen.getByTestId("url")).toHaveTextContent("?who=bob");
    });

    it("looks values up and lets one be chosen", async () => {
        const user = userEvent.setup();
        showEvents();
        await user.click(screen.getByRole("button", { name: "Host" }));
        await user.type(screen.getByRole("textbox", { name: "Find host" }), "we");
        await user.click(await screen.findByRole("checkbox", { name: "web-1" }));
        expect(screen.getByTestId("url")).toHaveTextContent("?host=h1");
    });

    it("replaces the value of a filter that takes one", async () => {
        const user = userEvent.setup();
        showEvents();
        await user.click(screen.getByRole("button", { name: "State" }));
        await user.click(screen.getByRole("menuitemcheckbox", { name: "live" }));
        await user.click(screen.getByRole("menuitemcheckbox", { name: "closed" }));
        expect(screen.getByTestId("url")).toHaveTextContent("?state=closed");
    });

    it("never counts the loaded rows as all of them", () => {
        const { unmount } = showEvents({ more: true });
        expect(screen.getByText("1+ activities")).toBeInTheDocument();
        unmount();
        const { unmount: end } = showEvents();
        expect(screen.getByText("1 activity")).toBeInTheDocument();
        end();
        showEvents({ capped: true });
        expect(screen.getByText("10,000+ activities")).toBeInTheDocument();
    });

    it("opens a row's detail beneath it", async () => {
        const user = userEvent.setup();
        showEvents();
        const button = screen.getByRole("button", { name: "Details" });
        await user.click(button);
        expect(screen.getByText("Details of e1")).toBeInTheDocument();
        expect(button).toHaveAttribute("aria-expanded", "true");
        await user.click(screen.getByText("ada"));
        expect(screen.queryByText("Details of e1")).not.toBeInTheDocument();
    });
});

const nameColumn = serverColumns.slice(0, 1);

it.each([false, true])("puts a heading where a group of rows starts (phone: %s)", (phone) => {
    vi.spyOn(window, "matchMedia").mockImplementation((media) => Object.assign(new EventTarget(), { matches: phone, media }) as MediaQueryList);
    render(
        <MemoryRouter>
            <DataTable<Pet>
                mode="server"
                id="pets"
                noun={"pet" as Noun}
                state={FIXED_TABLE}
                columns={nameColumn}
                page={page()}
                rowID={petID}
                group={(p) => `All ${p.kind}`}
                empty={null}
            />
        </MemoryRouter>,
    );
    expect(screen.getAllByText(/^(All |Rex|Tom|ada)/).map((e) => e.textContent)).toEqual(["All dog", "Rex", "All cat", "Tom", "All dog", "ada"]);
    vi.restoreAllMocks();
});

const nameOnly = completeColumns.filter((c) => c.id === "name");

it("offers no columns to choose on a fixed table", () => {
    render(
        <MemoryRouter initialEntries={["/pets?q=nothing"]}>
            <DataTable<Pet>
                mode="complete"
                id="pets"
                noun={"pet" as Noun}
                state={FIXED_TABLE}
                columns={nameOnly}
                rows={PETS}
                rowID={petID}
                empty="None"
            />
        </MemoryRouter>,
    );
    expect(screen.getByText("Rex")).toBeInTheDocument();
    expect(screen.queryByRole("button", { name: "Columns" })).not.toBeInTheDocument();
});
