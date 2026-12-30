// The plugins of Platypus of which a look-only host takes no method: they only
// act, or their answers may have secrets in them. As in the agent's
// internal/agent/lookonly/gate.go, which refusedPlugins.test.ts compares.
const REFUSED: ReadonlySet<string> = new Set(
    [
        "command-history-darwin",
        "command-history-linux",
        "command-history-windows",
        "cron-reboot-linux",
        "env-darwin",
        "env-linux",
        "env-windows",
        "file-caps-linux",
        "files-write",
        "home-proof",
        "mounts-linux",
        "process",
    ].map((name) => `com.platypus.sys-${name}`),
);

export const refusedPlugin = (id: string) => REFUSED.has(id);
