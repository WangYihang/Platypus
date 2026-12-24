import { useState } from "react";

import Card from "@/components/Card";
import RelativeTime from "@/components/RelativeTime";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import Trans from "@/i18n/Trans";
import type { PermissionUse } from "@/lib/api";
import { asDay } from "@/pages/access/Summary";

import { superfluous, rowsOf, type UseRow } from "./permissionUse";

interface Props {
    use: PermissionUse;
    /** Those of the form. */
    permissions: readonly string[];
    describe: (permission: string) => string;
    onChange: (permissions: string[]) => void;
}

const FEW = 5;

// UseCard says when the token last used each permission, and which it was
// refused for. What it never used can be taken off in the form.
export default function UseCard({ use, permissions, describe, onChange }: Props) {
    const t = useT();
    const [all, setAll] = useState(false);
    const rows = rowsOf(use, permissions);
    const unused = superfluous(use, rows);
    return (
        <Card
            header={t("account:tokens.use.title")}
            actions={
                <span className="text-xs text-text-secondary">
                    {t("account:tokens.use.since", { date: asDay(new Date(use.since)) })}
                </span>
            }
        >
            <div className="grid gap-3">
                {unused.length > 0 && (
                    <div className="flex flex-wrap items-center justify-between gap-2 text-sm">
                        <span>{t("account:tokens.use.unused", { count: unused.length })}</span>
                        <Button
                            size="sm"
                            variant="outline"
                            onClick={() => onChange(permissions.filter((p) => !unused.includes(p)))}
                        >
                            {t("account:tokens.use.takeOff", { count: unused.length })}
                        </Button>
                    </div>
                )}
                <ul className="divide-y" aria-label={t("account:tokens.use.title")}>
                    {(all ? rows : rows.slice(0, FEW)).map((row) => (
                        <li key={row.permission} className="grid py-2 text-sm sm:flex sm:justify-between sm:gap-4">
                            <span className="min-w-0">
                                {describe(row.permission)}{" "}
                                <span className="font-mono text-xs break-all text-text-muted">{row.permission}</span>
                            </span>
                            <State row={row} />
                        </li>
                    ))}
                </ul>
                {rows.length > FEW && (
                    <Button size="sm" variant="ghost" className="justify-self-start" aria-expanded={all} onClick={() => setAll(!all)}>
                        {all ? t("account:tokens.use.fewer") : t("account:tokens.use.all", { count: rows.length })}
                    </Button>
                )}
            </div>
        </Card>
    );
}

function State({ row: { has, usedAt, refused } }: { row: UseRow }) {
    const t = useT();
    return (
        <span className="grid content-start text-xs text-text-secondary sm:shrink-0 sm:justify-items-end">
            {refused && (
                <span className="text-danger">
                    <Trans k="account:tokens.use.refused" values={{ count: refused.count }} parts={{ time: <RelativeTime value={refused.at} /> }} />
                </span>
            )}
            {usedAt ? (
                <span>
                    <Trans k="account:tokens.use.used" parts={{ time: <RelativeTime value={usedAt} /> }} />
                </span>
            ) : (
                has && <span>{t("account:tokens.use.never")}</span>
            )}
            {!has && <span>{t("account:tokens.use.lacks")}</span>}
        </span>
    );
}
