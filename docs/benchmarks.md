# Benchmarks

The microbenchmarks behind the performance report ([issue #173](https://github.com/newoxanamerym/GoVex/issues/173)):
one command runs them, captures the metadata that makes runs comparable, and writes the
numbers to a file. Standard library only, as the report asks.

```sh
scripts/bench.sh
```

That runs, on `./pkg/...`:

```sh
go test -run '^$' -bench . -benchmem -benchtime 250ms -count 1 -cpu 1 ./pkg/...
```

The knobs, as environment variables:

| Variable | Default | What it does |
| --- | --- | --- |
| `BENCHTIME` | `250ms` | Time per benchmark. `1s` for steadier numbers. |
| `COUNT` | `1` | Passes per benchmark. `5` gives a median to read. |
| `CPU` | `1` | `-cpu` value; the report's runs are single-threaded. |
| `TASKSET` | unset | Pin to one Linux CPU (`TASKSET=2`), what the #173 router and styles runs did. |

In a container, with the repo mounted at `/gox`:

```sh
docker run --rm -v "$PWD":/gox -w /gox golang:1.27 scripts/bench.sh
```

The output file (`bench-<date>.txt`) starts with the run's metadata — date, `go version`,
OS/arch and CPU — because two runs are only comparable when their Go version and CPU match.
Compare runs with `benchstat`, or read the medians by hand:

```sh
go install golang.org/x/perf/cmd/benchstat@latest
benchstat bench-old.txt bench-new.txt
```

## What is measured

| Package | Benchmarks |
| --- | --- |
| `pkg/router` | `BenchmarkTreeMatch` (static, parameter, catch-all, miss) |
| `pkg/styles` | `BenchmarkStyleCompileClass` (inline, hover, responsive) |
| `pkg/flow` | `BenchmarkDerived3Value`, `BenchmarkSharedSetSameValue*`, `BenchmarkMutateNoOpWithEqual`, `BenchmarkValueFlowSetSync`, `BenchmarkReferenceFlowSet*` |
| `pkg/server` | `BenchmarkSSRRender`, `BenchmarkWSPatchRender` (10, 100, 1000 rows, with and without a head) |
| `pkg/runtime` | `BenchmarkValueToString`, `BenchmarkWriteClassAndStyle` |

The current numbers, and the before/after comparisons around the optimizations that
motivated them, live in issue #173 rather than here: measured numbers in a document go
stale, the command to remeasure them does not.

## Reading a run

`ns/op` is the time per operation, `B/op` the bytes allocated per operation and
`allocs/op` the number of allocations. Allocation counts are usually the more stable
signal on a busy machine: timing varies with the neighbours a shared CPU has, while
`0 B/op, 0 allocs/op` is the same on every run. When timing matters, pin one CPU
(`TASKSET=…`), take several passes (`COUNT=5`) and compare medians, and compare columns
of one machine's run rather than absolute numbers across machines — the same caveats the
#173 measurements carry.

What is left to look at, from the #173 results: parameter and catch-all routes still
allocate (the parameter map is the next place to profile before changing the router
API), warm responsive style compilation is around 2 µs, and `Flow` reference writes
allocate per subscriber — candidates for the next optimization pass, each with a
benchmark here to hold it to account.

## Build and hot-reload

`scripts/bench.sh` also times clean `govex build` (no `.gox/` or `go.work`) and `govex dev` hot-reload on `examples/studio` via `scripts/dev_bench` (waits for `#gox-root[data-gox-state="connected"]`, edits `core/pages/Home.gox`, and polls headless Chromium/Edge via CDP, falling back to `GET /`). Knobs: `SKIP_DEV=1`, `DEV_RUNS=5`, `BENCH_EXAMPLE=examples/studio`, `COLD_GOCACHE=1`, `DEV_MODE=auto|http`.

Measured on i5-13400F (16 CPUs), 31.7 GiB RAM, `windows/amd64`, `go1.27.5`, headless `msedge.exe`:

| Measurement | Median | Conditions | Runs |
| --- | --- | --- | --- |
| Clean `govex build` | `1.61 s` | `examples/studio`, clean `.gox/`, warm `GOCACHE` | 1.78s, 1.45s, 1.69s, 1.61s, 1.55s |
| Clean `govex build` (cold) | `14.82 s` | `examples/studio`, clean `.gox/`, empty `GOCACHE` | 14.49s, 16.18s, 14.82s |
| `govex dev` hot-reload | `1.53 s` | Save `Home.gox` → browser DOM (`msedge.exe`) | 1.80s, 1.68s, 1.53s, 1.34s, 1.49s |

```sh
DEV_RUNS=5 scripts/bench.sh && COLD_GOCACHE=1 DEV_RUNS=3 scripts/bench.sh
```
