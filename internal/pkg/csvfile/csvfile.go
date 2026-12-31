// Package csvfile reads the CSV files people import, the way Excel saves
// them: comma or, under Indonesian settings, semicolon separated, with or
// without a byte order mark, in UTF-8 or Windows-1252 (RFC 0024 §2).
package csvfile

import (
	"bytes"
	"encoding/csv"
	"errors"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"

	"golang.org/x/text/encoding/charmap"

	"sa-ecommerce/server/internal/pkg/apperror"
)

const (
	// MaxBytes and MaxRows bound one import.
	MaxBytes = 2 << 20
	MaxRows  = 2000
)

var utf8BOM = []byte("\xef\xbb\xbf")

// File is a CSV file with its header row read.
type File struct {
	Rows []Row
	// Header has the column names in lower case, in order.
	Header []string
}

// Row is one line below the header.
type Row struct {
	Line  int
	cells []string
	col   map[string]int
	// TooLong: there are values past the last column, mostly a comma that
	// belongs to a text or a number.
	TooLong bool
}

// Get is the trimmed value of a column, "" when the file does not have it. The
// apostrophe that makes a spreadsheet keep '0812 or '-A1 as text is left out.
func (r Row) Get(column string) string {
	i, ok := r.col[column]
	if !ok || i >= len(r.cells) {
		return ""
	}
	v := strings.TrimSpace(r.cells[i])
	if len(v) > 1 && v[0] == '\'' && strings.IndexByte("0123456789=+-@", v[1]) >= 0 {
		return v[1:]
	}
	return v
}

// Damaged is the column of a long number Excel shortened to 8.99887E+12, whose
// digits are lost; "" without one.
func (r Row) Damaged() string {
	for name, i := range r.col {
		if i < len(r.cells) && scientific.MatchString(strings.TrimSpace(r.cells[i])) {
			return name
		}
	}
	return ""
}

// Invalid is IMPORT_INVALID: the file as a whole cannot be used. The details
// carry the reason and what goes with it.
func Invalid(reason string, details ...string) error {
	d := map[string]string{"reason": reason}
	for i := 0; i+1 < len(details); i += 2 {
		d[details[i]] = details[i+1]
	}
	return apperror.New(apperror.ImportInvalid, "the file cannot be imported: "+reason).WithDetails(d)
}

// Read parses data and requires the columns named in required. Empty lines are
// left out.
func Read(data []byte, required ...string) (*File, error) {
	if len(data) > MaxBytes {
		return nil, Invalid("too_large")
	}
	data = bytes.TrimPrefix(data, utf8BOM)
	if len(bytes.TrimSpace(data)) == 0 {
		return nil, Invalid("empty")
	}
	// A spreadsheet or a picture with another name.
	if bytes.IndexByte(data, 0) >= 0 || bytes.HasPrefix(data, []byte("PK\x03\x04")) {
		return nil, Invalid("not_csv")
	}
	if !utf8.Valid(data) {
		decoded, err := charmap.Windows1252.NewDecoder().Bytes(data)
		if err != nil {
			return nil, Invalid("not_csv")
		}
		data = decoded
	}

	cr := csv.NewReader(bytes.NewReader(data))
	cr.Comma = delimiter(data)
	cr.FieldsPerRecord = -1
	f := &File{}
	var col map[string]int
	for {
		rec, err := cr.Read()
		if errors.Is(err, io.EOF) {
			break
		}
		if err != nil {
			var pe *csv.ParseError
			if errors.As(err, &pe) {
				return nil, Invalid("quote", "line", strconv.Itoa(pe.StartLine))
			}
			return nil, Invalid("not_csv")
		}
		if strings.TrimSpace(strings.Join(rec, "")) == "" {
			continue
		}
		if col == nil {
			col = map[string]int{}
			for i, h := range rec {
				h = strings.ToLower(strings.TrimSpace(h))
				if h == "" {
					continue
				}
				if _, twice := col[h]; twice {
					return nil, Invalid("duplicate_column", "column", h)
				}
				col[h] = i
				f.Header = append(f.Header, h)
			}
			for _, name := range required {
				if _, ok := col[name]; !ok {
					return nil, Invalid("missing_column", "column", name)
				}
			}
			continue
		}
		if len(f.Rows) == MaxRows {
			return nil, Invalid("too_many_rows", "max", strconv.Itoa(MaxRows))
		}
		line, _ := cr.FieldPos(0)
		row := Row{Line: line, cells: rec, col: col}
		if last := maxIndex(col); len(rec) > last+1 {
			row.TooLong = strings.TrimSpace(strings.Join(rec[last+1:], "")) != ""
		}
		f.Rows = append(f.Rows, row)
	}
	if len(f.Rows) == 0 {
		return nil, Invalid("empty")
	}
	return f, nil
}

func maxIndex(col map[string]int) int {
	last := 0
	for _, i := range col {
		last = max(last, i)
	}
	return last
}

// Unknown lists the columns of the file that are not among known.
func (f *File) Unknown(known []string) []string {
	var out []string
	for _, h := range f.Header {
		if !slices.Contains(known, h) {
			out = append(out, h)
		}
	}
	return out
}

// delimiter is the one the header line has most of.
func delimiter(data []byte) rune {
	header, _, _ := bytes.Cut(data, []byte("\n"))
	best, most := ',', bytes.Count(header, []byte(","))
	for _, d := range []rune{';', '\t'} {
		if n := bytes.Count(header, []byte(string(d))); n > most {
			best, most = d, n
		}
	}
	return best
}
