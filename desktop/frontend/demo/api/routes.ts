import { activityRoutes, noted } from "./activities";
import { alertChannelRoutes } from "./alert_channels";
import { alertRuleRoutes } from "./alert_rules";
import { alertRoutes } from "./alerts";
import { autostartRoutes } from "./autostart";
import { changeRoutes } from "./changes";
import { collectedRoutes } from "./collected";
import { credentialRoutes } from "./credentials";
import { diskSpaceRoutes } from "./disk_space";
import { fileIntegrityRoutes } from "./file_integrity";
import { fileRoutes } from "./files";
import { historyRoutes } from "./history";
import { hostRoutes } from "./hosts";
import { inspectionRoutes } from "./inspections";
import { loginRoutes } from "./logins";
import { networkSecurityRoutes } from "./network_security";
import { pluginRoutes } from "./plugins";
import { projectRoutes } from "./project";
import { recordingRoutes } from "./recordings";
import { scanRoutes } from "./scans";
import { sessionRoutes } from "./sessions";
import { sshRoutes } from "./ssh";
import { timelineRoutes } from "./timeline";
import { uploadRoutes } from "./uploads";
import { usageRoutes } from "./usage";
import type { Routes } from "./server";

/** The first route that fits answers, so a named one comes before one with a parameter. */
export const routes: Routes = noted({
    ...projectRoutes, ...hostRoutes, ...usageRoutes, ...collectedRoutes, ...credentialRoutes, ...networkSecurityRoutes, ...sshRoutes, ...autostartRoutes, ...scanRoutes, ...fileIntegrityRoutes, ...loginRoutes, ...historyRoutes, ...changeRoutes, ...timelineRoutes, ...diskSpaceRoutes, ...pluginRoutes, ...alertRuleRoutes, ...alertChannelRoutes, ...alertRoutes, ...fileRoutes, ...uploadRoutes, ...recordingRoutes, ...sessionRoutes, ...activityRoutes, ...inspectionRoutes,
});
