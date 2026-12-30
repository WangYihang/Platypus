import { detailForms } from "@/i18n";

import { lookOnlyRefusal } from "./lookOnly";

// The details of problems come in English without codes, in a closed list of
// forms. internal/translate/details.go reads the same list.

/** What a value of a form may be. %v is a form itself, and %w one or any text;
 *  %_ is technical text that the Chinese leaves out. */
const VALUES: Record<string, string> = {
    "%_": ".+?",
    "%s": "(.+?)",
    "%v": "(.+?)",
    "%w": "(.+?)",
    "%d": "(\\d+)",
    "%t": "(\\d{4}-\\d\\d-\\d\\d \\d\\d:\\d\\d UTC)",
};

interface Form {
    english: RegExp;
    verbs: string[];
    chinese: string;
}

let read: { from: object; details: Form[]; changes: Form[] } | undefined;

const formOf = ([english, chinese]: [string, string]): Form => ({
    english: new RegExp(`^${english.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/%[svwdt_]/g, (v) => VALUES[v] ?? v)}$`),
    verbs: english.match(/%[svwdt]/g) ?? [],
    chinese,
});

/** The titles of changes, as "File %s", are apart: they would take other texts. */
function forms(of: "details" | "changes" = "details"): Form[] {
    const from = detailForms();
    if (!from) return [];
    if (read?.from !== from) {
        const { changes = [], ...details } = from;
        read = { from, details: Object.values(details).flat().map(formOf), changes: changes.map(formOf) };
    }
    return read[of];
}

function byForm(sent: string, of?: "changes"): string | undefined {
    for (const { english, verbs, chinese } of forms(of)) {
        const found = english.exec(sent);
        if (!found) continue;
        const values = found.slice(1).map((v, i) => (verbs[i] === "%v" ? byForm(v, of) : verbs[i] === "%w" ? (byForm(v, of) ?? v) : v));
        if (values.includes(undefined)) continue;
        let next = 0;
        return chinese.replace(/%[s%]/g, (verb) => (verb === "%%" ? "%" : (values[next++] ?? "")));
    }
    return undefined;
}

/** Why something failed, in the user's language if it has a form. It is often
 *  text of a program, which must stay whole. */
export const reasonText = (sent: string) => lookOnlyRefusal(sent) ?? byForm(sent) ?? sent;

/** What changed on a host, as internal/changes names it. */
export const changeTitle = (sent: string) => byForm(sent, "changes") ?? sent;

/** What the server says about a problem, in the user's language. Text of
 *  programs, and all in English, stays as it was sent. */
export function detailText(sent: string): string {
    if (forms().length === 0) return sent;
    const said = sent.replace(/\.$/, "");
    const lines = said.split("; ");
    const known = lines.map((line) => byForm(line));
    // Some forms have a "; " of their own.
    const whole = known.includes(undefined) ? byForm(said) : undefined;
    const text = whole ?? known.map((line, i) => line ?? lines[i]).join("；");
    return text === said ? sent : text + (said === sent ? "" : "。");
}
