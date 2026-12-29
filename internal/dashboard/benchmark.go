package dashboard

import (
	"embed"
	"encoding/json"
	"io/fs"
	"log/slog"
	"net/http"
	"os"
	"path/filepath"
	"slices"

	"cachestampede/internal/web"
)

//go:embed static
var static embed.FS

// StaticHandler trả các file HTML, CSS và JavaScript của dashboard.
func StaticHandler() http.Handler {
	files, err := fs.Sub(static, "static")
	if err != nil {
		panic(err) // thư mục static được nhúng lúc biên dịch nên luôn tồn tại
	}
	return http.FileServerFS(files)
}

type benchmark struct {
	Name        string          `json:"name"`
	Environment json.RawMessage `json:"environment"`
	Cells       json.RawMessage `json:"cells"`
}

// BenchmarkHandler xử lý GET /api/benchmark: trả kết quả benchmark chính thức mới
// nhất trong dir, đọc từ file mà "docker compose run --rm measure" ghi ra.
func BenchmarkHandler(dir string) http.HandlerFunc {
	return func(w http.ResponseWriter, _ *http.Request) {
		b, ok := latestOfficial(dir)
		if !ok {
			web.WriteError(w, http.StatusNotFound, "no official benchmark result")
			return
		}
		web.WriteJSON(w, http.StatusOK, b)
	}
}

// latestOfficial bỏ qua các lần chạy thử: chỉ nhận kết quả đủ 4 mức đồng thời, đủ
// 2 kịch bản và ít nhất 5 lần đo.
func latestOfficial(dir string) (benchmark, bool) {
	entries, err := os.ReadDir(dir) // sắp theo tên, tức theo thời gian
	if err != nil {
		slog.Warn("read benchmark results", "error", err)
		return benchmark{}, false
	}
	for _, entry := range slices.Backward(entries) {
		path := filepath.Join(dir, entry.Name())
		environment, err1 := os.ReadFile(filepath.Join(path, "environment.json"))
		cells, err2 := os.ReadFile(filepath.Join(path, "summary.json"))
		if err1 != nil || err2 != nil {
			continue
		}
		var env struct {
			Runs   int   `json:"runs_per_cell"`
			Levels []int `json:"concurrency_levels"`
		}
		var parsed []struct {
			Scenario string `json:"scenario"`
		}
		if json.Unmarshal(environment, &env) != nil || json.Unmarshal(cells, &parsed) != nil {
			continue
		}
		const wantCells = 2 * 4 * 2 // kịch bản x mức đồng thời x chế độ
		if env.Runs >= 5 && slices.Equal(env.Levels, []int{10, 50, 100, 200}) && len(parsed) == wantCells {
			return benchmark{entry.Name(), environment, cells}, true
		}
	}
	return benchmark{}, false
}
