import type { ReactNode } from "react";

import StatusDot from "@/components/StatusDot";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { byName } from "@/lib/byName";
import { cn } from "@/lib/cn";
import { written } from "@/lib/nouns";

import { SERVER } from "../hostTree";
import { rttText } from "../quality";
import { nextOf, type State } from "./model";
import { type Seen, ServerLine, Square } from "./squares";

/** Who is behind whom; "" is the server. */
function behindOf(state: State, nameOf: Seen["nameOf"]): Map<string, string[]> {
    const next = (host: string) => {
        const via = nextOf(state.get(host)?.link);
        return state.has(via) ? via : SERVER;
    };
    return Map.groupBy([...state.keys()].sort((a, b) => byName(nameOf(a), nameOf(b))), next);
}

/** Where there is no room for cards, as on a phone: only a host that others
 *  are behind has a line, each other one is a square. */
export default function PastHubs(seen: Seen) {
    const t = useT();
    const { state, nameOf, lit, chosen, onChoose } = seen;
    const behind = behindOf(state, nameOf);
    const all = (host: string, on: ReadonlySet<string>): string[] =>
        (behind.get(host) ?? []).flatMap((h) => (on.has(h) ? [] : [h, ...all(h, new Set([...on, h]))]));
    const squares = (hosts: readonly string[]) => (
        <span className="flex flex-wrap gap-1">
            {hosts.map((h) => (
                <Square key={h} host={h} at={state.get(h)} seen={seen} />
            ))}
        </span>
    );
    const rows = (of: string, on: ReadonlySet<string>): ReactNode => {
        const next = (behind.get(of) ?? []).filter((h) => !on.has(h));
        const single = next.filter((h) => !behind.has(h));
        return (
            <>
                {single.length > 0 && of === SERVER && <div className="mb-2">{squares(single)}</div>}
                {next.filter((h) => behind.has(h)).map((id) => {
                    const at = state.get(id)!;
                    const deep = all(id, new Set([id]));
                    const offline = deep.filter((h) => !state.get(h)!.online && !state.get(h)!.waiting).length;
                    return (
                        <div key={id} className={cn(of !== SERVER && "ml-3 border-l border-border-strong pl-3")}>
                            <div className={cn("mb-1.5 rounded-lg border border-border bg-surface px-2.5 py-1.5 text-xs text-text-secondary", lit.has(id) && (at.online ? "border-text-primary" : "border-danger"), chosen === id && "ring-1 ring-text-primary")}>
                                <Button variant="link" onClick={() => onChoose(id)} className="h-auto w-full justify-start p-0 text-text-primary">
                                    <StatusDot tone={at.online ? "success" : at.waiting ? "info" : lit.has(id) ? "danger" : "neutral"} />
                                    <span className="truncate">{nameOf(id)}</span>
                                    <span className="ml-auto shrink-0 text-xs font-normal text-text-secondary tabular-nums">
                                        {at.online ? rttText((at.link.rtt ?? 0) * 1e6) : t(at.waiting ? "common:host.waiting" : "common:host.offline")}
                                    </span>
                                </Button>
                                <span className="mt-1 flex items-center justify-between gap-3">
                                    {squares((behind.get(id) ?? []).filter((h) => !behind.has(h)))}
                                    <span className="shrink-0 tabular-nums">
                                        {t("topology:past.behind", { count: deep.length, n: written(deep.length) })}
                                        {offline > 0 && <span className="text-danger"> · {t("topology:past.behindOffline", { n: written(offline) })}</span>}
                                    </span>
                                </span>
                            </div>
                            {rows(id, new Set([...on, id]))}
                        </div>
                    );
                })}
            </>
        );
    };
    return (
        <div className="size-full overflow-auto p-3">
            <ServerLine state={state} className="mb-2 items-center justify-between" />
            {rows(SERVER, new Set())}
        </div>
    );
}
