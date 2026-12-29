# AI-LOG

**Công cụ:** Claude Code (model Claude Opus 5.6), chạy trong VS Code.

**Người thực hiện:** Nguyễn Tấn Hùng, MSSV 21120460.

**Dùng cho phần nào:** toàn bộ source code, test, benchmark, dashboard, báo cáo, slide và lời thuyết trình đều do AI viết theo yêu cầu của nhóm. Nhóm đưa yêu cầu, quyết định hướng làm, tự chạy benchmark chính thức, xem slide và yêu cầu sửa.

File này chỉ ghi những việc đã thật sự xảy ra. Mục "Nhóm kiểm chứng" do AI chép lại từ những gì nhóm đã nói và làm trong lúc chat.

## Giai đoạn 1 — Infrastructure (2026-12-29)

**Phần AI làm:** toàn bộ source code, Dockerfile, Docker Compose, Makefile, unit test, README.

### Vấn đề phát hiện và cách xử lý

| # | Vấn đề | Phát hiện bằng cách nào | Xử lý |
|---|---|---|---|
| 1 | Cổng 5432 trên máy đã bị một PostgreSQL cài sẵn chiếm | `lsof` trước khi viết Compose | Không mở cổng PostgreSQL và Redis ra host |
| 2 | Từ PostgreSQL 18, volume của image chuyển từ `/var/lib/postgresql/data` sang `/var/lib/postgresql` | Đọc tài liệu của image | Dùng đường dẫn mới |
| 3 | Pool mặc định của pgx là max(4, số CPU), nên mỗi máy có cấu hình kết nối khác nhau và benchmark sẽ khó so sánh | Đọc `go doc pgxpool.ParseConfig` | Cố định `pool_max_conns` (mặc định 50) |
| 4 | Mặc định go-redis không tuân theo deadline của context khi đọc/ghi | Đọc `Options.ContextTimeoutEnabled` trong source v9.24.1 | Bật tùy chọn này; kiểm tra bằng cách pause Redis, `/health` trả 503 sau 2,0 giây |
| 5 | AI viết `make test` gọi Go trên máy host, trong khi yêu cầu là toàn bộ project chạy bằng Docker Compose | Rà lại sau khi báo "hoàn thành" | Thêm service `test` trong Compose, `make test` chạy trong Docker |
| 6 | Script AI dùng để thử các ca khởi động lỗi gọi lệnh `timeout`, macOS không có, nên cả 5 ca không hề chạy | Đọc output thấy `exit=127`, không phải exit code của backend | Bỏ `timeout`, chạy lại cả 5 ca |

### Phương án đã cân nhắc và không dùng

| Phương án | Lý do |
|---|---|
| `pgxpool.New2` (tài liệu pgx 5.14.1 khuyến nghị thay cho `New`) | Tài liệu ghi API này chưa được semantic versioning đảm bảo; project không cần tính năng mới của nó |
| PostgreSQL 19.0 | Là bản `.0` đầu tiên của nhánh 19; chọn 18.7 cho an toàn |

### Kiểm tra AI đã chạy

- `go vet`, `go test -race ./...`: đạt.
- `make up`: cả 3 service healthy, `/health` trả 200.
- Stop và pause lần lượt Redis, PostgreSQL: `/health` trả 503 và chỉ đúng service lỗi; tự hồi phục sau khi bật lại.
- `docker compose stop app`: tắt mềm, exit code 0.
- Khởi động với cấu hình sai (thiếu `DATABASE_URL`, sai mật khẩu, không tìm thấy PostgreSQL, không tìm thấy Redis, `REDIS_URL` sai định dạng): cả 5 ca dừng với exit code 1, log nêu đúng nguyên nhân, không lộ mật khẩu.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: chưa ghi nhận lần kiểm tra riêng nào cho giai đoạn này. Khi nhóm tự chạy benchmark ở Giai đoạn 5, backend, PostgreSQL và Redis chạy được suốt 80 lần đo.
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao):
  - Báo cáo của AI viết quá chung ("chạy cùng nhau bằng một lệnh"), đọc không biết AI đã làm gì. Nhóm yêu cầu viết lại, nêu rõ từng việc như cài đặt Docker.
- Rejected (nhóm đã bác bỏ gì, vì sao): không có.

## Giai đoạn 2 — Product API (2026-12-29)

