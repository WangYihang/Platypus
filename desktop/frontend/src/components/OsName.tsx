import { Grid2x2, Monitor } from "lucide-react";

import { cn } from "@/lib/cn";
import { type HostOs, osMark, osName } from "@/lib/os";

// OsIcon stands beside a text that says the same.
export function OsIcon({ host, className }: { host: HostOs; className?: string }) {
    const mark = osMark(host);
    const look = cn("inline-block size-3.5 shrink-0", className);
    if (!mark) {
        const Plain = host.os === "windows" ? Grid2x2 : Monitor;
        return <Plain aria-hidden className={look} />;
    }
    return (
        <svg aria-hidden viewBox="0 0 24 24" fill="currentColor" className={look}>
            <path d={mark} />
        </svg>
    );
}

/** A host's operating system, "Ubuntu 24.04", behind its icon. more is
 *  text that goes with it, such as the architecture. */
export default function OsName({ host, more, className }: { host: HostOs; more?: string; className?: string }) {
    const text = [osName(host), more].filter(Boolean).join(" ");
    return (
        <span className={cn("wrap-anywhere", className)} title={text}>
            <OsIcon host={host} className="mr-1.5 align-[-0.125em]" />
            {text}
        </span>
    );
}
