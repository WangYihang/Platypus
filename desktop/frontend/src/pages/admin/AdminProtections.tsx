import { useQuery } from "@tanstack/react-query";
import { CircleCheck, TriangleAlert } from "lucide-react";
import { Link } from "react-router-dom";

import Card from "@/components/Card";
import PageShell from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { type Protections, getProtections, secondFactorCoverage } from "@/lib/api";
import { cn } from "@/lib/cn";
import { helpPath } from "@/lib/guideLinks";
import { qk } from "@/lib/queryKeys";
import { useT } from "@/i18n";

// What a new server asks for.
const PASSWORD = 12;

interface Protection {
    id: "secondFactor" | "passwords" | "publishers" | "accounts" | "key" | "hosts";
    on: boolean;
    /** What is the case, and what can happen when it is off. */
    what: string;
    /** What a new server has instead. */
    fresh?: string;
    /** Where it is changed. */
    to: string;
}

const settingAt = (key: string) => `/admin/settings#${key}`;

// AdminProtections is /admin/protections: what protects the server, those that
// are off first. It turns nothing on: it leads to where that is done.
export default function AdminProtections() {
    const t = useT();
    const { data, error, refetch } = useQuery({ queryKey: qk.protections(), queryFn: getProtections, staleTime: 0 });
    return (
        <PageShell title={t("layout:nav.protections")} subtitle={t("admin:protections.subtitle")}>
            {data ? <List data={data} /> : <StateView state="loading" what={t("layout:nav.protections")} error={error} onRetry={refetch} />}
        </PageShell>
    );
}

function List({ data }: { data: Protections }) {
    const t = useT();
    const rows = useRows(data);
    const off = rows.filter((r) => !r.on);
    return (
        <Card
            flush
            header={
                <h2 className="flex items-center gap-2.5">
                    <Sign on={off.length === 0} className="size-[18px]" />
                    {off.length > 0 ? t("admin:protections.off", { count: off.length }) : t("admin:protections.allOn")}
                </h2>
            }
        >
            <ul className="divide-y divide-border text-sm">
                {[...off, ...rows.filter((r) => r.on)].map((r) => (
                    <Row key={r.id} {...r} />
                ))}
            </ul>
        </Card>
    );
}

function useRows(p: Protections): Protection[] {
    const t = useT();
    const everybody = p.second_factor === "everybody";
    const coverage = useQuery({ queryKey: qk.secondFactorCoverage(), queryFn: secondFactorCoverage, enabled: !everybody, staleTime: 0 });
    const { users = 0, without = 0 } = coverage.data?.everybody ?? {};
    const long = p.min_password_length >= PASSWORD;
    return [
        {
            id: "secondFactor",
            on: everybody,
            what: [
                t(`admin:protections.secondFactor.${p.second_factor}`),
                !everybody && without > 0 && t("admin:protections.secondFactor.without", { count: without, users }),
            ].filter(Boolean).join(t("admin:protections.space")),
            to: settingAt("auth.require_second_factor"),
        },
        {
            id: "passwords",
            on: long,
            what: t(long ? "admin:protections.passwords.on" : "admin:protections.passwords.off", { count: p.min_password_length }),
            fresh: t("admin:protections.passwords.fresh", { count: PASSWORD }),
            to: settingAt("auth.min_password_length"),
        },
        {
            id: "publishers",
            on: !p.unknown_publishers,
            what: t(p.unknown_publishers ? "admin:protections.publishers.off" : "admin:protections.publishers.on"),
            fresh: t("admin:protections.publishers.fresh"),
            to: settingAt("plugins.allow_unknown_publishers"),
        },
        {
            id: "accounts",
            on: p.account_messages,
            what: t(p.account_messages ? "admin:protections.accounts.on" : "admin:protections.accounts.off"),
            to: "/admin/channels",
        },
        {
            id: "key",
            on: !p.key_with_data,
            what: t(p.key_with_data ? "admin:protections.key.off" : "admin:protections.key.on"),
            to: helpPath("firstThings"),
        },
        {
            id: "hosts",
            on: p.host_approval,
            what: t(p.host_approval ? "admin:protections.hosts.on" : "admin:protections.hosts.off"),
            fresh: t("admin:protections.hosts.fresh"),
            to: settingAt("enrollment.require_approval"),
        },
    ];
}

function Sign({ on, className }: { on: boolean; className?: string }) {
    const Icon = on ? CircleCheck : TriangleAlert;
    return <Icon aria-hidden className={cn("size-3.5 shrink-0", on ? "text-success" : "text-warning", className)} />;
}

// On a phone the name and the state are above the rest.
function Row({ id, on, what, fresh, to }: Protection) {
    const t = useT();
    const name = t(`admin:protections.name.${id}`);
    return (
        <li
            className={cn(
                "grid grid-cols-[minmax(0,1fr)_auto] gap-x-4 gap-y-0.5 px-4 md:grid-cols-[88px_176px_minmax(0,1fr)_auto]",
                on ? "py-2.5 text-text-secondary" : "py-3",
            )}
        >
            <span className="flex items-center gap-1.5 self-start whitespace-nowrap max-md:col-start-2 max-md:row-start-1 max-md:justify-self-end">
                <Sign on={on} />
                {t(on ? "admin:protections.state.on" : "admin:protections.state.off")}
            </span>
            <span className={cn("text-text-primary max-md:col-start-1 max-md:row-start-1", !on && "font-medium")}>{name}</span>
            <div className="max-md:col-span-2 max-md:row-start-2">
                {what}
                {!on && fresh && <p className="mt-1 text-text-secondary">{fresh}</p>}
            </div>
            {!on && (
                <Button asChild variant="outline" size="sm" className="max-md:col-span-2 max-md:mt-2 max-md:justify-self-start">
                    <Link to={to} aria-label={t("admin:protections.changeOf", { name })}>
                        {t("admin:protections.change")}
                    </Link>
                </Button>
            )}
        </li>
    );
}
