# The receiver of the usage statistics

A Cloudflare Worker with a D1 database. It takes one small document a week from
each server whose administrator agreed, and answers with the totals. The
[design](../../docs/design/usage-statistics.md) says what is in a document, and
why it is built this way. `internal/usage/fields.json` lists the fields; server,
receiver and website all read it.

`cd website && pnpm test` tests it without Cloudflare. To run it on your machine,
which needs no account:

```sh
cd website/receiver
npx wrangler d1 migrations apply DB --local
npx wrangler dev --local --test-scheduled
```

## Publishing it

By the owner of the Cloudflare account, once the website has a domain and what is
under *Before the first release* in the design is decided:

1. `npx wrangler d1 create platypus-usage --jurisdiction eu`, and write the `database_id` it prints
   into `wrangler.jsonc`.
2. Write the domain into `routes` in `wrangler.jsonc`: the path `/api/usage` goes
   to this Worker, the rest to the website.
3. `npx wrangler d1 migrations apply DB --remote`, then `npx wrangler deploy`.
4. Set the domain in `internal/website/address.go` and `website/site.config.ts`.
   From the next release on, servers ask their administrators.

After a change of `fields.json`, publish the Worker **before** the release that
sends the new fields: it refuses a document it does not know. That goes for the
documents of older servers too, so it has to take both formats for a while. Count
up `format`: administrators who agreed are then asked again.

## A spoilt week

Anyone can send invented documents. The published numbers of a week go away with:

```sh
npx wrangler d1 execute DB --remote --command \
  "DELETE FROM documents WHERE week = '2027-01-04'; DELETE FROM totals WHERE week = '2027-01-04'"
```

The website shows the change after its next build.

## Restoring the database

Cloudflare can take the database back to any minute of the last 7 days on the
free plan, of the last 30 on the paid one. Documents that were deleted since come
back with it, and nothing says which. So restore only if you must, and then delete
the single documents; the totals are what matters:

```sh
npx wrangler d1 execute DB --remote --command "DELETE FROM documents"
```

The current week is then counted too low, and who stayed is wrong for 8 weeks.
