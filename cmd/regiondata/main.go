// Command regiondata builds internal/migration/data/regions.tsv.gz, the
// Indonesian administrative regions loaded by the regions migration (RFC 0007).
//
// Source: github.com/cahyadsn/wilayah (db/wilayah.sql, db/wilayah_level_1_2.sql)
// and github.com/cahyadsn/wilayah_kodepos (db/wilayah_kodepos.sql), MIT
// licensed, following the Kepmendagri region codes. Download the three files
// into one folder, then:
//
//	go run ./cmd/regiondata -src <folder> -out internal/migration/data/regions.tsv.gz
//
// Output rows: code, name, postal code (villages), latitude, longitude
// (provinces and regencies), tab separated, sorted by code.
package main

import (
	"bufio"
	"compress/gzip"
	"flag"
	"fmt"
	"io"
	"os"
	"path/filepath"
	"regexp"
	"sort"
	"strconv"
	"strings"
)

var (
	// ('11.01.01.2001','Keude Bakongan'),
	regionRow = regexp.MustCompile(`^\('([0-9.]+)',\s*'((?:[^'\\]|\\.|'')*)'`)
	// ('11.01.01.2001', '23773'),
	postalRow = regexp.MustCompile(`^\('([0-9.]+)',\s*'([0-9]{5})'`)
	// ('11','Aceh','Banda Aceh', 5.57, 95.34, ...
	coordRow  = regexp.MustCompile(`^\('([0-9.]+)',\s*'(?:[^'\\]|\\.|'')*',\s*(?:'(?:[^'\\]|\\.|'')*'|NULL),\s*(-?[0-9.]+),\s*(-?[0-9.]+)`)
	validCode = regexp.MustCompile(`^\d{2}(\.\d{2}(\.\d{2}(\.\d{4})?)?)?$`)
)

type region struct {
	name, postal string
	lat, lng     string
}

func main() {
	src := flag.String("src", ".", "folder holding wilayah.sql, wilayah_kodepos.sql and wilayah_level_1_2.sql")
	out := flag.String("out", "internal/migration/data/regions.tsv.gz", "output file")
	flag.Parse()

	if err := run(*src, *out); err != nil {
		fmt.Fprintln(os.Stderr, "regiondata:", err)
		os.Exit(1)
	}
}

func run(src, out string) error {
	regions := map[string]*region{}

	err := eachLine(filepath.Join(src, "wilayah.sql"), func(line string) {
		if m := regionRow.FindStringSubmatch(line); m != nil && validCode.MatchString(m[1]) {
			regions[m[1]] = &region{name: unquote(m[2])}
		}
	})
	if err != nil {
		return err
	}

	err = eachLine(filepath.Join(src, "wilayah_kodepos.sql"), func(line string) {
		if m := postalRow.FindStringSubmatch(line); m != nil {
			if r, ok := regions[m[1]]; ok {
				r.postal = m[2]
			}
		}
	})
	if err != nil {
		return err
	}

	err = eachLine(filepath.Join(src, "wilayah_level_1_2.sql"), func(line string) {
		if m := coordRow.FindStringSubmatch(line); m != nil {
			if r, ok := regions[m[1]]; ok {
				r.lat, r.lng = round(m[2]), round(m[3])
			}
		}
	})
	if err != nil {
		return err
	}

	// Drop branches whose parent is missing, so every row has its ancestors.
	codes := make([]string, 0, len(regions))
	for code := range regions {
		if parent := parentOf(code); parent != "" && regions[parent] == nil {
			continue
		}
		codes = append(codes, code)
	}
	sort.Strings(codes)

	if err := os.MkdirAll(filepath.Dir(out), 0o755); err != nil {
		return err
	}
	f, err := os.Create(out)
	if err != nil {
		return err
	}
	defer f.Close()
	zw, err := gzip.NewWriterLevel(f, gzip.BestCompression)
	if err != nil {
		return err
	}
	w := bufio.NewWriter(zw)

	counts := map[int]int{}
	for _, code := range codes {
		r := regions[code]
		counts[strings.Count(code, ".")+1]++
		fmt.Fprintf(w, "%s\t%s\t%s\t%s\t%s\n", code, r.name, r.postal, r.lat, r.lng)
	}
	if err := w.Flush(); err != nil {
		return err
	}
	if err := zw.Close(); err != nil {
		return err
	}
	fmt.Printf("wrote %s: %d provinces, %d regencies, %d districts, %d villages\n",
		out, counts[1], counts[2], counts[3], counts[4])
	return nil
}

func eachLine(path string, fn func(string)) error {
	f, err := os.Open(path)
	if err != nil {
		return err
	}
	defer f.Close()
	// Boundary lines in wilayah_level_1_2.sql run to megabytes.
	r := bufio.NewReaderSize(f, 1<<20)
	for {
		line, err := r.ReadString('\n')
		if line != "" {
			fn(strings.TrimSpace(line))
		}
		if err == io.EOF {
			return nil
		}
		if err != nil {
			return err
		}
	}
}

func unquote(s string) string {
	s = strings.ReplaceAll(s, "''", "'")
	s = strings.ReplaceAll(s, `\'`, "'")
	s = strings.ReplaceAll(s, "\t", " ")
	return strings.Join(strings.Fields(s), " ")
}

func round(s string) string {
	v, err := strconv.ParseFloat(s, 64)
	if err != nil {
		return ""
	}
	return strconv.FormatFloat(v, 'f', 6, 64)
}

func parentOf(code string) string {
	i := strings.LastIndexByte(code, '.')
	if i < 0 {
		return ""
	}
	return code[:i]
}
