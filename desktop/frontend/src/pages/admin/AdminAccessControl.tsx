import PageShell from "../../components/PageShell";
import { Tabs, TabsContent, TabsList, TabsTrigger } from "@/components/ui/tabs";

import PermissionsTab from "./access-control/PermissionsTab";
import RolesTab from "./access-control/RolesTab";
import { useT } from "@/i18n";

// /admin/access-control — admin-only RBAC management.
//
//   • Roles       — list / create / edit / delete. Builtins (viewer /
//                   operator / admin) cannot be deleted; their slot
//                   affinity (is_global / is_project) is locked, but
//                   the permission set is editable.
//   • Permissions — read-only catalogue, sorted by resource.
export default function AdminAccessControl() {
    const t = useT();
    return (
        <PageShell
            title={t("layout:nav.accessControl")}
            subtitle={t("admin:access.subtitle")}
        >
            <div className="max-w-240">
                <Tabs defaultValue="roles">
                    <TabsList data-testid="access-control-tabs" className="mb-4">
                        <TabsTrigger value="roles">{t("admin:access.roles")}</TabsTrigger>
                        <TabsTrigger value="permissions">{t("common:labels.permissions")}</TabsTrigger>
                    </TabsList>
                    <TabsContent value="roles" className="space-y-4">
                        <RolesTab />
                    </TabsContent>
                    <TabsContent value="permissions" className="space-y-4">
                        <PermissionsTab />
                    </TabsContent>
                </Tabs>
            </div>
        </PageShell>
    );
}
