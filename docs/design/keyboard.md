# Work without the mouse (#664)

**Status: built.** Pictures are of the web UI in Chinese, with made-up data.

![The shortcuts of the page, behind "?"](keyboard/overview-1440.webp)

![The row that has the keyboard](keyboard/row-1440.webp)

![Sections of the guides in the palette](keyboard/palette-1440.webp)

On a phone: [overview](keyboard/overview-390.webp), [row](keyboard/row-390.webp),
[palette](keyboard/palette-390.webp).

## One list

`desktop/frontend/src/lib/shortcuts/list.ts` has every shortcut. The handlers, the labels in
menus and titles, `aria-keyshortcuts` and the overview read it, and a test compares the
[guide](../keyboard.md) in both languages with it.

- `useShortcuts` handles keys wherever the focus is, and offers them in the overview while the
  component is there. A right that is missing is a handler that is missing.
- `useOffered` offers the keys that an element handles itself: a table, the map, the editor.
- A shortcut does nothing in a field, dialog, editor or terminal, unless the list gives it a
  `reach`.

## The keys

- **New folder is Alt+N.** Chrome, Edge and Firefox keep `Ctrl+N` and `Ctrl+Shift+N` for
  windows, and Safari `Cmd+N`. In the desktop app `Ctrl+N` works too: WebView2 has its own keys
  switched off there, and no menu of the app uses it.
- **Servers are Alt+1–9**, as before. `Ctrl` with a number, which browsers use for their tabs,
  is left to the desktop app.
- `/` and `?` go by the character, not by the place of the key, as they need Shift on many
  keyboards. The numbers go by the place, and so does `Alt+N` on a Mac, where Option types
  other characters.
- **`/` and `?` can be switched off** in the preferences (WCAG 2.1.4), as people who dictate
  can press them by accident. The other single keys act only on what has the focus, or are no
  characters.

## Lists

- The rows are one stop for Tab (roving `tabindex`), in tables that stay tables: a screen
  reader keeps its own keys for them. The controls in a row stay stops of their own.
- In a long list the row that gets the focus is drawn first (`useRowWindow.draw`). Its place
  is right only two frames later, when the rows around it are measured.
- When the row with the focus goes away, the one in its place gets it. If a dialog is open
  then, it gets it when the dialog closes. In the files, that is the folder one came out of,
  or the new name of a file.
- Cards on a phone and the grid of files have no arrows.

## The palette

The guides are loaded with the first search of two letters. They are a file of their own, the
one of Help, and stay out of the first load. At most six sections are shown, below the rest.
