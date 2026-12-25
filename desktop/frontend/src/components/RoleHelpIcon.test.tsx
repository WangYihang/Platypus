import { expect, it } from "vitest";
import { render, screen } from "@testing-library/react";

import RoleHelpIcon from "./RoleHelpIcon";

it("explains each role, to the eye and to a screen reader", () => {
    const role = (slug: string, name: string, description: string) => ({ slug, name, description, assignable: true, displays: false, enrolls: false });
    render(<RoleHelpIcon roles={[role("viewer", "Viewer", "Read-only."), role("ops", "Ops", "")]} />);
    const icon = screen.getByRole("button", { name: /role descriptions/i });
    expect(icon).toHaveAttribute("title", "Viewer: Read-only.\nOps: no description");
});
