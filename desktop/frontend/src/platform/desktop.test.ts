// @vitest-environment jsdom
import { afterEach, expect, it, vi } from "vitest";

import { openLinksInBrowser } from "./desktop";

afterEach(() => {
    delete (window as { runtime?: unknown }).runtime;
    document.body.innerHTML = "";
});

it("links that open a tab go to the system's browser in the desktop app only", () => {
    document.body.innerHTML = `<a href="https://example.com/docs" target="_blank"><b>Docs</b></a><a href="/projects">Projects</a><a href="other-app:open" target="_blank">Other</a>`;
    // The test's window does not follow links.
    const followed = vi.fn((e: Event) => e.preventDefault());
    window.addEventListener("click", followed);
    const [docs, projects] = [document.querySelector("b")!, document.querySelector<HTMLElement>("a[href='/projects']")!];

    openLinksInBrowser();
    const open = vi.fn();
    docs.click();
    expect(open).not.toHaveBeenCalled();

    (window as { runtime?: unknown }).runtime = { BrowserOpenURL: open };
    openLinksInBrowser();
    docs.click();
    projects.click();
    document.querySelector<HTMLElement>("a[href^='other-app']")!.click();
    expect(open.mock.calls).toEqual([["https://example.com/docs"]]);
    window.removeEventListener("click", followed);
});
