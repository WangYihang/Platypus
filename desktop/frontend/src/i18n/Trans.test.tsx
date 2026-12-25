import { render } from "@testing-library/react";
import { expect, it } from "vitest";

import i18n from "i18next";

import type { TextKey } from ".";
import Trans from "./Trans";

const parts = { b: <b className="x" />, time: <time>now</time> };

it.each([
    ["Run <b>it</b> <time/>.", 'Run <b class="x">it</b> <time>now</time>.'],
    ["<b>Seen <time/></b>, <b>{{n}}</b>", '<b class="x">Seen <time>now</time></b>, <b class="x">3</b>'],
    // A value is never markup, and an unknown tag is text.
    ["{{name}} in <b>{{name}}</b> <pid>", '&lt;b&gt;f&lt;/b&gt; in <b class="x">&lt;b&gt;f&lt;/b&gt;</b> &lt;pid&gt;'],
])("shows %s", (text, html) => {
    i18n.addResource("en-US", "common", "trans-test", text);
    const { container } = render(<Trans k={"common:trans-test" as TextKey} values={{ n: 3, name: "<b>f</b>" }} parts={parts} />);
    expect(container.innerHTML).toBe(html);
});

it("takes the plural form of its count", () => {
    i18n.addResources("en-US", "common", { "trans-n_one": "<b>{{count}}</b> host", "trans-n_other": "<b>{{count}}</b> hosts" });
    const { container } = render(<Trans k={"common:trans-n" as TextKey} values={{ count: 2 }} parts={parts} />);
    expect(container.textContent).toBe("2 hosts");
});
