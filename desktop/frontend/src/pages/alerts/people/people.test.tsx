import { beforeEach, describe, expect, it, vi } from "vitest";
import { act, screen, waitFor, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, RouterProvider, createMemoryRouter } from "react-router-dom";

import type { Alert } from "@/lib/api";
import { authJSON } from "@/lib/auth";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const as = vi.hoisted(() => ({ role: "operator" }));
vi.mock("@/layout/ProjectShell", () => ({ useCurrentProject: () => ({ id: "p1", slug: "proj", name: "Proj" }) }));
vi.mock("@/lib/useAccess", async () => {
    const { accessAs } = await import("@/testing/access");
    return { useAccess: () => accessAs(as.role) };
});
vi.mock("@/lib/auth", async (orig) => ({
    ...(await orig<typeof import("@/lib/auth")>()),
    authJSON: vi.fn(),
    getSessionUser: () => ({ id: "me", username: "me", role: "user" }),
}));
vi.mock("sonner", () => ({ toast: { success: vi.fn(), info: vi.fn(), error: vi.fn() } }));

import { toast } from "sonner";
import LeaveGuard from "@/layout/LeaveGuard";
import AlertsPage from "../AlertsPage";

const send = vi.mocked(authJSON);
const alert = (id: string, over: Partial<Alert> = {}): Alert => ({
    id, project_id: "p1", rule_id: "r", rule_name: "New SSH key", kind: "ssh_key_added", host_id: "h1", hostname: "web-1",
    state: "open", severity: "high", title: `Key ${id}`, count: 1, opened_at_ms: 1, last_seen_at_ms: 1, ...over,
});
const lina = { taken_by: "lina", taken_by_name: "lina", taken_at_ms: 1 };
const comment = (id: string, user_id: string, body: string) => ({ id, user_id, user_name: user_id, body, created_at_ms: 1 });

function show(alerts: Alert[], answer: object = {}) {
    send.mockImplementation(async (path: string, init?: RequestInit) => {
        if (init?.method) return answer;
        const one = alerts.find((a) => path.endsWith(`/alerts/${a.id}`));
        return one ?? { alerts, mutes: [] };
    });
    renderWithQueryClient(<MemoryRouter><AlertsPage /></MemoryRouter>);
}
const sent = () =>
    send.mock.calls.filter(([, init]) => init?.method).map(([path, init]) => [init!.method, path.replace("/api/v1/projects/p1", ""), init!.body && JSON.parse(init!.body as string)]);
const button = (name: string) => screen.queryByRole("button", { name });
const details = async () => userEvent.click(await screen.findByRole("button", { name: "Details" }));

beforeEach(() => {
    as.role = "operator";
    vi.clearAllMocks();
});

describe("who works on an alert", () => {
    it("is in place of the state, and only a free one can be taken", async () => {
        show([alert("a", lina)]);
        expect(await screen.findByText("lina is on it")).toBeInTheDocument();
        expect(button("Take")).toBeNull();
        expect(button("Acknowledge")).not.toBeNull();
    });

    it("says who was faster", async () => {
        show([alert("a")], { taken: 0, others: [{ id: "a", ...lina }] });
        await userEvent.click(await screen.findByRole("button", { name: "Take" }));
        await waitFor(() => expect(toast.info).toHaveBeenCalledWith("lina is already working on it"));
        expect(sent()).toEqual([["POST", "/alerts/take", { ids: ["a"], take_over: false }]]);
    });

    it.each([
        ["somebody else", lina, "Take over", ["POST", "/alerts/take", { ids: ["a"], take_over: true }]],
        ["me", { ...lina, taken_by: "me" }, "Give back", ["POST", "/alerts/release", { ids: ["a"] }]],
    ])("offers what fits when %s has it", async (_, holder, name, request) => {
        show([alert("a", holder)], { taken: 1, others: [], released: 1 });
        await details();
        await userEvent.click(within(screen.getByTestId("alert-holder")).getByRole("button", { name }));
        await waitFor(() => expect(sent()).toEqual([request]));
    });

    it("keeps the name of one that is over, without a button", async () => {
        show([alert("a", { ...lina, state: "resolved" })]);
        await details();
        const box = screen.getByTestId("alert-holder");
        expect(box).toHaveTextContent("lina worked on it");
        expect(within(box).queryByRole("button")).toBeNull();
    });
});

