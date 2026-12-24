import { Minus, Plus } from "lucide-react";

import { type T, useT } from "@/i18n";
import type { AccessCheck } from "@/lib/api";

interface Props {
    /** Undefined while nothing is known about the text. */
    answer: AccessCheck | undefined;
    changed: boolean;
    describe: (permission: string) => string;
    projectNames: ReadonlyMap<string, string>;
}

// Changes are the permissions, projects and addresses that saving would add and
// remove, as the server compared them.
export default function Changes({ answer, changed, describe, projectNames }: Props) {
    const t = useT();
    if (!changed) return <p className="text-sm text-text-secondary">{t("access:unchanged")}</p>;
    if (!answer) return <p className="text-sm text-text-secondary">{t("access:checking")}</p>;
    const project = (slug: string) => projectLabel(t, slug, projectNames);
    const from = (address: string) => (address === "anywhere" ? t("access:fromAnywhere") : t("access:from", { address }));
    const lines = [
        ...answer.projects_added.map((slug) => ({ added: true, id: slug, name: project(slug), what: "" })),
        ...answer.projects_removed.map((slug) => ({ added: false, id: slug, name: project(slug), what: "" })),
        ...answer.addresses_added.map((a) => ({ added: true, id: a, name: from(a), what: "" })),
        ...answer.addresses_removed.map((a) => ({ added: false, id: a, name: from(a), what: "" })),
        ...answer.added.map((p) => ({ added: true, id: p, name: p, what: describe(p) })),
        ...answer.removed.map((p) => ({ added: false, id: p, name: p, what: describe(p) })),
    ];
    if (lines.length === 0) return <p className="text-sm text-text-secondary">{t("access:onlyText")}</p>;
    return (
        <ul className="grid gap-2 text-sm">
            {lines.map(({ added, id, name, what }) => {
                const Icon = added ? Plus : Minus;
                return (
                    <li key={`${added}${id}`} className="flex gap-2">
                        <Icon
                            aria-label={added ? t("access:added") : t("access:removed")}
                            className={`mt-1 size-3.5 shrink-0 ${added ? "text-success" : "text-danger"}`}
                        />
                        <div className="min-w-0">
                            <div className={what ? "font-mono text-xs leading-5 break-all" : undefined}>{name}</div>
                            {what && <div className="text-xs text-text-secondary">{what}</div>}
                        </div>
                    </li>
                );
            })}
        </ul>
    );
}

const projectLabel = (t: T, slug: string, names: ReadonlyMap<string, string>) =>
    slug === "all" ? t("access:allProjects") : t("access:project", { name: names.get(slug) ?? slug });
