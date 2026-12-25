import { useMutation, useQueryClient } from "@tanstack/react-query";
import { Plus } from "lucide-react";
import { useNavigate } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import CopyBlock from "@/components/CopyBlock";
import Disclosure from "@/components/Disclosure";
import InlineError from "@/components/InlineError";
import PageShell from "@/components/PageShell";
import StateView from "@/components/StateView";
import { Button } from "@/components/ui/button";
import { useCurrentProject } from "@/layout/ProjectShell";
import { scriptHref } from "@/layout/nav";
import { type ReadyScript, createScript } from "@/lib/api";
import { listWords } from "@/lib/listWords";
import { useReadyScripts } from "@/lib/queries/scripts";
import { qk } from "@/lib/queryKeys";

import { DEFAULT_TIMEOUT_S } from "./scripts";
import { useLanguage, useT } from "@/i18n";

/** The scripts that come with the server, each to copy into the project. */
export default function ReadyScriptsPage() {
    const t = useT();
    const project = useCurrentProject();
    const { data, error, refetch } = useReadyScripts(project.id);
    return (
        <PageShell
            back={{ to: scriptHref(project.slug), label: t("layout:nav.scripts") }}
            title={t("scripts:ready.title")}
            subtitle={t("scripts:ready.subtitle")}
        >
            {data ? (
                <div className="grid items-start gap-4 lg:grid-cols-2">
                    {data.map((s) => (
                        <Ready key={s.id} script={s} />
                    ))}
                </div>
            ) : (
                <StateView state="loading" what={t("layout:nav.scripts")} error={error} onRetry={refetch} />
            )}
        </PageShell>
    );
}

function Ready({ script: s }: { script: ReadyScript }) {
    const t = useT();
    const lang = useLanguage() === "zh-CN" ? "zh" : "en";
    const project = useCurrentProject();
    const client = useQueryClient();
    const navigate = useNavigate();
    const name = s.name[lang];
    const add = useMutation({
        mutationFn: () =>
            createScript(project.id, { name, text: s.text, interpreter: "sh", timeout_sec: DEFAULT_TIMEOUT_S, scope: {}, schedule: {}, new_hosts: false }),
        onSuccess: (saved) => {
            client.setQueryData(qk.script(project.id, saved.id), saved);
            void client.invalidateQueries({ queryKey: qk.scriptList(project.id) });
            toast.success(t("scripts:ready.added"));
            // What has to be filled in opens in the form.
            void navigate(scriptHref(project.slug, saved.id, s.settings ? "edit" : undefined));
        },
    });
    return (
        <Card
            data-testid={`ready-${s.id}`}
            header={name}
            actions={
                <Button size="sm" variant="outline" loading={add.isPending} aria-label={t("scripts:ready.addNamed", { name })} onClick={() => add.mutate()}>
                    <Plus />
                    {t("scripts:ready.add")}
                </Button>
            }
        >
            <div className="grid gap-3 text-sm">
                <p>{s.about[lang]}</p>
                {s.settings && <p className="text-text-secondary">{t("scripts:ready.settings")}</p>}
                <p className="text-xs text-text-secondary">{t("scripts:ready.tried", { systems: listWords(s.systems) })}</p>
                <InlineError error={add.error} />
                <Disclosure summary={t("scripts:text.title")}>
                    <CopyBlock text={s.text} />
                </Disclosure>
            </div>
        </Card>
    );
}
