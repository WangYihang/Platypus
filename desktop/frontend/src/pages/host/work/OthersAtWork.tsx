import { Users } from "lucide-react";

import { Alert } from "@/components/ui/alert";
import { useT } from "@/i18n";
import { only } from "@/lib/list";
import { useHostWork } from "@/lib/queries/hostWork";
import { useAccess } from "@/lib/useAccess";

import { othersAt } from "./others";

// OthersAtWork says in a question whom the action would disturb. The question
// does not wait for it, and it forbids nothing.
export default function OthersAtWork({ projectID, hostIDs }: { projectID: string; hostIDs: readonly string[] }) {
    const t = useT();
    const { data, error } = useHostWork(projectID, useAccess(projectID), only(hostIDs));
    if (error) return <p className="text-sm text-text-secondary">{t("work:others.unknown")}</p>;
    const others = data && othersAt(t, data.work, hostIDs);
    if (!others) return null;
    return (
        <Alert tone="warning" icon={<Users className="text-warning" />} title={others.title} data-testid="others-at-work">
            <ul>{others.lines.map((line) => <li key={line}>{line}</li>)}</ul>
        </Alert>
    );
}
