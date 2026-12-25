import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { type Host, type HostWorkItem, endTerminal, listHostWork } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

let access: Access;
vi.mock("@/lib/useAccess", () => ({ useAccess: () => access }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "prod", name: "Prod" }) }));
vi.mock("@/lib/api", async (orig) => ({ ...(await orig<typeof import("@/lib/api")>()), listHostWork: vi.fn(), endTerminal: vi.fn(() => Promise.resolve()) }));

import { loadTexts } from "@/i18n";
import HostWork from "./HostWork";
import OthersAtWork from "./OthersAtWork";

const list = vi.mocked(listHostWork);
const MIN = 60_000;
const at = (user: string, kind: HostWorkItem["kind"], minutes: number, more: Partial<HostWorkItem> = {}): HostWorkItem => ({
    id: `${user}-${kind}-${minutes}`, host_id: "h1", kind, user_id: user, username: user, mine: user === "me", automatic: false,
    started_at_ms: Date.now() - minutes * MIN, ...more,
});
const answer = (...work: HostWorkItem[]) => list.mockResolvedValue({ work, truncated: false });
const section = () =>
    renderWithQueryClient(<MemoryRouter><HostWork host={{ id: "h1", project_id: "p1" } as Host} access={access} /></MemoryRouter>);
const question = (...hostIDs: string[]) => renderWithQueryClient(<OthersAtWork projectID="p1" hostIDs={hostIDs} />);

beforeEach(async () => {
    // The time stands still, so that the durations are exact.
    vi.useFakeTimers({ toFake: ["Date"] });
    access = accessAs("viewer");
    list.mockReset();
    await loadTexts("tasks", "work");
});
afterEach(() => void vi.useRealTimers());

it("lists who works on the host, and leads to a task", async () => {
    answer(at("lina", "terminal", 42), at("bo", "task", 6, { task_kind: "package_install", task_id: "t1" }), at("me", "tunnel", 1));
    section();
    expect((await screen.findAllByRole("listitem")).map((li) => li.textContent)).toEqual([
        "linaterminalstarted 42m ago", "boInstall updatesstarted 6m ago", "meyoutunnelstarted 1m ago",
    ]);
    expect(screen.getByRole("link", { name: "Install updates" })).toHaveAttribute("href", "/projects/prod/activity/tasks/t1");
    expect(list).toHaveBeenCalledWith("p1", "h1");
});

it("says as which user of the host somebody works", async () => {
    answer(at("lina", "terminal", 42, { host_user: "deploy" }));
    section();
    expect(await screen.findByRole("listitem")).toHaveTextContent("linaterminalas deploystarted 42m ago");
});

it("is one line when only the caller works there", async () => {
    answer(at("me", "terminal", 42), at("me", "terminal", 3), at("me", "tunnel", 2));
    section();
    expect(await screen.findByTestId("host-work")).toHaveTextContent("Only you are working on this host: terminal, 42m; tunnel, 2m");
    expect(screen.queryByRole("list")).toBeNull();
});

it("lets an administrator look on at a terminal of somebody else, and end it", async () => {
    answer(at("lina", "terminal", 42), at("bo", "shared_terminal", 2), at("me", "terminal", 1));
    const { unmount } = section();
    await screen.findAllByRole("listitem");
    expect(screen.queryByRole("button")).toBeNull();
    unmount();

    access = accessAs("admin");
    section();
    const [lina, bo, me] = await screen.findAllByRole("listitem");
    expect(within(lina!).getByRole("link", { name: "Look on" })).toHaveAttribute("href", "/projects/prod/shared/lina-terminal-42?uninvited=true");
    expect(within(bo!).queryByRole("button")).toBeNull();
    expect(within(me!).queryByRole("button")).toBeNull();
    const user = userEvent.setup({ advanceTimers: vi.advanceTimersByTime });
    await user.click(within(lina!).getByRole("button", { name: "End" }));
    await user.click(await screen.findByRole("button", { name: "End terminal" }));
    expect(endTerminal).toHaveBeenCalledExactlyOnceWith("p1", "lina-terminal-42");
});

it("a question names the others, each once, and not the caller", async () => {
    answer(at("lina", "terminal", 42), at("lina", "tunnel", 3), at("me", "terminal", 2), at("bo", "task", 1, { task_kind: "exec", automatic: true }));
    question("h1");
    expect(await screen.findByText("1 other person is working on this host")).toBeVisible();
    expect(screen.getAllByRole("listitem").map((li) => li.textContent)).toEqual(["lina (terminal, 42m; tunnel, 3m)", "Automatic task (Command, 1m)"]);
});

it("a question about several hosts counts only these", async () => {
    answer(at("lina", "terminal", 9), at("bo", "terminal", 8, { host_id: "h2" }), at("kim", "terminal", 7, { host_id: "h9" }));
    question("h1", "h2", "h3");
    expect(await screen.findByText("2 other people are working on 2 of these hosts")).toBeVisible();
    expect(list).toHaveBeenCalledWith("p1", undefined);
});

it("a question says when it could not be read", async () => {
    list.mockRejectedValue(new Error("down"));
    question("h1");
    expect(await screen.findByText("Could not check whether others are working there.")).toBeVisible();
});

it("asks nothing without the permission", () => {
    access = accessAs(["inventory:read"]);
    expect(section().container).toBeEmptyDOMElement();
    expect(question("h1").container).toBeEmptyDOMElement();
    expect(list).not.toHaveBeenCalled();
});

it("names only those with a desktop open before one connects to it", async () => {
    answer(at("lina", "terminal", 42), at("bo", "desktop", 3), at("me", "desktop", 1));
    renderWithQueryClient(<OthersAtWork projectID="p1" hostIDs={["h1"]} kind="desktop">One at a time</OthersAtWork>);
    expect((await screen.findAllByRole("listitem")).map((li) => li.textContent)).toEqual(["bo (remote desktop, 3m)"]);
    expect(screen.getByTestId("others-at-work")).toHaveTextContent("One at a time");
});
