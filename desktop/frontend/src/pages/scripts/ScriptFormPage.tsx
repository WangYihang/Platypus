import { type FormEvent, useState } from "react";
import { useMutation, useQueryClient } from "@tanstack/react-query";
import { useNavigate, useParams, useSearchParams } from "react-router-dom";
import { toast } from "sonner";

import Card from "@/components/Card";
import CheckboxLabel from "@/components/CheckboxLabel";
import Field from "@/components/Field";
import { ScopeFields } from "@/components/HostScope";
import InlineError from "@/components/InlineError";
import NumberInput from "@/components/NumberInput";
import OptionSelect from "@/components/OptionSelect";
import PageShell from "@/components/PageShell";
import ScheduleFields from "@/components/ScheduleFields";
import StateView from "@/components/StateView";
import { useUnsaved } from "@/components/unsaved";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { Input } from "@/components/ui/input";
import { Textarea } from "@/components/ui/textarea";
import { SAVED } from "@/layout/LeaveGuard";
import { useCurrentProject } from "@/layout/ProjectShell";
import { scriptHref } from "@/layout/nav";
import { type Interpreter, type Schedule, type Script, type ScriptFields, createScript, updateScript } from "@/lib/api";
import { statusOf } from "@/lib/apiError";
import { useScript, useScriptHosts } from "@/lib/queries/scripts";
import { qk } from "@/lib/queryKeys";
import { scheduleComplete } from "@/lib/schedule";
import { useDebouncedValue } from "@/lib/useDebouncedValue";

import HostCount from "./HostCount";
import { DEFAULT_TIMEOUT_S, INTERPRETERS, MAX_TIMEOUT_S } from "./scripts";
import { t, useT } from "@/i18n";

type Draft = Omit<ScriptFields, "schedule"> & { schedule?: Schedule };

const EMPTY: Draft = { name: "", text: "", interpreter: "bash", timeout_sec: DEFAULT_TIMEOUT_S, scope: {}, new_hosts: false };

const draftOf = ({ name, text = "", interpreter, timeout_sec, scope, schedule, new_hosts = false }: Script): Draft => ({
    name, text, interpreter, timeout_sec, scope, schedule, new_hosts,
});

// ScriptFormPage edits a script, or adds one: empty, or a copy (?from=) that
// runs only by hand until someone sets more.
export default function ScriptFormPage() {
    const t = useT(); // the parts below follow it
    const project = useCurrentProject();
    const { scriptId } = useParams();
    const [query] = useSearchParams();
    const id = scriptId ?? query.get("from") ?? "";
    const { data: script, error, refetch } = useScript(project.id, id, !!id);
    if (id && !script) {
        return (
            <PageShell back={{ to: scriptHref(project.slug), label: t("layout:nav.scripts") }} title={t("scripts:form.edit")}>
                <StateView state="loading" what={t("scripts:theScript")} error={error} onRetry={refetch} />
            </PageShell>
        );
    }
    if (scriptId) return <Form key={id} script={script} start={draftOf(script!)} />;
    const copy = script && { ...draftOf(script), name: t("scripts:form.copyOf", { name: script.name }), schedule: undefined, new_hosts: false };
    return <Form key={id} start={copy ?? EMPTY} />;
}

const isComplete = ({ name, text, timeout_sec, schedule }: Draft) =>
    !!name.trim() && !!text.trim() && timeout_sec >= 1 && timeout_sec <= MAX_TIMEOUT_S && scheduleComplete(schedule);

