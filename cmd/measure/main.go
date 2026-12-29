// Lệnh measure chạy toàn bộ benchmark: gọi k6 cho từng lần đo, lưu kết quả thô
// vào results/ rồi tính trung vị và độ phân tán.
package main

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net/http"
	"os"
	"os/exec"
	"os/signal"
	"path/filepath"
	"runtime"
	"slices"
	"strconv"
	"strings"
	"syscall"
	"time"
)

var modes = []string{"baseline", "treatment"}

func main() {
	ctx, stop := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer stop()
	if err := run(ctx); err != nil {
		fmt.Fprintln(os.Stderr, "\nLỖI, phép đo bị dừng:", err)
		os.Exit(1)
	}
}

func run(ctx context.Context) error {
	api := env("API_URL", "http://app:8080")
	runsPerCell, err := strconv.Atoi(env("RUNS", "5"))
	if err != nil || runsPerCell < 1 {
		return fmt.Errorf("RUNS must be a positive integer")
	}
	levels, err := parseLevels(env("LEVELS", "10,50,100,200"))
	if err != nil {
		return err
	}

	scenarios := strings.Split(env("SCENARIOS", "hot,warm"), ",")
	for _, s := range scenarios {
		if _, ok := scenarioTitles[s]; !ok {
			return fmt.Errorf("SCENARIOS must be hot, warm or hot,warm, got %q", s)
		}
	}

	started := time.Now().UTC()
	dir := filepath.Join(env("RESULTS_DIR", "results"), started.Format("20060102T150405Z"))
	if err := os.MkdirAll(filepath.Join(dir, "raw"), 0o755); err != nil {
		return err
	}
	environment, err := describeEnvironment(ctx, api, started, runsPerCell, levels)
	if err != nil {
		return err
	}
	if err := writeJSON(filepath.Join(dir, "environment.json"), environment); err != nil {
		return err
	}
	defer setMode(api, environment.Backend["mode"])

	total := len(scenarios) * len(levels) * len(modes) * runsPerCell
	fmt.Printf("Bắt đầu %d lần đo, lưu vào %s. Đừng gọi API trong lúc đo.\n", total, dir)
	fmt.Println("Chạy nháp một lần cho hệ thống ổn định (không lưu kết quả)...")
	if err := k6(ctx, api, "hot", modes[0], levels[len(levels)-1], filepath.Join(os.TempDir(), "warmup.json")); err != nil {
		return err
	}

	var results []Run
	for number := 1; number <= runsPerCell; number++ {
		// Đổi thứ tự hai chế độ ở mỗi vòng, để thay đổi của máy theo thời gian
		// không luôn thiệt cho cùng một chế độ.
		order := slices.Clone(modes)
		if number%2 == 0 {
			slices.Reverse(order)
		}
		for _, scenario := range scenarios {
			for _, vus := range levels {
				for _, mode := range order {
					raw := filepath.Join(dir, "raw", fmt.Sprintf("%s-n%03d-%s-run%02d.json", scenario, vus, mode, number))
					if err := k6(ctx, api, scenario, mode, vus, raw); err != nil {
						return err
					}
					values, err := readRaw(raw)
					if err != nil {
						return err
					}
					results = append(results, Run{scenario, vus, mode, number, values})
					fmt.Printf("[%*d/%d] vòng %d  %-4s  %3d request đồng thời  %-9s  truy vấn DB %4.0f   p95 %7.1f ms\n",
						len(strconv.Itoa(total)), len(results), total, number, scenario, vus, mode, values["db_queries"], values["p95_ms"])
				}
			}
		}
	}

	cells := aggregate(results, scenarios, levels)
	report := markdown(cells, scenarios, runsPerCell)
	if err := writeJSON(filepath.Join(dir, "summary.json"), cells); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "summary.md"), []byte("# Kết quả benchmark "+started.Format(time.RFC3339)+"\n\n"+report), 0o644); err != nil {
		return err
	}
	var table bytes.Buffer
	if err := writeCSV(&table, results); err != nil {
		return err
	}
	if err := os.WriteFile(filepath.Join(dir, "runs.csv"), table.Bytes(), 0o644); err != nil {
		return err
	}

	fmt.Printf("\n%s\nXong sau %s. Kết quả nằm trong %s\n", report, time.Since(started).Round(time.Second), dir)
	return nil
}

