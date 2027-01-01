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

It is published, since 2027-01-01, at https://platypus-usage.overflow.host. No
release sends to it yet. What was done, by the owner of the Cloudflare account:

1. **Done:** the database, with `npx wrangler d1 create platypus-usage --jurisdiction eu`.
   Its `database_id` is in `wrangler.jsonc`. The jurisdiction cannot be changed later.
2. **Done:** the tables, with `npx wrangler d1 migrations apply DB --remote`, and the
   Worker with its address, with `npx wrangler deploy`.
3. **Done:** a rule of the domain that limits one address to 20 requests in 10 seconds,
   for `platypus-usage.overflow.host` only. It is the only rule of this kind that the
   free plan of a domain allows, so another host cannot have one. It slows a steady
   stream, 51 of 70 requests in a test, but let 60 sent at the same moment pass.
   Behind it is the limit of the Worker itself.
4. **Not done:** fill in the gaps of the notice, `TO FILL IN` in
   `website/src/i18n/usage.*.yaml`. Then set `USAGE_ADDRESS` in `scripts/release.sh`
   to `https://platypus-usage.overflow.host`. Until then the website has no such page;
   a push to `main` publishes it. From the next release on, servers ask their
   administrators.

Requests that the rule refuses do not reach the Worker. The others are counted for
the account: 10 million a month are included in its plan, and more
[cost money](https://developers.cloudflare.com/workers/platform/pricing/).

### After a change

Nothing publishes it by itself, also not a push to `main`. Whoever has the account
does, in `website/receiver`, with the tests passed and the change in `main`:

```sh
npx wrangler d1 migrations apply DB --remote   # only with a new file in migrations/
npx wrangler deploy
curl https://platypus-usage.overflow.host      # has to answer with the totals
```

A published migration is never changed; a new one gets the next number. If the new
Worker is wrong, `npx wrangler rollback` brings back the one before, but not its tables.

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
