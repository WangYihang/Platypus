# Downloads of plugins (#577)

**Status: accepted by the owner on 2027-01-01, and built.** The page of a plugin shows how often servers downloaded it, from 20 downloads on. The database exists; nobody counts
until the owner has stored the key. [website.md](website.md) has the steps.

**Nobody is asked**, because no server sends anything for it: a server that installs a plugin fetches it from the website anyway. The list of plugins says so in a section of its own, at `/plugins/#downloads`, as soon as somebody counts. This is apart from the [usage statistics](usage-statistics.md) that servers may share (#576).

**Cloudflare counts already, so we only read.** Its [analytics](https://developers.cloudflare.com/analytics/graphql-api/limits/) have the number of requests for each file, for at least 31 days, on the free plan too. Once a day a job reads yesterday's
numbers and keeps plugin, version, day and number for good. The download itself does not change at all, so a fault of the counter can neither stop nor slow it. If the job fails, it catches up within the 31 days.

A look at the figures of `overflow.host` on 2027-01-01, by file and program, without addresses:

| Since the first request on 28 December | |
|---|---|
| Requests for the code of the two plugins | 69 |
| of these from the builds of our own website (`platypus-website`) | 69 |
| from servers | **0** |

So **the number would be 0 today**, and a counter that does not leave out our builds would show about 35 for each plugin.

| | Read Cloudflare's figures: **chosen** | A Worker in front of the files, as #577 says |
|---|---|---|
| Download | as today | each goes through the Worker first |
| If the counter fails | the number is late | can be caught in the code |
| A flood | the files are [free and without a limit](https://developers.cloudflare.com/workers/static-assets/billing-and-limitations/) | each request for a file is one of the Worker, and costs money beyond 10 million a month |
| Delay | none | some, not measured |
| Cost | 0, one question a day | 0 at today's numbers, one request for each download |
| To look after | a job once a day | code in the way of every download |
| Exact | yes at today's numbers. With many requests Cloudflare [estimates from a sample](https://developers.cloudflare.com/analytics/graphql-api/sampling/); a question for 30 days at once was sampled already, for single days not. The job notes when it was | always |

The account is on the paid plan. On the free one, a flood could also stop the installation of plugins with a Worker in front.

**What one download is:** one `GET` of the `.wasm` file, answered with 200. The manifest and the signature are not counted. Counted are only requests whose program calls itself `Go-http-client`, as our servers do.
That leaves out the builds of the website, which call themselves `platypus-website`, browsers and most robots. The name of the program is used in the question and not kept. It can be faked, and repeated downloads cannot be told from each other without looking at addresses, which we do not.

**If a build or a test of ours fetches a package with Go's client**, it is counted as a server, and nothing tells the two apart afterwards: not the day, not the number. With two plugins and a build a day that would be 30 invented downloads
a month for each, and it would pass the minimum of 20 by itself. So whatever of ours fetches from the website gives a name of its own, and tests use a local address, as they do today. If it happens, the days in question have to be deleted by hand
from `downloads`; they leave a gap, as the rest cannot be told. The other way round, if the server ever gives itself a name, the count falls to 0; a test of the website fails then, so that `downloads.ts` is changed with it. Other programs
written in Go, such as a mirror, are counted too.

**Why "downloads" and never "installations":** a server keeps a version and can install it on many hosts. It also fetches it when somebody only opens the installation to read the permissions. A new version counts again. A copy of the directory in
a company's network counts once or not at all.

**Not one Worker and not one database with the receiver of the usage statistics.** That one takes messages from anybody. The job has a key that can read the analytics, which include visitors' addresses. A hole in the one must not
lead to the other, and two subjects that we promise to keep apart should be apart. The job goes into the Worker of the website, whose daily run starts the build already: first count, then build, and build also if counting fails.
It needs a small D1 database, and a key that may only read the analytics of this domain. The build reads the totals at `/plugins/downloads.json`, or takes the last copy in the repository. That address has only the plugins with 20 or more.

**The answer there is kept for an hour**, so that a flood does not read the database each time; each request still counts for the Worker. The count drops the copy, but only in the data centre where it ran. Another one can keep a copy from before the count for up to an hour,
and the build may ask just there. At worst the website then shows **the numbers of the day before**, until the next daily build. A fault is not kept.

**The plugin's page** shows the sum of all versions from 20 downloads on, with the day since when. Below that it shows nothing, not even "fewer than 20": a small number says nothing about a plugin and looks like a judgement.
Built-in plugins have no number, as nobody downloads them. The list of plugins is not sorted by it.

*Rejected:* counting in the server, which would be a message nobody agreed to; Analytics Engine, which forgets after three months; GitHub's numbers, as servers do not fetch from there.

**For the owner or a lawyer:** the privacy notice has to name the analytics of Cloudflare for the whole website. They exist today already, without any of this.
