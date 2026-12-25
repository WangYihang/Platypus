import { type T, locale, useT, word } from "@/i18n";
import type { AccessLevels } from "@/lib/api";
import { listWords } from "@/lib/listWords";

import type { AccessDocument } from "./document";
import { chosen } from "./levels";

interface Props {
    doc: AccessDocument;
    levels: AccessLevels;
    held: ReadonlySet<string>;
    describe: (permission: string) => string;
    projectNames: ReadonlyMap<string, string>;
    /** Where a token works from, as the server read it; undefined while it has
     *  not answered. */
    from: readonly string[] | undefined;
}

// Summary says in words what a new role or token can do.
export default function Summary({ doc, levels, held, describe, projectNames, from }: Props) {
    const t = useT();
    const lines = [...where(t, doc, projectNames), ...what(t, doc, levels, held), ...oneByOne(doc, levels, describe)];
    if (doc.kind === "token") {
        if (from?.length) lines.push(from[0] === "anywhere" ? t("access:summary.fromAnywhere") : t("access:summary.from", { addresses: listWords([...from]) }));
        lines.push(t("access:summary.account"));
        lines.push(t("access:summary.ends", { date: dayIn(doc.expires_in_days ?? 90) }));
    }
    return (
        <ul className="grid list-disc gap-1 pl-4 text-sm">
            {lines.map((line) => (
                <li key={line}>{line}</li>
            ))}
        </ul>
    );
}

function where(t: T, doc: AccessDocument, names: ReadonlyMap<string, string>): string[] {
    if (doc.kind === "role") {
        return [doc.is_global && t("access:summary.global"), doc.is_project && t("access:summary.project"), !!doc.host_user && t("access:hostUser", { user: doc.host_user })].filter((s) => s !== false && s !== undefined);
    }
    if (doc.projects === "all") return [t("access:summary.everywhere")];
    if (!doc.projects?.length) return [t("access:summary.nowhere")];
    return [t("access:summary.projects", { projects: listWords(doc.projects.map((slug) => names.get(slug) ?? slug)) })];
}

function what(t: T, doc: AccessDocument, levels: AccessLevels, held: ReadonlySet<string>): string[] {
    if (doc.permissions.length === 0) return [t("access:summary.nothing")];
    const names = { view: t("access:viewOnly"), change: t("access:change") };
    const rows = levels.levels.flatMap((level) => {
        const choice = chosen(level, doc.permissions, held);
        if (choice === "none") return [];
        const what = choice === "custom" ? listWords([...level.view, ...level.change].filter((p) => doc.permissions.includes(p))) : names[choice];
        return t("access:summary.row", { kind: word("access:kind", level.kind), level: what });
    });
    return [...rows, doc.permissions.includes("hosts:exec") ? t("access:summary.exec") : t("access:summary.noExec")];
}

/** The permissions of no row, among them the strongest: a pasted document
 *  must not have them unseen. hosts:exec has a line of its own. */
const oneByOne = (doc: AccessDocument, levels: AccessLevels, describe: (permission: string) => string) =>
    [...levels.one_by_one, ...levels.server]
        .filter((p) => p !== "hosts:exec" && doc.permissions.includes(p))
        .map((p) => `${describe(p)} (${p})`);

/** The date in some days, as the user writes dates. */
export function dayIn(days: number): string {
    const date = new Date();
    date.setDate(date.getDate() + days);
    return asDay(date);
}

export const asDay = (date: Date) => date.toLocaleDateString(locale("en-GB"), { dateStyle: "medium" });