**Phần AI làm:** bảng và seed dữ liệu, repository, handler, độ trễ giả lập, unit test, integration test với PostgreSQL thật.

### Quyết định và phương án không dùng

| Chọn | Không dùng | Lý do |
|---|---|---|
| Backend tự tạo bảng và seed khi khởi động | Script trong `/docker-entrypoint-initdb.d` | Script đó chỉ chạy khi database còn trống, nên máy đã chạy Giai đoạn 1 sẽ không có bảng `products` |
| `pg_sleep` trong câu SQL | `time.Sleep` trong Go | `time.Sleep` không giữ kết nối database, nên không phản ánh tải lên database khi nhiều request cùng lúc |
| Seed bằng công thức từ id | `random()` | Mọi máy phải có dữ liệu giống nhau |
| `go test -count=1` | `go test` mặc định | Go dùng lại kết quả test cũ, không biết dữ liệu trong PostgreSQL đã đổi |

### Kiểm tra AI đã chạy

- `make test`: đạt, gồm integration test với PostgreSQL thật.
- Seed trên hai database độc lập (một bản đang dùng, một bản mới tinh): cùng 1.000 dòng, cùng checksum MD5 `5ea14df5871973264eef711e7f25fa3c`.
- Sửa `stock` trực tiếp trong PostgreSQL: API trả giá trị mới ngay.
- `EXPLAIN ANALYZE` với id không tồn tại: `pg_sleep` vẫn chạy, đúng một lần.
- `DB_QUERY_DELAY` bằng 0, 50ms, 200ms: một request mất lần lượt khoảng 3, 53–59 và 206 ms. Giá trị `50` (thiếu đơn vị): backend dừng và báo lỗi.
- 200 request đồng thời: cả 200 trả về HTTP 200. Đây chỉ là kiểm tra API không lỗi, không phải số liệu benchmark.
- Tắt PostgreSQL: API trả 500, không lộ chi tiết lỗi; bật lại thì tự hồi phục.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: chưa ghi nhận lần kiểm tra riêng nào cho giai đoạn này. Benchmark nhóm tự chạy ở Giai đoạn 5 gọi chính API sản phẩm này, không request nào lỗi.
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao):
  - Bỏ Makefile, dùng thẳng lệnh `docker compose`. Lý do: project đã chạy hoàn toàn bằng Docker nên `make` là thừa và phải cài thêm. Các lệnh `make ...` nhắc đến trong nhật ký này là lệnh cũ, trước khi thay đổi.
- Rejected (nhóm đã bác bỏ gì, vì sao):
  - AI ghi "chưa thử trên Linux, Windows" là vấn đề còn tồn tại. Nhóm bác bỏ: project chạy hoàn toàn trong Docker nên không cần coi đây là việc phải làm riêng cho từng hệ điều hành.

## Giai đoạn 3 — Multi-layer Caching (2026-12-29)

**Phần AI làm:** cache L1 và L2, cache-aside, bộ đếm, API xem metrics và trạng thái cache, test.

### Vấn đề phát hiện và cách xử lý

| # | Vấn đề | Phát hiện bằng cách nào | Xử lý |
|---|---|---|---|
| 1 | Pool mặc định của go-redis là 10 × số CPU, nên mỗi máy một khác | Đọc `Options.PoolSize` trong source v9.24.1 | Cố định `pool_size=200` |
| 2 | Với Redis, TTL bằng 0 nghĩa là không bao giờ hết hạn | Đọc tài liệu `Client.Set` | Chặn TTL dưới 10 ms khi đọc cấu hình |
| 3 | go-redis mặc định thử kết nối 5 lần, làm API chậm khi Redis chết | Đọc `Options.DialerRetries` | Giảm xuống 1 lần |
| 4 | 300 request trên 100 sản phẩm tạo 102 truy vấn thay vì 100 | So số đếm với số mong đợi, nghi cache lỗi | Chạy tách đợt: luôn đúng 100 rồi 0. Truy vấn thừa đến từ các request cùng sản phẩm chạy chồng lên nhau, không phải lỗi cache. Không sửa, vì đây là hành vi của Baseline |

### Kiểm tra AI đã chạy

