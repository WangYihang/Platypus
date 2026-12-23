import { render, screen } from "@testing-library/react";
import { expect, it, vi } from "vitest";

import { Mounts } from "./Mounts";

vi.mock("../shared/PluginTable", () => ({ default: () => null }));

const plugin = { projectID: "p", hostID: "h", agentID: "a", pluginID: "x", active: true };

it.each([
    ["linux", true],
    ["darwin", false],
])("%s: fstab %s", (hostOS, has) => {
    render(<Mounts {...plugin} hostOS={hostOS} />);
    expect(screen.queryByText("fstab") !== null).toBe(has);
});
