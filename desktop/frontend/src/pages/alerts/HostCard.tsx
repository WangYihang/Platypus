import type { HostPreview } from "@/lib/api";
import { cn } from "@/lib/cn";

/** HostCard is a message about a host as the card that Feishu makes of it. */
export default function HostCard({ message: m, online }: { message: HostPreview; online: boolean }) {
    return (
        <div className="overflow-clip rounded-md border border-border bg-panel text-sm [overflow-wrap:anywhere]" data-testid="host-message-preview">
            <p className={cn("px-3 py-2 font-medium", online ? "bg-success-soft text-success" : "bg-danger-soft text-danger")}>{m.title}</p>
            <div className="grid gap-3 p-3">
                <p className="text-text-muted">{m.top}</p>
                {m.text && <p className="whitespace-pre-line">{m.text}</p>}
                {m.lead && <p className="font-medium">{m.lead}</p>}
                {m.bad && (
                    <ul>
                        {m.bad.map((what) => (
                            <li key={what}>
                                <span aria-hidden className="text-danger">
                                    ●{" "}
                                </span>
                                {what}
                            </li>
                        ))}
                    </ul>
                )}
                {m.groups?.map((g) => (
                    <div key={g.title}>
                        <p className="font-medium">{g.title}</p>
                        {g.rows.map((row, i) => (
                            <Row key={i} row={row} />
                        ))}
                    </div>
                ))}
                <p className="flex flex-wrap gap-2">
                    {m.buttons?.map((label) => (
                        <span key={label} className="rounded-md border border-border px-2 py-1 text-xs text-text-secondary">
                            {label}
                        </span>
                    ))}
                </p>
            </div>
        </div>
    );
}

type Fact = NonNullable<HostPreview["groups"]>[number]["rows"][number];

function Row({ row: { label, text, percent, high } }: { row: Fact }) {
    return (
        <p>
            <span className="text-text-muted">{label}</span>{" "}
            {percent !== undefined && (
                <span className={cn(high && "text-danger")}>
                    <span aria-hidden className="mr-1 inline-block h-2.5 w-24 overflow-clip rounded-xs bg-accent">
                        <span className="block h-full bg-current" style={{ width: `${Math.min(percent, 100)}%` }} />
                    </span>
                    {percent}%
                </span>
            )}
            {percent !== undefined && text && " · "}
            {text}
        </p>
    );
}
