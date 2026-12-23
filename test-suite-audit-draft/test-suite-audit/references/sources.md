# Sources

Read this to defend a rule or to weigh a disagreement. Quotes are from the pages linked.

## Size and level

- Google sorts tests by what they may use, not by length. Small: one process, no sleeping, no I/O. Medium: one machine, only localhost. Large: anything. Rough mix: 80 % narrow, 15 % integration, 5 % end to end. [Software Engineering at Google, ch. 11](https://abseil.io/resources/swe-book/html/ch11.html)
- "Even for integration tests, smaller is better", and "a handful of large tests is preferable to an enormous one". [ch. 14](https://abseil.io/resources/swe-book/html/ch14.html)
- When a high-level test fails and no lower one does, a lower one is missing or wrong. But: "If my high level tests are fast, reliable, and cheap to modify - then lower-level tests aren't needed." [Fowler, TestPyramid](https://martinfowler.com/bliki/TestPyramid.html)
- The commit suite "should run in no more than ten minutes" (Beck's rule of thumb); slower tests go into a later stage. [Fowler, UnitTest](https://martinfowler.com/bliki/UnitTest.html)

## Tests that cost more than they give

- "The ideal test is unchanging": it changes only when the requirements do. Test behaviours, not methods. Tests of calls are more brittle than tests of state. [Software Engineering at Google, ch. 12](https://abseil.io/resources/swe-book/html/ch12.html)
- Prefer the real implementation if it is "fast, deterministic, and has simple dependencies"; a fake needs tests of its own. [ch. 13](https://abseil.io/resources/swe-book/html/ch13.html)
- A fake that records the real service once and replays it keeps early stages fast; the last stage uses the real one. [Fowler, SelfInitializingFake](https://martinfowler.com/bliki/SelfInitializingFake.html)
- Tests of implementation details break when you refactor and may pass when the program is broken. [Dodds](https://kentcdodds.com/blog/testing-implementation-details)
- Good properties compete: isolated, fast, deterministic, insensitive to structure, predictive. "Making tests more predictive of production behavior makes them slower." [Beck, Test Desiderata](https://testdesiderata.com/)

## Flaky tests

- Of 161 repairs with a known cause, 45 % were about not waiting properly; then came concurrency and the order of tests. 54 % of the first kind were repaired by waiting for a condition. 78 % of the tests were flaky from the day they were written. [Luo et al., FSE 2014](https://huang.isis.vanderbilt.edu/cs8395/paper/flakytest.pdf)
- "As you approach 1% flakiness, the tests begin to lose value." [Software Engineering at Google, ch. 11](https://abseil.io/resources/swe-book/html/ch11.html)
- Never use bare sleeps. Quarantine a flaky test, with a limit on how many or how long. [Fowler, nonDeterminism](https://martinfowler.com/articles/nonDeterminism.html)

## Choosing and removing tests

- Running a learned selection of tests per change halved the cost at Facebook and still reported over 99.9 % of faulty changes. The full set still ran later. [Machalica et al., 2018](https://arxiv.org/abs/1810.05286)
- "Very few of our tests ever fail, but those that do are generally closer to the code they test." [Memon et al., Google, 2017](https://research.google/pubs/taming-google-scale-continuous-testing/)
- Suites cut down automatically by coverage missed faults in up to 52.2 % of 1478 real failed builds, much worse than the usual measures predicted. So use coverage to find candidates, not to approve a cut. [Shi et al., ISSTA 2018](https://mir.cs.illinois.edu/gyori/pubs/issta18.pdf)
- With the size of the suite held equal, coverage says little about how many faults it finds. [Inozemtseva and Holmes, ICSE 2014](https://cs.ubc.ca/~rtholmes/papers/icse_2014_inozemtseva.pdf)
- Small artificial mistakes are linked to real faults: for many real bugs, a mutant that nothing killed was there to be seen. [Petrović et al., 2021](https://arxiv.org/abs/2103.07189) Mutate only the changed code, or it takes too long. [Google, 2021](https://research.google/pubs/practical-mutation-testing-at-scale-a-view-from-google/)

## Tools

- **Go.** The race detector costs 2 to 20 times the time and 5 to 10 times the memory ([docs](https://go.dev/doc/articles/race_detector)). Packages run in parallel by default, tests in a package only with `t.Parallel`. `-count=1` switches the result cache off ([cmd/go](https://pkg.go.dev/cmd/go)). `testing/synctest` gives a fake clock that jumps ahead when all goroutines wait. Network I/O, system calls and mutexes do not count as waiting, and `t.Run` and `t.Parallel` are not allowed inside; use `net.Pipe` ([docs](https://pkg.go.dev/testing/synctest)). Use a table when the logic is the same and separate tests when it is not ([wiki](https://go.dev/wiki/TestComments)).
- **Playwright.** Files run in parallel, tests in a file in order. A failure restarts the worker. In fully parallel mode `beforeAll` runs again for each test, so share costly set-up in a worker fixture ([docs](https://playwright.dev/docs/test-parallel)). Sign in once and reuse the state ([docs](https://playwright.dev/docs/auth)). Traces on every test are "very performance heavy" ([docs](https://playwright.dev/docs/best-practices)).
- **Vitest.** jsdom costs about 200 to 500 ms for each file, so keep plain functions in the node environment. `isolate: false` is faster, but files then share state ([docs](https://vitest.dev/guide/improving-performance)).

## Where the sources disagree

- **Pyramid or trophy.** Google and Fowler want most tests narrow. Dodds wants most of them at the integration level, as the best trade between confidence and cost. Fowler calls the argument moot, since both sides mean different things by "unit" ([2021](https://martinfowler.com/articles/2021-test-shapes.html)). What helps here: choose the cheapest level at which the mistake shows, and ignore the shape.
- **Real or mocked neighbours.** Dodds: "When you mock something you're removing all confidence in the integration." Fowler uses real neighbours where they are quick, and allows doubles for slow or unsteady ones.
- **Are slow tests a reason to delete?** Fowler doubts it: move them to a later stage first. The papers on reducing suites support the caution.
- **How much coverage.** Fowler expects the upper 80s or 90s and distrusts 100 %. Dodds sees little gain above about 70 %, a number he says he made up. Both use coverage only to find what is not tested.
- **Mix.** The same Google book says 80/15/5 in one chapter and 80/20 in another. Take it as a direction.
