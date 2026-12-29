# Self-assessment — Seminar C5: Multi-layer caching và cache stampede

Submitted by: 21120460 — Nguyễn Tấn Hùng

Total I claim: 100 / 100

| Criterion | Max | I claim | Evidence |
|---|---|---|---|
| 1. The question and the baseline | 15 | 15 | REPORT.md mục 1 (một câu hỏi, hai chỉ số: số truy vấn database và p95 latency tính bằng ms); mục 2 (hai chế độ chỉ khác một nhánh `if` trong `internal/cache/service.go`, và danh sách những gì giữ cố định) |
| 2. The measurement re-runs | 30 | 30 | README.md mục Benchmark (`docker compose run --rm --build measure`); dữ liệu thô trong `results/20261229T081304Z/raw/`; `summary.md` cùng thư mục có trung vị, nhỏ nhất, lớn nhất của 5 lần đo; lượt đo đầy đủ thứ hai ở `results/20261229T040221Z/` |
| 3. Findings and recommendation | 20 | 20 | REPORT.md mục 5 (kết quả, gồm cả mức 10 và 50 request chưa thấy lợi ích về latency), mục 6 (đánh đổi), mục 7 (khi nào không nên dùng), mục 8 (giới hạn) |
| 4. The talk | 15 | 15 | Video trong TALK.md; slides.pdf trang 2 (câu hỏi), trang 10 (demo), trang 12 và 13 (con số chính kèm khoảng dao động), trang 15 (khuyến nghị) |
| 5. Sources and facts | 10 | 10 | REPORT.md mục 9 (6 nguồn chính thức, có ngày đọc); slides.pdf trang 17; AI-LOG.md mục "Nguồn đã đọc" (nguồn của các phiên bản) |
| 6. AI-LOG.md | 10 | 10 | AI-LOG.md: mục Changed / Rejected của từng giai đoạn; Giai đoạn 7, vấn đề 6 đến 9 (lỗi của AI và cách phát hiện) |

## What I did not manage

- Chưa thử cài đặt lại từ một bản clone mới sau khi project hoàn thành. Benchmark mới chỉ chạy trên một máy (Apple M5), nên máy khác có thể cho số ms khác.
- REPORT.md ghi phiên bản của Go, PostgreSQL, Redis và k6 nhưng chưa dẫn nguồn cho các phiên bản đó ngay trong báo cáo. Nguồn chỉ có trong AI-LOG.md.
- Ở 10 và 50 request, khoảng dao động của hai chế độ chồng lên nhau, nên chưa kết luận được về latency ở mức tải thấp.
- Chỉ đo với một backend. Trường hợp nhiều backend, và các cách khác như khóa phân tán, chỉ được nêu trên lý thuyết.

## What I would do differently

- Tra tài liệu chính thức cho các thuật ngữ trước khi viết. Request Coalescing (kỹ thuật) và Singleflight (thư viện) bị dùng lẫn cho tới lúc làm slide, nên phải sửa lại câu hỏi nghiên cứu, báo cáo và slide.
- Đo thêm với nhiều backend, vì đó là giới hạn lớn nhất của cách gộp request trong ứng dụng.