- `docker compose run --rm test`: đạt, có race detector, dùng Redis và PostgreSQL thật.
- Gọi API theo thời gian: DB lúc đầu, L1 ngay sau đó, L2 sau 2,3 giây, DB sau 5,6 giây.
- Đối chiếu `db_queries` với `pg_stat_user_tables` của PostgreSQL: cùng là 106.
- Tắt Redis: API vẫn trả 200 từ PostgreSQL. Làm treo Redis: request vào database mất khoảng 1,07 giây (chờ timeout 0,5 giây khi đọc và 0,5 giây khi ghi).

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: thử cách kiểm chứng bằng trình duyệt mà AI hướng dẫn, không xem được kết quả vì chuyển tab và bấm request mất quá nhiều thời gian (xem mục Changed).
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao):
  - AI hướng dẫn kiểm chứng bằng cách mở 3 tab trình duyệt và tự canh thời gian. Nhóm thử và thấy không làm được, vì L1 chỉ sống 2 giây, chuyển tab xong thì đã hết hạn. Thay bằng `docker compose run --rm demo`, tự gọi API đúng thời điểm và in bảng kết quả.
- Rejected (nhóm đã bác bỏ gì, vì sao): không có.

## Giai đoạn 4 — Cache Stampede Prevention (2026-12-29)

**Phần AI làm:** chế độ Treatment dùng Singleflight, API đổi chế độ, lệnh tái hiện stampede, test.

### Quyết định và phương án không dùng

| Chọn | Không dùng | Lý do |
|---|---|---|
| Singleflight bọc cả bước hỏi L2 và database | Chỉ bọc database | Request đã thấy L2 trống nhưng đến trễ một nhịp sẽ tạo thêm truy vấn. Đã thử bằng cách sửa code thành phương án này: test báo 2 truy vấn thay vì 1 |
| Tự đánh dấu request chạy `load` | Đếm bằng `Result.Shared` | `Shared` bằng true cho cả request đi đầu (đọc source v0.25.0), đếm bằng nó sẽ dư |
| `DoChan` với context tách khỏi request đầu | `Do` với context của request đầu | Client đầu tiên ngắt kết nối sẽ làm hỏng mọi request đang chờ |

### Vấn đề phát hiện và cách xử lý

| # | Vấn đề | Phát hiện bằng cách nào | Xử lý |
|---|---|---|---|
| 1 | Baseline phải mở thêm nhiều kết nối ngay lúc stampede còn Treatment thì không, nên latency của Baseline bị cộng thêm | Rà lại điều kiện so sánh | Mở sẵn đủ 50 kết nối PostgreSQL và 200 kết nối Redis cho cả hai chế độ; kiểm tra bằng `pg_stat_activity` và `redis-cli info clients` |
| 2 | Lần đầu chạy kiểm tra sửa sai code và chạy lặp test, lệnh shell của AI sai cú pháp nên không có gì được chạy | Đọc output thấy `command not found` | Sửa lệnh và chạy lại |

### Kiểm tra AI đã chạy

- Test đạt, có race detector; riêng package cache chạy lặp 8 lần không lỗi.
- Tái hiện stampede với 10, 50, 100, 200 request, mỗi mức một lần: Baseline tạo 10, 50, 100, 200 truy vấn; Treatment luôn 1 truy vấn. Không request nào lỗi.
- Đối chiếu `db_queries` với `pg_stat_user_tables` của PostgreSQL: cùng là 264.
- Quan sát từ một lần chạy, chưa phải kết luận: ở 10 và 50 request, latency của Treatment không thấp hơn Baseline; ở 100 và 200 thì thấp hơn. Giả thuyết: do pool chỉ có 50 kết nối nên Baseline phải xếp hàng. Cần kiểm chứng ở Giai đoạn 5.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: kiểm chứng qua lần đo ở Giai đoạn 5: Baseline tạo 10, 50, 100, 200 truy vấn, Treatment luôn 1 truy vấn.
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao): không có.
- Rejected (nhóm đã bác bỏ gì, vì sao): không có.

## Giai đoạn 5 — Automated Benchmark (2026-12-29)

**Phần AI làm:** kịch bản k6, chương trình chạy và tổng hợp phép đo, test cho phần tính toán, chạy benchmark.

### Quyết định và phương án không dùng

