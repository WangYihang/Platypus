const quoted = (value: unknown) => {
    const text = typeof value === "string" ? value : value === undefined ? "" : JSON.stringify(value);
    return /[",\n]/.test(text) ? `"${text.replaceAll('"', '""')}"` : text;
};

/** A list as a file, as CSV or as JSON. */
export function csvOf<T extends object>(rows: T[], columns: (keyof T & string)[], query: URLSearchParams): Response {
    if (query.get("format") !== "csv") return new Response(JSON.stringify(rows, null, 2), { headers: { "Content-Type": "application/json" } });
    return new Response([columns.join(","), ...rows.map((r) => columns.map((c) => quoted(r[c])).join(","))].join("\n"), { headers: { "Content-Type": "text/csv" } });
}
