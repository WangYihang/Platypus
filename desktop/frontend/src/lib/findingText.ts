import { allFindingTexts, findingTexts } from "@/i18n";
import { withWord } from "./shellWord";

interface Sent {
    title?: string;
    description?: string;
    remediation?: string;
    location?: string;
}

/** A finding with its texts in the user's language, by its id. What has no
 *  text there, as all in English, stays as the server or plugin sent it. */
export function findingText<F extends Sent>(id: string, sent: F): F {
    const dot = id.lastIndexOf(".");
    const [kind, name] = [id.slice(0, dot), id.slice(dot + 1)];
    // "cloud.aws.gitleaks.jwt" has the title of "*.jwt" and the rest of
    // "cloud.aws.gitleaks.*".
    const texts = {
        ...findingTexts("findings:finding", `*.${name}`),
        ...findingTexts("findings:finding", `${kind}.*`),
        ...findingTexts("findings:finding", id),
    };
    const out = { ...sent, ...texts };
    out.title = out.title?.replace("{{name}}", name);
    if (texts.remediation) out.remediation = remedyOf(texts.remediation, sent.location);
    if (texts.description) out.description = texts.description + noteOf(kind, sent.description);
    return out;
}

const SHELL_PATH = "{{shellPath}}";

// The place of a leak with a command is the path, of others "path:line".
function remedyOf(text: string, location = "") {
    if (!text.includes(SHELL_PATH)) return text.replace("{{path}}", () => location.replace(/:\d+$/, ""));
    const remedy = withWord(text, SHELL_PATH, location);
    if (remedy !== text) return remedy;
    return text.replaceAll(SHELL_PATH, "<path>") + (findingTexts("findings:note", "path.not_shown")?.text ?? "");
}

/** The findings with q in the title that the user reads, for the server, which
 *  searches the English one: ids, or patterns such as "*.jwt". */
export function findingsTitled(q: string): string[] {
    const needle = q.trim().toLowerCase();
    if (!needle) return [];
    return Object.entries(allFindingTexts()).flatMap(([id, { title }]) =>
        title?.replace("{{name}}", "").toLowerCase().includes(needle) ? id : [],
    );
}

/** A check or auditor. A rule of the server is a check of its own, with the
 *  texts of its finding. */
export function checkText<C extends Sent>(id: string, sent: C): C {
    const texts = findingTexts("findings:check", id);
    return texts ? { ...sent, ...texts } : findingText(id, sent);
}

// The server ends a description with a note on how sure it is. Not every
// finding comes with its confidence, so it is read from there.
function noteOf(kind: string, description = "") {
    const at = description.indexOf("\n\n");
    if (at < 0) return "";
    const note = description.slice(at + 2);
    const confidence = /^Confidence: (\w+)/.exec(note)?.[1];
    return `\n\n${findingTexts("findings:note", `${kind}.${confidence}`)?.text ?? note}`;
}
