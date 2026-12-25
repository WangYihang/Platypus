# The big screen

The big screen shows a project in large numbers, for a display on a wall that nobody operates.
It takes turns between the map, the open alerts and the usage, 20 seconds each. The project, the
time, the hosts online and offline and the number of open alerts are always there.

[中文](zh/big-screen.md)

![The big screen with the map](screenshots/big-screen-map.webp)

- [Open it](#open-it)
- [A display on a wall](#a-display-on-a-wall)
- [What visitors can read](#what-visitors-can-read)
- [When something is wrong](#when-something-is-wrong)
- [Set up the display](#set-up-the-display)

## Open it

If you are signed in, click **Big screen** on the project overview. It shows only what you may see.

A view with nothing to say is left out: without open alerts there is none for them, and without a known
place no map. Moving the mouse pauses the turns and shows the buttons.

| Key | Does |
|---|---|
| `←` `→` | the view before or after |
| `Space` | pauses, for 10 minutes at the longest, or goes on |
| `Esc` | leaves |

## A display on a wall

A display does not sign in. It opens a link of its own, which can read the big screen of one project
and nothing else. To make one you need `projects:settings` and `hosts:read`:

1. Click **Add display** under *Settings → Displays*, and name the place where it is.
2. Choose whether it shows the **names of hosts**. This is off at first. Without them an alert has only
   the place, and the usage has only the number of hosts.
3. If the display always has the same address, enter it under **Only from these addresses**. This is the
   address that the server sees.
4. Copy the link. It is shown only once. Open it on the display, or make it the start page there.

The page takes the link out of the address bar at once and keeps it in the browser, so the display also
finds it after a restart. The list has the last use of each display, and a project has at most 20.
Making and removing one is in the activity.

A link has no fixed end. It stops working when

- somebody **removes** the display,
- whoever made it **may no longer change the project**, or their account or access ends. It does not come back
  if they get the access again. Whoever removes a member, lowers their role or limits their hosts is told before
  which displays go dark,
- the password of that person is reset, or they change it and also end their tokens and links, or a backup of the
  server is restored,
- it was **not used for 90 days**.

The display is then empty within about 15 seconds and says that it has no access any more. Make a new link for it.

## What visitors can read

- **Always:** the name of the project, the number of hosts, their cities on the map, the kind, severity and
  age of the worst alerts, and the average usage.
- **If you choose it:** names of hosts, with alerts and usage.
- **Never:** addresses, names of people, titles and texts of alerts, commands, files and notes. The server does
  not send them to the display.

Whoever has the link sees the same from anywhere, unless you limit the addresses. Treat it like a password.
The browser that opened a link keeps it, also after you sign out. To try one at your desk, use a private window.

![The usage with the names of hosts](screenshots/big-screen-usage.webp)

## When something is wrong

| The display shows | Meaning |
|---|---|
| a red bar with *No connection to the server since …* | The server has not answered for 45 seconds. The numbers below are old, and grey. The display goes on asking and recovers by itself |
| *This display no longer has access* | The link has ended, see above |
| *The page did not start* | The browser is too old. Those built into televisions often are. Use a small computer with a current browser |

After an update of the server the display loads the new page by itself within about a minute, and once every night too.

## Set up the display

- Start a current Chrome, Edge or Firefox in full screen (kiosk mode) with the link as its start page.
- Turn off the sleep of the computer. The page asks the browser to keep the display on, but this works only over HTTPS.
- The page moves by a few pixels every few minutes against burn-in. It is still better to turn the display off at night.
- The page cannot be shown in a frame of other software. Such software has to open the address itself.
