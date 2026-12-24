import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";
import type { GuideGroup } from "../../../vite/guides/types";

const server = vi.hoisted(() => ({ version: "v2.2.0" }));
vi.mock("@/lib/api", async (original) => ({
    ...(await original<typeof import("@/lib/api")>()),
    getServerInfo: () => Promise.resolve(server),
}));

import { setLanguage } from "@/i18n";
import { Help } from "./HelpPage";

const block = (lang: string, code: string) => `\`\`\`${lang}\n${code}\n\`\`\`\n\n`;
const CODE = block("python", "py1") + block("go", "go1") + "Text\n\n" + block("python", "py2") + block("go", "go2") + block("sh", "sh1") + block("python", "py3");

const groups: GuideGroup[] = [{ title: "Use", guides: [
    { slug: "alerts", title: "Alerts", lang: "en", headings: [{ depth: 2, text: "Mutes", id: "mutes" }], text: "Intro\n\n## Mutes\n\nSee [the file](/@repository/blob/docs/x.md).\n\n```sh\nls -l\n```\n" },
    { slug: "plugins/users", title: "Plugins", lang: "en", headings: [], text: CODE },
] }];

const scrolled = vi.fn();
beforeEach(() => {
    vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) {
        scrolled(this.id || this.tagName);
    });
});
afterEach(async () => {
    vi.restoreAllMocks();
    scrolled.mockClear();
    localStorage.clear();
    server.version = "v2.2.0";
    await setLanguage("en-US");
});

const open = (at: string) =>
    renderWithQueryClient(
        <MemoryRouter initialEntries={[at]}>
            <Routes>
                <Route path="/help/*" element={<Help groups={groups} pictures={{}} />} />
            </Routes>
        </MemoryRouter>,
    );

it("opens a guide at the section, with a link to the newest text and the files of the version", async () => {
    open("/help/alerts#mutes");
    expect(scrolled).toHaveBeenLastCalledWith("mutes");
    expect(await screen.findByText(/version v2\.2\.0/)).toBeInTheDocument();
    expect(screen.getByRole("link", { name: "read the newest text" })).toHaveAttribute("href", "https://platypus.execve.workers.dev/docs/alerts/");
    expect(screen.getByRole("link", { name: "the file" })).toHaveAttribute("href", "https://github.com/WangYihang/Platypus/blob/v2.2.0/docs/x.md");
});

it("names the version of the desktop app there, not that of the server", async () => {
    vi.stubGlobal("runtime", { BrowserOpenURL: vi.fn() });
    open("/help");
    expect(screen.getByText("The guides of version v9.9.9")).toBeInTheDocument();
    vi.unstubAllGlobals();
    open("/help");
    expect(await screen.findByText("The guides of version v2.2.0")).toBeInTheDocument();
});

it("copies code", async () => {
    const user = userEvent.setup();
    open("/help/alerts");
    await user.click(screen.getByRole("button", { name: "Copy the code" }));
    expect(await navigator.clipboard.readText()).toBe("ls -l");
});

it("shows the same code in several languages as tabs, and remembers the choice", async () => {
    const user = userEvent.setup();
    const { unmount } = open("/help/plugins/users");
    expect(screen.getAllByRole("tab").map((x) => x.textContent)).toEqual(["Python", "Go", "Python", "Go"]);
    expect(screen.getByText("py1")).toBeInTheDocument();
    expect(screen.queryByText("go1")).toBeNull();
    await user.click(screen.getAllByRole("tab", { name: "Go" })[0]!);
    expect(screen.getByText("go2")).toBeInTheDocument();
    expect(screen.queryByText("py1")).toBeNull();
    // A block in another language, or alone, has no tabs.
    expect(screen.getByText("sh1")).toBeInTheDocument();
    expect(screen.getByText("py3")).toBeInTheDocument();
    unmount();
    open("/help/plugins/users");
    expect(screen.getByText("go1")).toBeInTheDocument();
});

it("finds a section and opens it", async () => {
    const user = userEvent.setup();
    open("/help");
    expect(within(screen.getByRole("navigation", { name: "Guides" })).getAllByRole("link").map((a) => a.getAttribute("href"))).toEqual(["/help/alerts", "/help/plugins/users", "/help/api-reference"]);
    await user.type(screen.getByRole("searchbox", { name: "Search the guides" }), "ls -l");
    await user.click(screen.getByRole("link", { name: /Mutes/ }));
    expect(await screen.findByRole("heading", { level: 1, name: "Alerts" })).toBeInTheDocument();
    expect(scrolled).toHaveBeenLastCalledWith("mutes");
});

it("says in Chinese that a guide is in English, and leads to main from a development version", async () => {
    server.version = "v0.0.0-dev+abc";
    await setLanguage("zh-CN");
    open("/help/alerts");
    expect(screen.getByText("这篇文档还没有中文版，下面是英文原文。")).toBeInTheDocument();
    expect(await screen.findByRole("link", { name: "阅读官网上的版本" })).toHaveAttribute("href", "https://platypus.execve.workers.dev/zh/docs/alerts/");
    expect(screen.getByRole("link", { name: "the file" })).toHaveAttribute("href", "https://github.com/WangYihang/Platypus/blob/main/docs/x.md");
});

it("says when there is no such guide", () => {
    open("/help/nothing");
    expect(screen.getByText("There is no such guide")).toBeInTheDocument();
});