// k6 chạy một lần đo và ghi kết quả thô vào out.
func k6(ctx context.Context, api, scenario, mode string, vus int, out string) error {
	cmd := exec.CommandContext(ctx, "k6", "run", "--quiet", "--no-usage-report", "--log-output=stderr",
		"-e", "API_URL="+api, "-e", "SCENARIO="+scenario, "-e", "MODE="+mode, "-e", "VUS="+strconv.Itoa(vus), "-e", "OUT="+out,
		env("K6_SCRIPT", "/bench/k6.js"))
	output, err := cmd.CombinedOutput()
	if err != nil {
		return fmt.Errorf("k6 %s %s %d: %w\n%s", scenario, mode, vus, err, output)
	}
	return nil
}

type environment struct {
	StartedAt   string         `json:"started_at"`
	RunsPerCell int            `json:"runs_per_cell"`
	Levels      []int          `json:"concurrency_levels"`
	K6Version   string         `json:"k6_version"`
	CPUs        int            `json:"docker_cpus"`
	MemoryKB    string         `json:"docker_memory_kb"`
	Arch        string         `json:"arch"`
	Backend     map[string]any `json:"backend"` // GET /api/config
}

func describeEnvironment(ctx context.Context, api string, started time.Time, runs int, levels []int) (environment, error) {
	e := environment{StartedAt: started.Format(time.RFC3339), RunsPerCell: runs, Levels: levels, CPUs: runtime.NumCPU(), Arch: runtime.GOARCH}
	version, err := exec.CommandContext(ctx, "k6", "version").Output()
	if err != nil {
		return e, fmt.Errorf("k6 version: %w", err)
	}
	e.K6Version = strings.TrimSpace(string(version))
	if meminfo, err := os.ReadFile("/proc/meminfo"); err == nil {
		if fields := strings.Fields(string(meminfo)); len(fields) > 1 {
			e.MemoryKB = fields[1] // dòng đầu: "MemTotal:  8126672 kB"
		}
	}

	req, err := http.NewRequestWithContext(ctx, http.MethodGet, api+"/api/config", nil)
	if err != nil {
		return e, err
	}
	resp, err := http.DefaultClient.Do(req)
	if err != nil {
		return e, err
	}
	defer resp.Body.Close()
	if resp.StatusCode != http.StatusOK {
		return e, fmt.Errorf("GET /api/config: %s", resp.Status)
	}
	return e, json.NewDecoder(resp.Body).Decode(&e.Backend)
}

// setMode trả backend về chế độ trước khi đo.
func setMode(api string, mode any) {
	body, _ := json.Marshal(map[string]any{"mode": mode})
	req, err := http.NewRequest(http.MethodPut, api+"/api/mode", bytes.NewReader(body))
	if err != nil {
		return
	}
	if resp, err := http.DefaultClient.Do(req); err == nil {
		resp.Body.Close()
	}
}

func parseLevels(s string) ([]int, error) {
	var levels []int
	for _, part := range strings.Split(s, ",") {
		n, err := strconv.Atoi(strings.TrimSpace(part))
		if err != nil || n < 1 {
			return nil, fmt.Errorf("LEVELS must be positive integers separated by commas, got %q", s)
		}
		levels = append(levels, n)
	}
	return levels, nil
}

func env(name, def string) string {
	if v := os.Getenv(name); v != "" {
		return v
	}
	return def
}

func writeJSON(path string, v any) error {
	data, err := json.MarshalIndent(v, "", "  ")
	if err != nil {
		return err
	}
	return os.WriteFile(path, append(data, '\n'), 0o644)
}
