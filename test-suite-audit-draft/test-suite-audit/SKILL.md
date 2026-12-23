---
name: test-suite-audit
description: Audit a project's tests and make the suite small and fast without losing what it protects. Measures every suite, finds where the time goes, then says which tests to delete, merge, move to a cheaper level, speed up or run less often, and proves that nothing is lost. Use it whenever someone says the tests or CI are slow, asks "are these tests needed", "do we have too many tests", wants to clean up, trim or audit tests, complains about flaky tests or sleeps in tests, or asks what to run on each change, before a merge or nightly, even if they do not say "audit". Use it too when writing a new test or reviewing one in a change (section 9).
---

# Test suite audit

A test is worth its time if it would fail for a loss that somebody cares about, and nothing cheaper would. Everything else is cost: minutes on every run, and work on every refactoring. The numbers behind the rules here, and where the sources disagree, are in [references/sources.md](references/sources.md).

Work in this order. Changes that lose nothing usually save more time than deleting tests, and carry no risk, so do them first.

## 1. Measure

Guesses about slow tests are mostly wrong. Before you change anything:

- Run each suite **alone** on an idle machine. Write down the machine, the cores and whether caches were cold. Time cold and warm compilation apart from the tests.
- Get the time per file or package and the slowest 40 tests. Most runners have a report: `go test -json`, `pytest --durations=40`, `vitest --reporter=json`, `playwright --reporter=json`, `cargo test -- --report-time` (nightly).
- Compare the wall time with the sum of the test times and with CPU time. Wall time well above CPU time per core means waiting; one long package at the end means a poor order or no parallelism.
- Run the suite a second time. A test that is slow only once was compiling or filling a cache.
- Look at skipped tests. A test that is always skipped protects nothing, and its suite looks faster than it is.
- Run the suites the way the project does (race detector, databases, coverage), not only the quick way.

Put every slow place under one of these causes: compiling, set-up for each test, sleeping or waiting for a clock, waiting for a process, too much data, too little parallelism, one long test that all others wait for, the same thing tested at several levels, or simply many tests.

A test that reads the real machine (home directory, running processes, network) is slow on one computer and quick on another. Give it a small directory of its own: that is faster and tests more, because the content is known.

## 2. Read the history

- Which tests changed most often? Read a few of those commits. If the test changed while the behaviour stayed the same, it checks the code's shape, not its behaviour.
- Which were repaired as flaky? Search the log for *flaky, wait, timeout, race, steadier*.
- Which failed for a real bug? Search for *found by, caught by, regression*, and for tests that arrived together with a fix. Those are regression tests: protected, see section 5.

The log shows only what was committed. A test that failed on somebody's machine and was then satisfied leaves no trace. "Never failed" is a reason to look, never a reason to delete.

## 3. Ask of each expensive or doubtful test

1. What would a user, an attacker or the owner of the data lose if this broke? If there is no answer, it is a candidate.
2. Has it ever found that?
3. Does a cheaper test fail for the same mistake? Make the mistake and see; do not judge by the names.
4. Does it break when the behaviour stays the same (exact calls, private names, whole snapshots, a copy of a list that is in the code)?
5. Is its cost in what it checks or only in how it is set up?

## 4. Decide

| Decision | When |
| --- | --- |
| **Speed up** | The check is good, the cost is not in it. Always try this first. |
| **Merge** | Several tests repeat the same expensive set-up and differ in one input or one assertion. Keep a name for each case, so that a failure still says what broke. |
| **Push down** | A browser or whole-system test checks a rule that one function decides. Test the variants there; keep one path through the whole system. |
| **Run less often** | The check is needed but slow, and what it guards changes seldom: large data, every platform, real services, long waits. Say who sees it fail. A nightly run that nobody reads is a deletion. |
| **Delete** | It repeats the code (change detector), tests a library or the language, tests a removed feature, or another test fails for every mistake it would find. |

Ways to speed up that lose nothing:

- **Clocks.** Never sleep for a fixed time: wait for the condition, with a generous limit. Where the code itself waits, use a fake clock or make the interval a setting that tests shorten. To show that something does *not* happen, wait for a later event that proves it had its chance. That is quicker and stricter than a pause.
- **Set-up.** Build it once and share it if tests only read it; otherwise copy a finished one (a migrated database file, a template database). Log in once and reuse the session. Compile a helper binary or module once.
- **Repeats.** A suite that runs once per database, browser or platform repeats every test that does not depend on it. Run those once.
- **Parallelism.** Look at the tail first: one package or file that still runs when all others are done decides the time. Split it, or share its cases among the workers. Run independent tests at the same time. Tests that change globals, environment variables or shared ports are not independent: fix that first. Tests that wait gain the most; tests that compute gain only while there are free cores. Tests that measure time or memory must run alone.
- **Data.** Use the smallest amount that crosses the limit under test. Lower the limit in the test rather than write 100 000 rows.
- **Environment.** Give a test only what it uses: no simulated browser for plain functions, no database for a parser.
- **Compiling.** Keep caches between runs. Fewer test binaries and fewer heavy imports in small packages help more than fewer tests.
- **Build flags.** Look at how tests are built, not only at what they do. A race detector or sanitizer may spend most of its time in one large library (translated C code, an interpreter): keep it on for your code and turn it off there, after a deliberate race shows that yours is still found. Then run the whole suite: a library that shares generic code with yours can bring false alarms (in Go, one that uses `sync.Map`). Debug builds that work through megabytes may want a little optimisation, with their checks left on. Packages of one repository that each keep their own build folder compile the same libraries again and again.
- **Order.** Put fast checks first, start the longest package first, and stop early on a broken build.
- **Selection.** On each change run what the change can reach through the dependency graph, and everything before a merge.

