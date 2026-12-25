import InlineError from "@/components/InlineError";
import { Alert } from "@/components/ui/alert";
import { useT, word } from "@/i18n";
import type { AccessProblem } from "@/lib/api";
import { cn } from "@/lib/cn";
import { listWords } from "@/lib/listWords";

import { type AccessDocument, matching, patternsIn } from "./document";
import { isUnfilled } from "./problems";
import type { CheckedText } from "./useAccessCheck";

interface Props {
    text: string;
    check: CheckedText;
    /** In the JSON view the mistakes are in their lines. */
    asText: boolean;
    allPermissions: readonly string[];
    explain: (problem: AccessProblem) => string;
    /** Whether hosts:exec is given that was not there before. */
    exec: boolean;
    /** Null while the text is nothing the form can show. */
    doc: AccessDocument | null;
}

// Findings are the mistakes, the warnings and the notes about a document.
export default function Findings({ text, check, asText, allPermissions, explain, exec, doc }: Props) {
    const t = useT();
    const { answer, current } = check;
    const hostUser = doc?.host_user;
    const patterns = asText ? patternsIn(text) : [];
    return (
        <>
            <InlineError error={check.error} what={t("access:checkFailed")} onRetry={check.retry} />
            {current && answer && <Problems problems={answer.problems} asText={asText} explain={explain} />}
            {/* They stay while the next text is read: coming and going they
                would be read out each time. */}
            {answer && answer.warnings.length > 0 && (
                <div className={cn("grid gap-4", !current && "opacity-60")} aria-busy={!current}>
                    {answer.warnings.map((w) => (
                        <Alert key={w.code + w.path} tone="warning">
                            {explain(w)}
                        </Alert>
                    ))}
                </div>
            )}
            {hostUser ? <Alert tone="warning">{t("access:checkSudo", { user: hostUser })}</Alert> : exec && <Alert tone="warning">{t("access:exec")}</Alert>}
            {patterns.map((pattern) => {
                const list = matching(pattern, allPermissions);
                return (
                    list.length > 0 && (
                        <Alert key={pattern} tone="info">
                            {t("access:writtenOut", { pattern, count: list.length, list: listWords(list) })}
                        </Alert>
                    )
                );
            })}
        </>
    );
}

function Problems({ problems, asText, explain }: Pick<Props, "asText" | "explain"> & { problems: readonly AccessProblem[] }) {
    const t = useT();
    const toFill = asText ? [] : problems.filter(isUnfilled);
    const wrong = problems.filter((p) => !toFill.includes(p));
    return (
        <>
            {toFill.length > 0 && <Alert>{t("access:toFill", { what: listWords(fieldNames(toFill)) })}</Alert>}
            {wrong.length > 0 && (
                <Alert tone="danger" title={asText ? t("access:problems", { count: wrong.length }) : undefined}>
                    <ul className="grid gap-1">
                        {wrong.map((p, i) => (
                            // In the JSON view it is read out here, and seen in its line.
                            <li key={i} className={asText && p.line ? "sr-only" : undefined}>
                                {explain(p)}
                            </li>
                        ))}
                    </ul>
                </Alert>
            )}
        </>
    );
}

// As the form has them, from top to bottom.
const ORDER = ["name", "slug", "projects", "addresses", "permissions"];

const fieldNames = (problems: readonly AccessProblem[]) =>
    [...new Set(problems.map((p) => p.value ?? ""))]
        .sort((a, b) => ORDER.indexOf(a) - ORDER.indexOf(b))
        .map((field) => word("access:field", field));
