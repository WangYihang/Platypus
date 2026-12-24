import { alertRoutes } from "./alerts";
import { collectedRoutes } from "./collected";
import { diskSpaceRoutes } from "./disk_space";
import { fileRoutes } from "./files";
import { hostRoutes } from "./hosts";
import { pluginRoutes } from "./plugins";
import { projectRoutes } from "./project";
import type { Routes } from "./server";
import { uploadRoutes } from "./uploads";
import { usageRoutes } from "./usage";

/** The first route that fits answers, so a named one comes before one with a parameter. */
export const routes: Routes = {
    ...projectRoutes, ...hostRoutes, ...usageRoutes, ...collectedRoutes, ...diskSpaceRoutes, ...pluginRoutes, ...alertRoutes, ...fileRoutes, ...uploadRoutes,
};