describe("comments", () => {
    it.each([["wide", false], ["a phone", true]])("are not lost without a question: %s", async (_, phone) => {
        const media = vi.spyOn(window, "matchMedia").mockImplementation((query) => Object.assign(new EventTarget(), { matches: phone, media: query }) as MediaQueryList);
        send.mockImplementation(async (path: string) => (path.endsWith("/alerts/a") ? alert("a") : { alerts: [alert("a")], mutes: [] }));
        const router = createMemoryRouter([{ path: "/", element: <><AlertsPage /><LeaveGuard /></> }, { path: "/other", element: "other" }]);
        renderWithQueryClient(<RouterProvider router={router} />);
        await details();
        const field = () => screen.getByRole("textbox", { name: "Comments" });
        await userEvent.click(await screen.findByRole("textbox", { name: "Comments" }));
        await userEvent.type(field(), "done");
        for (const leave of [details, () => act(() => router.navigate("/other"))]) {
            await leave();
            expect(await screen.findByText("Discard unsaved text?")).toBeInTheDocument();
            await userEvent.click(button("Keep editing")!);
            expect(field()).toHaveValue("done");
        }
        await details();
        await userEvent.click(await screen.findByRole("button", { name: "Discard" }));
        await waitFor(() => expect(screen.queryByRole("textbox", { name: "Comments" })).toBeNull());
        await act(() => router.navigate("/other"));
        expect(await screen.findByText("other")).toBeInTheDocument();
        media.mockRestore();
    });

    const written = { comments_total: 2, comments: [comment("c1", "me", "log rotation was off"), comment("c2", "lina", "fixed")] };

    it("are written, and only the own one can be deleted", async () => {
        show([alert("a", written)]);
        await details();
        expect(await screen.findByText("log rotation was off")).toBeInTheDocument();
        expect(screen.getAllByRole("button", { name: "Delete comment" })).toHaveLength(1);
        expect(button("Comment")).toBeDisabled();
        await userEvent.type(screen.getByRole("textbox", { name: "Comments" }), "done");
        await userEvent.click(button("Comment")!);
        await waitFor(() => expect(sent()).toEqual([["POST", "/alerts/a/comments", { body: "done" }]]));
        await waitFor(() => expect(screen.getByRole("textbox", { name: "Comments" })).toHaveValue(""));
        await userEvent.click(button("Delete comment")!);
        await userEvent.click(within(screen.getByRole("alertdialog")).getByRole("button", { name: "Delete comment" }));
        await waitFor(() => expect(sent()[1]).toEqual(["DELETE", "/alerts/a/comments/c1", undefined]));
    });

    it("can all be deleted by an admin", async () => {
        as.role = "admin";
        show([alert("a", written)]);
        await details();
        expect(await screen.findAllByRole("button", { name: "Delete comment" })).toHaveLength(2);
    });

    it("can only be read by a viewer, with those of last time", async () => {
        as.role = "viewer";
        show([alert("a", { ...lina, ...written, last_time: { id: "old", opened_at_ms: 1, last_seen_at_ms: 2, taken_by: "wanglei", taken_by_name: "wanglei", comments: [comment("c0", "wanglei", "cleaned the logs")] } })]);
        await details();
        expect(await screen.findByText("cleaned the logs")).toBeInTheDocument();
        expect(screen.getByText(/wanglei worked on it/)).toBeInTheDocument();
        for (const name of ["Delete comment", "Comment", "Take over"]) expect(button(name)).toBeNull();
        expect(screen.queryByRole("textbox", { name: "Comments" })).toBeNull();
    });
});
