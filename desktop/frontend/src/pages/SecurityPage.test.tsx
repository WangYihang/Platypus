import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import type { SecurityFinding } from "../lib/api";

vi.mock("../layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));

vi.mock("../lib/api", async (orig) => ({
    ...(await orig<typeof import("../lib/api")>()),
    listProjectFindings: vi.fn(),
}));

import { listProjectFindings } from "../lib/api";
import SecurityPage from "./SecurityPage";

const list = vi.mocked(listProjectFindings);

function finding(id: string): SecurityFinding {
    return {
        id,
        finding_id: id,
        check_id: "ssh",
        category: "ssh",
        severity: "high",
        title: `title ${id}`,
        description: `about ${id}`,
        evidence: "",
        remediation: "",
        references: [],
        host_id: "h1",
        host_name: "web-01",
    };
}

function renderPage(url = "/") {
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <SecurityPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

const asked = () => list.mock.calls.at(-1)?.[1];

describe("<SecurityPage>", () => {
    beforeEach(() => {
        list.mockReset();
        list.mockResolvedValue({ items: [], total: 0 });
    });

    it("loads the next page after the first, and names hosts from the rows", async () => {
        list.mockImplementation(async (_pid, opts) =>
            opts?.cursor === "c1"
                ? { items: [finding("b")] }
                : { items: [finding("a")], next_cursor: "c1", total: 2 },
        );
        renderPage();
        expect(await screen.findByText("title a")).toBeInTheDocument();
        expect(screen.getByText("2 findings")).toBeInTheDocument();
        expect(screen.getByRole("link", { name: "web-01" })).toHaveAttribute(
            "href",
            "/projects/test-project/hosts/h1/security",
        );
        fireEvent.click(screen.getByRole("button", { name: "Load more" }));
        expect(await screen.findByText("title b")).toBeInTheDocument();
        expect(screen.getByText("title a")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Load more" })).toBeNull();
    });

    it("takes the severities of a link that lists them", async () => {
        renderPage("/?severity=critical,high&host_id=");
        await waitFor(() => expect(asked()?.severity).toEqual(["critical", "high"]));
        expect(await screen.findByText("No findings match")).toBeInTheDocument();
        fireEvent.click(screen.getByRole("button", { name: "Remove filter Severity Critical" }));
        await waitFor(() => expect(asked()?.severity).toEqual(["high"]));
    });

    it("opens what a finding says beneath it", async () => {
        list.mockResolvedValue({ items: [finding("a")], total: 1 });
        renderPage();
        await screen.findByText("title a");
        expect(screen.queryByText("about a")).toBeNull();
        fireEvent.click(screen.getByRole("button", { name: "Details" }));
        expect(screen.getByText("about a")).toBeInTheDocument();
    });

    it("shows a capped total as 10,000+", async () => {
        list.mockResolvedValue({ items: [finding("a")], next_cursor: "c1", total: 10000, total_capped: true });
        renderPage();
        expect(await screen.findByText("10,000+ findings")).toBeInTheDocument();
    });
});
