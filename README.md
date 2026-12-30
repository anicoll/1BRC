# 1BRC in Alloy

Min/mean/max temperature per weather station over the One Billion Row
Challenge data set: one billion `station;temp` lines in `measurements.txt`
(about 13 GB), the challenge from [gunnarmorling/1brc](https://github.com/gunnarmorling/1brc).
There is no data file to download — the challenge ships a generator, and so
does this repo.

| File | What |
| --- | --- |
| `main.alloy` | the solution |
| `gen/main.alloy` | the data generator |
| `gen/stations.alloy` | the 413 stations and their mean temperatures |

Both are built with `alloyc` from [anicoll/alloy](https://github.com/anicoll/alloy)
and clang 18 or later.

## Generate the data

```sh
alloyc build -O3 -o create-measurements ./gen
./create-measurements 1000000000   # writes ./measurements.txt
```

`gen/` is a port of `dev.morling.onebrc.CreateMeasurements`: pick one of the
413 stations uniformly at random, draw a temperature from a Gaussian with
the station's mean and a standard deviation of 10, round to one decimal. It
does not clamp to [-99.9, 99.9], like the original. The Java RNG is unseeded
and so is this one, so files differ between runs; the distribution matches
(verified per station: sample means and standard deviations line up with the
Java parameters, and every line matches `station;-99.9` form with one
decimal). The Alloy generator is also much faster than the Java one on the
machine below: 10M rows in 0.7 s against Java's 3.1 s of generation time.

For the authoritative original, use the upstream repo's
`./create_measurements.sh 1000000000` (needs JDK 21 and Maven). The timings
below were measured on a file it produced.

## Run the solution

```sh
alloyc build -O3 -o 1brc .
./1brc measurements.txt
```

The file is cut into 64 MiB chunks; one task per CPU pulls chunks from a
channel, reads its chunk with `pread`, and parses it into a private hash
table keyed on the station bytes in the buffer — no string is built for a
lookup, and a chunk's table only ever holds names copied on insertion.
Temperatures parse as integer tenths, so sums are exact; the mean rounds to
one decimal with ties toward positive infinity (`floor((2*sum + n) / 2n)`),
as the challenge requires. A chunk owns every line that starts inside it,
reads its last line past the chunk end, and the next chunk skips that line's
tail. Tables merge on one task at the end.

Output is the challenge's one-line format,
`{Abha=-20.4/17.9/58.7, ...}`, stations sorted by name.

## Results

Best of 5 runs after one warm-up run each, end to end including process
start, on the Java-generated 1B file (1,000,000,000 rows, 13 GB),
2026-12-30, on the machine below. Alloy and the C reference agree
byte-for-byte; both also match an exact-arithmetic Python oracle on a
10M-row file.

| Implementation | Best | All five runs |
| --- | --- | --- |
| Alloy (this repo) | 24.1 s | 24.0–25.1 s |
| C, dannyvankooten `7.c` | 20.4 s | 20.4–46.2 s |
| C, dannyvankooten `analyze.c` | 4.4 s | 4.4–7.4 s — see note |

Machine: Intel Core i5-8600 (6 cores), 31 GiB RAM, Linux x86_64, clang
23.1.5. The 13 GB file does not fit in the page cache left over on this
machine (about 9 GiB), so every run is partly disk-bound and the C numbers
vary a lot between runs; treat them as cold-cache timings, not pure parse
speed. The challenge's own protocol uses a RAM disk.

Note on `analyze.c`: it is the fastest C version (mmap, no copies), but on
this machine it exits 1 and prints corrupted output — a phantom duplicate
station entry at 10M rows, nothing at 1B rows — so its time is shown for
scale only and its output was not used. `7.c`, the previous iteration of
the same program, is stable and correct; that is the comparison above.
With a fully cached file the gap between the Alloy version and `analyze.c`
would be the honest parse-speed gap, roughly 5x on this evidence.

The Alloy version's headroom, in likely order: a word-at-a-time hash
instead of per-byte FNV (the hot loop also re-checks bounds per byte),
smaller chunks for load balance on smaller files, and avoiding the
`pread` copy with an mmap — Alloy user code cannot index an mmap without
copying (`ffi.Bytes` clones), so that wants a stdlib or FFI change, not a
rewrite of the parser.
