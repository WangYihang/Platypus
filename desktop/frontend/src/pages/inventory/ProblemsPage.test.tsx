import { beforeEach, describe, expect, it, vi } from "vitest";
import { fireEvent, render, screen, waitFor, within } from "@testing-library/react";
import { QueryClient, QueryClientProvider } from "@tanstack/react-query";
import { MemoryRouter } from "react-router-dom";

import { loadTexts, setLanguage } from "@/i18n";
import type { Problem, ProblemsPage as Page } from "@/lib/api";

vi.mock("@/layout/ProjectShell", () => ({
    useCurrentProject: () => ({ id: "p1", slug: "test-project", name: "Test Project" }),
}));
vi.mock("@/lib/api", async (orig) => ({
    ...(await orig<typeof import("@/lib/api")>()),
    listProblems: vi.fn(),
    expectProblem: vi.fn(),
    unexpectProblem: vi.fn(),
    listHostFilters: vi.fn().mockResolvedValue({ tag: [{ value: "role=db", count: 1 }] }),
}));

import { expectProblem, listProblems, unexpectProblem } from "@/lib/api";
import ProblemsPage from "./ProblemsPage";

const list = vi.mocked(listProblems);
const KEY = { kind: "hardware", item: "disk md0", problem: "raid_degraded" } as const;

const problem = (over: Partial<Problem> = {}): Problem => ({
    ...KEY, host_id: "h1", hostname: "db-01", name: "md0", severity: "high", title: "A RAID is missing a disk", detail: "1 missing",
    remediation: "Replace the disk with `mdadm --add`.", first_seen_unix: 1_690_000_000, checked_at_unix: 1_700_000_000, ...over,
});

function renderPage(page: Partial<Page>, url = "/") {
    list.mockResolvedValue({
        items: [], counts: { critical: 0, high: 0, medium: 0, low: 0, info: 0 }, kinds: {}, hosts: 0, expected: 0, can_mark: true, all_kinds: ["hardware"],
        coverage: [{ kind: "hardware", checked: 2, failed: 0, never: 0 }], ...page,
    });
    const client = new QueryClient({ defaultOptions: { queries: { retry: false } } });
    return render(
        <QueryClientProvider client={client}>
            <MemoryRouter initialEntries={[url]}>
                <ProblemsPage />
            </MemoryRouter>
        </QueryClientProvider>,
    );
}

const asked = () => list.mock.calls.at(-1)?.[1];

describe("ProblemsPage", () => {
    beforeEach(() => list.mockReset());

    it("leads to the thing on its host and says what to do", async () => {
        renderPage({ items: [problem()] });
        expect(await screen.findByRole("link", { name: "db-01" })).toHaveAttribute("href", "/projects/test-project/hosts/h1/hardware");
        fireEvent.click(screen.getByText("A RAID is missing a disk"));
        expect(await screen.findByText("mdadm --add")).toBeInTheDocument();
        expect(asked()).toMatchObject({ sort: "severity", desc: false, expected: false });
    });

    it("finds a problem by its Chinese title", async () => {
        await loadTexts("findings", "problems", "security");
        await setLanguage("zh-CN");
        renderPage({ items: [problem()] }, "/?q=缺少磁盘");
        expect(await screen.findByText("RAID 缺少磁盘")).toBeInTheDocument();
        expect(asked()).toMatchObject({ q: "缺少磁盘", problem: ["hardware.raid_degraded"] });
        await setLanguage("en-US");
    });

    it("says of how many hosts nothing is known", async () => {
        renderPage({ coverage: [{ kind: "hardware", checked: 2, failed: 1, never: 3 }] });
        expect(await screen.findByText(/never checked on 3 hosts, so nothing is known/)).toBeInTheDocument();
        expect(screen.getByText(/could not be checked last time on 1 host,/)).toBeInTheDocument();
        expect(screen.getByText(/2 hosts were checked/)).toBeInTheDocument();
    });

    it("does not call it good when no host was checked", async () => {
        renderPage({ coverage: [{ kind: "hardware", checked: 0, failed: 0, never: 1 }] });
        expect(await screen.findByText("No host was checked yet")).toBeInTheDocument();
        expect(screen.queryByText("No known problem")).not.toBeInTheDocument();
    });

    it("marks a problem on its host, or on all", async () => {
        renderPage({ items: [problem()] });
        for (const everywhere of [false, true]) {
            fireEvent.click(await screen.findByRole("button", { name: "Mark as expected" }));
            const dialog = within(await screen.findByRole("dialog"));
            fireEvent.change(dialog.getByLabelText("Why"), { target: { value: " ordered " } });
            if (everywhere) fireEvent.click(dialog.getByRole("checkbox"));
            fireEvent.click(dialog.getByRole("button", { name: "Mark as expected" }));
            await waitFor(() => expect(expectProblem).toHaveBeenLastCalledWith("p1", everywhere ? KEY : { ...KEY, host_id: "h1" }, "ordered"));
            await waitFor(() => expect(screen.queryByRole("dialog")).not.toBeInTheDocument());
        }
    });

    it("shows what is expected on request, and takes a mark back where it was set", async () => {
        renderPage({ items: [problem({ expected: { everywhere: true, note: "lab", marked_by: "ann", marked_at_unix: 1_700_000_000 } })], expected: 1 }, "/?tag=role%3Ddb");
        fireEvent.click(await screen.findByRole("checkbox", { name: "Show 1 expected" }));
        await waitFor(() => expect(asked()).toMatchObject({ expected: true, tag: "role=db" }));
        fireEvent.click(await screen.findByRole("button", { name: "Not expected any more" }));
        fireEvent.click(within(await screen.findByRole("dialog")).getByRole("button", { name: "Remove mark" }));
        await waitFor(() => expect(unexpectProblem).toHaveBeenCalledWith("p1", KEY));
    });

    it("leads to what is expected when nothing else is there", async () => {
        renderPage({ expected: 2 });
        fireEvent.click(await screen.findByRole("button", { name: "Show 2 expected" }));
        await waitFor(() => expect(asked()).toMatchObject({ expected: true }));
    });

    it("has the button only in the opened row on a phone", async () => {
        const media = vi.spyOn(window, "matchMedia").mockImplementation((query) => Object.assign(new EventTarget(), { matches: true, media: query }) as MediaQueryList);
        renderPage({ items: [problem()] });
        const title = await screen.findByText("A RAID is missing a disk");
        expect(screen.queryByRole("button", { name: "Mark as expected" })).not.toBeInTheDocument();
        fireEvent.click(title);
        expect(await screen.findByRole("button", { name: "Mark as expected" })).toBeInTheDocument();
        media.mockRestore();
    });

    it("only lists for who may not mark", async () => {
        renderPage({ items: [problem()], can_mark: false });
        expect(await screen.findByText("A RAID is missing a disk")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Mark as expected" })).not.toBeInTheDocument();
    });
});
