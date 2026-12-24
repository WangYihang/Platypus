# Transfers

Every upload and download has an entry in the drawer behind **Transfers**, at
the bottom right, and under *Activity › Transfers*. Both show how far it is
and have the same buttons.

A video or a PDF that you view in the browser is read in parts, and so is a
file when a download program asks for one range of bytes. These reads are not
in the list of transfers. The activity log has them as `download.file`, with
the first range: one entry for each file and reader in 5 minutes, however many
parts are read. The browser reads a video or a PDF by a link; the reader is the
user who opened the file.

The activity log also has what is not in the list: files written with
`PUT …/fs/write`, as `upload.file`, and reads that the host refused, with the
reason.

![The transfers of a project: an upload that waits for its file with the buttons Choose file and Cancel, one that waits for its owner, a failed one that can be started again, and two that are done](screenshots/transfers.webp)

## Uploads that go on

An upload of more than 8 MiB from the *Files* page is sent in parts. The host
keeps the parts beside the target, and the file gets its name only when all of
it is there and its checksum is right. Until then an existing file with that
name stays as it is.

Before an upload replaces a file, the page asks. If the name is a symbolic
link, it says so and names the file that the link leads to: that one is
replaced, and the link stays. A link that leads to no file is an error.
Naming the file needs an updated agent.

Uploads in parts need an updated agent. With an older one, and for smaller files, an
upload that breaks off has to start again.

| The entry says | What it means | What you can do |
| --- | --- | --- |
| Paused | You paused it. The part under way was still sent. | **Continue** |
| Waiting for the connection, or for the host | It tries again by itself, at least every 30 seconds. | **Try now** |
| Choose the file again to continue | Its page was closed or reloaded. | **Choose file** |
| All is sent, but not yet in its place | Only the last step is missing. | **Finish** |
| Waiting for its owner | Another user started it, and their page is closed. | Only **Cancel** |
| The file on the host changed meanwhile | Somebody wrote to the target after the upload began. | **Replace** |

A browser cannot open a file again by itself after a reload, so you choose it
once more. The page compares it with what was sent, and then sends only the
rest. Another file, or one that has changed, is refused. The comparison needs
HTTPS.

An upload without new parts is kept until the date in its entry, 7 days unless
an admin set *Unfinished upload retention* to another time; then it is
canceled. **Cancel** ends it at once. Either way its parts are deleted
from the host.

A failed or canceled upload of your own has **Start again**: it asks for the
file and sends it from the beginning, to the same path.

## Downloads that go on

A download with the [Go client](https://github.com/WangYihang/Platypus/blob/main/sdk/go/README.md)
goes on after a broken connection, and stays one entry in the list. A download
in the browser starts again. A program of your own does it like this:

1. Keep the header `X-Transfer-Id` of the first answer.
2. When the connection breaks, ask for the same file again, with that header and
   `Range: bytes=N-`, where `N` is the number of bytes you have. The answer is
   206 and has the rest.

The server compares size and date of the file. If it changed, the answer is 409:
start again. It is also a 409 if somebody pressed **Cancel** while it ran. The date
of most hosts is exact to a second: a change of equal size within the same second
is not noticed. An archive of a folder cannot go on.

## On a phone

![The transfers drawer on a phone, with an upload that waits for its file](screenshots/transfers-phone.webp)

A phone stops the page while it is locked or shows another app. The upload
goes on when you come back to the page.
