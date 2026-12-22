import { useState } from "react";
import { useNavigate } from "react-router-dom";
import { Trash2 } from "lucide-react";
import { toast } from "sonner";

import Card from "../components/Card";
import DataList from "../components/DataList";
import Mono from "../components/Mono";
import PageShell from "../components/PageShell";
import { useCurrentProject, useShell } from "../layout/ProjectShell";
import { deleteProject } from "../lib/api";
import InventoryPolicyCard from "./settings/InventoryPolicyCard";
import LogForwardingCard from "./settings/LogForwardingCard";

import { Button } from "@/components/ui/button";
import ConfirmDialog from "@/components/ConfirmDialog";
import SettingRow from "@/components/SettingRow";
import { belowAdmin, useProjectRole } from "@/lib/useProjectRole";
import StateView from "@/components/StateView";
import { getSessionUser } from "@/lib/auth";

// ProjectSettings hosts the *project-scoped, server-side* settings:
// identity (read-only here), agent log forwarding and the danger
// zone. Browser-local preferences (UI density, terminal font, default
// Fleet view, …) used to share
// this page via tabs but they're now at /preferences — moving them
// resolved the "Project · {slug}" subtitle lying about prefs that
// were actually browser-scoped.
//
// Re-introduce a TabsList here only when the stack of cards grows
// past what reads cleanly on one page.
export default function ProjectSettings() {
    const project = useCurrentProject();
    const { refresh } = useShell();
    const navigate = useNavigate();
    const [confirmOpen, setConfirmOpen] = useState(false);

    const role = useProjectRole(project.id);

    async function handleDelete() {
        await deleteProject(project.id);
        toast.success(`Deleted project ${project.slug}`);
        await refresh();
        void navigate("/projects", { replace: true });
    }

    if (belowAdmin(role)) {
        return (
            <PageShell title="Settings" subtitle={`Project · ${project.slug}`}>
                <StateView state="denied" what="the project settings" role="admin" />
            </PageShell>
        );
    }

    return (
        <PageShell title="Settings" subtitle={`Project · ${project.slug}`}>
            <div className="flex max-w-180 flex-col gap-4">
                <Card header="Identity">
                    <DataList
                        items={[
                            { label: "Name", value: project.name },
                            { label: "Slug", value: <Mono>{project.slug}</Mono> },
                            { label: "ID", value: <Mono>{project.id}</Mono> },
                        ]}
                    />
                </Card>

                <LogForwardingCard
                    projectID={project.id}
                    level={project.log_forward_level ?? "warn"}
                    onChanged={refresh}
                />

                <InventoryPolicyCard projectID={project.id} />

                {getSessionUser()?.role === "admin" && (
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
            </div>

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
        </PageShell>
    );
}