| Chọn | Không dùng | Lý do |
|---|---|---|
| Đợi TTL hết hạn tự nhiên | Xóa key bằng tay | Đúng với tình huống trong câu hỏi nghiên cứu |
| Chỉ số riêng cho request sản phẩm trong lúc đo | `http_req_duration` có sẵn của k6 | Chỉ số có sẵn gộp cả request chuẩn bị (nạp cache, xem trạng thái), làm sai percentile |
| Chạy xen kẽ hai chế độ, đổi thứ tự mỗi vòng | Chạy hết Baseline rồi tới Treatment | Máy nóng dần hoặc có việc nền sẽ chỉ ảnh hưởng một chế độ |
| Dừng khi số request của k6 và backend lệch nhau, hoặc khi có request phải mở kết nối mới | Bỏ qua | Số liệu bị lẫn thì không dùng được. Đã thử bằng cách gọi API trong lúc đo: phép đo báo lỗi và dừng |

### Giả thuyết đã kiểm chứng

Ở Giai đoạn 4, Treatment chỉ nhanh hơn từ mức 100 request. Giả thuyết: Baseline phải xếp hàng chờ 50 kết nối PostgreSQL. Thử với 90 request, chỉ đổi số kết nối, mỗi ô 5 lần đo:

| Số kết nối | p95 Baseline | p95 Treatment |
|---|---|---|
| 50 | 117,8 ms (112,3–119,1) | 59,7 ms (56,9–63,5) |
| 90 | 65,4 ms (62,3–76,6) | 59,7 ms (55,9–61,2) |

Đủ kết nối thì phần lớn chênh lệch biến mất, nên giả thuyết đúng. Số truy vấn không đổi: 90 so với 1.

### Kiểm tra AI đã chạy

- Benchmark chính thức: 80 lần đo, không request nào lỗi. Trên toàn bộ thời gian chạy, backend và `pg_stat_user_tables` của PostgreSQL cùng đếm 2.101 truy vấn.
- Throughput Warm Cache trên 100.000 req/s trông bất thường nên đã đối chiếu: số request k6 gửi và backend nhận khớp nhau.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: tự chạy benchmark đầy đủ (`docker compose run --rm measure`), khoảng 11 phút, đủ 80 lần đo, không request nào lỗi. Kết quả lưu ở `results/20261229T081304Z/`. Ở 200 request: truy vấn database từ 200 còn 1, p95 từ 218,6 ms còn 59,4 ms. Số truy vấn giống hệt lượt AI đo trước, p95 gần như trùng.
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao): không có.
- Rejected (nhóm đã bác bỏ gì, vì sao): không có.

## Giai đoạn 6 — Dashboard (2026-12-29)

**Phần AI làm:** giao diện, API chạy thí nghiệm tương tác, API đọc kết quả benchmark, test.

### Quyết định và phương án không dùng

| Chọn | Không dùng | Lý do |
|---|---|---|
| Backend tạo request cho phần chạy thử | Trình duyệt gửi 200 request | Trình duyệt giới hạn số kết nối đồng thời tới một địa chỉ nên không tạo được stampede thật |
| Mỗi thí nghiệm có cache và bộ đếm riêng | Đổi TTL, chế độ của API chính | Tránh để cấu hình thử nghiệm lọt vào benchmark |
| Chart.js nằm sẵn trong project | Tải từ CDN | Demo không cần Internet; đã đối chiếu checksum với npm |

### Vấn đề phát hiện và cách xử lý

| # | Vấn đề | Phát hiện bằng cách nào | Xử lý |
|---|---|---|---|
| 1 | Đổi cấu hình rồi chạy lại, bảng so sánh vẫn hiện số của cấu hình cũ cho tới khi chạy xong | Cho Chrome tự bấm và đọc nội dung bảng | Xóa số cũ ngay khi bắt đầu |
| 2 | Tỷ lệ hit của Treatment thấp hơn Baseline, người xem dễ hiểu là Singleflight làm cache kém đi | Đọc kết quả chạy thử (78% so với 94%) | Thêm chú thích: request được gộp không tính là hit |
| 3 | Thí nghiệm trên dashboard dùng bộ đếm riêng nên cơ chế chống nhiễu cũ của benchmark không thấy nó | Rà lại thiết kế | Benchmark kiểm tra thêm số thí nghiệm đã chạy. Lần thử đầu không báo lỗi vì bấm trúng lúc benchmark đang chờ; thử lại đúng lúc đang đo thì phát hiện được |

### Kiểm tra AI đã chạy