After each change run the test several times, also under load and in random order: a test that became fast and unreliable is worse than before.

A flaky test: find the cause, or put it into a quarantine with an owner and a date. Retrying hides it, and the cause is sometimes a bug in the product.

## 5. Never cut without the owner

List these apart, ask, and wait for the answer, even if they look like duplicates:

- security: sign-in, permissions, signatures, sandboxes, validation of hostile input, secrets
- loss or corruption of data: writes, deletes, retention, backup and restore, concurrency around them
- migrations and upgrades, compatibility with older clients, files, protocols and APIs
- regressions of real bugs
- money, law and privacy

Speeding them up is allowed if the same check remains. Say so for each one.

Two tests of the same rule at two levels are often no duplicate here: one shows that the rule is right, the other that it is asked at all.

## 6. Prove that a cut loses nothing

Coverage alone does not prove it: it says that a line ran, not that anybody looked at the result. Do both of these for each group of cuts:

1. **Coverage** by package, before and after, with the same command. A line that is no longer covered needs a reason.
2. **Mutations.** Make five to ten small mistakes in the code that the test guarded: turn a condition round, drop a check, return early, move a limit by one, leave out a call. Run what remains. Each mistake that the old suite found must still be found. Use a tool if the project has one, on the changed code only. For a permission rule, remove the rule.

Undo every mutation and check that the tree is clean. If a mistake now gets through, keep the test, or write the cheaper one first.

For a change that only speeds a test up, make the mistake it guards against once and see it fail. A test whose wait was removed can pass because it no longer waits for anything.

## 7. Say what runs when

- **On every change** (about 2 minutes): formatting, lint, compile, and the tests the change can reach.
- **Before a merge** (about 10 minutes): all tests that protect behaviour, with the race detector and the real database, and the main paths in a browser.
- **Nightly or before a release**: every platform, large data, load, long waits, fuzzing, vulnerability scans.

Everything that can block a merge must be reliable. A change to a guarded area (migrations, protocol, sandbox) brings its nightly tests forward into its own merge.

## 8. Report

Lead with the time, then the proposal. Sort by minutes saved for the risk taken.

```
Baseline   <machine>: suite, cold / warm, number of tests
Causes     the five largest, in minutes
A  Done or safe      change, before -> after, how it was checked
B  To delete/merge   file, test, why, what still covers it, seconds saved
   Security etc.     the same list, apart, each waiting for a yes
C  What runs when    the three levels, with measured times
Not checked          what you could not run or prove
```

Give measured numbers only, and mark estimates. Report small savings honestly: deleting 200 quick tests may save a second, and is then a question of upkeep, not of time.

Do not delete until the owner has seen the list. Make each kind of change a commit of its own, with the times before and after, so that one can be taken back alone.

## 9. Write and review tests

Most flaky tests are flaky from the day they are written, so this is the cheapest place to stop them. Ask of each new test, your own first:

- **Did you see it fail?** Break the code once. A test that was never red may check nothing.
- **What does it wait for?** A condition with a generous limit, never a fixed time. The only fixed wait that is right is one that gives something forbidden time to happen; say so beside it.
- **Can it fail by chance?** To check that something is absent, look for a value that cannot occur by accident. A search for `ccc` in an answer with random ids is a false alarm waiting to happen: use a long, unmistakable marker, or look at the one field.
- **Whose content does it lean on?** Not "the fifth heading" of a real guide, the order of a menu, or a count of what others add to for good reasons. Give the test content of its own, or check the rule (every entry has a title) instead of the copy of a list.
- **What does it leave behind, and what does it find?** Data that another test made on the same server turns up in lists. Names must be harmless everywhere, and a test must pass alone and in any order.
- **Does everything end before the clean-up?** Background work that still writes while the database is closed and the folder deleted fails once in fifty runs. Stop it and wait for its end.
- **Is this the cheapest level?** What one function decides needs no browser and no server.
- **What does it cost?** Time it. More than a second needs a reason, more than ten a place in a later stage.
- **Will the failure explain itself?** Name, input, what came, what was expected.

In a review, treat a new fixed wait, a retry, a raised time limit or a changed expectation without a changed behaviour as a question to the author, not as a detail.
