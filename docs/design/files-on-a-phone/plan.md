# Files and forms on a phone (#697)

**Status: points 4 (long press) and 5 (log search) are fixed. Points 1 to 3 are proposed here.**

| A file open for editing | Back to the list with changes | The x of a dialog with text |
|---|---|---|
| ![](1-file-390.png) | ![](2-question-390.png) | ![](3-dialog-390.png) |

The pictures are the real web UI on the demo's data, at 390 px. `ui-prototype.patch` is the code behind them; it can be deleted.

## The rule for unsaved text (1 and 3)

- **Nothing typed:** everything closes at once, as today. Text typed and taken back counts as nothing.
- **A tap outside a dialog with text does nothing.** On a phone that tap mostly puts the keyboard away; a question each time would annoy.
- **x, Escape, Back, a menu item, another file, another folder and the way back to the list ask**, always the same question: 放弃 or 继续编辑. A reload asks in the browser's own words.
- **取消 in a dialog closes at once.** The button says what it does, so a question would only repeat it.

## How

- `lib/unsaved.ts` keeps what is unsaved now. `useUnsaved(on)` adds to it, `discardFirst(then)` asks if needed and goes on.
- `LeaveGuard` moves to the root, once: the router allows one blocker at a time, and a dialog can be open over a form. It has the question, the blocker and the warning on reload. The three pages that have a guard of their own call `useUnsaved` instead.
- `ui/dialog.tsx` finds typed text by comparing its fields with what they had first, so no dialog changes. Search fields and checkboxes do not count.
- The script form and the file editor call `useUnsaved`. A host that goes on in its tab does not ask, as nothing is lost.
- While a file has changes, the editor stays on it: ticking a row or opening its menu does not replace it. Only opening another file asks.

## Files (2)

- Below 768 px an open file covers the whole screen. The arrow leads back to the same place in the list. Ticking a file does not open it there.
- One bar, not the two of the pictures: the arrow (文件列表 for screen readers) and the name of the file on the left, 未保存 and 保存 on the right. A long name is cut before its ending.
- On a phone the text is 16 px, or iPhones zoom in, and long lines wrap. A computer keeps the split.
- A failed save shows above the text in two lines at most, with 重试; the text keeps the rest of the screen.
- File rows are 40 px for a finger, also with the compact density. With a mouse they stay as they are.

## Tests

Vitest, without sleeps: the rule for a dialog (untouched, typed, taken back; outside, x, Escape, 取消); the guard (menu, Back, two forms at once, a host in a tab); the file browser (another file, folder, tick, failed save). One e2e test on a phone: edit, back, keep, save.