- Test đạt, có race detector: Baseline đạt đỉnh N truy vấn, Treatment 1; mỗi lúc một thí nghiệm; đóng trình duyệt thì thí nghiệm dừng.
- Dùng Chrome thật để bấm thử: so sánh cả hai, đổi cấu hình, dừng giữa chừng, mở hai tab, nhập sai, nền tối, cỡ điện thoại. Không có lỗi JavaScript, không tải gì từ Internet.
- Chạy thử không làm thay đổi `/api/metrics` của API chính.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: mở dashboard tại http://localhost:8080 và chạy thử. Chạy lại thấy kết quả vẫn như vậy, nên chọn demo thành hai lần chạy riêng (xem Giai đoạn 7).
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao): không có.
- Rejected (nhóm đã bác bỏ gì, vì sao): không có.

## Giai đoạn 7 — Báo cáo (2026-12-29)

**Phần AI làm:** viết REPORT.md, cập nhật README, soạn slide (`slides.html`), lời thuyết trình (`script-thuyet-trinh.txt`), kịch bản demo (`DEMO.md`), đổi màu Treatment trên dashboard sang xanh lá cho khớp slide, xuất `slides.pdf` từ `slides.html`, soạn nháp SELF_ASSESSMENT_REPORT.md. Bản nộp chỉ giữ `slides.pdf`; `slides.html`, lời thuyết trình và kịch bản demo là file làm việc nên không nộp.

### Vấn đề phát hiện và cách xử lý

| # | Vấn đề | Phát hiện bằng cách nào | Xử lý |
|---|---|---|---|
| 1 | Nhóm chỉ hỏi bước tiếp theo là gì, AI đã tự bắt đầu Giai đoạn 7 | Nhóm yêu cầu dừng | AI dừng lại, chỉ viết báo cáo sau khi nhóm yêu cầu |
| 2 | Bản slide đầu tiên vào thẳng câu hỏi và kết quả, thiếu giới thiệu, lý thuyết caching và phần demo | Nhóm xem và yêu cầu làm lại theo đề cương 15 slide | Làm lại toàn bộ, thêm lý thuyết, sơ đồ kiến trúc, demo, speaker notes |
| 3 | Bản slide thứ hai: phần lý thuyết nói về project thay vì về caching, chưa nêu khác biệt RAM và disk, slide phòng tránh và slide kiến trúc khó hiểu, chuyển động gây rối | Nhóm xem từng slide và góp ý | Vẽ lại slide 1, 3, 4, 5, 6, 7, 9, bỏ hết chuyển động |
| 4 | Trang Microsoft Learn ghi độ trễ SSD là 70–150 nano giây, gần bằng RAM, mâu thuẫn với các nguồn khác | So với bài giảng của CMU và trang caching của AWS | Không dùng con số SSD, chỉ dùng số của RAM và ổ đĩa từ |
| 5 | Ở mức 10 request, chênh lệch p95 đổi chiều giữa hai lượt benchmark: Treatment thấp hơn 6% ở lượt đầu, cao hơn 4% ở lượt sau | So sánh hai lượt | Báo cáo không kết luận chế độ nào nhanh hơn ở mức 10 và 50 |
| 6 | AI nói sai về Singleflight và đổi ý hai lần mà không tra nguồn: lúc đầu ghi là thư viện của Go, nhóm hỏi lại thì đồng ý ngay rằng đó là tên giải pháp, sau đó lại đổi về thư viện | Nhóm tự tìm trên Google, thấy Request Coalescing mới là tên kỹ thuật, và yêu cầu AI tìm hiểu kỹ thay vì nói theo | Đọc tài liệu Go và bài của AWS: Request Coalescing là kỹ thuật, Singleflight là package của Go để làm việc đó. Sửa lại slide và lời nói |
| 7 | AI khuyên giữ chữ "cơ chế Singleflight" trong câu hỏi nghiên cứu | Nhóm chỉ ra đây là seminar về cache, không phải về Go. Đối chiếu đề của thầy: đề cũng chỉ nói về khóa "coalesces requests" | Đổi câu hỏi thành "kỹ thuật Request Coalescing" trong slide, REPORT.md và README.md. Phép đo và số liệu không đổi |
| 8 | Slide 7 ghi "chỉ gộp được trong từng backend" như điểm yếu của cả kỹ thuật | Đọc bài của AWS khi tra lại mục 6: Nginx và Varnish cũng gộp request được | Ghi rõ giới hạn này là của cách gộp bên trong ứng dụng |
| 9 | Slide demo ghi 7 bước chép theo đề cương, trong đó có "nạp cache rồi chờ hết hạn", nhưng dashboard gửi request liên tục từ đầu chứ không chờ | Nhóm đọc slide, thấy không khớp với lời nói và hỏi lại | Viết lại phần demo cho đúng cách dashboard chạy. Bước nạp rồi chờ chỉ thuộc về benchmark chính thức |

