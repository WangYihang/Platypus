import type { CompleteColumn } from "@/components/DataTable";
import { cn } from "@/lib/cn";

type Look<T> = Partial<Omit<CompleteColumn<T>, "id" | "header" | "filter">> & {
    /** A machine value: ID, address, path, command, version. */
    mono?: boolean;
    /** Long text: one line, in full on hover. */
    cut?: boolean;
    /** Few values repeat, so a filter by them helps. */
    filter?: boolean;
    /** What to show and search, where it is not the field as it is. */
    text?: (row: T) => string | undefined;
    /** The word for a value that is a code. Filters keep the code. */
    label?: (value: string) => string;
};

/** without leaves out the columns with these ids. */
export const without = <T,>(columns: readonly CompleteColumn<T>[], ...ids: string[]) =>
    columns.filter((c) => !ids.includes(c.id));

/** field is a column that shows a field of the row, sorts by it and lets
 *  the search box look in it. */
export function field<T>(
    id: keyof T & string,
    header: string,
    { mono, cut, filter, text, label, className, ...column }: Look<T> = {},
): CompleteColumn<T> {
    const value = (row: T) => {
        const v = row[id];
        return typeof v === "number" || typeof v === "string" ? v : undefined;
    };
    const code = text ?? ((row: T) => value(row)?.toString());
    const shown = label
        ? (row: T) => {
              const v = code(row);
              return v && label(v);
          }
        : code;
    return {
        id,
        header,
        sort: text || label ? shown : value,
        search: shown,
        filter: filter ? { values: (row) => [code(row)].filter((v) => v !== undefined && v !== "") as string[], label } : undefined,
        className: cn(!column.primary && "text-text-secondary", mono && "font-mono text-xs", className),
        cell: (row) => {
            const t = shown(row) || "—";
            return cut ? (
                <span className="inline-block max-w-80 truncate align-bottom" title={t}>
                    {t}
                </span>
            ) : (
                t
            );
        },
        ...column,
    };
}
