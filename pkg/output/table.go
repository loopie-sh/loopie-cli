package output

import (
	"github.com/olekukonko/tablewriter"
)

func RenderTable(headers []string, rows [][]string) {
	if jsonMode {
		return
	}
	table := tablewriter.NewWriter(stdout)
	table.SetHeader(headers)
	table.SetAutoFormatHeaders(false)
	table.SetBorder(true)
	table.SetCenterSeparator("|")
	table.SetColumnSeparator("|")
	table.SetRowSeparator("-")
	table.SetHeaderLine(true)
	table.AppendBulk(rows)
	table.Render()
}
