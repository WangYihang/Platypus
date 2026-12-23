import { describe, expect, it } from "vitest";
import { render, screen } from "@testing-library/react";
import { MemoryRouter } from "react-router-dom";

import Preferences from "./Preferences";

// The page says that its settings are only in this browser, and has the tabs Display,
// Terminal, Behaviour and Notifications.

function renderInRouter(ui: React.ReactElement) {
    return render(<MemoryRouter>{ui}</MemoryRouter>);
}

describe("<Preferences>", () => {
    it("renders a 'this browser only' scope hint in the page header", () => {
        renderInRouter(<Preferences />);
        expect(
            screen.getByText(/this browser only/i),
        ).toBeInTheDocument();
    });

    it("exposes Display, Terminal, Behaviour, and Notifications tabs", () => {
        renderInRouter(<Preferences />);
        expect(screen.getByRole("tab", { name: /display/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /^terminal$/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /behaviour/i })).toBeInTheDocument();
        expect(screen.getByRole("tab", { name: /notifications/i })).toBeInTheDocument();
    });
});
