# bench/

Four 1BRC implementations side by side on one dataset, modeled on
[anomalyco/blood's `bench/1brc`](https://github.com/anomalyco/blood/tree/dev/bench/1brc):
the Alloy solution, a C entry, the Blood entry, and a Go entry, plus the
Alloy generator and a golden output. This folder is a copy; blood's repo is
untouched.

| File | What |
| --- | --- |
| `alloy_1brc.alloy` | the Alloy solution (copy of `../main.alloy`; keep in sync) |
| `c_1brc.c` | C entry, from anomalyco/blood `bench/1brc` (MIT, see below) |
| `blood_1brc.blood` + `package.blood` | Blood entry (`brc.main`), same source, same note |
| `go/main.go` + `go/go.mod` | Go entry, standard library only; mmap, one range per CPU, custom hash table |
| `../gen/` (repo root) | the Alloy generator; bench builds it for the `<rows> [out] [seed]` interface |
| `expected_10m.out` | golden output for the seeded dataset below |
| `run.sh` | build all, generate, parity-check, time best-of-N |

`blood_1brc.blood` and `c_1brc.c` are verbatim from anomalyco/blood at
`dev` (MIT License, Copyright (c) 2026 Anomaly), with one exception:
`blood_1brc.blood` line 1047 was migrated with
`blood rewrite --to=0.0.26 --from=0.0.25 --apply`
(`std.MmapAdvice` → `std.sys.AccessAdvice`), because the release binary is
0.0.26 and the `dev` source predates the rename. Everything else is
byte-identical to upstream.

## Run

```sh
./bench/run.sh                          # 10M rows, seed 12345, best of 3
ROWS=1000000000 RUNS=5 ./bench/run.sh   # the full challenge size
BLOOD_BIN=/path/to/blood ./bench/run.sh # explicit blood compiler
```

Needs `alloyc` and `clang` on PATH (or `ALLOYC`/`CC` set) and Linux x86_64
(the C entry uses `-march=x86-64-v3`). The Blood and Go entries are
optional: without a blood binary (0.0.26 or newer) or without `go` on PATH
(or `GO_BIN` set) the missing one is skipped and the others still run.
Build commands, if you want them by hand:

```sh
alloyc build -O3 -o out/alloy_1brc bench
alloyc build -O3 -o bench/out/gen_1brc gen
clang -O3 -march=x86-64-v3 -flto -pthread bench/c_1brc.c -lm -o out/c_1brc
(cd bench && blood build brc.main -o out/blood_1brc)
(cd bench/go && go build -o ../out/go_1brc .)
```

## Generator correctness

Re-verified 2026-12-30 against both other sources of the station table:

- The 413 `(name, mean)` pairs in `gen/stations.alloy` are identical — same
  order — to `dev.morling.onebrc.CreateMeasurements` in gunnarmorling/1brc
  and to the `STATIONS` table in blood's `bench/1brc/gen_1brc.c`.
- Bench-interface generation is deterministic when seeded: two runs with
  seed 12345 produce byte-identical files; a different seed differs.
  Unseeded, it matches the Java original's behaviour (unseeded
  `ThreadLocalRandom`).
- On a seeded 10M-row file: every line matches `station;-99.9` form with
  one decimal, all 413 stations appear, and per-station sample means and
  standard deviations track the Java parameters (worst mean deviation
  0.164, worst SD deviation 0.185, against standard errors of about 0.065
  and 0.046 at this size — the expected spread over 413 stations).
- Parity on that seeded file: Alloy, C, Blood, and Go outputs are all
  byte-identical to each other and to an exact-arithmetic Python oracle.
  `expected_10m.out` is that shared output; regenerate it by running any
  entry on the seeded dataset from `run.sh` (10M rows, seed 12345).

The generator is the port described in the top-level README: uniform
station choice, Gaussian(mean, 10) rounded to one decimal, no clamping.
