import { screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, useLocation } from "react-router-dom";
import { beforeEach, expect, it, vi } from "vitest";

import { type Host, getPreparation } from "@/lib/api";
import { milestone, plugin, preparation, round } from "@/preparation/testing";
import { useTerminals } from "@/terminal/terminals";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import ArrivedStep from "./ArrivedStep";

const host = { id: "h1", project_id: "p1", agent_id: "a1", hostname: "web-1", os: "linux", online: true, approval_status: "approved", last_seen_at: new Date().toISOString() } as Host;
const state = vi.hoisted(() => ({ over: {} }));

vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getHost: () => Promise.resolve({ ...host, ...state.over }),
    getHostAnnotations: () => Promise.resolve({ note: "", tags: [], can_edit: true }),
    getPreparation: vi.fn(),
}));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "demo" }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs("admin") };
});

const Where = () => <p data-testid="where">{useLocation().pathname}</p>;
const onMore = vi.fn();
const show = (others = 0) =>
    renderWithQueryClient(
        <MemoryRouter>
            <ArrivedStep arrived={{ ...host, ...state.over }} others={others} onMore={onMore} />
            <Where />
        </MemoryRouter>,
    );

beforeEach(() => {
    state.over = {};
    useTerminals.getState().closeAll();
    vi.mocked(getPreparation).mockResolvedValue(preparation({ milestones: [milestone("terminal", 2, 1)], current: plugin("org.db", { state: "installing" }) }));
});

it("shows the progress of the host and leads on from there", async () => {
    show(2);
    expect(await screen.findByText("Installing org.db 1.0.0")).toBeInTheDocument();
    expect(screen.getByText("2 more hosts have connected.")).toBeInTheDocument();
    expect(await screen.findByRole("button", { name: /Add tag/ })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: /Add another host/ }));
    expect(onMore).toHaveBeenCalled();
    // The terminal waits by itself until the host can start one.
    await userEvent.click(screen.getByRole("button", { name: /Open a terminal/ }));
    expect(screen.getByTestId("where")).toHaveTextContent("/projects/demo/hosts/h1");
    expect(useTerminals.getState().shells).toHaveLength(1);
});

it("opens the log on the page of the host, as the dialog covers it", async () => {
    vi.mocked(getPreparation).mockResolvedValue(preparation({ state: "done", round: round({ state: "done", done: 31 }) }));
    show();
    expect(await screen.findByRole("heading", { name: "The host is ready" })).toBeInTheDocument();
    await userEvent.click(screen.getByRole("button", { name: "View log" }));
    expect(screen.getByTestId("where")).toHaveTextContent("/projects/demo/hosts/h1");
    expect(useTerminals.getState()).toMatchObject({ open: true, part: "log", log: { host: { id: "h1", name: "web-1" } } });
});

it("says that a host waits for approval", async () => {
    state.over = { approval_status: "pending" };
    vi.mocked(getPreparation).mockResolvedValue(preparation({ state: "none" }));
    show();
    expect(await screen.findByText("The host waits for approval. Its plugins are installed once it is approved.")).toBeInTheDocument();
    expect(screen.getByRole("button", { name: /Open a terminal/ })).toBeDisabled();
});
