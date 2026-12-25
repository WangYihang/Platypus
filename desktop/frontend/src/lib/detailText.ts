import { detailForms } from "@/i18n";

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

let read: { from: object; forms: Form[] } | undefined;

function forms(): Form[] {
    const from = detailForms();
    if (!from) return [];
    if (read?.from !== from) {
        const all = Object.values(from).flat();
        read = {
            from,
            forms: all.map(([english, chinese]) => ({
                english: new RegExp(`^${english.replace(/[.*+?^${}()|[\]\\]/g, "\\$&").replace(/%[svwdt_]/g, (v) => VALUES[v] ?? v)}$`),
                verbs: english.match(/%[svwdt]/g) ?? [],
                chinese,
            })),
        };
    }
    return read.forms;
}

function byForm(sent: string): string | undefined {
    for (const { english, verbs, chinese } of forms()) {
        const found = english.exec(sent);
        if (!found) continue;
        const values = found.slice(1).map((v, i) => (verbs[i] === "%v" ? byForm(v) : verbs[i] === "%w" ? (byForm(v) ?? v) : v));
        if (values.includes(undefined)) continue;
        let next = 0;
        return chinese.replace(/%[s%]/g, (verb) => (verb === "%%" ? "%" : (values[next++] ?? "")));
    }
    return undefined;
}

/** Why something failed, in the user's language if it has a form. It is often
 *  text of a program, which must stay whole. */
export const reasonText = (sent: string) => byForm(sent) ?? sent;

/** What the server says about a problem, in the user's language. Text of
 *  programs, and all in English, stays as it was sent. */
export function detailText(sent: string): string {
    if (forms().length === 0) return sent;
    const said = sent.replace(/\.$/, "");
    const text = byForm(said) ?? said.split("; ").map((line) => byForm(line) ?? line).join("；");
    return text === said ? sent : text + (said === sent ? "" : "。");
}
