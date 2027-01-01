import Disclosure from "@/components/Disclosure";
import { useLanguage, useT } from "@/i18n";
import type { UsageStatistics } from "@/lib/api/usageStatistics";

// As it is sent, but one field on a line.
function lines(message: object) {
    const fields = Object.entries(message).map(([name, value]) => {
        const text = Array.isArray(value) ? `[${value.map((v) => JSON.stringify(v)).join(", ")}]` : JSON.stringify(value);
        return `  ${JSON.stringify(name)}: ${text}`;
    });
    return `{\n${fields.join(",\n")}\n}`;
}

interface Props {
    title: string;
    state: UsageStatistics;
    /** The last message instead of the one as it would be sent now. */
    last?: boolean;
}

// UsageMessage opens to show a message of the usage statistics, as the server
// made it, and what each field is for.
export default function UsageMessage({ title, state, last }: Props) {
    const t = useT();
    const chinese = useLanguage() === "zh-CN";
    const message = last ? state.last?.message : state.message;
    if (!message) return null;
    return (
        <Disclosure summary={title}>
            <pre className="rounded-md bg-rail p-3 font-mono text-xs whitespace-pre-wrap text-text-primary">{lines(message)}</pre>
            {!last && <p>{t("statistics:sentTo", { receiver: state.receiver ?? "" })}</p>}
            <dl className="grid gap-1.5">
                {state.fields?.map(({ name, why }) => (
                    <div key={name} className="grid grid-cols-[7.5rem_1fr] gap-2">
                        <dt className="font-mono text-text-primary">{name}</dt>
                        <dd>{chinese ? why.zh : why.en}</dd>
                    </div>
                ))}
            </dl>
        </Disclosure>
    );
}
