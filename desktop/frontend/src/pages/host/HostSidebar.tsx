import { ChevronDown } from "lucide-react";
import { useId, useState } from "react";
import { Link, useSearchParams } from "react-router-dom";

import CountBadge from "@/components/CountBadge";
import { Button } from "@/components/ui/button";
import { cn } from "@/lib/cn";
import type { SeverityCounts } from "@/lib/api";
import type { Access } from "@/lib/permissions";
import { openFindings } from "@/lib/severity";
import { useOnValueChange } from "@/lib/useOnValueChange";

import { type HostView, type ViewedHost, VIEW_GROUPS, hostViews, missingPlugins } from "./views";
import { useT } from "@/i18n";
import { pluginName } from "@/lib/pluginName";

interface Props {
    host: ViewedHost;
    access: Access;
    active?: HostView;
    href: (key: string) => string;
    installed: ReadonlySet<string> | null;
    // Plugins are being installed: what is missing may still come.
    preparing: boolean;
    // The plugins that have a report on this host.
    reports: readonly { id: string; name: string }[];
    liveSessions: number;
    findings?: SeverityCounts | null;
    // Nothing but Info works before the host is approved.
    pending: boolean;
}

const LOOK = "flex h-8 items-center justify-between gap-2 rounded-md px-2 whitespace-nowrap";
const LINK =
    "min-w-0 flex-1 text-text-secondary hover:bg-surface aria-[current=page]:bg-surface aria-[current=page]:font-medium aria-[current=page]:text-text-primary";

// HostSidebar lists the views of one host in groups that fold, and the reports of its
// plugins: who may ask for one may not see the plugins themselves.
export default function HostSidebar({ host, access, active, reports, ...item }: Props) {
    const t = useT();
    const prefix = useId();
    const [folded, setFolded] = useState<readonly string[]>([]);
    // A view reached some other way (a link, the palette) shows where it is.
    useOnValueChange(active?.key, () => setFolded((f) => f.filter((g) => g !== active?.group)));
    const views = hostViews(host, access);
    const report = useSearchParams()[0].get("report");
    const shown = active?.key === "plugins" ? reports.find((r) => r.id === report) : undefined;
    return (
        <nav aria-label={t("host:sidebar.label")} className="flex flex-col gap-4">
            {VIEW_GROUPS.map((group) => {
                const inGroup = views.filter((v) => v.group === group);
                const own = group === "system" ? reports : [];
                // A look-only host leaves some empty.
                if (inGroup.length + own.length === 0) return null;
                const open = !folded.includes(group);
                const id = `${prefix}-${group}`;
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
                            {inGroup.map((v) => (
                                <li key={v.key}>
                                    <Entry view={v} current={v === active && !shown} host={host} {...item} />
                                </li>
                            ))}
                            {own.map((r) => (
                                <li key={r.id}>
                                    <Link
                                        to={`${item.href("plugins")}?report=${encodeURIComponent(r.id)}`}
                                        title={pluginName(r)}
                                        aria-current={r === shown ? "page" : undefined}
                                        className={cn(LOOK, LINK)}
                                    >
                                        <span className="truncate">{pluginName(r)}</span>
                                    </Link>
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
    host,
    href,
    pending,
    liveSessions,
    ...marks
}: Omit<Props, "access" | "active" | "reports"> & { view: HostView; current: boolean }) {
    const t = useT();
    if (pending && view.key !== "info") {
        return (
            <span aria-disabled className={cn(LOOK, "text-text-muted")} title={t("host:sidebar.approveFirst")}>
                {view.title}
            </span>
        );
    }
    const link = (
        <Link
            to={href(view.key)}
            aria-current={current ? "page" : undefined}
            data-testid={`host-view-${view.key}`}
            className={cn(LOOK, LINK)}
        >
            {view.title}
            {!pending && <Mark view={view} host={host} {...marks} />}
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
    host,
    installed,
    preparing,
    findings,
}: Pick<Props, "host" | "installed" | "preparing" | "findings"> & { view: HostView }) {
    const t = useT();
    if (missingPlugins(view, host, installed).length > 0) {
        return <span className="text-xs font-normal text-text-muted">{t(preparing ? "prepare:hostState" : "host:sidebar.needsPlugin")}</span>;
    }
    if (view.key === "security") {
        const { count, tone } = openFindings(findings);
        return <CountBadge count={count} tone={tone} label={t("host:sidebar.openFindings", { count })} />;
    }
    return null;
}
