import { useState } from "react";
import { describe, expect, it, vi } from "vitest";
import { render, screen } from "@testing-library/react";
import userEvent from "@testing-library/user-event";

import PluginSpecEditor, { PluginSpecDraft } from "./PluginSpecEditor";
import { MarketplacePlugin } from "../lib/api";

// PluginSpecEditor combines:
//   1. capability checkboxes (declared by the manifest, opt-in
//      grants — operator-authority-wins)
//   2. schema-driven config form (delegates to SchemaForm)
//
// The contract is:
//   - The editor is controlled (value + onChange).
//   - capability ticks update spec.granted_capabilities.
//   - config edits update spec.config_overrides as a delta.
//   - A field in the manifest's secret_fields is masked, and the form
//     says that its value is stored in clear.
//   - Plugins without a config block render only the capability
//     section — the form gracefully no-ops when schema is absent.

function harness({
    plugin,
    initial,
}: {
    plugin: MarketplacePlugin;
    initial: PluginSpecDraft;
}) {
    const onChange = vi.fn();
    function Wrapper() {
        const [v, setV] = useState<PluginSpecDraft>(initial);
        return (
            <PluginSpecEditor
                plugin={plugin}
                value={v}
                onChange={(next) => {
                    setV(next);
                    onChange(next);
                }}
            />
        );
    }
    render(<Wrapper />);
    return { onChange };
}

const baseManifest: MarketplacePlugin = {
    plugin_id: "com.example.syslog",
    version: "1.0.0",
    name: "Syslog",
    author: "Test",
    license: "Apache-2.0",
    homepage: "",
    description: "",
    latest_version: "1.0.0",
    publisher_key_id: "k",
    wasm_url: "",
    signature_url: "",
    wasm_sha256_hex: "",
    capabilities: ["net.dial", "log"],
    fetched_at_unix: 0,
    config_schema: {
        type: "object",
        properties: {
            destination: {
                type: "string",
                description: "Syslog destination URI",
            },
            auth_token: {
                type: "string",
                description: "Bearer token",
            },
            tls: {
                type: "boolean",
                default: true,
            },
        },
    },
    config_secret_fields: ["/auth_token"],
    config_schema_version: 1,
};

describe("<PluginSpecEditor>", () => {
    it("renders capability checkboxes for the manifest's declared set", () => {
        harness({
            plugin: baseManifest,
            initial: { plugin_id: "com.example.syslog" },
        });
        // Each declared family rendered as a row; granted defaults
        // to "off" — operators must explicitly grant.
        expect(screen.getByLabelText(/net\.dial/i)).not.toBeChecked();
        expect(screen.getByLabelText(/^log$/i)).not.toBeChecked();
    });

    it("ticking a capability adds it to granted_capabilities", async () => {
        const user = userEvent.setup();
        const { onChange } = harness({
            plugin: baseManifest,
            initial: { plugin_id: "com.example.syslog" },
        });
        await user.click(screen.getByLabelText(/net\.dial/i));
        const last = onChange.mock.calls[onChange.mock.calls.length - 1][0];
        expect(last.granted_capabilities).toEqual(["net.dial"]);
    });

    it("renders a schema-driven config form when the manifest has one", () => {
        harness({
            plugin: baseManifest,
            initial: { plugin_id: "com.example.syslog" },
        });
        expect(screen.getByLabelText(/Syslog destination URI/i)).toBeInTheDocument();
        expect(screen.getByLabelText(/Bearer token/i)).toHaveAttribute("type", "password");
        expect(screen.getByText(/stored and shown in clear/i)).toBeInTheDocument();
    });

    it("plugins without config_schema show only the capability section", () => {
        const noConfig: MarketplacePlugin = {
            ...baseManifest,
            config_schema: undefined,
            config_secret_fields: undefined,
            config_schema_version: undefined,
        };
        harness({
            plugin: noConfig,
            initial: { plugin_id: "com.example.syslog" },
        });
        // Capability section still renders.
        expect(screen.getByLabelText(/net\.dial/i)).toBeInTheDocument();
        // No config form fields.
        expect(
            screen.queryByLabelText(/Syslog destination/i),
        ).not.toBeInTheDocument();
    });

    it("saves the version of the schema with the configuration", async () => {
        const user = userEvent.setup();
        const { onChange } = harness({
            plugin: baseManifest,
            initial: { plugin_id: "com.example.syslog" },
        });
        await user.type(screen.getByLabelText(/Bearer token/i), "x");
        const last = onChange.mock.calls[onChange.mock.calls.length - 1][0];
        expect(last.config_overrides).toEqual({ auth_token: "x" });
        expect(last.schema_version).toBe(1);
    });
});
