// Writes ../api/catalog/plugins.json: the plugins that the server brings along, as it answers. Run it
// with node after a change of their manifests.

import path from "node:path";

import { ROOT, runInServer } from "./go.mjs";

runInServer("internal/api", "plugins_test.go.txt", { MANIFESTS: path.join(ROOT, "plugins/system"), TO: path.join(import.meta.dirname, "../api/catalog/plugins.json") });
