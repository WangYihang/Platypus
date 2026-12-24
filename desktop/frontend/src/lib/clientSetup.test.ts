import { expect, it, vi } from "vitest";

const session = vi.hoisted(() => ({ serverURL: "" }));
vi.mock("./auth", () => ({ getSession: () => (session.serverURL ? session : null) }));

import { addressForClients, codeWithServer, loginCommand, pageAddress } from "./clientSetup";

it("names the address of the page in the command and the code", () => {
    expect(pageAddress()).toBe("http://127.0.0.1:7331");
    session.serverURL = "https://10.0.0.5:8443/";
    expect(loginCommand({ ca_pem: "PEM" })).toBe("platypus-cli login https://10.0.0.5:8443 --ca platypus-ca.pem");
    expect(codeWithServer("t1.ABC")).toBe("10.0.0.5:8443/t1.ABC");
    // An AI agent gets the address that the server is set up with.
    expect(addressForClients({ url: "https://platypus.example.com/" })).toBe("https://platypus.example.com");
    expect(addressForClients({ url: "" })).toBe("https://10.0.0.5:8443");
});
