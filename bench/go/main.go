// Command go_1brc is a Go entry for the 1BRC bench: same job as
// ../c_1brc.c and ../alloy_1brc.alloy, written in Go with no
// dependencies beyond the standard library.
//
// The file is mmap'd read-only and split into one byte range per CPU.
// Each worker owns every line that starts in its range and parses into a
// private open-addressing table keyed on the station bytes in the map
// (kept as offset and length, so no string is built for a lookup). The
// tables merge on the main goroutine. Temperatures are integer tenths,
// so sums are exact and the mean rounds ties toward positive infinity.
package main

import (
	"bytes"
	"fmt"
	"os"
	"runtime"
	"sort"
	"strings"
	"sync"
	"syscall"
	"unsafe"
)

type agg struct {
	min, max, sum, n int
}

type entry struct {
	off, length int
	a           agg
	used        bool
}

// table is a fixed-capacity open-addressing map from station bytes in
// the mmap to their aggregations. It grows at 70% load.
type table struct {
	slots []entry
	data  []byte
	count int
}

func fnv(data []byte, off, length int) uint64 {
	h := uint64(14695981039346656037)
	for i := off; i < off+length; i++ {
		h ^= uint64(data[i])
		h *= 1099511628211
	}
	return h
}

func (t *table) grow() {
	old := t.slots
	t.slots = make([]entry, len(old)*2)
	mask := uint64(len(t.slots) - 1)
	for _, e := range old {
		if !e.used {
			continue
		}
		i := fnv(t.data, e.off, e.length) & mask
		for t.slots[i].used {
			i = (i + 1) & mask
		}
		t.slots[i] = e
	}
}

func (t *table) add(off, length, v int) {
	if t.count*10 >= len(t.slots)*7 {
		t.grow()
	}
	mask := uint64(len(t.slots) - 1)
	i := fnv(t.data, off, length) & mask
	for {
		e := &t.slots[i]
		if !e.used {
			*e = entry{off: off, length: length, a: agg{min: v, max: v, sum: v, n: 1}, used: true}
			t.count++
			return
		}
		if e.length == length && bytes.Equal(t.data[e.off:e.off+e.length], t.data[off:off+length]) {
			if v < e.a.min {
				e.a.min = v
			}
			if v > e.a.max {
				e.a.max = v
			}
			e.a.sum += v
			e.a.n++
			return
		}
		i = (i + 1) & mask
	}
}

func (t *table) merge(o *table) {
	for _, e := range o.slots {
		if !e.used {
			continue
		}
		if t.count*10 >= len(t.slots)*7 {
			t.grow()
		}
		mask := uint64(len(t.slots) - 1)
		i := fnv(t.data, e.off, e.length) & mask
		for {
			s := &t.slots[i]
			if !s.used {
				*s = e
				t.count++
				break
			}
			if s.length == e.length && bytes.Equal(t.data[s.off:s.off+s.length], t.data[e.off:e.off+e.length]) {
				if e.a.min < s.a.min {
					s.a.min = e.a.min
				}
				if e.a.max > s.a.max {
					s.a.max = e.a.max
				}
				s.a.sum += e.a.sum
				s.a.n += e.a.n
				break
			}
			i = (i + 1) & mask
		}
	}
}

func parseRange(data []byte, start, end int) *table {
	t := &table{slots: make([]entry, 1024), data: data}
	pos := start
	if start > 0 {
		i := bytes.IndexByte(data[pos:], '\n')
		if i < 0 {
			return t
		}
		pos += i + 1
	}
	for pos < end {
		semi := pos
		for semi < len(data) && data[semi] != ';' {
			semi++
		}
		if semi >= len(data) {
			break
		}
		i := semi + 1
		neg := false
		if i < len(data) && data[i] == '-' {
			neg = true
			i++
		}
		v := 0
		for i < len(data) && data[i] >= '0' && data[i] <= '9' {
			v = v*10 + int(data[i]-'0')
			i++
		}
		if i+1 >= len(data) || data[i] != '.' || data[i+1] < '0' || data[i+1] > '9' {
			break
		}
		i++
		v = v*10 + int(data[i]-'0')
		i++
		if neg {
			v = -v
		}
		t.add(pos, semi-pos, v)
		pos = i + 1 // skip the newline (or step past EOF and stop)
	}
	return t
}

func floorDiv(a, b int) int {
	q := a / b
	if a%b != 0 && (a < 0) != (b < 0) {
		q--
	}
	return q
}

func t10(v int) string {
	if v < 0 {
		return fmt.Sprintf("-%d.%d", -v/10, -v%10)
	}
	return fmt.Sprintf("%d.%d", v/10, v%10)
}

func main() {
	path := "measurements.txt"
	if len(os.Args) > 1 {
		path = os.Args[1]
	}
	f, err := os.Open(path)
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	defer f.Close()
	info, err := f.Stat()
	if err != nil {
		fmt.Fprintln(os.Stderr, err)
		os.Exit(1)
	}
	size := int(info.Size())
	var data []byte
	if size > 0 {
		data, err = syscall.Mmap(int(f.Fd()), 0, size, syscall.PROT_READ, syscall.MAP_PRIVATE)
		if err != nil {
			fmt.Fprintln(os.Stderr, err)
			os.Exit(1)
		}
		defer syscall.Munmap(data)
	}

	workers := runtime.GOMAXPROCS(0)
	if size == 0 {
		workers = 1
	} else if workers > size {
		workers = size
	}
	chunk := 0
	if size > 0 {
		chunk = (size + workers - 1) / workers
	}
	parts := make([]*table, workers)
	var wg sync.WaitGroup
	for w := 0; w < workers; w++ {
		start := w * chunk
		if start > size {
			start = size
		}
		end := start + chunk
		if end > size {
			end = size
		}
		wg.Add(1)
		go func(slot, start, end int) {
			defer wg.Done()
			parts[slot] = parseRange(data, start, end)
		}(w, start, end)
	}
	wg.Wait()

	total := &table{slots: make([]entry, 1024), data: data}
	for _, part := range parts {
		total.merge(part)
	}

	type named struct {
		name string
		a    agg
	}
	rows := make([]named, 0, total.count)
	for _, e := range total.slots {
		if !e.used {
			continue
		}
		name := ""
		if e.length > 0 {
			name = unsafe.String(&data[e.off], e.length)
		}
		rows = append(rows, named{name, e.a})
	}
	sort.Slice(rows, func(i, j int) bool { return rows[i].name < rows[j].name })

	var sb strings.Builder
	sb.WriteByte('{')
	for i, r := range rows {
		if i > 0 {
			sb.WriteString(", ")
		}
		mean := floorDiv(2*r.a.sum+r.a.n, 2*r.a.n)
		fmt.Fprintf(&sb, "%s=%s/%s/%s", r.name, t10(r.a.min), t10(mean), t10(r.a.max))
	}
	sb.WriteString("}\n")
	fmt.Print(sb.String())
}