### Kiểm tra AI đã chạy

- Tính lại trung vị, nhỏ nhất, lớn nhất của kịch bản Hot Key từ `runs.csv`: khớp với bảng trong REPORT.md.
- Dò các số thập phân ở mục 1 và mục 5 của REPORT.md: số nào cũng có trong `summary.md` của các lượt đo.
- In thử REPORT.md ra khổ A4: 3 trang.
- Số liệu chính trong báo cáo là lượt `results/20261229T081304Z/`, do nhóm tự chạy trên máy của mình.
- Mở toàn bộ slide bằng Chrome: không slide nào tràn chữ, không lỗi JavaScript, không tải gì từ Internet.
- Chạy thử phần demo trên dashboard một lần, 200 request: Baseline đạt đỉnh 200 truy vấn, Treatment 1. Đây là một lần chạy, không phải số liệu chính thức.
- Chưa làm: cài đặt lại từ một thư mục trống sau khi project hoàn thành. Lần thử ở đầu Giai đoạn 7 bị dừng giữa chừng, và nhóm quyết định không chạy thêm.

### Nhóm kiểm chứng

- Người kiểm chứng, ngày: Nguyễn Tấn Hùng (21120460), 2026-12-29
- Đã chạy lệnh gì, thấy gì: mở `slides.html` và `script-thuyet-trinh.txt`, góp ý chi tiết từ slide 1 đến slide 11, chạy thử phần demo trên dashboard, đã quay xong video.
- Changed (nhóm đã sửa gì so với bản AI đưa ra, vì sao):
  - Nhóm mới hỏi bước tiếp theo là gì mà AI đã tự chạy Giai đoạn 7. Nhóm yêu cầu dừng: hỏi thì chỉ trả lời, khi nào nhóm bảo làm mới làm.
  - Slide 3: AI mở đầu bằng kết luận "disk chậm hơn RAM". Nhóm yêu cầu kể theo thứ tự: database lưu trên disk, disk chậm, rồi mới tới RAM và cache.
  - Slide 4: AI so sánh L1 với L2 khi chưa nói chúng là gì. Nhóm yêu cầu giải thích khái niệm trước.
  - Slide 6 đến 15: nhóm yêu cầu viết lại để có đầu có đuôi, slide sau nối tiếp slide trước.
  - Slide 8: ghi chú nằm ngay dưới hình "Không gộp" nên dễ hiểu nhầm là của hình đó. Nhóm yêu cầu sửa bố cục.
  - Slide 9: nhóm thấy sơ đồ kiến trúc chưa ổn và câu "chỉ khác ở ô viền xanh" khó nghe. AI vẽ lại và viết lại câu.
  - Demo: nhóm đổi từ một lần chạy so sánh cả hai thành hai lần chạy riêng, chờ có kết quả rồi mới nói, vì vừa chạy vừa nói khó theo dõi.
  - Nhóm đề xuất đưa phần cách đo ra sau phần demo. AI góp ý thêm và nhóm đồng ý bản cuối: slide 10 là demo, slide 11 là cách đo.
- Rejected (nhóm đã bác bỏ gì, vì sao):
  - AI định tự đo lại toàn bộ benchmark. Nhóm không đồng ý và tự chạy; số liệu chính của REPORT.md lấy từ lần chạy đó.
  - Bốn hình thời gian nhỏ ở slide 7: nhóm bỏ vì nhìn rối, thay bằng một danh sách đơn giản.
  - Dòng "Không phải cache" ở slide 8: nhóm bỏ vì không giúp người nghe hiểu thêm.
  - Chuyển động trên slide 1: nhóm bỏ vì khó nhìn.
  - AI tra quá nhiều trang chỉ để lấy số cho phần RAM và disk. Nhóm yêu cầu kiến thức cơ bản thì không tra dài dòng.

