import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { type Host, type Problem, type ProblemsPage, listProblems } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), listProblems: vi.fn() }));

import HostProblems from "./HostProblems";

const list = vi.mocked(listProblems);
const disk = (n: number) =>
    ({
        host_id: "h1", kind: "hardware", item: `name:sd${n}`, name: `sd${n}`, problem: "disk_offline", severity: "high", title: "A disk is offline", detail: "offline",
        first_seen_unix: 1_700_000_000, checked_at_unix: 1_700_000_000,
    }) as Problem;
const answer = (n: number) =>
    list.mockResolvedValue({
        items: Array.from({ length: n }, (_, i) => disk(i)), counts: { critical: 0, high: n, medium: 0, low: 1, info: 0 },
    } as unknown as ProblemsPage);
const show = (access = accessAs("viewer")) =>
    renderWithQueryClient(
        <MemoryRouter>
            <HostProblems host={{ id: "h1", project_id: "p1" } as Host} access={access} />
        </MemoryRouter>,
    );

beforeEach(() => list.mockReset());

it("shows the worst problems of the host, and leads to the thing and to all of them", async () => {
    answer(4);
    show();
    expect(await screen.findAllByRole("listitem")).toHaveLength(3);
    expect(screen.getAllByRole("link", { name: "A disk is offline" })[0]).toHaveAttribute("href", "/projects/prod/hosts/h1/hardware");
    expect(screen.getByRole("link", { name: "View all 4 problems" })).toHaveAttribute("href", "/projects/prod/inventory/problems?host_id=h1");
    expect(list.mock.calls[0]![1]).toMatchObject({ host_id: "h1", severity: ["critical", "high", "medium"], expected: false });
});

it("shows nothing without a problem that matters, and does not ask without the permission", async () => {
    answer(0);
    const { container } = show();
    await vi.waitFor(() => expect(list).toHaveBeenCalledOnce());
    expect(container).toBeEmptyDOMElement();
    show(accessAs([]));
    expect(list).toHaveBeenCalledOnce();
});
