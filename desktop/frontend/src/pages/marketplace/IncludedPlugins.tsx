import { useState } from "react";
import { useQuery } from "@tanstack/react-query";
import { Download } from "lucide-react";
import { useNavigate } from "react-router-dom";

import Field from "@/components/Field";
import FormDialog from "@/components/FormDialog";
import HostPicker from "@/components/HostPicker";
import OptionSelect from "@/components/OptionSelect";
import Section from "@/components/Section";
import { Alert } from "@/components/ui/alert";
import { Button } from "@/components/ui/button";
import { useT } from "@/i18n";
import { hostHref } from "@/layout/nav";
import { useShell } from "@/layout/ProjectShell";
import type { Project } from "@/lib/api";
import { type SystemPlugin, listSystemPlugins } from "@/lib/api/system_plugins";
import { osName, runsOn } from "@/lib/os";
import { useHost } from "@/lib/queries/hosts";
import { useProjectsWhere } from "@/lib/useProjectsWhere";
import PluginItem from "@/pages/host/PluginItem";
import { pluginAbout, pluginName } from "@/lib/pluginName";

// IncludedPlugins are those that come with the server and that not every host gets. They
// are here without a plugin index too.
export default function IncludedPlugins({ query }: { query: string }) {
    const t = useT();
    const [picked, setPicked] = useState<SystemPlugin | null>(null);
    const projects = useProjectsWhere(useShell().projects, "plugins:manage");
    const { data = [] } = useQuery({ queryKey: ["system-plugins"], queryFn: listSystemPlugins });
    const wanted = query.trim().toLowerCase();
    const plugins = data.filter((p) => p.optional && `${p.id} ${p.name} ${pluginName(p)} ${pluginAbout(p)}`.toLowerCase().includes(wanted));
    if (plugins.length === 0) return null;
    return (
        <Section title={t("plugins:included.title")}>
            <p className="mb-2 text-sm text-text-secondary">{t("plugins:included.hint")}</p>
            <ul className="grid gap-2">
                {plugins.map((p) => (
                    <PluginItem
                        key={p.id}
                        id={p.id}
                        name={pluginName(p)}
                        version={p.version}
                        description={pluginAbout(p)}
                        capabilities={p.capabilities}
                        actions={projects.length > 0 && (
                            <Button size="sm" variant="outline" onClick={() => setPicked(p)}>
                                <Download />
                                {t("plugins:included.install")}
                            </Button>
                        )}
                    />
                ))}
            </ul>
            {picked && <ChooseHost projects={projects} plugin={picked} onClose={() => setPicked(null)} />}
        </Section>
    );
}

// ChooseHost leads to the plugins of a host, where the install is confirmed.
function ChooseHost({ projects, plugin, onClose }: { projects: Project[]; plugin: SystemPlugin; onClose: () => void }) {
    const t = useT();
    const navigate = useNavigate();
    const [slug, setSlug] = useState(projects[0]?.slug ?? "");
    const [host, setHost] = useState("");
    const project = projects.find((p) => p.slug === slug);
    const { data: chosen } = useHost(project?.id ?? "", host);
    const fits = chosen && runsOn(plugin.os_targets, chosen.os ?? "");
    return (
        <FormDialog
            open
            onOpenChange={onClose}
            title={t("plugins:included.choose", { plugin: pluginName(plugin) })}
            description={t("plugins:included.next")}
            submitLabel={t("common:actions.continue")}
            submitDisabled={!fits}
            onSubmit={() => navigate(`${hostHref(slug, host, "plugins")}?install=${encodeURIComponent(plugin.id)}`)}
        >
            {projects.length > 1 && (
                <Field label={t("plugins:included.project")}>
                    <OptionSelect
                        value={slug}
                        onChange={(next) => {
                            setSlug(next);
                            setHost("");
                        }}
                        options={projects.map((p) => ({ value: p.slug, label: p.name }))}
                    />
                </Field>
            )}
            {project && <HostPicker projectID={project.id} host={host} onChange={setHost} />}
            {chosen && !fits && (
                <Alert tone="warning">{t("plugins:included.otherSystem", { plugin: pluginName(plugin), system: osName({ os: chosen.os }) })}</Alert>
            )}
        </FormDialog>
    );
}
