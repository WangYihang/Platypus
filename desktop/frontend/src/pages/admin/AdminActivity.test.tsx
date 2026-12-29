import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import { authJSON } from "@/lib/auth";
import { setLanguage } from "@/i18n";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import AdminActivity from "./AdminActivity";

vi.mock("@/lib/auth", async (original) => ({ ...(await original<object>()), authJSON: vi.fn() }));
const get = vi.mocked(authJSON);

const row = (id: number, action: string) => ({
    id, action, at: "2026-12-22T05:12:06Z", first_at: "2026-12-22T05:12:06Z", last_at: "2026-12-22T05:12:06Z", count: 1,
    actor_type: "user", actor_user: "u1", actor_name: "alice", category: "user", outcome: "success", target_label: "bob",
});
const show = (url: string) => renderWithQueryClient(<MemoryRouter initialEntries={[url]}><AdminActivity /></MemoryRouter>);
const asked = () => get.mock.calls.map(([url]) => new URLSearchParams(url.split("?")[1]));

describe("<AdminActivity>", () => {
    let old: object[];
    beforeEach(() => {
        old = [row(4182, "user.update")];
        get.mockReset().mockImplementation((url) => Promise.resolve({ items: url.includes("id=") ? old : [row(4200, "user.login")] }));
    });

    it("lists what is of the server only", async () => {
        show("/admin/activity?outcome=success");
        expect(await screen.findByText("user.login")).toBeInTheDocument();
        expect(screen.queryByTestId("activity-entry")).toBeNull();
        expect(asked()).toHaveLength(1);
        expect(asked()[0]!.get("scope")).toBe("global");
        expect(asked()[0]!.get("outcome")).toBe("success");
    });

    it("opens the entry a message links to, however old, and closes it", async () => {
        show("/admin/activity?entry=4182");
        expect(await screen.findByText("user.update")).toBeInTheDocument();
        expect(screen.getByTestId("activity-entry")).toHaveTextContent("Entry 4182");
        expect(asked().some((q) => q.get("id") === "4182" && q.get("scope") === "global")).toBe(true);
        await userEvent.click(screen.getByRole("button", { name: "Close" }));
        await waitFor(() => expect(screen.queryByTestId("activity-entry")).toBeNull());
    });

    it("has words for the server itself", async () => {
        const server = { actor_type: "system", actor_user: "", actor_name: "system" };
        old = [{ ...row(9, "server.start"), ...server }];
        get.mockImplementation((url) => Promise.resolve({ items: url.includes("id=") ? old : [{ ...row(10, "server.stop"), ...server }] }));
        await setLanguage("zh-CN");
        show("/admin/activity?entry=9");
        expect(await screen.findByText("server.stop")).toBeInTheDocument();
        await waitFor(() => expect(screen.getAllByText("系统")).toHaveLength(2));
        expect(screen.queryByText("system")).toBeNull();
        await setLanguage("en-US");
    });

    it("says when the entry is not there any more", async () => {
        old = [];
        show("/admin/activity?entry=7");
        expect(await screen.findByText("This entry is not there any more")).toBeInTheDocument();
    });
});
