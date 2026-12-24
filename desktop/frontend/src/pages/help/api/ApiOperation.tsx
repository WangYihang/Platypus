import { Link } from "react-router-dom";

import ApiFields, { Values } from "./ApiFields";
import CopyButton from "@/components/CopyButton";
import ViewTabs from "@/components/ViewTabs";
import type { Answer, Operation } from "@/lib/apiReference";
import { useT } from "@/i18n";

// i18n-ignore: names of languages and programs
const LANGUAGES: Record<string, string> = { curl: "curl", python: "Python", go: "Go", ts: "TypeScript", "platypus-cli": "platypus-cli" };

/** One route. `lang` is the language chosen for the examples of the page. */
export default function ApiOperation({ op, lang, onLang }: { op: Operation; lang: string; onLang: (lang: string) => void }) {
    const t = useT();
    const sample = op.samples.find((s) => s.lang === lang) ?? op.samples[0]!;
    return (
        <section aria-labelledby={op.id}>
            <h2 id={op.id} lang="en">{op.title}</h2>
            <p className="route"><strong>{op.method}</strong> <code>{op.path}</code></p>
            <p className="note">{t("help:api.name")} <code>{op.id}</code></p>
            {op.description && op.description.split("\n\n").map((p) => <p key={p} lang="en">{p}</p>)}
            <Needs op={op} />
            {op.parameters.length > 0 && (
                <>
                    <h3>{t("help:api.parameters")}</h3>
                    <ul className="fields">
                        {op.parameters.map((p) => (
                            <li key={`${p.in} ${p.name}`}>
                                <code>{p.name}</code>{" "}
                                <span className="note">{[p.type, t(`help:api.in.${p.in}`), ...(p.required ? [t("help:api.required")] : [])].join(", ")}</span>
                                {p.description && <p lang="en">{p.description}</p>}
                                <Values values={p.values} />
                            </li>
                        ))}
                    </ul>
                </>
            )}
            {op.body && (
                <>
                    <h3>{t("help:api.body")}</h3>
                    <p className="note"><code>{op.body.contentType}</code>{!op.body.required && `, ${t("help:api.optionalBody")}`}</p>
                    <ApiFields fields={op.body.fields} request />
                </>
            )}
            <h3>{t("help:api.example")}</h3>
            {op.samples.length > 1 && (
                <ViewTabs value={sample.lang} onChange={onLang} options={op.samples.map((s) => ({ value: s.lang, label: LANGUAGES[s.lang] ?? s.lang }))} />
            )}
            <div className="relative">
                <pre tabIndex={0}><code>{sample.source}</code></pre>
                <div className="absolute top-2 right-2 rounded-md bg-rail"><CopyButton iconOnly label={t("help:copyCode")} text={sample.source} /></div>
            </div>
            <h3>{t("help:api.answers")}</h3>
            {op.answers.map((a) =>
                a.fields.length ? (
                    <details key={a.status}>
                        <summary><Status answer={a} /></summary>
                        <ApiFields fields={a.fields} />
                    </details>
                ) : (
                    <p key={a.status}><Status answer={a} /></p>
                ),
            )}
            {op.errors.length > 0 && (
                <>
                    <h3>{t("help:api.errors")}</h3>
                    <ul className="fields">
                        {op.errors.map((e) => (
                            <li key={e.status}>
                                <strong>{e.status}</strong> <span lang="en">{e.description}</span>
                                <Values values={e.fields.map((f) => f.name)} label={t("help:api.also")} />
                            </li>
                        ))}
                    </ul>
                </>
            )}
        </section>
    );
}

const Status = ({ answer }: { answer: Answer }) => (
    <><strong>{answer.status}</strong> <span lang="en">{answer.description}</span> <span className="note">{answer.type}</span></>
);

/** What it takes to call the route. */
function Needs({ op }: { op: Operation }) {
    const t = useT();
    const needs = [
        ...op.permissions.map((p) => <Link key={p} to="/help/permissions"><code>{p}</code></Link>),
        ...(op.administrator ? [<span key="administrator">{t("help:api.administrator")}</span>] : []),
    ];
    const how = op.caller === "anybody" ? t("help:api.nobody") : op.caller === "session" ? t("help:api.session") : t(needs.length ? "help:api.token" : "help:api.signedIn");
    return (
        <p>
            <span className="note">{t("help:api.needs")}</span>{" "}
            {needs.map((n) => [n, ", "])}
            {how}
        </p>
    );
}
