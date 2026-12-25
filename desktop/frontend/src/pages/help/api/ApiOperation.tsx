import { Link } from "react-router-dom";

import CodeTabs from "../CodeTabs";
import ApiFields, { Values } from "./ApiFields";
import CopyButton from "@/components/CopyButton";
import type { Answer, Operation, Sample } from "@/lib/apiReference";
import { useT } from "@/i18n";

/** One route. */
export default function ApiOperation({ op }: { op: Operation }) {
    const t = useT();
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
                                <span className="note">{[p.type, t(`help:api.in.${p.in}`), ...(p.required ? [t("help:api.required")] : [])].join(t("common:comma"))}</span>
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
                    <p className="note"><code>{op.body.contentType}</code>{!op.body.required && `${t("common:comma")}${t("help:api.optionalBody")}`}</p>
                    <ApiFields fields={op.body.fields} request />
                </>
            )}
            <h3>{t("help:api.example")}</h3>
            {op.samples.length > 1 ? (
                <CodeTabs languages={op.samples.map((s) => s.lang)}>{op.samples.map((s) => <Code key={s.lang} sample={s} />)}</CodeTabs>
            ) : (
                op.samples.map((s) => <Code key={s.lang} sample={s} />)
            )}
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

function Code({ sample }: { sample: Sample }) {
    const t = useT();
    return (
        <div className="relative">
            <pre tabIndex={0}><code>{sample.source}</code></pre>
            <div className="absolute top-2 right-2 rounded-md bg-rail"><CopyButton iconOnly label={t("help:copyCode")} text={sample.source} /></div>
        </div>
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
            {needs.map((n) => [n, t("common:comma")])}
            {how}
        </p>
    );
}
