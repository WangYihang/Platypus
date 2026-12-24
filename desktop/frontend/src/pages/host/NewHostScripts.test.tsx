import { screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { expect, it, vi } from "vitest";

import { type Host, type NewHostRun, listNewHostRuns } from "@/lib/api";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), listNewHostRuns: vi.fn() }));

import NewHostScripts from "./NewHostScripts";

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

it("does not ask without the permission", () => {
    vi.mocked(listNewHostRuns).mockClear();
    const { container } = show(accessAs("viewer"));
    expect(container).toBeEmptyDOMElement();
    expect(listNewHostRuns).not.toHaveBeenCalled();
});
