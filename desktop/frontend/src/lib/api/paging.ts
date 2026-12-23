// Every list that grows with data is paged the same way on the server
// (#518): ?limit= rows (default 50, at most MAX_PAGE_LIMIT) and an
// opaque next_cursor, passed back as ?cursor=, that is absent on the
// last page.

/** The largest page the server returns. */
export const MAX_PAGE_LIMIT = 200;

/** One page of a list: its rows and the cursor of the next page. */
export interface Page<T> {
    items: T[];
    next_cursor?: string;
}

/** An answer of the server as a page: its rows, which it calls Rows,
 * become items. Everything else stays. */
export type PageOf<T, Rows extends keyof T> = Omit<T, Rows> & Page<T[Rows] extends (infer Row)[] ? Row : never>;

/** pagePath adds the page parameters to a list path (which may
 * already carry a query string). */
export function pagePath(path: string, page: { limit?: number; cursor?: string } = {}): string {
    const p = new URLSearchParams();
    if (page.limit) p.set("limit", String(page.limit));
    if (page.cursor) p.set("cursor", page.cursor);
    const q = p.toString();
    if (!q) return path;
    return path + (path.includes("?") ? "&" : "?") + q;
}

/** fetchRest walks the pages after a first one, following next_cursor
 * to the end, and returns every row, first page included. Rows are
 * deduplicated by id: a row whose sort key changed between two pages
 * may show up on both. */
export async function fetchRest<T extends { id: string }>(
    first: Page<T>,
    fetchPage: (cursor: string) => Promise<Page<T>>,
): Promise<T[]> {
    const seen = new Set<string>();
    const out: T[] = [];
    const add = (rows: T[]) => {
        for (const r of rows) {
            if (seen.has(r.id)) continue;
            seen.add(r.id);
            out.push(r);
        }
    };
    add(first.items);
    let cursor = first.next_cursor;
    while (cursor) {
        const page = await fetchPage(cursor);
        add(page.items);
        cursor = page.next_cursor;
    }
    return out;
}
