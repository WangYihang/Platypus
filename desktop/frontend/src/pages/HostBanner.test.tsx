import { screen } from "@testing-library/react";
import { expect, it } from "vitest";

import type { Host } from "@/lib/api";
import { renderWithQueryClient } from "@/testing/renderWithQueryClient";

import { Banner } from "./HostView";

const host = { id: "h1", project_id: "p1", approval_status: "approved", last_seen_at: new Date().toISOString() } as Host;

it("warns while two agents share the host's identity, also when it is online", () => {
    renderWithQueryClient(<Banner host={{ ...host, duplicate_agent: true }} live canDecide={false} />);
    expect(screen.getByRole("alert")).toHaveTextContent("Two agents are running with this host’s identity");
});

// The server remembers the two for some minutes after both have stopped.
it("says that the host is offline beside the warning", () => {
    renderWithQueryClient(<Banner host={{ ...host, duplicate_agent: true }} live={false} canDecide={false} />);
    expect(screen.getByRole("alert")).toBeInTheDocument();
    expect(screen.getByText(/offline/i)).toBeInTheDocument();
});

it("says nothing about an ordinary online host", () => {
    const { container } = renderWithQueryClient(<Banner host={host} live canDecide={false} />);
    expect(container).toBeEmptyDOMElement();
});
