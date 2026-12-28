import { useState } from "react";
import { act, render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { Outlet, RouterProvider, createMemoryRouter } from "react-router-dom";
import { beforeEach, describe, expect, it, vi } from "vitest";

import FormDialog from "@/components/FormDialog";
import { useQuestion, useUnsaved } from "@/components/unsaved";
import { useHostTabs } from "@/hosttabs/tabs";
import { PageOfHost } from "@/hosttabs/useKeepWorking";

import LeaveGuard from "./LeaveGuard";

const TITLE = "Discard unsaved text?";
const closed = vi.fn();
const run = vi.fn();
let router: ReturnType<typeof createMemoryRouter>;
let user: ReturnType<typeof userEvent.setup>;

function Command({ found = "" }) {
    const [open, setOpen] = useState(true);
    const [text, setText] = useState("");
    return (
        <FormDialog open={open} onOpenChange={(o) => { closed(); setOpen(o); }} title="Run" submitLabel="Run it" onSubmit={async () => { await run(text); setOpen(false); await router.navigate("/task"); }}>
            <input aria-label="Command" value={text || found} onChange={(e) => setText(e.target.value)} />
            <input aria-label="Find" type="search" />
        </FormDialog>
    );
}

function Page({ file }: { file?: string }) {
    useUnsaved(true, { file });
    return <p>editing</p>;
}

/** Opens the page as the second entry of the history, so that Back leads to "home". */
function open(page: React.ReactNode, at = "/page") {
    user = userEvent.setup();
    router = createMemoryRouter(
        [{ element: <><Outlet /><LeaveGuard /></>, children: [{ path: "/", element: "home" }, { path: "/task", element: "task" }, { path: at.split("?")[0], element: page }] }],
        { initialEntries: ["/", "/", at] },
    );
    return render(<RouterProvider router={router} />);
}
const back = () => act(() => router.navigate(-1));
const asks = () => screen.queryAllByText(TITLE).length;
const press = (name: string) => user.click(screen.getByRole("button", { name }));
const outside = () => user.click(document.querySelector("[data-slot=dialog-overlay]")!);

beforeEach(() => {
    vi.clearAllMocks();
    useQuestion.setState({ asked: null });
    useHostTabs.setState({ tabs: [], working: [] });
});

describe("a dialog", () => {
    it.each([["outside", outside], ["Escape", () => user.keyboard("{Escape}")], ["the x", () => press("Close")]])("closes at once without typed text: %s", async (_, leave) => {
        open(<Command found="filled in by the page" />);
        await user.type(screen.getByLabelText("Find"), "web");
        await user.type(screen.getByLabelText("Command"), "x{Backspace}");
        await leave();
        expect(closed).toHaveBeenCalledTimes(1);
        expect(asks()).toBe(0);
    });

    it("keeps typed text: nothing happens outside, Escape and the x ask, Cancel closes", async () => {
        open(<Command />);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await outside();
        expect(asks()).toBe(0);
        for (const leave of [() => user.keyboard("{Escape}"), () => press("Close")]) {
            await leave();
            expect(asks()).toBe(1);
            await press("Keep editing");
            expect(screen.getByLabelText("Command")).toHaveValue("uptime");
        }
        expect(closed).not.toHaveBeenCalled();
        await press("Cancel");
        expect(closed).toHaveBeenCalledTimes(1);
        expect(asks()).toBe(0);
    });

    it("closes after Discard", async () => {
        open(<Command />);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await press("Close");
        await press("Discard");
        expect(closed).toHaveBeenCalledTimes(1);
        expect(asks()).toBe(0);
    });

    it("goes on to the task without a question, and keeps the text when that fails", async () => {
        run.mockRejectedValueOnce(new Error("boom")).mockResolvedValue(undefined);
        open(<Command />);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await press("Run it");
        expect(await screen.findByText("Boom")).toBeInTheDocument();
        await press("Close");
        expect(asks()).toBe(1);
        await press("Keep editing");
        await press("Run it");
        expect(await screen.findByText("task")).toBeInTheDocument();
        expect(asks()).toBe(0);
    });
});

describe("a page", () => {
    it("does not ask for a step on the same address, where the page stays", async () => {
        open(<Page />);
        await act(() => router.navigate("/page", { state: { over: true } }));
        await back();
        expect(asks()).toBe(0);
        await back();
        expect(asks()).toBe(1);
    });

    it("asks once for Back twice, a link and a dialog over it", async () => {
        open(<><Page file="nginx.conf" /><Command /></>);
        await user.type(screen.getByLabelText("Command"), "uptime");
        await press("Close");
        await back();
        await back();
        expect(asks()).toBe(1);
        await press("Keep editing");
        expect(asks()).toBe(0);
        expect(screen.getByLabelText("Command")).toHaveValue("uptime");
        await press("Cancel");
        await act(() => router.navigate("/task"));
        expect(screen.getByText(/Your changes to nginx.conf are not saved/)).toBeInTheDocument();
        await press("Discard");
        expect(await screen.findByText("task")).toBeInTheDocument();
        expect(asks()).toBe(0);
    });

    it("warns before a reload", () => {
        const { unmount } = open(<Page />);
        const reload = () => !window.dispatchEvent(new Event("beforeunload", { cancelable: true }));
        expect(reload()).toBe(true);
        unmount();
        expect(reload()).toBe(false);
    });

    it("does not ask while the page of a host stays in its tab", async () => {
        const at = "/projects/p/hosts/h1/files";
        const page = <PageOfHost value="h1"><Page /></PageOfHost>;
        useHostTabs.setState({ tabs: [{ id: "h1", projectID: "p", name: "h1", path: "files" }] });
        const { unmount } = open(page, at);
        await act(() => router.navigate("/task"));
        expect(asks()).toBe(0);
        unmount();
        useHostTabs.setState({ tabs: [] });
        open(page, at);
        await act(() => router.navigate("/task"));
        expect(asks()).toBe(1);
    });
});
