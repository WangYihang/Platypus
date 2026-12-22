import { useLayoutEffect } from "react";
import { describe, expect, it } from "vitest";
import { act, render, screen } from "@testing-library/react";
import { RouterProvider, createMemoryRouter } from "react-router-dom";

import Redirect from "./Redirect";

// open mounts a page that forwards to its first tab. clicked runs when the
// redirect is on the page and has not acted yet.
function open(clicked = () => {}) {
    function Forward() {
        useLayoutEffect(clicked, []);
        return <Redirect to="/activity/sessions" />;
    }
    const router = createMemoryRouter(
        [
            { path: "/hosts", element: "hosts" },
            { path: "/projects", element: "projects" },
            { path: "/activity", element: <Forward /> },
            { path: "/activity/sessions", element: "sessions" },
        ],
        { initialEntries: ["/hosts"] },
    );
    render(<RouterProvider router={router} />);
    return router;
}

describe("Redirect", () => {
    it("opens the other page in place of its own address", async () => {
        const router = open();
        await act(() => router.navigate("/activity?q=1#a"));
        expect(screen.getByText("sessions")).toBeVisible();
        expect(router.state.location).toMatchObject({ search: "?q=1", hash: "#a" });
        await act(() => router.navigate(-1));
        expect(screen.getByText("hosts")).toBeVisible();
    });

    it("does not take back a user who has gone on to another page", async () => {
        const router = open(() => void router.navigate("/projects"));
        await act(() => router.navigate("/activity"));
        expect(screen.getByText("projects")).toBeVisible();
        expect(router.state.location.pathname).toBe("/projects");
    });
});
