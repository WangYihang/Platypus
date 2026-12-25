import { Server } from "lucide-react";

import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { cn } from "@/lib/cn";
import { onlineText } from "../HostCard";
import type { At, State } from "./model";
import { SQUARE } from "./parts";

/** What a picture of many hosts is drawn from. */
export interface Seen {
    state: State;
    nameOf: (host: string) => string;
    /** The hosts to which something has just happened. */
    lit: ReadonlyMap<string, unknown>;
    chosen?: string;
    onChoose: (host: string) => void;
}

/** A host: filled if online, else a ring, red if it has just been lost. */
export function Square({ host, at, seen: { nameOf, lit, chosen, onChoose } }: { host: string; at: At | undefined; seen: Seen }) {
    const t = useT();
    if (!at) return null;
    const words = `${nameOf(host)} · ${t(`common:host.${at.online ? "online" : at.waiting ? "waiting" : "offline"}`)}`;
    return (
        <Button
            variant="link"
            title={words}
            aria-label={words}
            aria-pressed={chosen === host}
            // One stop for the keyboard is enough: the list has them all.
            tabIndex={-1}
            onClick={() => onChoose(host)}
            style={{ width: SQUARE, height: SQUARE }}
            className={cn(
                "block rounded-[2px] p-0",
                at.online ? (lit.has(host) ? "bg-text-primary" : "bg-success") : at.waiting ? "bg-info" : cn("border-2", lit.has(host) ? "border-danger" : "border-text-muted"),
                chosen === host && "outline-2 outline-offset-1 outline-text-primary",
            )}
        />
    );
}

export function ServerLine({ state, className, style }: { state: State; className?: string; style?: React.CSSProperties }) {
    const t = useT();
    const all = [...state.values()];
    const count = (of: (at: At) => boolean) => all.filter(of).length;
    return (
        <div className={cn("flex text-xs text-text-secondary", className)} style={style}>
            <span className="flex items-center gap-2 text-sm font-medium text-text-primary">
                <Server aria-hidden className="size-3.5 text-info" />
                {t("topology:graph.server")}
            </span>
            <span className="tabular-nums">{onlineText(t, count((s) => s.online), count((s) => s.waiting), all.length)}</span>
        </div>
    );
}
