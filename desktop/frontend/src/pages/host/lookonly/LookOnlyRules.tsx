import { Check, X } from "lucide-react";
import type { ReactNode } from "react";

import { Alert } from "@/components/ui/alert";
import { type TextKey, useT } from "@/i18n";
import type { HostOS } from "@/lib/hostSystem";

import { notYetOnWindows } from "../views";

const SEEN: Record<HostOS, readonly TextKey[]> = {
    linux: ["lookOnly:seen.system", "lookOnly:seen.running", "lookOnly:seen.access", "lookOnly:seen.problems", "lookOnly:seen.logs", "lookOnly:seen.upgrade"],
    darwin: ["lookOnly:seen.system", "lookOnly:seen.runningMac", "lookOnly:seen.accessMac", "lookOnly:seen.checks", "lookOnly:seen.logs", "lookOnly:seen.upgrade"],
    windows: ["lookOnly:seen.system", "lookOnly:seen.upgrade"],
};

const REFUSED: readonly TextKey[] = [
    "lookOnly:refused.run",
    "lookOnly:refused.files",
    "lookOnly:refused.change",
    "lookOnly:refused.connect",
    "lookOnly:refused.secrets",
    "lookOnly:refused.end",
];

// LookOnlyRules are what is still possible on a host that only lets itself be
// looked at, and what is not. One of an unknown system counts as Linux.
export default function LookOnlyRules({ os }: { os?: string }) {
    const t = useT();
    const windows = os === "windows";
    const seen = SEEN[os as HostOS] ?? SEEN.linux;
    return (
        <div className="grid gap-4 text-sm" data-testid="look-only-rules">
            <div className="grid gap-4 sm:grid-cols-2">
                <List title={t("lookOnly:seen.title")} icon={<Check className="text-success" />} items={seen.map((k) => t(k))} />
                <List title={t("lookOnly:refused.title")} icon={<X className="text-text-muted" />} items={REFUSED.map((k) => t(k))} />
            </div>
            {windows ? (
                <Alert tone="warning" title={t("lookOnly:windows.title")}>
                    {t("lookOnly:windows.what", { views: notYetOnWindows().map((v) => v.title).join(t("common:listComma")) })}
                </Alert>
            ) : (
                <Alert tone="warning">{t(os === "darwin" ? "lookOnly:logsMac" : "lookOnly:logs")}</Alert>
            )}
        </div>
    );
}

function List({ title, icon, items }: { title: string; icon: ReactNode; items: readonly string[] }) {
    return (
        <section className="grid content-start gap-1.5">
            <h3 className="font-medium text-text-primary">{title}</h3>
            <ul className="grid gap-1 text-text-secondary">
                {items.map((item) => (
                    <li key={item} className="flex items-start gap-2 [&>svg]:mt-0.5 [&>svg]:size-4 [&>svg]:shrink-0">
                        {icon}
                        <span className="min-w-0">{item}</span>
                    </li>
                ))}
            </ul>
        </section>
    );
}