function Form({ script, start }: { script?: Script; start: Draft }) {
    const project = useCurrentProject();
    const client = useQueryClient();
    const navigate = useNavigate();
    // The script may be read again below; the draft was made on this one.
    const [revision] = useState(script?.revision ?? 0);
    const [draft, setDraft] = useState(start);
    useUnsaved(JSON.stringify(draft) !== JSON.stringify(start));
    const set = (change: Partial<Draft>) => setDraft({ ...draft, ...change });
    const { name, text, interpreter, timeout_sec, scope, schedule, new_hosts } = draft;
    const back = scriptHref(project.slug, script?.id);
    const save = useMutation({
        mutationFn: () => {
            const fields: ScriptFields = { ...draft, name: name.trim(), schedule: schedule ?? {} };
            return script ? updateScript(project.id, script.id, revision, fields) : createScript(project.id, fields);
        },
        onSuccess: (saved) => {
            client.setQueryData(qk.script(project.id, saved.id), saved);
            void client.invalidateQueries({ queryKey: qk.scriptList(project.id) });
            toast.success(t("scripts:form.saved"));
            void navigate(scriptHref(project.slug, saved.id), { replace: true, ...SAVED });
        },
    });
    const complete = isComplete(draft);
    function submit(e: FormEvent) {
        e.preventDefault();
        if (complete && !save.isPending) save.mutate();
    }
    return (
        <PageShell
            back={{ to: back, label: script?.name ?? t("layout:nav.scripts") }}
            title={t(script ? "scripts:form.edit" : "scripts:form.new")}
        >
            <form onSubmit={submit} className="grid items-start gap-4 lg:grid-cols-[minmax(0,1fr)_24rem]" data-testid="script-form">
                <div className="grid min-w-0 gap-4">
                    <Field label={t("scripts:form.name")} required>
                        <Input value={name} maxLength={100} onChange={(e) => set({ name: e.target.value })} />
                    </Field>
                    <Field label={t("scripts:form.text")} hint={t("scripts:form.textHint")} required>
                        <Textarea
                            className="min-h-72 font-mono"
                            spellCheck={false}
                            autoCapitalize="off"
                            autoCorrect="off"
                            value={text}
                            onChange={(e) => set({ text: e.target.value })}
                        />
                    </Field>
                    <div className="grid gap-4 sm:grid-cols-2">
                        <Field label={t("scripts:form.interpreter")}>
                            <OptionSelect
                                aria-label={t("scripts:form.interpreter")}
                                value={interpreter}
                                onChange={(v) => set({ interpreter: v as Interpreter })}
                                options={INTERPRETERS}
                            />
                        </Field>
                        <Field label={t("scripts:form.limit")} hint={t("scripts:form.limitHint")} required>
                            <NumberInput
                                min={0}
                                max={MAX_TIMEOUT_S / 60}
                                step="any"
                                value={timeout_sec ? timeout_sec / 60 : undefined}
                                onChange={(m) => set({ timeout_sec: Math.round((m ?? 0) * 60) })}
                            />
                        </Field>
                    </div>
                </div>
                <div className="grid gap-4">
                    <Card header={t("scripts:column.hosts")}>
                        <ScopeFields
                            projectID={project.id}
                            scope={scope}
                            except={{ example: "env=test", hint: t("scripts:form.except") }}
                            onChange={(s) => set({ scope: { ...scope, ...s } })}
                        />
                        <Hosts projectID={project.id} scope={scope} interpreter={interpreter} />
                    </Card>
                    <Card header={t("scripts:column.schedule")}>
                        <ScheduleFields schedule={schedule} had={!!script?.schedule} onChange={(s) => set({ schedule: s })} />
                        <div className="mt-4">
                            <CheckboxLabel checked={new_hosts} onChange={(on) => set({ new_hosts: on })}>
                                {t("scripts:form.newHosts")}
                            </CheckboxLabel>
                        </div>
                        <div className="mt-3 grid gap-2 text-xs text-text-muted empty:hidden">
                            {new_hosts && <p>{t("scripts:form.newHostsHint")}</p>}
                            {schedule && <p>{t("scripts:form.offline")}</p>}
                            {(new_hosts || schedule) && <p>{t("scripts:form.right")}</p>}
                        </div>
                    </Card>
                    <Alert>{t("scripts:form.yours")}</Alert>
                    <InlineError error={script && statusOf(save.error) === 409 ? new Error(t("scripts:form.outdated")) : save.error} />
                    <div className="flex gap-2">
                        <Button type="submit" loading={save.isPending} disabled={!complete}>
                            {t("common:actions.save")}
                        </Button>
                        <Button type="button" variant="outline" onClick={() => void navigate(back, SAVED)}>
                            {t("common:actions.cancel")}
                        </Button>
                    </div>
                </div>
            </form>
        </PageShell>
    );
}

function Hosts({ projectID, scope, interpreter }: { projectID: string } & Pick<ScriptFields, "scope" | "interpreter">) {
    const tag = useDebouncedValue(scope.tag, 300);
    const not_tag = useDebouncedValue(scope.not_tag, 300);
    const { data, error } = useScriptHosts(projectID, { scope: { tag, not_tag }, interpreter });
    return (
        <div className="mt-3 text-xs text-text-secondary">
            {error ? <InlineError error={error} /> : <HostCount count={data} interpreter={interpreter} />}
        </div>
    );
}
