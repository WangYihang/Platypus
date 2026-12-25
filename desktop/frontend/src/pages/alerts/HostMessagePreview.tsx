import { useState } from "react";
import { useQuery } from "@tanstack/react-query";

import HostPicker from "@/components/HostPicker";
import InlineError from "@/components/InlineError";
import OptionSelect from "@/components/OptionSelect";
import { ALL_PROJECTS, type TemplateProblem, listProjects } from "@/lib/api";
import { qk } from "@/lib/queryKeys";

import type { useHostPreview } from "./useHostPreview";
import { t, useT } from "@/i18n";

// HostMessagePreview is the message in plain text: each service has a look of
// its own, but says the same.
export default function HostMessagePreview({ projectID, preview }: { projectID: string; preview: ReturnType<typeof useHostPreview> }) {
    const t = useT();
    const { answer, online, host, setHost } = preview;
    return (
        <section className="grid min-w-0 content-start gap-3" aria-label={t("alerts:template.preview")}>
            <h3 className="text-sm font-medium">{t("alerts:template.preview")}</h3>
            <div className="flex flex-wrap gap-2">
                <AnyHost projectID={projectID} host={host} onChange={setHost} />
                <OptionSelect
                    aria-label={t("alerts:template.event")}
                    value={online ? "online" : "offline"}
                    onChange={(v) => preview.setOnline(v === "online")}
                    options={[
                        { value: "offline", label: t("alerts:template.offline") },
                        { value: "online", label: t("alerts:template.online") },
                    ]}
                />
            </div>
            <InlineError error={preview.error} what={t("alerts:template.previewFailed")} />
            {answer?.problem && (
                <p role="alert" className="text-sm text-danger [overflow-wrap:anywhere]">
                    {problemText(answer.problem)}
                </p>
            )}
            {answer && !answer.problem && (
                <div className="grid gap-3 rounded-md border border-border bg-rail p-3 text-sm [overflow-wrap:anywhere]" data-testid="host-message-preview">
                    <div>
                        <p className="font-medium">
                            <span aria-hidden className={online ? "text-success" : "text-danger"}>
                                ●{" "}
                            </span>
                            {answer.title}
                        </p>
                        <p className="text-xs text-text-muted">{answer.top}</p>
                    </div>
                    {answer.text && <p className="whitespace-pre-line">{answer.text}</p>}
                </div>
            )}
            <p className="text-xs text-text-muted">{t("alerts:template.previewHint")}</p>
        </section>
    );
}

const WHAT = { syntax: "syntax", not_allowed: "notAllowed", unknown_field: "unknownField", field_off: "fieldOff", too_long: "tooLong" } as const satisfies Record<TemplateProblem["reason"], string>;

function problemText({ part, line, reason, what, setting }: TemplateProblem): string {
    const where = part === "title" ? t("alerts:template.inTitle") : t("alerts:template.inLine", { line });
    return where + t(`alerts:template.problem.${WHAT[reason]}`, { what, setting: setting ? t(`alerts:setting.${setting}`) : "" });
}

// AnyHost picks a host of the project, for a channel of the server of any.
function AnyHost({ projectID, host, onChange }: { projectID: string; host: string; onChange: (id: string) => void }) {
    const t = useT();
    const ofServer = projectID === ALL_PROJECTS;
    const [chosen, setChosen] = useState("");
    const { data: projects = [] } = useQuery({ queryKey: qk.projects(), queryFn: listProjects, enabled: ofServer });
    if (!ofServer) return <HostPicker projectID={projectID} host={host} onChange={onChange} none={t("alerts:template.example")} />;
    return (
        <>
            <OptionSelect
                aria-label={t("alerts:template.project")}
                value={chosen}
                onChange={(id) => {
                    setChosen(id);
                    onChange("");
                }}
                options={[{ value: "", label: t("alerts:template.example") }, ...projects.map(({ id, name }) => ({ value: id, label: name }))]}
            />
            {chosen && <HostPicker projectID={chosen} host={host} onChange={onChange} />}
        </>
    );
}
