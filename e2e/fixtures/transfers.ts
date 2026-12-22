import type { Page } from "@playwright/test";

const MB = 1000 * 1000;
const MIN = 60_000;
const iso = (ago: number) => new Date(Date.now() - ago).toISOString();

// fakeTransfers answers the lists of transfers with made-up ones. Call it
// after the login: some of them are the user's own.
export async function fakeTransfers(page: Page): Promise<void> {
    const me = await page.evaluate(() => {
        const sessions = Object.values(JSON.parse(localStorage.getItem("platypus.sessions") ?? "{}"));
        return (sessions[0] as { user: { id: string } }).user.id;
    });
    const left = { part_size: 8 * 1024 * 1024, state: "open", expires_at: iso(-7 * 24 * 60 * MIN) };
    const usual = { project_id: "p", host_id: "host-web", host_name: "web-fra-01", user_id: me, direction: "upload" };
    const done = (total: number) => ({ status: "done", total_bytes: total, bytes_transferred: total });
    const items = [
        {
            ...usual, id: "t5", status: "running", paths: ["/srv/shop/release-2.6.0.tar.gz"],
            total_bytes: 1480 * MB, bytes_transferred: 612 * MB, started_at: iso(12 * MIN),
            upload: { ...left, file_name: "release-2.6.0.tar.gz", received: 612 * MB, last_active_at: iso(9 * MIN) },
        },
        {
            ...usual, id: "t4", user_id: "someone", status: "running", paths: ["/var/backups/orders.sql.gz"],
            total_bytes: 940 * MB, bytes_transferred: 750 * MB, started_at: iso(50 * MIN),
            upload: { ...left, file_name: "orders.sql.gz", received: 750 * MB, last_active_at: iso(41 * MIN) },
        },
        {
            ...usual, id: "t3", status: "failed", paths: ["/srv/shop/media.zip"], error_message: "no space left on device",
            total_bytes: 320 * MB, bytes_transferred: 201 * MB, started_at: iso(95 * MIN), finished_at: iso(94 * MIN),
        },
        { ...usual, id: "t2", ...done(18.4 * MB), direction: "download", paths: ["/var/log/nginx/access.log"], started_at: iso(130 * MIN), finished_at: iso(129.8 * MIN) },
        { ...usual, id: "t1", ...done(42 * MB), paths: ["/srv/shop/release-2.5.1.tar.gz"], started_at: iso(300 * MIN), finished_at: iso(299.5 * MIN) },
    ];
    await page.route(/\/api\/v1\/(projects\/[^/]+\/)?transfers(\?|$)/, (route) => route.fulfill({ json: { items } }));
}
