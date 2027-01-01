# The receiver of the usage statistics

A Cloudflare Worker with a D1 database. It takes one small message a week from
each server whose administrator agreed, adds it to the totals of the week, and
does not keep it. The [design](../../docs/design/usage-statistics.md) says why it
is built this way. `internal/usage/fields.json` lists the fields and the limits of
what is published; server, receiver and website all read it.

`cd website && pnpm test` tests it without Cloudflare. To run it on your machine,
which needs no account:

```sh
cd website/receiver
npx wrangler d1 migrations apply DB --local
npx wrangler dev --local
```

## Publishing it

By the owner of the Cloudflare account, once *Steps left for the owner* in the
design are decided. Nothing in the repository does it.

1. `npx wrangler d1 create platypus-usage --jurisdiction eu`, and write the
   `database_id` it prints into `wrangler.jsonc`. The jurisdiction cannot be
   changed later.
2. `npx wrangler d1 migrations apply DB --remote`, then `npx wrangler deploy`. This
   also makes the address in `wrangler.jsonc`.
3. In Cloudflare, under the rules of the domain, limit the requests of one address
   to `platypus-usage.overflow.host` to 20 in 10 seconds. The Worker has its own
   limit, but a refused request still counts for the 100,000 a day that the free
   plan shares among all Workers of the account, the website included.
4. Fill in the gaps of the notice, `TO FILL IN` in `website/src/i18n/usage.*.yaml`.
   Then set `USAGE_ADDRESS` in `scripts/release.sh` to
   `https://platypus-usage.overflow.host`. Until then the website has no such page;
   a push to `main` publishes it. From the next release on, servers ask their
   administrators.

After a change of `fields.json`, publish the Worker **before** the release that
sends the new fields: it refuses a message it does not know. Older servers still
send the old one, so it has to take both for a while. Count up `format`:
administrators who agreed are then asked again.

## Reading the numbers

```sh
cd website
pnpm usage       # the last 4 weeks, also those with too few servers to be published
pnpm usage 12
```

These are exact numbers. Do not pass them on: with few servers, a rare value can
point to one of them.

## A spoilt week

Anyone can send invented messages, and nothing tells them from real ones. The
numbers of a week go away with:

```sh
npx wrangler d1 execute DB --remote --command "DELETE FROM totals WHERE week = '2027-01-04'"
```

The receiver answers with the old ones for up to an hour, and the website shows
them until its next build.

## Switching it off

Delete the Worker, or its address. Servers then try once a week, note that the
message did not arrive, and go on as before.
