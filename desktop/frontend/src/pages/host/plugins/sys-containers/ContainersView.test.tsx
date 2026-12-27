import { fireEvent, screen, waitFor, within } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";
import { afterEach, beforeEach, describe, expect, it, vi } from "vitest";

import { loadTexts, setLanguage } from "@/i18n";
import type { Container } from "@/lib/api";
import { ApiError } from "@/lib/apiError";
import { authJSON } from "@/lib/auth";
import type { Permission } from "@/lib/permissions";
import { rememberShell, rememberedShell } from "@/lib/terminalShells";
import { useTerminals } from "@/terminal/terminals";
import { accessAs } from "@/testing/access";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { type HostContextValue, HostContextProvider } from "../../HostContext";
import ContainersView from "./ContainersView";

vi.mock("@/lib/auth", async (orig) => ({ ...(await orig<typeof import("@/lib/auth")>()), authJSON: vi.fn() }));
vi.mock("@/lib/servers", async (orig) => ({ ...(await orig<typeof import("@/lib/servers")>()), getActiveServerId: () => "srv1" }));

const ID = "a".repeat(64);
const container = (over: Partial<Container> = {}) => ({
    seq: 0, id: ID, runtime: "docker", name: "web", image: "nginx:1", state: "running", started: "2026-01-31T08:00:00Z", finished: "", command: "x",
    labels: [{ name: "com.docker.compose.project", value: "shop" }, { name: "com.docker.compose.service", value: "front" }], ...over,
}) as Container;

let answers: Record<string, () => unknown>;
let asked: string[];
const ANY = "/api/v1/projects/p1/hosts/h1";

function show({ items = [container()], access = ["files:read", "hosts:exec"], age = 0, live = true }: { items?: Container[]; access?: Permission[]; age?: number; live?: boolean } = {}) {
    asked = [];
    vi.mocked(authJSON).mockImplementation(async (path, init) => {
        const call = `${init?.method ?? "GET"} ${path.replace(ANY, "").replaceAll(ID, "ID")}`;
        if (/\/ID\/|refresh/.test(call)) asked.push(call);
        const of = Object.keys(answers).find((a) => call.startsWith(a));
        if (of) return answers[of]!();
        if (call.startsWith("GET /containers/list")) return { containers: items, total: items.length };
        if (call.startsWith("GET /containers/images")) return { images: [], total: 0 };
        if (call === "GET /containers") {
            return { collected: true, collected_at_unix: Date.now() / 1000 - age, runtimes: [{ runtime: "docker", status: "ok" }], states: { running: 1 }, findings: [], warnings: [], containers_total: 1, images_total: 0, policy_mode: "full" };
        }
        return call.includes("inventory/status") ? { online: true, schedule_interval_seconds: 0, kinds: [], reads: [], actions: [] } : {};
    });
    const host = { host: { id: "h1", hostname: "web-1" }, access: accessAs(access), live, installed: null } as unknown as HostContextValue;
    return renderWithQueryClient(
        <MemoryRouter>
            <HostContextProvider value={host}>
                <ContainersView projectID="p1" hostID="h1" agentID="a1" hostOS="linux" pluginID="com.platypus.sys-containers-linux" active />
            </HostContextProvider>
        </MemoryRouter>,
    );
}

it("does not say that all was read when a runtime could not be asked", async () => {
    const audit = { collected: true, runtimes: [{ runtime: "docker", status: "denied" }], states: {}, findings: [], warnings: [] };
    for (const incomplete of [true, false]) {
        answers = { "GET /containers/": () => ({ containers: [], images: [], total: 0 }), "GET /containers": () => ({ ...audit, incomplete }) };
        const { unmount } = show();
        await screen.findByText("Coverage");
        expect(screen.queryAllByText("Every container and image that was found could be read.")).toHaveLength(incomplete ? 0 : 1);
        unmount();
    }
});

const button = (name: string | RegExp) => screen.findByRole("button", { name });
async function choose(action: string) {
    fireEvent.keyDown(await button("Actions for web"), { key: "Enter" });
    fireEvent.click(await screen.findByRole("menuitem", { name: action }));
}

beforeEach(() => {
    answers = {};
});

