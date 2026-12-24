import { accountTokenRoutes } from "./account_tokens";
import { activityRoutes, noted } from "./activities";
import { adminRoutes } from "./admin";
import { alertChannelRoutes } from "./alert_channels";
import { alertRuleRoutes } from "./alert_rules";
import { alertRoutes } from "./alerts";
import { collecting } from "./audits";
import { autostartRoutes } from "./autostart";
import { backupRoutes } from "./backups";
import { bulkTaskRoutes } from "./bulk_tasks";
import { changeRoutes } from "./changes";
import { collectedRoutes } from "./collected";
import { compareRoutes } from "./compare";
import { credentialRoutes } from "./credentials";
import { developerRoutes } from "./developer_tools";
import { diskSpaceRoutes } from "./disk_space";
import { enrollmentRoutes } from "./enrollment";
import { environmentRoutes } from "./environment";
import { fileIntegrityRoutes } from "./file_integrity";
import { fileRoutes } from "./files";
import { hardwareRoutes } from "./hardware";
import { historyRoutes } from "./history";
import { hostRoutes } from "./hosts";
import { inspectionRoutes } from "./inspections";
import { loginRoutes } from "./logins";
import { marketplaceRoutes } from "./marketplace";
import { neighbourRoutes } from "./neighbours";
import { networkSecurityRoutes } from "./network_security";
import { packageAuditRoutes } from "./package_audit";
import { pluginRoutes } from "./plugins";
import { problemRoutes } from "./problems";
import { projectRoutes } from "./project";
import { projectSettingRoutes } from "./project_settings";
import { recordingRoutes } from "./recordings";
import { reportRoutes } from "./reports";
import { scanRoutes } from "./scans";
import { sessionRoutes } from "./sessions";
import { sshRoutes } from "./ssh";
import { timelineRoutes } from "./timeline";
import { tunnelRoutes } from "./tunnels";
import { uploadRoutes } from "./uploads";
import { usageRoutes } from "./usage";
import type { Routes } from "./server";

/** The first route that fits answers, so a named one comes before one with a parameter. */
export const routes: Routes = noted(collecting({
    ...projectRoutes, ...hostRoutes, ...usageRoutes, ...collectedRoutes, ...credentialRoutes, ...networkSecurityRoutes, ...sshRoutes, ...autostartRoutes, ...scanRoutes, ...fileIntegrityRoutes, ...loginRoutes, ...historyRoutes, ...changeRoutes, ...timelineRoutes, ...diskSpaceRoutes, ...pluginRoutes, ...alertRuleRoutes, ...alertChannelRoutes, ...alertRoutes, ...fileRoutes, ...uploadRoutes, ...recordingRoutes, ...sessionRoutes, ...activityRoutes, ...inspectionRoutes, ...backupRoutes, ...compareRoutes, ...developerRoutes, ...environmentRoutes, ...hardwareRoutes, ...neighbourRoutes, ...packageAuditRoutes, ...problemRoutes, ...accountTokenRoutes, ...adminRoutes, ...bulkTaskRoutes, ...enrollmentRoutes, ...marketplaceRoutes, ...projectSettingRoutes, ...reportRoutes, ...tunnelRoutes,
}));
