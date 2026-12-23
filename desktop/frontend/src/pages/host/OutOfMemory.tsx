import Mono from "@/components/Mono";
import Section from "@/components/Section";
import type { OomKill } from "@/lib/api";
import { clockTime } from "@/lib/time";

import { formatBytes } from "./format";

const SHOWN = 10;

// OutOfMemory lists the processes the kernel ended because memory ran out
// (#450), the newest first.
export default function OutOfMemory({ kills }: { kills: readonly OomKill[] }) {
    if (kills.length === 0) return null;
    return (
        <Section title="Ended for lack of memory">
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
            {kills.length > SHOWN && <p className="mt-2 text-xs text-text-secondary">And {kills.length - SHOWN} earlier.</p>}
        </Section>
    );
}

function Kill({ kill: k }: { kill: OomKill }) {
    if (!k.process) {
        return `${k.count === 1 ? "1 process" : `${k.count} processes`}. The agent may not read the kernel's log, which has the names.`;
    }
    const where = k.container ? "container" : "service";
    return (
        <>
            <Mono>{k.process}</Mono> with {formatBytes(k.memory_bytes)}
            {k.service && (
                <>
                    {" "}
                    in {where} <Mono>{k.service}</Mono>
                </>
            )}
            {k.service_limit ? `, at the memory limit of the ${where}` : ", the host was out of memory"}
        </>
    );
}
