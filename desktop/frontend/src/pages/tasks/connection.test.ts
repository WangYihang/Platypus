import { describe, expect, it } from "vitest";

import type { ConnectionCheck } from "@/lib/api";

import { brokenAddresses, connectionSentence } from "./connection";

const found = (...addresses: [string, ConnectionCheck["addresses"][number]["result"], string?][]): ConnectionCheck => ({
    lookup_ms: 1,
    addresses: addresses.map(([address, result, detail]) => ({ address, result, detail, ms: 12 })),
});

const withCertificate = (problems: ("expired" | "untrusted")[]): ConnectionCheck => ({
    ...found(["10.0.3.7", "open"]),
    tls: {
        address: "10.0.3.7",
        ms: 3,
        certificate: { subject: "db", issuer: "ca", not_before_unix: 1_700_000_000, not_after_unix: 1_800_000_000, problems },
    },
});

describe("what a connection check found", () => {
    it.each([
        ["", found(["10.0.3.7", "open"]), "A connection to 10.0.3.7 works. It took 12 ms."],
        ["name_not_found", found(), "The name does not exist for this host"],
        ["connection_refused", found(["10.0.3.7", "timeout"], ["10.0.3.8", "connection_refused"]), "10.0.3.8 refuses the connection."],
        ["timeout", found(["10.0.3.7", "timeout"], ["fd00::7", "timeout"]), "No answer from 10.0.3.7 and fd00::7 within 5s."],
        ["unreachable", found(["fd00::7", "unreachable", "network is unreachable"]), "There is no way to fd00::7: network is unreachable."],
        ["", withCertificate([]), "with a valid certificate until 15 January 2027."],
        ["certificate", withCertificate(["expired", "untrusted"]), "the certificate expired on 15 January 2027."],
        ["tls_failed", { ...found(["10.0.3.7", "open"]), tls: { address: "10.0.3.7", ms: 1, error: "not_tls" as const } }, "does not start with TLS"],
    ])("says what %s means", (code, check, words) => {
        expect(connectionSentence(check, code)).toContain(words);
    });

    it("warns of addresses that fail beside one that works, but not of missing IPv6", () => {
        expect(brokenAddresses(found(["10.0.3.7", "open"], ["10.0.3.8", "timeout"], ["fd00::7", "unreachable"]))).toBe("10.0.3.8");
        expect(brokenAddresses(found(["10.0.3.8", "timeout"]))).toBe("");
    });
});
