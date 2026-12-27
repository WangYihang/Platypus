import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Trash2 } from "lucide-react";
import { toast } from "sonner";

import Card from "@/components/Card";
import ConfirmDialog from "@/components/ConfirmDialog";
import DataList from "@/components/DataList";
import Mono from "@/components/Mono";
import SettingRow from "@/components/SettingRow";
import { Button } from "@/components/ui/button";
import { useCurrentProject, useShell } from "@/layout/ProjectShell";
import { deleteProject } from "@/lib/api";
import { useAccess } from "@/lib/useAccess";
import Trans from "@/i18n/Trans";
import { useT } from "@/i18n";

import DirectCard from "./DirectCard";
import JoinCard from "./JoinCard";
import RelayCard from "./RelayCard";
import type { StillHere } from "@/components/useAction";

// GeneralSettings is the project's identity, how its hosts connect and, for who may delete it, its
// deletion.
export default function GeneralSettings() {
    const t = useT();
    const project = useCurrentProject();
    const { refresh } = useShell();
    const navigate = useNavigate();
    const { can } = useAccess();
    const [confirmOpen, setConfirmOpen] = useState(false);

    async function handleDelete(here: StillHere) {
        await deleteProject(project.id);
        toast.success(t("settings:general.deleted", { project: project.slug }));
        await refresh();
        if (here()) void navigate("/projects", { replace: true });
    }

    return (
        <div className="grid max-w-180 gap-4">
            <Card header={t("settings:general.identity")}>
                <DataList
                    items={[
                        { label: t("common:labels.name"), value: project.name },
                        { label: t("common:labels.slug"), value: <Mono>{project.slug}</Mono> },
                        { label: "ID", value: <Mono>{project.id}</Mono> },
                    ]}
                />
            </Card>
            <RelayCard project={project} />
            <DirectCard project={project} />
            <JoinCard project={project} />
            {can("projects:delete") && (
                <Card header={<span className="text-danger">{t("settings:general.danger")}</span>}>
                    <SettingRow
                        label={t("settings:general.delete.do")}
                        description={t(
                            project.signs_server_certificate ? "settings:general.delete.refused" : "settings:general.delete.note",
                        )}
                        borderless
                    >
                        <Button
                            variant="destructive"
                            size="sm"
                            disabled={project.signs_server_certificate}
                            onClick={() => setConfirmOpen(true)}
                        >
                            <Trash2 />
                            {t("settings:general.delete.do")}
                        </Button>
                    </SettingRow>
                </Card>
            )}
            <ConfirmDialog
                open={confirmOpen}
                onOpenChange={setConfirmOpen}
                title={t("settings:general.delete.title")}
                about={project.name}
                description={
                    <Trans
                        k="settings:general.delete.description"
                        values={{ project: project.slug }}
                        parts={{ mono: <Mono /> }}
                    />
                }
                confirmLabel={t("common:actions.delete")}
                destructive
                onConfirm={handleDelete}
            />
        </div>
    );
}