describe("a container's buttons", () => {
    it("asks before it stops one, and again when that deletes it", async () => {
        answers["POST /containers/ID/stop?delete=true"] = () => ({ state: "" });
        answers["POST /containers/ID/stop"] = () => {
            throw new ApiError(409, '{"error":"made with --rm","code":"would_delete"}');
        };
        show();
        await choose("Stop");
        expect(asked).toEqual([]);
        fireEvent.click(within(await screen.findByRole("alertdialog", { name: "Stop web?" })).getByRole("button", { name: "Stop" }));
        const second = await screen.findByRole("alertdialog", { name: "Stop and delete web?" });
        expect(asked).toEqual(["POST /containers/ID/stop"]);
        fireEvent.click(within(second).getByRole("button", { name: "Stop and delete" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        expect(asked).toEqual(["POST /containers/ID/stop", "POST /containers/ID/stop?delete=true"]);
    });

    it("closes the question at once, and the row says what goes on", async () => {
        const { promise, resolve } = Promise.withResolvers<unknown>();
        answers["POST /containers/ID/restart"] = () => promise;
        show();
        await choose("Restart");
        fireEvent.click(within(await screen.findByRole("alertdialog", { name: "Restart web?" })).getByRole("button", { name: "Restart" }));
        await waitFor(() => expect(screen.queryByRole("alertdialog")).toBeNull());
        expect(await screen.findByText("restarting")).toBeInTheDocument();
        expect(await button("Actions for web")).toBeDisabled();
        resolve({ state: "running" });
        await waitFor(() => expect(screen.queryByText("restarting")).toBeNull());
        expect(asked).toEqual(["POST /containers/ID/restart"]);
    });

    it("starts one at once", async () => {
        answers["POST /containers/ID/start"] = () => ({ state: "running" });
        show({ items: [container({ state: "exited" })] });
        await choose("Start");
        await waitFor(() => expect(asked).toEqual(["POST /containers/ID/start"]));
        expect(screen.queryByRole("alertdialog")).toBeNull();
    });

    it("says that systemd may start it again", async () => {
        show({ items: [container({ labels: [{ name: "PODMAN_SYSTEMD_UNIT" }] })] });
        await choose("Restart");
        expect(await screen.findByText(/systemd runs this container/)).toBeInTheDocument();
    });

    it("open a terminal in it, whose shell is no habit of the host", async () => {
        rememberShell("h1", "/bin/zsh");
        show();
        fireEvent.click(await button("Terminal in web"));
        const [shell] = useTerminals.getState().shells;
        expect(shell).toMatchObject({ container: { id: ID, name: "web" }, label: "web · web-1", shell: "" });
        useTerminals.getState().setStartedShell(shell!.id, "/bin/sh");
        expect(rememberedShell("h1")).toBe("/bin/zsh");
    });

    it("open none in one that is paused", async () => {
        show({ items: [container({ state: "paused" })] });
        const terminal = await button("Terminal in web");
        expect(terminal).toBeDisabled();
        expect(terminal.parentElement?.title).toBe("The container does not run");
    });

    it.each([
        ["may not", { access: [] }, /./],
        ["the host is offline", { live: false }, /offline/],
    ])("are off when the caller %s", async (_, how, why) => {
        show(how);
        for (const name of ["Logs of web", "Terminal in web"]) {
            const off = await button(name);
            expect(off).toBeDisabled();
            expect(off.parentElement?.title).toMatch(why);
        }
        expect(await button("Actions for web")).toBeDisabled();
    });

    it("are not there for Kubernetes", async () => {
        show({ items: [container({ runtime: "cri" })] });
        expect(await screen.findByText("shop / front")).toBeInTheDocument();
        expect(screen.queryByRole("button", { name: "Logs of web" })).toBeNull();
    });
});

describe("a container's log", () => {
    const line = (time: string, text: string, more = {}) => ({ time, text, ...more });

    it("shows and searches the last lines as plain text", async () => {
        answers["GET /containers/ID/logs"] = () => ({ lines: [line("2026-01-31T08:00:00Z", "<b>GET</b> /"), line("2026-01-31T08:00:01Z", "failed", { stderr: true, cut: true })], too_large: true, incomplete: false });
        show({ items: [container({ state: "exited" })] });
        fireEvent.click(await button("Logs of web"));
        expect(await screen.findByText(/<b>GET<\/b> \//)).toBeInTheDocument();
        expect(asked).toEqual(["GET /containers/ID/logs?lines=200"]);
        expect(screen.getByText(/older ones are left out/)).toBeInTheDocument();
        expect(screen.getByTitle("Written to standard error")).toHaveTextContent("failed");
        fireEvent.change(screen.getByRole("searchbox", { name: "Find in these lines" }), { target: { value: "FAIL" } });
        expect(screen.getByText("1 of 2")).toBeInTheDocument();
        expect(screen.queryByText(/GET/)).toBeNull();
        // Off for one that does not run, until it is asked for.
        expect(screen.getByRole("switch", { name: "Live" })).not.toBeChecked();
    });

    it("asks for what is new since the last line", async () => {
        answers["GET /containers/ID/logs?lines=1000"] = () => ({ lines: [line("t1", "one"), line("t2", "two")] });
        answers["GET /containers/ID/logs"] = () => ({ lines: [line("t1", "one")] });
        show({ items: [container({ state: "exited" })] });
        fireEvent.click(await button("Logs of web"));
        await screen.findByText("one");
        fireEvent.click(await button("Read again"));
        await screen.findByText("two");
        expect(screen.getAllByText("one")).toHaveLength(1);
        expect(asked).toEqual(["GET /containers/ID/logs?lines=200", "GET /containers/ID/logs?lines=1000&since=t1"]);
    });

    it("says what the runtime said when there is none", async () => {
        answers["GET /containers/ID/logs"] = () => {
            throw new ApiError(502, '{"error":"Error response from daemon: configured logging driver does not support reading","code":"upstream"}');
        };
        show();
        fireEvent.click(await button("Logs of web"));
        expect(await screen.findByText(/does not support reading/)).toBeInTheDocument();
    });
});

describe("opening the page", () => {
    it.each([
        ["collects again when the last time is a while ago", 61, ["inventory:refresh"], ["POST /containers/refresh?opened=true"]],
        ["does not when it is fresh", 5, ["inventory:refresh"], []],
        ["does not for who may not", 9_000, [], []],
    ] as [string, number, Permission[], string[]][])("%s", async (_, age, access, calls) => {
        show({ age, access });
        await screen.findByText("web");
        expect(asked).toEqual(calls);
    });
});

describe("in Chinese", () => {
    afterEach(() => setLanguage("en-US"));

    it("asks in Chinese", async () => {
        await loadTexts("collected");
        await setLanguage("zh-CN");
        show();
        fireEvent.keyDown(await button("web 的操作"), { key: "Enter" });
        fireEvent.click(await screen.findByRole("menuitem", { name: "重启" }));
        expect(await screen.findByRole("alertdialog", { name: "重启 web？" })).toHaveTextContent("依赖这个容器的服务都无法使用");
    });
});
