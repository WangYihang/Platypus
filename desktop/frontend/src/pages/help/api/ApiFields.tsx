import type { Field } from "@/lib/apiReference";
import { useT } from "@/i18n";

/** The fields of a body or an answer, with those of the objects in them. */
export default function ApiFields({ fields, request = false }: { fields: Field[]; request?: boolean }) {
    const t = useT();
    if (fields.length === 0) return null;
    return (
        <ul className="fields">
            {fields.map((f) => (
                <li key={f.name}>
                    <code>{f.name}</code>{" "}
                    <span className="note">
                        {f.type}
                        {f.nullable && ` ${t("help:api.nullable")}`}
                        {f.required === request && `${t("common:comma")}${t(request ? "help:api.required" : "help:api.optional")}`}
                    </span>
                    {f.description && <p lang="en">{f.description}</p>}
                    <Values values={f.values} />
                    <ApiFields fields={f.fields} request={request} />
                </li>
            ))}
        </ul>
    );
}

export function Values({ values, label }: { values: string[]; label?: string }) {
    const t = useT();
    if (values.length === 0) return null;
    return <p className="note">{label ?? t("help:api.values")} {values.map((v, i) => [i > 0 && t("common:listComma"), <code key={v}>{v}</code>])}</p>;
}
