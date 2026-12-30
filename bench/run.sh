#!/bin/sh
# bench/run.sh — build every available 1BRC entry, generate a seeded dataset
# with the Alloy generator, check that every entry's output matches, and
# time each at best-of-RUNS. Linux x86_64 (uses date +%s%N and -march=x86-64-v3).
#
# Env: ROWS (default 10000000), SEED (12345), RUNS (3),
#      ALLOYC (alloyc), BLOOD_BIN (blood on PATH if set), GO_BIN (go on PATH
#      if set), CC (clang)
set -eu
here=$(CDPATH= cd -- "$(dirname -- "$0")" && pwd)
out=$here/out
mkdir -p "$out"
rows=${ROWS:-10000000}
seed=${SEED:-12345}
runs=${RUNS:-3}
alloyc=${ALLOYC:-alloyc}
cc=${CC:-clang}

cmp "$here/alloy_1brc.alloy" "$here/../main.alloy" || { echo "bench/alloy_1brc.alloy differs from ../main.alloy; copy it over" >&2; exit 1; }

echo "== build =="
"$alloyc" build -O3 -o "$out/gen_1brc" "$here/../gen"
"$alloyc" build -O3 -o "$out/alloy_1brc" "$here"
"$cc" -O3 -march=x86-64-v3 -flto -pthread "$here/c_1brc.c" -lm -o "$out/c_1brc"
impls="alloy_1brc c_1brc"
blood_bin=${BLOOD_BIN:-}
if [ -z "$blood_bin" ] && command -v blood >/dev/null 2>&1; then
    blood_bin=blood
fi
if [ -n "$blood_bin" ]; then
    if (cd "$here" && "$blood_bin" build brc.main -o "$out/blood_1brc"); then
        impls="$impls blood_1brc"
    else
        echo "blood build failed; continuing without it (needs blood 0.0.26+)" >&2
    fi
else
    echo "blood: skipped (no blood binary; set BLOOD_BIN or put blood on PATH)"
fi
go_bin=${GO_BIN:-}
if [ -z "$go_bin" ] && command -v go >/dev/null 2>&1; then
    go_bin=go
fi
if [ -n "$go_bin" ]; then
    if (cd "$here/go" && "$go_bin" build -o "$out/go_1brc" .); then
        impls="$impls go_1brc"
    else
        echo "go build failed; continuing without it" >&2
    fi
else
    echo "go: skipped (no go binary; set GO_BIN or put go on PATH)"
fi

echo "== generate (seeded) =="
"$out/gen_1brc" "$rows" "$out/data.txt" "$seed"

echo "== parity =="
ref=""
for name in $impls; do
    "$out/$name" "$out/data.txt" > "$out/$name.out"
    if [ -z "$ref" ]; then
        ref=$name
    else
        cmp "$out/$ref.out" "$out/$name.out" && echo "$name == $ref OK" || { echo "$name != $ref MISMATCH"; exit 1; }
    fi
done
if [ "$rows" = "10000000" ] && [ "$seed" = "12345" ]; then
    for name in $impls; do
        cmp "$out/$name.out" "$here/expected_10m.out" && echo "$name == golden OK" || { echo "$name != golden MISMATCH"; exit 1; }
    done
else
    echo "golden check skipped (ROWS/SEED differ from the golden parameters)"
fi

echo "== timing (best of $runs, $rows rows, seed $seed) =="
for name in $impls; do
    best=999999999
    times=""
    i=0
    while [ $i -lt "$runs" ]; do
        start=$(date +%s%N)
        "$out/$name" "$out/data.txt" > /dev/null
        end=$(date +%s%N)
        ms=$(( (end - start) / 1000000 ))
        times="$times $ms"
        [ "$ms" -lt "$best" ] && best=$ms
        i=$((i + 1))
    done
    printf '%-12s best %6d ms  (runs:%s)\n' "$name" "$best" "$times"
done
