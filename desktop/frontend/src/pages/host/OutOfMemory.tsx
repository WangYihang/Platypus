import Mono from "@/components/Mono";
import Section from "@/components/Section";
import type { OomKill } from "@/lib/api";
import { clockTime } from "@/lib/time";

import { formatBytes } from "./format";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

const SHOWN = 10;

// OutOfMemory lists the processes the kernel ended because memory ran out
// (#450), the newest first.
export default function OutOfMemory({ kills }: { kills: readonly OomKill[] }) {
    const t = useT();
    if (kills.length === 0) return null;
    return (
        <Section title={t("host:oom.title")}>
            <ul className="grid gap-1.5 text-sm">
                {kills.slice(0, SHOWN).map((k, i) => (
                    <li key={i} className="flex flex-wrap gap-x-3">
                        <time className="w-28 shrink-0 text-text-secondary tabular-nums">{clockTime(k.at * 1000)}</time>
                        <span className="min-w-0 wrap-anywhere">
                            <Kill kill={k} />
                        </span>
                    </li>
                ))}
            </ul>
            {kills.length > SHOWN && <p className="mt-2 text-xs text-text-secondary">{t("host:oom.earlier", { n: kills.length - SHOWN })}</p>}
        </Section>
    );
}

function Kill({ kill: k }: { kill: OomKill }) {
    const t = useT();
    if (!k.process) {
        return t("host:oom.unnamed", { count: k.count });
    }
    const where = k.container ? "container" : "service";
    const why = k.service_limit ? "limit" : "host";
    return (
        <Trans
            k={k.service ? `host:oom.${where}.${why}` : k.service_limit ? `host:oom.${where}.unnamed` : "host:oom.alone"}
            values={{ memory: formatBytes(k.memory_bytes) }}
            parts={{ process: <Mono>{k.process}</Mono>, name: <Mono>{k.service}</Mono> }}
        />
    );
}
