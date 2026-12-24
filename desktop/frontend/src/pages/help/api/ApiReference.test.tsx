import { screen, within } from "@testing-library/react";
import userEvent from "@testing-library/user-event";
import { MemoryRouter, Route, Routes } from "react-router-dom";
import { afterEach, beforeEach, expect, it, vi } from "vitest";

import type { Spec } from "@/lib/apiReference";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

const op = { security: [{}], responses: { 200: { description: "OK", schema: { type: "object", properties: { id: { type: "string" } } } } } };
const spec = {
    tags: [{ name: "hosts", "x-title": "Hosts", description: "The hosts." }, { name: "alerts", "x-title": "Alerts", description: "The alerts." }],
    paths: {
        "/hosts": { get: { ...op, operationId: "list_hosts", summary: "List the hosts", tags: ["hosts"], "x-permissions": ["hosts:read"], "x-samples": [{ lang: "python", source: "client.hosts()" }] } },
        "/hosts/{hid}": { delete: { ...op, operationId: "delete_host", summary: "Delete a host", tags: ["hosts"], "x-session-only": true } },
        "/alerts": { get: { ...op, operationId: "list_alerts", summary: "List the alerts", tags: ["alerts"] } },
    },
    definitions: {},
} satisfies Spec;
const authJSON = vi.hoisted(() => vi.fn());
vi.mock("@/lib/auth", async (original) => ({ ...(await original<typeof import("@/lib/auth")>()), authJSON }));

import { Help } from "../HelpPage";

const scrolled = vi.fn();
beforeEach(() => {
    authJSON.mockImplementation((path: string) => Promise.resolve(path === "/swagger/doc.json" ? spec : { version: "v2.2.0" }));
    vi.spyOn(Element.prototype, "scrollIntoView").mockImplementation(function (this: Element) {
        scrolled(this.id || this.tagName);
    });
});
afterEach(() => vi.restoreAllMocks());

const open = (at: string) =>
    renderWithQueryClient(
        <MemoryRouter initialEntries={[at]}>
            <Routes>
                <Route path="/help/*" element={<Help groups={[]} pictures={{}} />} />
            </Routes>
        </MemoryRouter>,
    );

it("opens a group at the route, with what it needs and its example in the language chosen", async () => {
    open("/help/api-reference/hosts#delete_host");
    const route = within(await screen.findByRole("region", { name: "List the hosts" }));
    expect(scrolled).toHaveBeenLastCalledWith("delete_host");
    expect(await screen.findByText("The routes of this server, version v2.2.0")).toBeInTheDocument();
    expect(route.getByRole("link", { name: "hosts:read" })).toHaveAttribute("href", "/help/permissions");
    expect(route.getByText(/^curl -sS/)).toBeInTheDocument();
    await userEvent.click(route.getByRole("tab", { name: "Python" }));
    expect(route.getByText("client.hosts()")).toBeInTheDocument();
    expect(within(screen.getByRole("region", { name: "Delete a host" })).getByText(/access token cannot call it/)).toBeInTheDocument();
});

it("searches the routes, not the guides, and says when a group is not there", async () => {
    open("/help/api-reference/nothing");
    expect(await screen.findByText("This server has no such group of routes")).toBeInTheDocument();
    await userEvent.type(screen.getByPlaceholderText("Search the routes"), "alerts list");
    expect(await screen.findByRole("link", { name: /List the alerts/ })).toHaveAttribute("href", "/help/api-reference/alerts#list_alerts");
    expect(screen.queryByRole("link", { name: /List the hosts/ })).not.toBeInTheDocument();
});

it("does not read the description of the API for a guide", () => {
    open("/help/alerts");
    expect(authJSON).not.toHaveBeenCalledWith("/swagger/doc.json");
});
