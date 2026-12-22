import { beforeEach, describe, expect, it, vi } from "vitest";
import { screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";

let role = "operator";
vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "shop", name: "Shop" }),
}));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(role) };
});
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: vi.fn(),
    listHostPage: vi.fn(),
    compareHosts: vi.fn(),
    getComparedRow: vi.fn(),
    readHostLists: vi.fn(),
}));

import { type Comparison, compareHosts, getComparedRow, getHost, readHostLists } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import HostComparePage from "./HostComparePage";

const NOW = Math.floor(Date.now() / 1000);

const answer = (over: Partial<Comparison> = {}): Comparison => ({
    section: "environment",
    hosts: [
        { host_id: "h1", hostname: "alpha", collected: true, collected_at_unix: NOW, incomplete: false },
        { host_id: "h2", hostname: "beta", collected: true, collected_at_unix: NOW, incomplete: true, notes: ["cut"] },
        { host_id: "h3", hostname: "gamma", collected: false, incomplete: false },
    ],
    items: [
        {
            kind: "process",
            group: "app",
            name: "TOKEN",
            status: "hidden",
            cells: [
                { state: "present", values: ["[redacted]"], masked: true },
                { state: "present", values: ["[redacted]"], masked: true },
                { state: "unknown" },
            ],
        },
        {
            kind: "file",
            group: "/etc/environment",
            name: "LANG",
            status: "missing",
            cells: [{ state: "present", values: [""] }, { state: "absent" }, { state: "unknown" }],
        },
    ],
    counts: { different: 0, missing: 1, hidden: 1, unknown: 3, same: 0 },
    redaction: "policy",
    ...over,
});

function Url() {
    const { pathname, search } = useLocation();
    return <output data-testid="url">{pathname + search}</output>;
}

function show(search: string) {
    renderWithQueryClient(
        <MemoryRouter initialEntries={[`/projects/shop/inventory/compare${search}`]}>
            <HostComparePage />
            <Url />
        </MemoryRouter>,
    );
    return userEvent.setup();
}

const THREE = "?host=h1&host=h2&host=h3";
const rowOf = async (text: string) => (await screen.findByText(text)).closest("tr")!;

beforeEach(() => {
    vi.clearAllMocks();
    localStorage.clear();
    role = "operator";
    vi.mocked(getHost).mockImplementation((_, id) => Promise.resolve({ id, hostname: id } as never));
    vi.mocked(compareHosts).mockResolvedValue(answer());
});

describe("<HostComparePage>", () => {
    it("asks for nothing until there are two hosts", async () => {
        show("?host=h1&host=h1");
        expect(await screen.findByText("Choose hosts to compare")).toBeInTheDocument();
        expect(compareHosts).not.toHaveBeenCalled();
    });

    it("asks for what the URL says", async () => {
        show(`${THREE}&section=environment&status=missing&q=lang`);
        await screen.findByText("LANG");
        expect(compareHosts).toHaveBeenCalledWith(
            "p1",
            { hosts: ["h1", "h2", "h3"], section: "environment", status: ["missing"], q: "lang" },
            undefined,
        );
        expect(screen.getByRole("note")).toHaveTextContent("Not compared and not in this list: 1 with hidden values, 3 without enough data.");
    });

    it("tells hidden, missing, empty and no data apart", async () => {
        show(`${THREE}&section=environment`);
        const token = await rowOf("TOKEN");
        expect(within(token).getByText("Not compared")).toBeInTheDocument();
        expect(within(token).getAllByText("Hidden")).toHaveLength(2);
        expect(within(token).getByText("No data")).toBeInTheDocument();
        const lang = await rowOf("LANG");
        expect(within(lang).getByText("empty")).toBeInTheDocument();
        // The status and the cell.
        expect(within(lang).getAllByText("Missing")).toHaveLength(2);
        const hosts = screen.getByRole("list", { name: "Compared hosts" });
        expect(hosts).toHaveTextContent("Incomplete");
        expect(hosts).toHaveTextContent("No data, not compared");
    });

    it("opens a value that is cut, and says when processes were merged", async () => {
        const row = (value: string, key?: string) => ({
            kind: "process", group: "app", name: "PATH", status: "different" as const, key,
            cells: [
                { state: "present" as const, values: [value], value_truncated: !!key, count: 3 },
                { state: "present" as const, values: ["/bin"] },
                { state: "unknown" as const },
            ],
        });
        vi.mocked(compareHosts).mockResolvedValue(answer({ items: [row("/opt", "k1")] }));
        vi.mocked(getComparedRow).mockResolvedValue(row("/opt/a/long/way"));
        const user = show(`${THREE}&section=environment`);
        const path = await rowOf("PATH");
        expect(path).toHaveTextContent("3 processes");
        await user.click(within(path).getByRole("button", { name: "Details" }));
        expect(screen.getByText(/long values are cut/)).toBeInTheDocument();
        await user.click(screen.getByRole("button", { name: "Show whole values" }));
        expect(await screen.findByText("/opt/a/long/way")).toBeInTheDocument();
        expect(getComparedRow).toHaveBeenCalledWith("p1", { hosts: ["h1", "h2", "h3"], section: "environment" }, "k1");
        expect(screen.queryByRole("button", { name: "Show whole values" })).toBeNull();
    });

    it("reads a list from the hosts, and says which could not be", async () => {
        const none = answer().hosts.map((h) => ({ ...h, collected: false }));
        vi.mocked(compareHosts).mockResolvedValue(answer({ section: "packages", hosts: none, items: [] }));
        vi.mocked(readHostLists).mockResolvedValue({ hosts: [{ host_id: "h1" }, { host_id: "h2", error: "agent is offline" }] });
        const user = show(`${THREE}&section=packages&status=different`);
        expect(await screen.findByText("Nothing to compare yet")).toBeInTheDocument();
        vi.mocked(compareHosts).mockResolvedValue(answer({ section: "packages" }));
        await user.click(screen.getByRole("button", { name: "Read now" }));
        expect(readHostLists).toHaveBeenCalledWith("p1", "packages", ["h1", "h2", "h3"]);
        expect(await screen.findByText(/Could not be read now: agent is offline/)).toBeInTheDocument();
        await waitFor(() => expect(screen.queryByText("Nothing to compare yet")).toBeNull());
    });

    it("does not ask for what a viewer may not see", async () => {
        role = "viewer";
        const user = show(`${THREE}&section=packages`);
        expect(await screen.findByText("You need permission to use rpc:invoke")).toBeInTheDocument();
        expect(compareHosts).not.toHaveBeenCalled();
        await user.click(screen.getByRole("tab", { name: "Tags" }));
        await waitFor(() => expect(screen.getByTestId("url")).toHaveTextContent("section=tags"));
        await waitFor(() => expect(compareHosts).toHaveBeenCalled());
        expect(screen.queryByRole("button", { name: "Read now" })).toBeNull();
    });
});
