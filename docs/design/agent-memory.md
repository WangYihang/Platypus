# Memory of the agent (#562)

**Status: proposal.** The agent uses 168 MB at most and 103 MB when nobody
works; the target is 100 MB at most. Almost all of it is plugins that are
loaded and never unloaded. Unloading them when idle, unloading them after the
check at installation, and an earlier garbage collection bring it to about
82 MB at most and 34 MB when nobody works.

## What it consists of

Measured like `scripts/task perf -- agent`: the real agent in a small container.
"At rest" is after a restart and one collection of everything, with 9 of the 25
plugins loaded. "New" is a minute after the first connect, with all 25.

| MB | At rest | New |
|---|---|---|
| The program itself | 22 | 22 |
| Machine code of the plugins | 11 | 28 |
| Go heap: memory of the plugins, what they left behind, and reserve | 64 | 113 |
| Rest: stacks and tables of Go and the engine | 5 | 6 |
| **Together** | **103** | **169** |

- **Each loaded plugin costs about 1 MB of machine code** (0.75 to 4) **and 2.1 MB for
  each instance**, more once it has worked. All 25 are alike in this.
- **Go keeps as much again in reserve.** It collects garbage when the heap has
  doubled. At rest about 30 MB of the heap are in use, and it may grow to 64.
- **Nothing is ever unloaded.** The pool keeps every instance until the agent
  stops. Installing a plugin loads it, to check it, and leaves it loaded.
  The agent stays at "new" until it restarts, and someone who opens every page
  of a host brings it back there.
- Caches are no part of it: without plugins 3 MB of heap are in use.

## What helps

| | At rest | A minute after the first connect | Highest | CPU, first connect |
|---|---|---|---|---|
| Today | 103 | 169 | 168 | 4.6 s |
| A. Collect garbage earlier (`GOGC=50`) | 83 | 135 | 133 | 5.1 s |
| B. Memory limit for Go (`GOMEMLIMIT=80MiB`) | 103 | 95 | 103 | **13.0 s** |
| C. Close idle instances, keep the machine code | 58 | 90 | 172 | 4.7 s |
| D. Unload idle plugins | 36 | 39 | 170 | 4.7 s |
| E. D, and unload after the check at installation | 36 | 36 | 104 | 7.0 s |
| **F. E and A** | **33** | **34** | **82** | 8.4 s |

MB, one run each. In C to F idle memory is also given back to the system.

What unloading costs: making an instance takes less than 1 ms, compiling a plugin
again about 100 ms of CPU (`sys-config-audit` 580 ms), on this machine. So the first
click on a page after a while is that much later. The hourly collection compiles
two plugins again, 0.4 s of CPU an hour, 0.01 % of a core. The first connect takes 2.5
seconds longer, once in the life of an agent.

## Proposal: F

1. **Unload a plugin nobody used for 5 minutes**: instances and machine code. The pool
   takes all its places first, so that no call can come in between. A plugin with a
   call, a stream, or an open process or connection is not idle.
2. **Unload after the check at installation.**
3. **`GOGC=50` in the agent**, unless the operator sets it. Without it the highest
   is 104 MB, just over the target.
4. **Give memory back** to the system once after unloading.

About 100 lines in `internal/agent/plugin`, nothing in the plugins or the
protocol. Tests: a call during unloading, a stream that outlives the limit, a plugin with an open
process, and memory after use in `perf -- agent`, which then also opens every page.

**Not proposed**

- **A cache of machine code on disk** would save the 100 ms. But the agent
  checks a plugin's signature each time it loads it, and the machine code has none:
  whoever can write that file would run code as the agent.
- **B, a memory limit:** near the limit Go collects without pause. The first connect took
  three times the CPU, and at rest nothing changed.
- **One runtime for all plugins:** each has its own memory limit and host functions, and
  they would have to be untangled. It saves little once idle ones are unloaded.

## Not measured

- A real host with many processes, logs and containers. The plugins then use more while
  they work, and the highest can be above 82 MB. Unloading gives that back too.
- Windows, macOS and ARM.
- Three newer plugins (hardware, network security, credential files), which are not in the
  bundle in the repository yet. By the numbers above they add about 3 MB each while loaded.
- F with 5 minutes: the runs used 20 seconds, to be short.

## Decisions

1. F, or D and E without the earlier collection (104 MB)? **F.**
2. 5 minutes until a plugin is unloaded? **Yes.** Longer keeps pages quick for longer; the
   hourly collection would still find them unloaded.
