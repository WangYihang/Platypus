import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import { useLanguage, useT } from "@/i18n";
import type { UsageStatistics } from "@/lib/api";

// UsageDocument shows a document of the usage statistics: every field with
// its value, what it is and what it is for, in the words of the server.
export default function UsageDocument({
    document,
    fields,
}: {
    document: NonNullable<UsageStatistics["document"]>;
    fields: NonNullable<UsageStatistics["fields"]>;
}) {
    const t = useT();
    const lang = useLanguage() === "zh-CN" ? "zh" : "en";
    const values = new Map<string, unknown>(Object.entries(document));
    const shown = (name: string) => {
        const value = [values.get(name)].flat().join(", ");
        if (value !== "") return <Mono>{value}</Mono>;
        return name === "id" ? t("statistics:noNumber") : t("statistics:empty");
    };
    return (
        <DataList
            items={fields.map((f) => ({
                label: <Mono>{f.name}</Mono>,
                value: (
                    <>
                        <div>{shown(f.name)}</div>
                        <div className="text-xs text-text-secondary">{f.what[lang]}</div>
                        <div className="text-xs text-text-muted">{f.why[lang]}</div>
                    </>
                ),
            }))}
        />
    );
}
