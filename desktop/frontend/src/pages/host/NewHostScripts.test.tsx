import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { type Host, type NewHostRun, listNewHostRuns } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), listNewHostRuns: vi.fn() }));

import NewHostScripts from "./NewHostScripts";

beforeEach(() => vi.mocked(listNewHostRuns).mockReset());

const run = (over: Partial<NewHostRun>): NewHostRun => ({ script_id: "s1", script_name: "Tools", task_id: "t1", seq: 2, state: "failed", started_at_ms: 1, ...over });
const show = (access = accessAs("admin")) =>
    renderWithQueryClient(
        <MemoryRouter>
            <NewHostScripts host={{ id: "h1", project_id: "p1" } as Host} access={access} />
        </MemoryRouter>,
    );

it("shows how each script ended, leads to its output, and says what is tried again", async () => {
    vi.mocked(listNewHostRuns).mockResolvedValue([run({}), run({ script_id: "s2", script_name: "Users", state: "offline", waiting: true })]);
    show();
    expect(await screen.findByRole("link", { name: "Tools" })).toHaveAttribute("href", "/projects/prod/activity/tasks/t1?host=2");
    expect(screen.getAllByRole("listitem")[0]).toHaveTextContent(/^Failed/);
    expect(screen.getAllByText("Nothing was sent to the host. It is tried again.")).toHaveLength(1);
});

it.each<[string, Partial<NewHostRun>, boolean]>([
    ["failed", {}, true],
    ["unknown", { state: "unknown" }, true],
    ["running", { state: "running" }, true],
    ["waiting", { state: "cancelled", waiting: true }, true],
    ["succeeded", { state: "succeeded" }, false],
    ["cancelled by a person", { state: "cancelled" }, false],
    ["failed, but succeeded later", { succeeded_later: true }, false],
])("after a week: %s", async (_, over, shown) => {
    const day = 24 * 3_600_000;
    vi.mocked(listNewHostRuns).mockResolvedValue([run({ finished_at_ms: Date.now() - 8 * day, ...over })]);
    const { container } = show();
    if (shown) expect(await screen.findByRole("link", { name: "Tools" })).toBeInTheDocument();
    else {
        await vi.waitFor(() => expect(listNewHostRuns).toHaveBeenCalled());
        await vi.waitFor(() => expect(vi.mocked(listNewHostRuns).mock.settledResults.at(-1)?.type).toBe("fulfilled"));
        expect(container).toBeEmptyDOMElement();
    }
});

it("shows what succeeded for a week", async () => {
    vi.mocked(listNewHostRuns).mockResolvedValue([run({ state: "succeeded", finished_at_ms: Date.now() - 6 * 24 * 3_600_000 })]);
    show();
    expect(await screen.findByRole("link", { name: "Tools" })).toBeInTheDocument();
});

it("does not ask without the permission", () => {
    const { container } = show(accessAs("viewer"));
    expect(container).toBeEmptyDOMElement();
    expect(listNewHostRuns).not.toHaveBeenCalled();
});
