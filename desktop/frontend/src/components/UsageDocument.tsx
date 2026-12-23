import DataList from "@/components/DataList";
import Disclosure from "@/components/Disclosure";
import Mono from "@/components/Mono";
import { useLanguage, useT } from "@/i18n";
import type { UsageStatistics } from "@/lib/api";

// UsageDocument opens to show a document of the usage statistics: every field
// with its value, what it is and what it is for, in the words of the server.
export default function UsageDocument({
    title,
    document,
    fields,
}: {
    title: string;
    document: NonNullable<UsageStatistics["document"]>;
    fields: NonNullable<UsageStatistics["fields"]>;
}) {
    const t = useT();
    const lang = useLanguage() === "zh-CN" ? "zh" : "en";
    const values = new Map<string, unknown>(Object.entries(document));
    const shown = (name: string) => {
        const value = [values.get(name)].flat().join(", ");
        if (value !== "") return <Mono>{value}</Mono>;
        return name === "id" ? t("statistics:document.noNumber") : t("statistics:document.none");
    };
    return (
        <Disclosure summary={title}>
            <DataList
                items={fields.map((f) => ({
                    label: <Mono>{f.name}</Mono>,
                    value: (
                        <>
                            <div>{shown(f.name)}</div>
                            <div className="text-xs text-text-secondary">{f.what[lang]}</div>
                            <div className="text-xs text-text-muted">{t("statistics:document.why", { why: f.why[lang] })}</div>
                        </>
                    ),
                }))}
            />
        </Disclosure>
    );
}
