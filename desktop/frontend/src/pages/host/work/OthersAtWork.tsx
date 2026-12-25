import { Users } from "lucide-react";
import type { ReactNode } from "react";

import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import type { HostWorkItem } from "@/lib/api";
import { only } from "@/lib/list";
import { useHostWork } from "@/lib/queries/hostWork";
import { useAccess } from "@/lib/useAccess";

import { othersAt } from "./others";

interface Props {
    projectID: string;
    hostIDs: readonly string[];
    /** Only those who do this. */
    kind?: HostWorkItem["kind"];
    /** Said below them. */
    children?: ReactNode;
}

// OthersAtWork says in a question whom the action would disturb. The question
// does not wait for it, and it forbids nothing.
export default function OthersAtWork({ projectID, hostIDs, kind, children }: Props) {
    const t = useT();
    const { data, error } = useHostWork(projectID, useAccess(projectID), only(hostIDs));
    if (error) return <p className="text-sm text-text-secondary">{t("work:others.unknown")}</p>;
    const others = data && othersAt(t, kind ? data.work.filter((w) => w.kind === kind) : data.work, hostIDs);
    if (!others) return null;
    return (
        <Alert tone="warning" icon={<Users className="text-warning" />} title={others.title} data-testid="others-at-work">
            <ul>{others.lines.map((line) => <li key={line}>{line}</li>)}</ul>
            {children}
        </Alert>
    );
}