## Nguồn đã đọc

| Nội dung | Nguồn | Ngày truy cập |
|---|---|---|
| Phiên bản Go 1.27.5 | https://go.dev/dl/?mode=json | 2026-12-29 |
| Tag image golang, postgres, redis, alpine | https://github.com/docker-library/official-images/tree/master/library | 2026-12-29 |
| Volume và `PGDATA` của PostgreSQL 18 | https://github.com/docker-library/docs/blob/master/postgres/content.md | 2026-12-29 |
| `depends_on` với `service_healthy` | https://github.com/docker/docs/blob/main/content/manuals/compose/how-tos/startup-order.md | 2026-12-29 |
| pgx v5.14.1 | https://proxy.golang.org/github.com/jackc/pgx/v5/@latest và `go doc` | 2026-12-29 |
| Singleflight, golang.org/x/sync v0.25.0 | https://pkg.go.dev/golang.org/x/sync/singleflight (đọc qua `go doc` và source) | 2026-12-29 |
| Chart.js 4.6.4 | https://github.com/chartjs/Chart.js/releases/tag/v4.6.4 và https://registry.npmjs.org/chart.js/latest | 2026-12-29 |
| k6 2.4.0 | https://github.com/grafana/k6/releases/tag/v2.4.0 | 2026-12-29 |
| k6: vòng đời test, ý nghĩa `http_req_duration`, `handleSummary` | https://github.com/grafana/k6-docs/tree/main/docs/sources/k6/v2.4.x | 2026-12-29 |
| Image `curlimages/curl` 8.24.0 | https://github.com/curl/curl-container/releases | 2026-12-29 |
| Lệnh PTTL của Redis | https://github.com/redis/docs/blob/main/content/commands/pttl.md | 2026-12-29 |
| Mô hình cache-aside | https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside | 2026-12-29 |
| Lệnh SET của Redis (EX, PX) | https://redis.io/docs/latest/commands/set/ | 2026-12-29 |
| `pg_sleep` | https://www.postgresql.org/docs/18/functions-datetime.html | 2026-12-29 |
| `MaxConns` của pgxpool | https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool | 2026-12-29 |
| `Response.timings` của k6 | https://grafana.com/docs/k6/latest/javascript-api/k6-http/response/ | 2026-12-29 |
| Thundering herd, request coalescing | https://aws.amazon.com/builders-library/caching-challenges-and-strategies/ | 2026-12-29 |
| Request coalescing (địa chỉ mới của bài trên) | https://builder.aws.com/content/3K9TeXp6strMiJ4vhakpRD7BQWO/caching-challenges-and-strategies | 2026-12-29 |
| Đặt bước gộp request trước hay sau Redis: go-zero | https://github.com/zeromicro/go-zero/blob/master/core/stores/cache/cachenode.go | 2026-12-29 |
| Đặt bước gộp request trước hay sau Redis: FusionCache | https://github.com/ZiggyCreatures/FusionCache/blob/main/docs/CacheStampede.md | 2026-12-29 |
| Jitter | https://aws.amazon.com/builders-library/timeouts-retries-and-backoff-with-jitter/ | 2026-12-29 |
| Khóa phân tán bằng Redis | https://redis.io/docs/latest/develop/clients/patterns/distributed-locks/ | 2026-12-29 |
| Stale-while-revalidate, RFC 5861 | https://www.rfc-editor.org/rfc/rfc5861 | 2026-12-29 |
| Thời gian truy cập RAM và ổ đĩa từ | https://learn.microsoft.com/en-us/training/modules/cmu-cloud-storage/3-storage-devices | 2026-12-29 |
| RAM so với disk, định nghĩa cache | https://aws.amazon.com/caching/ | 2026-12-29 |
| Bài giảng memory hierarchy của CMU | https://www.cs.cmu.edu/~213/lectures/09-memory-hierarchy.pdf | 2026-12-29 |
| `shared_buffers` của PostgreSQL | https://www.postgresql.org/docs/18/runtime-config-resource.html | 2026-12-29 |
| Lệnh EXPIRE của Redis | https://redis.io/docs/latest/commands/expire/ | 2026-12-29 |
| go-redis v9.24.1 | https://proxy.golang.org/github.com/redis/go-redis/v9/@latest và `go doc` | 2026-12-29 |
