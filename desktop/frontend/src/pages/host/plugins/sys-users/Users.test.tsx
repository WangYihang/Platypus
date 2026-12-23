import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { Users } from "./Users";

const columns = vi.hoisted(() => ({ ids: [] as (string | undefined)[] }));
vi.mock("../shared/PluginTable", () => ({
    default: (p: { columns: { id?: string }[] }) => {
        columns.ids = p.columns.map((c) => c.id);
        return null;
    },
}));

const plugin = { projectID: "p", hostID: "h", agentID: "a", pluginID: "x", active: true };

it.each([
    ["linux", true],
    ["windows", false],
])("%s: UID, home, shell and sudoers %s", (hostOS, has) => {
    render(<Users {...plugin} hostOS={hostOS} />);
    expect(columns.ids.includes("username")).toBe(true);
    for (const id of ["uid", "home", "shell"]) expect(columns.ids.includes(id)).toBe(has);
    expect(screen.queryByText("Sudoers") !== null).toBe(has);
});
