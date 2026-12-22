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

// GeneralSettings is the project's identity and, for who may delete it, its
// deletion.
export default function GeneralSettings() {
    const project = useCurrentProject();
    const { refresh } = useShell();
    const navigate = useNavigate();
    const { can } = useAccess();
    const [confirmOpen, setConfirmOpen] = useState(false);

    async function handleDelete() {
        await deleteProject(project.id);
        toast.success(`Deleted project ${project.slug}`);
        await refresh();
        void navigate("/projects", { replace: true });
    }

    return (
        <div className="grid max-w-180 gap-4">
            <Card header="Identity">
                <DataList
                    items={[
                        { label: "Name", value: project.name },
                        { label: "Slug", value: <Mono>{project.slug}</Mono> },
                        { label: "ID", value: <Mono>{project.id}</Mono> },
                    ]}
                />
            </Card>
            {can("projects:delete") && (
                <Card header={<span className="text-danger">Danger zone</span>}>
                    <SettingRow
                        label="Delete project"
                        description="Removes its hosts, sessions, tokens and install artifacts. This cannot be undone."
                        borderless
                    >
                        <Button variant="destructive" size="sm" onClick={() => setConfirmOpen(true)}>
                            <Trash2 />
                            Delete project
                        </Button>
                    </SettingRow>
                </Card>
            )}
            <ConfirmDialog
                open={confirmOpen}
                onOpenChange={setConfirmOpen}
                title="Delete this project?"
                description={
                    <>
                        Deleting <Mono>{project.slug}</Mono> permanently removes every host, session, token,
                        and install artifact inside it. This cannot be undone.
                    </>
                }
                confirmLabel="Delete"
                destructive
                onConfirm={handleDelete}
            />
        </div>
    );
}
