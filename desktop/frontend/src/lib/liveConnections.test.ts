// @vitest-environment jsdom
import { expect, it } from "vitest";

import { foreignPage } from "./liveConnections";

it("names the server's address, but only for a page of another origin", () => {
    expect(foreignPage(window.location.origin + "/")).toBeNull();
    expect(foreignPage("https://ops.example.com:9443")).toContain("Open https://ops.example.com:9443 in a browser");
});
