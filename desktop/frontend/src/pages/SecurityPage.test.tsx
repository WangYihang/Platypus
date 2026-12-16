import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";
import { act, fireEvent, render, screen } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { SecurityFinding } from "../lib/api";

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));

vi.mock("../lib/queries/hosts", () => ({
    useProjectHosts: () => ({ data: [] }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    listProjectFindings: vi.fn(),
}));

import { listProjectFindings } from "../lib/api";
import SecurityPage, { SEARCH_DEBOUNCE_MS } from "./SecurityPage";

const list = vi.mocked(listProjectFindings);

// q values the page has asked the server for, in order.
const searched = () => list.mock.calls.map(([, opts]) => opts?.q);

function finding(id: string): SecurityFinding {
    return {
        id,
        finding_id: id,
        check_id: "ssh",
        category: "ssh",
        severity: "high",
        title: `title ${id}`,
        description: "",
        evidence: "",
        remediation: "",
        references: [],
        host_id: "h1",
    } as SecurityFinding;
}

function renderPage() {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter>
                <SecurityPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

async function advance(ms: number) {
    await act(async () => {
        await vi.advanceTimersByTimeAsync(ms);
    });
}

describe("<SecurityPage>", () => {
    beforeEach(() => {
        vi.useFakeTimers();
        list.mockReset();
        list.mockResolvedValue({ findings: [], total: 0 });
    });
    afterEach(() => {
        vi.useRealTimers();
    });

    it("waits for a pause in typing before searching, then sends one request", async () => {
        renderPage();
        await advance(0);
        expect(searched()).toEqual([undefined]);

        const box = screen.getByPlaceholderText("Search title or evidence");
        for (const v of ["r", "ro", "roo", "root"]) {
            fireEvent.change(box, { target: { value: v } });
            await advance(100);
        }
        expect(searched()).toEqual([undefined]);

        await advance(SEARCH_DEBOUNCE_MS - 100);
        expect(searched()).toEqual([undefined, "root"]);

        await advance(SEARCH_DEBOUNCE_MS * 3);
        expect(searched()).toEqual([undefined, "root"]);
    });

    it("clears the search at once", async () => {
        renderPage();
        const box = screen.getByPlaceholderText("Search title or evidence");
        fireEvent.change(box, { target: { value: "ssh" } });
        await advance(SEARCH_DEBOUNCE_MS);
        expect(searched().at(-1)).toBe("ssh");

        fireEvent.change(box, { target: { value: "" } });
        await advance(0);
        expect(searched().at(-1)).toBeUndefined();
    });

    it("loads the next page with the cursor and keeps the first page's total", async () => {
        list.mockImplementation(async (_pid, opts) =>
            opts?.cursor === "c1"
                ? { findings: [finding("b")] }
                : { findings: [finding("a")], next_cursor: "c1", total: 2 },
        );
        renderPage();
        await advance(0);
        expect(screen.getByText("title a")).toBeInTheDocument();
        expect(screen.getByText("2 findings")).toBeInTheDocument();

        fireEvent.click(screen.getByRole("button", { name: "Load more" }));
        await advance(0);
        expect(list.mock.calls.at(-1)?.[1]?.cursor).toBe("c1");
        expect(screen.getByText("title a")).toBeInTheDocument();
        expect(screen.getByText("title b")).toBeInTheDocument();
        expect(screen.getByText("2 findings")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
    });

    it("shows a capped total as 10000+", async () => {
        list.mockResolvedValue({ findings: [finding("a")], total: 10000, total_capped: true });
        renderPage();
        await advance(0);
        expect(screen.getByText("10000+ findings")).toBeInTheDocument();
    });
});
