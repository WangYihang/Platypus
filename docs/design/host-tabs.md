# Several hosts at once (#681)

**Status: built, for a version after v2.6.0. The owner has not decided yet; the questions are at the end.**
A tab for each host, and two hosts side by side. Who works on one host at a time sees no difference.

| Picture | 1440 | 1920 | 390 |
|---|---|---|---|
| Tabs | ![](img-tabs/tabs-1440.webp) | ![](img-tabs/tabs-1920.webp) | ![](img-tabs/tabs-390.webp) |
| Side by side | ![](img-tabs/side-by-side-1440.webp) | ![](img-tabs/side-by-side-1920.webp) | none, see 6 |
| Open from the list | ![](img-tabs/from-list-1440.webp) | | |
| Open from the palette | ![](img-tabs/from-palette-1440.webp) | | |
| Open from an alert | ![](img-tabs/from-alert-1440.webp) | | |
| Menu of a tab | ![](img-tabs/menu-1440.webp) | | |
| Keep the open host | | | ![](img-tabs/keep-390.webp) |

The pictures show the browser demo in Chinese, which has made-up hosts.

## 1. How tabs begin

There is no row of tabs until somebody asks for one:

- **List:** select hosts, then *Open*.
- **`Ctrl+K`:** search a host, then *Open in a tab*.
- **The open host:** *Keep … in a tab*, in the menu beside its name or in `Ctrl+K`.

From then on every host that is opened gets a tab, also from an alert or a link, or goes to the one it has. A host has one tab at most.
Closing the last tab removes the row; the page stays.

The row is below the pages of the project and stays there on the other pages of the server, so that the hosts are one click away.

## 2. What a tab keeps

| | In another tab | After a reload |
|---|---|---|
| Page, and the filters that are in the address | kept | kept |
| Scroll position, other filters, folded parts, typed text | kept for the last 10 | lost |
| Order of the tabs, the pair side by side | kept | kept |
| Terminal in front in the panel | comes back, if it still runs | as today |
| Remote desktop | stays connected | ends, as today |
| Unsaved text in the file editor | kept, and the browser asks before a reload | lost, after that question |

**One terminal panel for all tabs**, as today: a shell is often compared with the page of another host. A tab only brings its last terminal to the front.

## 3. The address

It is that of the host in front, as before. A link to a colleague opens that one host, without tabs. The tabs belong to one window of
the browser, one server and one user (`sessionStorage`): a second window has its own, and closing the window ends them.
Back and Forward go through the hosts as they were shown.

## 4. What it costs

A hidden page stays in the document but has no effects (React `Activity`): no polling and no connection. When it is shown, what is
too old is read again. Only a page with a connected remote desktop or unsaved text goes on, and that one does not poll either.
The last 10 pages stay loaded. An older tab reads its page again. After a reload only the tab in front is loaded.

Measured in Chromium with the made-up hosts of the e2e suite, after garbage collection:

| JavaScript memory | One host | 20 hosts one after the other, no tabs | 10 tabs | 20 tabs |
|---|---|---|---|---|
| All on *Info* | 15 MB | 17 MB | 42 MB | 36 MB |
| All on *Services* | 15 MB | 18 MB | 38 MB | 37 MB |
| All on *Usage*, the heaviest: seven charts | 35 MB | 41 MB | 234 MB | 152 MB |

With 20 tabs, 10 pages are loaded, as many as with 10. That *Usage* took less then is only because the script went on before some charts were drawn.
Reckon with about 3 MB for a tab and 20 MB for one with charts: 240 MB at worst.

| Requests in 60 s | No tabs | 20 tabs |
|---|---|---|
| *Info* | 38 | 40 |
| *Services* | 32 | 35 |
| *Usage* | 30 | 34 |

None was about a hidden host. The tabs add two a minute for each project, for their signs; the rest varies by when the minute begins.

## 5. Signs on a tab

- A ring: the host is offline. A number: its open alerts, in the colour of the worst. Both have a text for screen readers and on hover.
- The name of the project, once the tabs are of several.

| Something happens | What the tab does |
|---|---|
| The host goes offline | It gets the ring. The page shows the last data, as today |
| The server stops, and its hosts wait to connect again | No ring: they are not offline. The page says so |
| I remove or archive the host | Its tab goes, and cannot be reopened |
| Somebody else removes it | The tab stays, and its page says that the host is gone |
| My access to a project ends | Its tabs go, also from the closed ones, once the list of projects is read again |
| I change the project | The tabs stay: comparing hosts of two projects is a reason for them |
| Another user signs in, or another server is chosen | Each has tabs of their own |

## 6. Side by side

*Show side by side* puts the open host on the left and another tab on the right, for windows of at least 1280 px.
In a narrower window, and on a phone, the host in front is shown alone; the pair comes back when there is room.

- One menu of pages for both: choosing *Usage* shows it for both. Filters stay those of each host. The time range of *Usage* is common.
- The address and the shortcuts follow the side that is used. That adds no step to Back.
- The line between them sets the widths, from 30 to 70 percent, also with `←` and `→`. A double click makes them equal. The browser remembers it.
- Going to a third tab hides the pair, and going back to one of the two shows it again.

**Limits.** The scales of load and network fit each host, so compare their numbers and not their heights; CPU, memory and disks go to 100% on both.
Both sides have parts of the same name, such as *CPU*. For screen readers each side is a region with the name of its host.

## 7. Phone

The row scrolls sideways and keeps the tab in front in view. Without a right click, tabs are closed with their button and kept from the menu of the host.

## 8. Keyboard

`Alt+PageUp` and `Alt+PageDown` go to the previous and next tab, `Alt+W` closes it. Browsers keep `Ctrl+Tab` and `Ctrl+W` for themselves.
They do nothing in a terminal or while a dialog is open. The tabs are links in a named navigation, so `Tab` and `Enter` work. `Ctrl+K` lists the open tabs first,
and closes, reopens and pairs them.

## 9. Not built

- A sign for every offline host: the list that is read has the latest 100 of a project. One that has been away longer may have no ring.
- Three or more hosts side by side, or different pages on the two sides.
- Tabs on more than one device.

## Questions for the owner

1. **Should tabs begin by themselves with the second host?** Recommended: no. The issue asks that who uses one host at a time sees no change.
2. **Should a closed window bring its tabs back?** Recommended: no. Two windows would share them and change each other's.
3. **Common scales for load and network side by side?** Recommended: later, if somebody misses them. Both charts have to wait for each other's data then.
4. **Is 10 loaded pages right?** Fewer saves memory with charts; more keeps the scroll position of more tabs.
