package main

import (
	"encoding/csv"
	"fmt"
	"io"
	"slices"
	"strconv"
	"strings"
	"unicode/utf8"
)

// Stat tóm tắt một chỉ số qua các lần đo.
type Stat struct {
	Median float64 `json:"median"`
	Min    float64 `json:"min"`
	Max    float64 `json:"max"`
	N      int     `json:"n"`
}

// Cell là kết quả tổng hợp của một kịch bản, mức concurrency và chế độ.
type Cell struct {
	Scenario string          `json:"scenario"`
	VUs      int             `json:"vus"`
	Mode     string          `json:"mode"`
	Stats    map[string]Stat `json:"stats"`
}

func summarize(values []float64) Stat {
	s := slices.Sorted(slices.Values(values))
	n := len(s)
	return Stat{Median: (s[(n-1)/2] + s[n/2]) / 2, Min: s[0], Max: s[n-1], N: n}
}

// aggregate gộp các lần đo, giữ thứ tự xuất hiện của kịch bản và concurrency.
func aggregate(runs []Run, scenarios []string, levels []int) []Cell {
	var cells []Cell
	for _, scenario := range scenarios {
		for _, vus := range levels {
			for _, mode := range modes {
				values := map[string][]float64{}
				for _, r := range runs {
					if r.Scenario == scenario && r.VUs == vus && r.Mode == mode {
						for name, v := range r.Values {
							values[name] = append(values[name], v)
						}
					}
				}
				if len(values) == 0 {
					continue
				}
				cell := Cell{scenario, vus, mode, map[string]Stat{}}
				for name, v := range values {
					cell.Stats[name] = summarize(v)
				}
				cells = append(cells, cell)
			}
		}
	}
	return cells
}

func writeCSV(w io.Writer, runs []Run) error {
	out := csv.NewWriter(w)
	out.Write(append([]string{"scenario", "vus", "mode", "run"}, metricNames...))
	for _, r := range runs {
		row := []string{r.Scenario, strconv.Itoa(r.VUs), r.Mode, strconv.Itoa(r.Number)}
		for _, name := range metricNames {
			value := ""
			if v, ok := r.Values[name]; ok {
				value = strconv.FormatFloat(v, 'f', -1, 64)
			}
			row = append(row, value)
		}
		out.Write(row)
	}
	out.Flush()
	return out.Error()
}

var scenarioTitles = map[string]string{
	"hot":  "Hot Key Expiration: cả L1 và L2 đã hết hạn",
	"warm": "Warm Cache: cache còn hiệu lực",
}

type column struct {
	title, metric string
	scale         float64
	decimals      int
}

var loadColumns = []column{
	{"Truy vấn DB", "db_queries", 1, 0},
	{"Request được gộp", "coalesced", 1, 0},
	{"p50 (ms)", "p50_ms", 1, 1},
	{"p95 (ms)", "p95_ms", 1, 1},
	{"p99 (ms)", "p99_ms", 1, 1},
}

var rateColumns = []column{
	{"L1 hit (%)", "l1_hit_rate", 100, 3},
	{"L2 hit (%)", "l2_hit_rate", 100, 3},
	{"Hit tổng (%)", "overall_hit_rate", 100, 3},
	{"Throughput (req/s)", "throughput_rps", 1, 0},
	{"Lỗi (%)", "error_rate", 100, 2},
}

func markdown(cells []Cell, scenarios []string, runs int) string {
	var b strings.Builder
	fmt.Fprintf(&b, "Mỗi ô: trung vị (nhỏ nhất–lớn nhất) của %d lần đo. Chỉ có một số nghĩa là mọi lần đo như nhau.\n", runs)
	for _, scenario := range scenarios {
		fmt.Fprintf(&b, "\n## %s\n\n", scenarioTitles[scenario])
		if scenario == "hot" {
			b.WriteString(reductionTable(cells) + "\n")
		}
		b.WriteString(metricTable(cells, scenario, loadColumns) + "\n")
		b.WriteString(metricTable(cells, scenario, rateColumns))
	}
	return b.String()
}

func metricTable(cells []Cell, scenario string, columns []column) string {
	header := []string{"Đồng thời", "Chế độ"}
	for _, c := range columns {
		header = append(header, c.title)
	}
	rows := [][]string{header}
	for _, cell := range cells {
		if cell.Scenario != scenario {
			continue
		}
		row := []string{strconv.Itoa(cell.VUs), cell.Mode}
		for _, c := range columns {
			s, ok := cell.Stats[c.metric]
			row = append(row, formatStat(s, ok, c))
		}
		rows = append(rows, row)
	}
	return table(rows)
}

func formatStat(s Stat, ok bool, c column) string {
	if !ok {
		return "–"
	}
	f := func(v float64) string { return strconv.FormatFloat(v*c.scale, 'f', c.decimals, 64) }
	if s.Min == s.Max {
		return f(s.Median)
	}
	return fmt.Sprintf("%s (%s–%s)", f(s.Median), f(s.Min), f(s.Max))
}

// reductionTable so sánh trung vị của Treatment với Baseline.
func reductionTable(cells []Cell) string {
	rows := [][]string{{"Đồng thời", "Truy vấn DB", "Giảm truy vấn DB", "p50 thay đổi", "p95 thay đổi", "p99 thay đổi"}}
	for _, b := range cells {
		if b.Scenario != "hot" || b.Mode != modes[0] {
			continue
		}
		for _, t := range cells {
			if t.Scenario != b.Scenario || t.VUs != b.VUs || t.Mode != modes[1] {
				continue
			}
			bDB, tDB := b.Stats["db_queries"].Median, t.Stats["db_queries"].Median
			row := []string{strconv.Itoa(b.VUs), fmt.Sprintf("%.0f → %.0f", bDB, tDB), fmt.Sprintf("%.1f%%", (bDB-tDB)/bDB*100)}
			for _, name := range []string{"p50_ms", "p95_ms", "p99_ms"} {
				bv, tv := b.Stats[name].Median, t.Stats[name].Median
				row = append(row, fmt.Sprintf("%+.1f%%", (tv-bv)/bv*100))
			}
			rows = append(rows, row)
		}
	}
	return table(rows)
}

// table vẽ bảng Markdown căn cột đều để đọc được cả trong terminal.
func table(rows [][]string) string {
	width := make([]int, len(rows[0]))
	for _, row := range rows {
		for i, cell := range row {
			width[i] = max(width[i], utf8.RuneCountInString(cell))
		}
	}
	var b strings.Builder
	for i, row := range rows {
		for j, cell := range row {
			b.WriteString("| " + cell + strings.Repeat(" ", width[j]-utf8.RuneCountInString(cell)+1))
		}
		b.WriteString("|\n")
		if i == 0 {
			for _, w := range width {
				b.WriteString("|" + strings.Repeat("-", w+2))
			}
			b.WriteString("|\n")
		}
	}
	return b.String()
}
