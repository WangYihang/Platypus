import type { ComponentProps } from "react";
import { render } from "@testing-library/react";
import { expect, it } from "vitest";

import { HostLine } from "./lines";

type Data = NonNullable<ComponentProps<typeof HostLine>["data"]>;
const way = [{ x: 0, y: 0 }, { x: 40, y: 0 }];
const line = (data: Partial<Data>) => (
    <svg>
        <HostLine {...({ data: { from: "gw-01", way, whole: way, state: "online", busy: "quiet", title: "", ...data } } as ComponentProps<typeof HostLine>)} />
    </svg>
);

it("changes the colour slowly on the same way only: another one is a line of its own", () => {
    const { container, rerender } = render(line({ ns: 10e6 }));
    const path = () => container.querySelector(".line");
    const first = path();
    rerender(line({ ns: 400e6 }));
    expect(path()).toBe(first);
    rerender(line({ ns: 25e6, from: "gw-02" }));
    expect(path()).not.toBe(first);
});
