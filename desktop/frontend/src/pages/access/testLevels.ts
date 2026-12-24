import type { AccessLevels } from "@/lib/api";

// A few of the server's rows, for tests.
export const LEVELS: AccessLevels = {
    levels: [
        { kind: "hosts", view: ["hosts:read"], change: ["hosts:annotate", "hosts:manage"] },
        { kind: "files", view: ["files:read"], change: ["files:delete", "files:write"] },
        { kind: "alerts", view: [], change: ["alerts:ack"] },
        { kind: "activity", view: ["activity:read"], change: [] },
    ],
    one_by_one: ["hosts:exec"],
    server: ["admin:users"],
    unused: ["enrollment:issue"],
};
