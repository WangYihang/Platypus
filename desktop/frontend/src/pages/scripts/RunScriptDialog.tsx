import { useState } from "react";

import FormDialog from "@/components/FormDialog";
import { ScopeText } from "@/components/HostScope";
import InlineError from "@/components/InlineError";
import { useCurrentProject } from "@/layout/ProjectShell";
import { type Script, runScript } from "@/lib/api";
import { useScriptHosts } from "@/lib/queries/scripts";
import TypedCount, { countTyped } from "@/pages/fleet/bulk/TypedCount";
import { useOpenTask } from "@/pages/tasks/useOpenTask";

import HostCount from "./HostCount";
import { howItRuns } from "./scripts";
import { useT } from "@/i18n";

/** Runs a script on its own hosts, as it is on the page. */
export default function RunScriptDialog({ script, onClose }: { script: Script; onClose: () => void }) {
    const t = useT();
    const project = useCurrentProject();
    const openTask = useOpenTask();
    const [typed, setTyped] = useState("");
    const { data: count, error } = useScriptHosts(project.id, script);
    const n = count?.hosts ?? 0;
    return (
        <FormDialog
            open
            onOpenChange={(open) => !open && onClose()}
            title={t("scripts:run.title", { name: script.name })}
            description={
                <>
                    <ScopeText {...script.scope} />
                    {" · "}
                    {howItRuns(script)}
                </>
            }
            submitLabel={t("scripts:run.submit", { count: n })}
            submitDisabled={n === 0 || !countTyped(n, typed)}
            destructive
            onSubmit={async (here) => {
                const task = await runScript(project.id, script);
                if (here()) openTask(task);
            }}
            data-testid="run-script-dialog"
        >
            <p className="text-sm">
                {count?.hosts === 0 ? t("scripts:run.none") : <HostCount count={count} interpreter={script.interpreter} />}
            </p>
            <InlineError error={error} />
            <TypedCount n={n} typed={typed} onChange={setTyped} />
        </FormDialog>
    );
}
