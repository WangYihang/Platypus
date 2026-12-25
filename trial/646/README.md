# Trial for #646: a direct connection

Throwaway code, not part of the product and not built with it. What came of it
is in [the design note](../../docs/design/direct-connection.md). It copies
made-up bytes: it reads no file, runs no command and needs no root.

## Try it on real networks

Three programs from one file, with the same secret. Build it here, and for the
system of each machine:

```bash
CGO_ENABLED=0 GOOS=linux GOARCH=amd64 go build -o direct .   # or darwin, windows, arm64
export TRIAL_SECRET=some-long-words                           # on all three
```

1. **Relay**, on a machine that both others reach, such as the one of the
   server. Open TCP 7646, UDP 7646 and UDP 7647 there: `./direct relay -relay :7646`
2. **Host**, on a host behind NAT: `./direct host -relay RELAY:7646`
3. **Your computer**, from each network of interest (at home, over a phone, at
   work): `./direct home -relay RELAY:7646`

The third takes about a minute and ends by itself. It prints the kind of NAT on
both sides, how many of 5 tries went direct and how soon, and the speed of both
ways; no addresses. It copies 20 MiB through the relay and 100 MiB directly;
`-size` changes that. `-many` on host and computer tries harder with one hard
NAT, and opens 256 ports for it. Stop the first two with Ctrl+C, and close the
ports again.

Whoever has the secret can use the relay, and each side learns the addresses of
the other. The connection to the relay is not encrypted. So use it for the
test only.

## The laboratory

`lab/lab.py` builds networks of namespaces with nftables on one Linux, as root:
`lab/lab.py ./direct ./delay "keep+keep"`, with `delay` from `go build ./lab/delay`.
Without a name it runs all. `lab/extra.py` does speed, processor time, a mapping
that expires, a change of network and the end of a right. The names of the NATs:
`keep` has the same port outside as inside, `easy` another one for all targets,
`address` one for each address, `count` the next one for each target, `random`
any one for each target.

The IPv6 cases need a kernel with IPv6. The machine of the trial had none, so
they ran in QEMU without hardware help, with `JOBS=1`: their times are too long.
