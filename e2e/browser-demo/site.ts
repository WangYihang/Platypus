import { readFile } from "node:fs/promises";
import path from "node:path";
import { type Frame, type Page, test as base, expect } from "@playwright/test";

const FILES = path.resolve(import.meta.dirname, "../../desktop/frontend/dist-demo");
const TYPES: Record<string, string> = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".woff2": "font/woff2", ".ico": "image/x-icon" };

/** A folder somewhere on a website: the demo must not need the root. */
export const SITE = "https://site.example.com/some/folder/";

/**
 * What the router notes when a test goes to a second page as somebody does who changes the address behind the #: LeaveGuard
 * cannot ask there first, as the router did not make that entry of the history. The page opens all the same.
 */
const TYPED = "You are trying to use a blocker on a POP navigation to a location that was not created by";

interface Demo {
    /** Opens a page of the shop, in Chinese one of a project, or one of the server with a / before it. */
    open: (at: string, lang?: "en" | "zh") => Promise<void>;
}

/** Serves the built files, and fails for anything else that a page asks for or complains about. */
export const test = base.extend<{ demo: Demo }>({
    demo: async ({ page }, use) => {
        const wrong: string[] = [];
        page.on("console", (m) => ["error", "warning"].includes(m.type()) && !m.text().startsWith(TYPED) && wrong.push(m.text()));
        page.on("pageerror", (e) => wrong.push(e.message));
        await page.route("**/*", async (route) => {
            const url = route.request().url().replace(/[?#].*/, "");
            if (!url.startsWith(SITE)) {
                wrong.push(`asked for ${url}`);
                return route.abort();
            }
            const name = url.slice(SITE.length) || "index.html";
            // A sandboxed frame has no origin, so its scripts and fonts come from another one.
            const headers = { "Access-Control-Allow-Origin": "*", "Content-Type": TYPES[path.extname(name)] ?? "application/octet-stream" };
            await route.fulfill({ headers, body: await readFile(path.join(FILES, name)) });
        });
        await use({ open: async (at, lang = "en") => void (await page.goto(`${SITE}?lang=${lang}#${at.startsWith("/") ? at : `/projects/${lang === "en" ? "office/" : ""}${at}`}`)) });
        expect(wrong).toEqual([]);
        for (const frame of page.frames()) expect(await unanswered(frame)).toEqual([]);
    },
});

/** What the pages asked their made-up server for in vain. */
const unanswered = (frame: Frame) => frame.evaluate(() => (window as unknown as { unanswered?: string[] }).unanswered ?? []);

/** Types into the open terminal, after its prompt. */
export async function command(page: Page, line: string) {
    await page.locator(".xterm-helper-textarea").pressSequentially(line);
    await page.keyboard.press("Enter");
}

export { expect };
