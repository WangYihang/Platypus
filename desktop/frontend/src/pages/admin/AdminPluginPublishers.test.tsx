import { describe, expect, it, vi } from "vitest";
import { screen, waitFor } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter } from "react-router-dom";

import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const listSettings = vi.fn();
const updateSetting = vi.fn();
vi.mock("@/lib/api", () => ({
    listSettings: (...a: unknown[]) => listSettings(...a),
    updateSetting: (...a: unknown[]) => updateSetting(...a),
}));

const listPluginPublishers = vi.fn();
const trustPluginPublisher = vi.fn();
const untrustPluginPublisher = vi.fn();
vi.mock("@/lib/api/plugin_publishers", async (orig) => ({
    ...(await orig<typeof import("@/lib/api/plugin_publishers")>()),
    listPluginPublishers: (...a: unknown[]) => listPluginPublishers(...a),
    trustPluginPublisher: (...a: unknown[]) => trustPluginPublisher(...a),
    untrustPluginPublisher: (...a: unknown[]) => untrustPluginPublisher(...a),
}));

import AdminPluginPublishers from "./AdminPluginPublishers";
import { confirmWith } from "@/testing/dialogs";
import { nth } from "@/lib/list";

const PUB = "untrusted comment: minisign public key C5EEA69EB5A9A8A0\nRWTF7qaetamooN2dBV21sRsESKXr2LeGIVNziI8hD0M91PQB3qmlIc3I\n";

function setup() {
    listSettings.mockResolvedValue([
        {
            key: "plugins.allow_unknown_publishers",
            type: "bool",
            section: "plugins",
            label: "Allow unknown publishers",
            description: "Install plugins from unknown keys.",
            default: false,
            effective: false,
            source: "default",
        },
    ]);
    updateSetting.mockResolvedValue({});
    listPluginPublishers.mockResolvedValue({
        items: [
            { key_id: "aaaaaaaaaaaaaaaa", name: "Platypus", pubkey: "", status: "system" },
            { key_id: "c5eea69eb5a9a8a0", name: "", pubkey: "", status: "unknown", first_seen_by: "ada" },
            { key_id: "bbbbbbbbbbbbbbbb", name: "Acme", pubkey: "", status: "trusted" },
        ],
    });
    trustPluginPublisher.mockResolvedValue({ key_id: "c5eea69eb5a9a8a0", name: "Ada", status: "trusted" });
    untrustPluginPublisher.mockResolvedValue(undefined);
    renderWithQueryClient(
        <MemoryRouter>
            <AdminPluginPublishers />
        </MemoryRouter>,
    );
}

describe("<AdminPluginPublishers>", () => {
    it("lists keys with their status and offers the matching action", async () => {
        setup();
        expect(await screen.findByTestId("publisher-c5eea69eb5a9a8a0")).toBeInTheDocument();
        expect(screen.getByTestId("trust-c5eea69eb5a9a8a0")).toBeInTheDocument();
        expect(screen.getByTestId("untrust-bbbbbbbbbbbbbbbb")).toBeInTheDocument();
        expect(screen.queryByTestId("trust-aaaaaaaaaaaaaaaa")).toBeNull();
        expect(screen.queryByTestId("untrust-aaaaaaaaaaaaaaaa")).toBeNull();
    });

    it("trusts a listed key only with its own public key", async () => {
        setup();
        await userEvent.click(await screen.findByTestId("trust-c5eea69eb5a9a8a0"));
        const save = screen.getByRole("button", { name: "Trust key" });
        expect(save).toBeDisabled();
        await userEvent.type(screen.getByLabelText(/public key/i), "RWQBAgMEBQYHCAkKCwwNDg8QERITFBUWFxgZGhscHR4fICEiIyQlJico");
        expect(screen.getByRole("alert")).toHaveTextContent(/not c5eea69eb5a9a8a0/);
        expect(save).toBeDisabled();
        await userEvent.clear(screen.getByLabelText(/public key/i));
        await userEvent.type(screen.getByLabelText(/public key/i), nth(PUB.split("\n"), 1));
        await userEvent.type(screen.getByLabelText(/^name/i), "Ada");
        await userEvent.click(save);
        await waitFor(() =>
            expect(trustPluginPublisher).toHaveBeenCalledWith("c5eea69eb5a9a8a0", PUB.split("\n")[1], "Ada"),
        );
    });

    it("untrusts after confirmation and toggles unknown publishers", async () => {
        setup();
        await userEvent.click(await screen.findByTestId("untrust-bbbbbbbbbbbbbbbb"));
        await confirmWith("Stop trusting");
        await waitFor(() => expect(untrustPluginPublisher).toHaveBeenCalledWith("bbbbbbbbbbbbbbbb"));

        const sw = await screen.findByTestId("allow-unknown-switch");
        await waitFor(() => expect(sw).toBeEnabled());
        await userEvent.click(sw);
        await waitFor(() => expect(updateSetting).toHaveBeenCalledWith("plugins.allow_unknown_publishers", true));
    });
});
