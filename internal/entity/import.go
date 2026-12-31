package entity

// Importing a CSV file (RFC 0024). Preview and import answer the same way.

type ImportStatus string

const (
	ImportNew    ImportStatus = "new"
	ImportUpdate ImportStatus = "update"
	ImportError  ImportStatus = "error"
)

type ImportColumn struct {
	Name     string
	Required bool
}

// ImportTemplate is the file to fill in: its columns and example rows.
type ImportTemplate struct {
	Columns []ImportColumn
	Rows    [][]string
}

// ImportRow is what one line of the file does.
type ImportRow struct {
	// Line in the file; the header is line 1.
	Line   int
	Status ImportStatus
	Code   string
	Name   string
	// Values as they were understood, by column: "Rp 10.000" is "10000".
	Values map[string]string
	// Column and Reason say what is wrong with an ImportError; Column is empty
	// when it is not about one cell.
	Column string
	Reason string
	// Note is something to know about a row that is fine.
	Note string
}

type ImportResult struct {
	Rows    []ImportRow
	Created int
	Updated int
	Failed  int
	// Blank counts lines of a count sheet without a quantity.
	Blank int
	// Ignored lists columns of the file that are not in the template.
	Ignored []string
	Saved   bool
	// DocumentID is the draft a stock import made or filled.
	DocumentID string
}

// Add appends a row and counts it.
func (r *ImportResult) Add(row ImportRow) {
	switch row.Status {
	case ImportNew:
		r.Created++
	case ImportUpdate:
		r.Updated++
	default:
		r.Failed++
	}
	r.Rows = append(r.Rows, row)
}
