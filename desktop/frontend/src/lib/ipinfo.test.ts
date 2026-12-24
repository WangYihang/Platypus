import { describe, expect, it } from "vitest";

import { countryFlag, ipAttribution, publicAddress } from "./ipinfo";

describe("ipAttribution", () => {
    const text = (info: object) => ipAttribution({ ip: "192.0.2.1", ...info }).text;

    it("is the place, then the ISP", () => {
        expect(ipAttribution({ ip: "192.0.2.1", country: "中国", province: "福建省", city: "福州市", isp: "中国电信" })).toEqual({
            place: "中国 · 福建省 · 福州市",
            isp: "中国电信",
            text: "中国 · 福建省 · 福州市 · 中国电信",
        });
    });

    it("leaves out what is not known", () => {
        expect(text({ country: "中国", city: "福州市" })).toBe("中国 · 福州市");
        expect(text({ country: "日本", province: "", city: "", isp: "" })).toBe("日本");
        expect(text({ isp: "中国电信" })).toBe("中国电信");
        expect(text({ is_private: true })).toBe("");
        expect(ipAttribution(undefined)).toEqual({ place: "", isp: "", text: "" });
    });

    it("says nothing twice", () => {
        expect(text({ country: "中国", province: "北京市", city: "北京市", isp: "电信" })).toBe("中国 · 北京市 · 电信");
        expect(text({ country: "Google", isp: "Google" })).toBe("Google");
        expect(text({ country: "日本", province: "东京", isp: "东京" })).toBe("日本 · 东京");
    });
});

describe("publicAddress", () => {
    it("is what the agent found out, IPv4 first, else where the link comes from", () => {
        const egress_ip = "198.51.100.1";
        expect(publicAddress({ public_ipv4: "192.0.2.1", public_ipv6: "2001:db8::1", egress_ip })?.ip).toBe("192.0.2.1");
        expect(publicAddress({ public_ipv6: "2001:db8::1", egress_ip })?.ip).toBe("2001:db8::1");
        expect(publicAddress({ public_ip: "192.0.2.9", egress_ip })?.ip).toBe("192.0.2.9");
        expect(publicAddress({ egress_ip })?.ip).toBe(egress_ip);
    });

    it("is never a private one", () => {
        expect(publicAddress({ egress_ip: "10.0.0.1", egress_ip_info: { ip: "10.0.0.1", is_private: true } })).toBeUndefined();
        expect(publicAddress({ egress_ip: "::1", egress_ip_info: { ip: "::1", is_loopback: true } })).toBeUndefined();
        expect(publicAddress({})).toBeUndefined();
    });
});

describe("countryFlag", () => {
    it("is the flag of the country's code", () => {
        expect(countryFlag("DE")).toBe("🇩🇪");
        expect(countryFlag("US")).toBe("🇺🇸");
    });

    it("is nothing without a code, or for what is none", () => {
        for (const code of [undefined, "", "0", "de", "D", "DEU", "德国"]) expect(countryFlag(code)).toBeUndefined();
    });
});
