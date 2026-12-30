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
| `bench/` | Alloy vs C vs Blood vs Go on one seeded dataset, with golden output (see `bench/README.md`) |

Both are built with `alloyc` from [anicoll/alloy](https://github.com/anicoll/alloy)
and clang 18 or later. The bench Go entry needs Go 1.21 or later.

## Generate the data

```sh
alloyc build -O3 -o create-measurements ./gen
./create-measurements 1000000000   # writes ./measurements.txt
```

Optional `[out_path] [seed]` arguments follow the row count; a seed
makes the output reproducible (the bench harness relies on that).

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

The file is cut into 8 MiB chunks; one task per CPU pulls chunks from a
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

Two measurements, both 2026-12-30 on the machine below (Intel Core
i5-8600, 6 cores, 31 GiB RAM, Linux x86_64, clang 23.1.5). In both, every
implementation's output was checked byte-for-byte, and at 10M rows also
against an exact-arithmetic Python oracle.

The reproducible one is `bench/run.sh` on its seeded 10M-row dataset
(outputs checked against `bench/expected_10m.out`), best of 3:

| Implementation | Best |
| --- | --- |
| Alloy (this repo) | 75 ms |
| C (`bench/c_1brc.c`, from blood) | 27 ms |
| Blood (`bench/blood_1brc.blood`) | 24 ms |
| Go (`bench/go/main.go`) | 83 ms |

The full 13 GB file does not fit in the page cache left over on this
machine (about 9 GiB), so 1B timings are partly disk-bound; a
`ROWS=1000000000` bench run takes well over ten minutes end to end
mostly re-reading from disk, and is not recorded here. On the
Java-generated 1B file (1,000,000,000 rows), direct runs gave: Alloy
optimized (8 MiB chunks, word-at-a-time hash) 18.2 s best
(29.1 / 23.8 / 18.2 / 21.0 s across the four timed runs whose times were
recorded; a fifth run's output matched the C reference byte-for-byte),
dannyvankooten `7.c` 20.4 s best (20.4-46.2 s), and his `analyze.c`
4.4 s — with corrupted output on this machine (exit 1; a phantom
duplicate station entry at 10M rows, nothing at 1B), so its time is
scale only. Treat all 1B numbers as cold-cache timings, not pure parse
speed; the challenge's own protocol uses a RAM disk. The 10M bench
table above is the honest parse-speed gap on this machine: the mmap
entries C and Blood finish in about a third of the Alloy time, and the
Alloy version still copies every chunk through `pread`. The Go entry
also maps the file, but parses with scalar byte loops and a custom hash
table; at 83 ms it lands behind Alloy, whose scan is word-at-a-time.

Optimization note: shrinking chunks from 64 MiB to 8 MiB took the Alloy
10M time from 330 ms to 147 ms best; the word-at-a-time hash on top was
within noise (163 ms to 154 ms). Remaining headroom is the per-byte
bounds-checked scan loops, and avoiding the `pread` copy with an mmap.
That wants a stdlib change: [anicoll/alloy#357](https://github.com/anicoll/alloy/pull/357)
adds `os.Mmap`, and a trial of this parser on a mapping measured 63 ms
median interleaved against 76 ms for the `pread` version.
