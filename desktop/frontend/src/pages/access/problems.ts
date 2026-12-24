import { t, word } from "@/i18n";
import type { AccessProblem } from "@/lib/api";

import type { AccessDocument } from "./document";

// A document with one of these is more, or something else, than the form
// would show.
const ONLY_IN_TEXT = new Set(["syntax", "too_large", "unknown_field", "duplicate_field", "wrong_type", "wrong_version", "wrong_kind"]);

export const fitsForm = (problems: readonly AccessProblem[]) => !problems.some((p) => ONLY_IN_TEXT.has(p.code));

/** Nothing is wrong yet: it is not filled in. */
export const isUnfilled = (p: AccessProblem) => p.code === "missing" || p.code === "empty";

// Codes with a text of their own. A newer server may have others: those
// say it in English.
const CODES = [
    "syntax", "too_large", "unknown_field", "duplicate_field", "missing", "wrong_type", "wrong_version", "wrong_kind",
    "bad_text", "bad_slug", "empty", "out_of_range", "nowhere", "unknown_permission", "bad_pattern", "not_held", "server_permission",
    "unknown_project", "only_new", "bad_address", "other_slug", "scopes_bind", "not_there", "own_admin_roles",
] as const;

// Values that are words of the server.
const VALUES: Partial<Record<(typeof CODES)[number], (value: string) => string>> = {
    wrong_type: (value) => word("access:type", value),
    out_of_range: (value) => {
        const [, from, to] = /^(\d+) to (\d+)$/.exec(value) ?? [];
        return from && to ? t("access:range", { from, to }) : value;
    },
    too_large: (value) => {
        const [, count, what] = /^(\d+) (projects|addresses)$/.exec(value) ?? [];
        return count && what ? t(what === "projects" ? "access:projectCount" : "access:addressCount", { count: Number(count) }) : value;
    },
    syntax: (value) => {
        const [, char] = /^invalid character '(.+?)' /.exec(value) ?? [];
        return char ? t("access:unexpected", { char: char === "\\'" ? "'" : char }) : word("access:syntax", value);
    },
};

/** What is wrong, in the user's language. */
export function problemText(p: AccessProblem, projectName: (path: string) => string): string {
    const value = p.value ?? "";
    if (p.code === "refused") return word("access:refused", value, p.message);
    const code = CODES.find((c) => c === p.code);
    if (!code) return p.message;
    const text = t(`access:problem.${code}`, {
        value: VALUES[code]?.(value) ?? value,
        project: projectName(p.path),
    });
    return p.suggestion ? t("access:didYouMean", { what: text, name: p.suggestion }) : text;
}

/** The project a path such as /projects/1 is about, by its name. */
export function projectAt(path: string, doc: AccessDocument | null, names: ReadonlyMap<string, string>): string {
    const slug = Array.isArray(doc?.projects) ? doc.projects[Number(path.split("/")[2])] : undefined;
    return slug ? (names.get(slug) ?? slug) : "";
}

/** The problems of each line, by its number. */
export function byLine(problems: readonly AccessProblem[]): Map<number, AccessProblem[]> {
    const out = new Map<number, AccessProblem[]>();
    for (const p of problems) if (p.line) out.set(p.line, [...(out.get(p.line) ?? []), p]);
    return out;
}
