import { ChevronDown } from "lucide-react";
import { useState } from "react";
import { Link } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import type { SeverityCounts } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { openFindings } from "@/lib/severity";
import { useOnValueChange } from "@/lib/useOnValueChange";

import { type HostView, VIEW_GROUPS, hostViews, missingPlugins } from "./views";
import { useT } from "@/i18n";

interface Props {
    os: string;
    access: Access;
    active?: HostView;
    href: (key: string) => string;
    installed: ReadonlySet<string> | null;
    liveSessions: number;
    findings?: SeverityCounts | null;
    // Nothing but Info works before the host is approved.
    pending: boolean;
}

// HostSidebar lists the views of one host in groups that fold.
export default function HostSidebar({ os, access, active, ...item }: Props) {
    const t = useT();
    const [folded, setFolded] = useState<readonly string[]>([]);
    // A view reached some other way (a link, the palette) shows where it is.
    useOnValueChange(active?.key, () => setFolded((f) => f.filter((g) => g !== active?.group)));
    const views = hostViews(os, access);
    return (
        <nav aria-label={t("host:sidebar.label")} className="flex flex-col gap-4">
            {VIEW_GROUPS.map((group) => {
                const open = !folded.includes(group);
                const id = `host-views-${group}`;
                return (
                    <div key={group}>
                        <Button
                            variant="ghost"
                            size="xs"
                            aria-expanded={open}
                            aria-controls={id}
                            onClick={() => setFolded((f) => (open ? [...f, group] : f.filter((g) => g !== group)))}
                            className="h-7 w-full justify-between px-2 text-text-muted has-[>svg]:px-2"
                        >
                            {t(`layout:viewGroups.${group}`)}
                            <ChevronDown className={cn("size-3.5!", !open && "-rotate-90")} />
                        </Button>
                        <ul id={id} hidden={!open}>
                            {views
                                .filter((v) => v.group === group)
                                .map((v) => (
                                    <li key={v.key}>
                                        <Entry view={v} current={v === active} os={os} {...item} />
                                    </li>
                                ))}
                        </ul>
                    </div>
                );
            })}
        </nav>
    );
}

function Entry({
    view,
    current,
    os,
    href,
    pending,
    liveSessions,
    ...marks
}: Omit<Props, "access" | "active"> & { view: HostView; current: boolean }) {
    const t = useT();
    const look = "flex h-8 items-center justify-between gap-2 rounded-md px-2 whitespace-nowrap";
    if (pending && view.key !== "info") {
        return (
            <span aria-disabled className={cn(look, "text-text-muted")} title={t("host:sidebar.approveFirst")}>
                {view.title}
            </span>
        );
    }
    const link = (
        <Link
            to={href(view.key)}
            aria-current={current ? "page" : undefined}
            data-testid={`host-view-${view.key}`}
            className={cn(
                look,
                "min-w-0 flex-1 text-text-secondary hover:bg-surface aria-[current=page]:bg-surface aria-[current=page]:font-medium aria-[current=page]:text-text-primary",
            )}
        >
            {view.title}
            {!pending && <Mark view={view} os={os} {...marks} />}
        </Link>
    );
    if (view.key !== "timeline" || liveSessions === 0) return link;
    // The count leads to the connections: which are live, and from where.
    const label = t("host:sidebar.liveSessions", { count: liveSessions });
    return (
        <div className="flex items-center">
            {link}
            <Link
                to={href("timeline?source=connections")}
                aria-label={label}
                title={label}
                className="min-w-6 rounded-md px-2 py-1 text-center text-xs text-text-muted tabular-nums hover:bg-surface hover:text-text-primary"
            >
                {liveSessions}
            </Link>
        </div>
    );
}

function Mark({
    view,
    os,
    installed,
    findings,
}: Pick<Props, "os" | "installed" | "findings"> & { view: HostView }) {
    const t = useT();
    if (missingPlugins(view, os, installed).length > 0) {
        return <span className="text-xs font-normal text-text-muted">{t("host:sidebar.needsPlugin")}</span>;
    }
    if (view.key === "security") {
        const { count, tone } = openFindings(findings);
        return <CountBadge count={count} tone={tone} label={t("host:sidebar.openFindings", { count })} />;
    }
    return null;
}
