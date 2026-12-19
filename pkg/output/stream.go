package output

import (
	"encoding/csv"
	"encoding/json"
	"fmt"
	"os"
	"strings"

	"github.com/olekukonko/tablewriter"
)

// CellToString safely converts any interface{} value to a string.
func CellToString(v interface{}) string {
	if v == nil {
		return "NULL"
	}
	switch val := v.(type) {
	case string:
		return val
	case []byte:
		return string(val)
	case float64:
		if val == float64(int64(val)) {
			return fmt.Sprintf("%.0f", val)
		}
		return fmt.Sprintf("%.4f", val)
	case bool:
		if val {
			return "true"
		}
		return "false"
	default:
		b, err := json.Marshal(v)
		if err == nil {
			return string(b)
		}
		return fmt.Sprintf("%v", v)
	}
}

// ConvertRowsToStrings converts a 2D interface{} matrix into a 2D string matrix.
func ConvertRowsToStrings(rows [][]interface{}) [][]string {
	result := make([][]string, len(rows))
	for i, r := range rows {
		rowStr := make([]string, len(r))
		for j, c := range r {
			rowStr[j] = CellToString(c)
		}
		result[i] = rowStr
	}
	return result
}

// RenderDataset renders a dataset in Table, JSON, JSONL, CSV, TSV, or Plain format.
func RenderDataset(headers []string, rows [][]interface{}, maxDisplayRows int, requestedFormat ...OutputFormat) error {
	explicit := false
	format := GetOutputFormat()
	if len(requestedFormat) > 0 && requestedFormat[0] != "" {
		format = requestedFormat[0]
		explicit = true
	}

	// Auto-downgrade to TSV when stdout is not a TTY (e.g. redirected or piped) and no explicit format was requested.
	if !explicit && format == FormatTable && !IsTTY(os.Stdout) {
		format = FormatTSV
	}

	switch format {
	case FormatJSON:
		var list []map[string]interface{}
		for _, r := range rows {
			m := make(map[string]interface{})
			for j, h := range headers {
				if j < len(r) {
					m[h] = r[j]
				}
			}
			list = append(list, m)
		}
		return PrintJSON(list)

	case FormatJSONL:
		for _, r := range rows {
			m := make(map[string]interface{})
			for j, h := range headers {
				if j < len(r) {
					m[h] = r[j]
				}
			}
			b, err := json.Marshal(m)
			if err != nil {
				continue
			}
			fmt.Fprintln(stdout, string(b))
		}
		return nil

	case FormatCSV:
		writer := csv.NewWriter(stdout)
		if len(headers) > 0 {
			if err := writer.Write(headers); err != nil {
				return err
			}
		}
		strRows := ConvertRowsToStrings(rows)
		for _, r := range strRows {
			if err := writer.Write(r); err != nil {
				return err
			}
		}
		writer.Flush()
		return writer.Error()

	case FormatTSV:
		if len(headers) > 0 {
			fmt.Fprintln(stdout, strings.Join(headers, "\t"))
		}
		strRows := ConvertRowsToStrings(rows)
		for _, r := range strRows {
			// Sanitize tabs and newlines for TSV output.
			clean := make([]string, len(r))
			for idx, cell := range r {
				c := strings.ReplaceAll(cell, "\t", " ")
				c = strings.ReplaceAll(c, "\n", " ")
				clean[idx] = c
			}
			fmt.Fprintln(stdout, strings.Join(clean, "\t"))
		}
		return nil

	case FormatPlain:
		strRows := ConvertRowsToStrings(rows)
		for _, r := range strRows {
			fmt.Fprintln(stdout, strings.Join(r, " "))
		}
		return nil

	case FormatTable:
		fallthrough
	default:
		strRows := ConvertRowsToStrings(rows)
		totalRows := len(strRows)
		displayRows := strRows
		truncated := false

		if maxDisplayRows > 0 && totalRows > maxDisplayRows {
			displayRows = strRows[:maxDisplayRows]
			truncated = true
		}

		table := tablewriter.NewWriter(stdout)
		table.SetHeader(headers)
		table.SetAutoFormatHeaders(false)
		table.SetBorder(true)
		table.SetCenterSeparator("|")
		table.SetColumnSeparator("|")
		table.SetRowSeparator("-")
		table.SetHeaderLine(true)
		table.AppendBulk(displayRows)
		table.Render()

		if truncated {
			fmt.Fprintf(stdout, "\n(Showing first %d of %d rows. Use --limit 0 or -o csv/jsonl for full dataset)\n", maxDisplayRows, totalRows)
		}
		return nil
	}
}
