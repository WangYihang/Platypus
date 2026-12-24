import { expect, it } from "vitest";

import { connectionOf } from "./ConnectionFields";

it("takes one address and port, and guesses TLS from the port until it is told", () => {
    const of = (target: string, tls: boolean | null = null) => connectionOf({ target, tls });
    expect(of("db.internal:5432")).toEqual({ address: "db.internal", port: 5432, tls: false });
    expect(of("[fd00::1]:443")).toEqual({ address: "fd00::1", port: 443, tls: true });
    expect(of("web:443", false)?.tls).toBe(false);
    for (const wrong of ["db.internal", "10.0.0.0/24:80", "db:80-90", "db:80,81", "db:0"]) expect(of(wrong)).toBeNull();
});
