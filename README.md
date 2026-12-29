# Multi-layer Caching và Cache Stampede (C5)

Câu hỏi nghiên cứu: khi một hot key hết hạn ở cả L1 và L2 cache, kỹ thuật Request Coalescing giúp giảm bao nhiêu truy vấn xuống database và ảnh hưởng như thế nào đến response latency?

**Kết quả và khuyến nghị:** xem [REPORT.md](REPORT.md). Nhật ký dùng AI: [AI-LOG.md](AI-LOG.md). Slide: [slides.pdf](slides.pdf). Video thuyết trình: [TALK.md](TALK.md). Tự đánh giá: [SELF_ASSESSMENT_REPORT.md](SELF_ASSESSMENT_REPORT.md).

## Yêu cầu

Chỉ cần Docker đang chạy (có Docker Compose). Không phải cài Go, PostgreSQL hay Redis.

## Chạy project

```bash
docker compose up -d --build --wait   # build, khởi chạy, đợi đến khi cả 3 service healthy
docker compose run --rm demo          # xem cache hoạt động: tự gọi API và in bảng kết quả (khoảng 10 giây)
docker compose run --rm stampede      # tái hiện cache stampede, so sánh có và không có Singleflight (khoảng 15 giây)
docker compose run --rm measure       # benchmark chính thức, khoảng 11 phút (xem mục Benchmark)
docker compose run --rm test          # unit test và integration test (lần đầu tải thêm image Go nên lâu)
docker compose logs app               # xem log của backend
docker compose down                   # dừng, giữ lại dữ liệu PostgreSQL
docker compose down --volumes         # dừng và XÓA dữ liệu PostgreSQL của project
```

Sau khi khởi chạy, mở trên trình duyệt:

- **http://localhost:8080: dashboard**, chạy thử hai chế độ và xem kết quả benchmark
- http://localhost:8080/health: `"status":"ok"`
- http://localhost:8080/api/products/1: thông tin sản phẩm số 1
- http://localhost:8080/api/products/1/cache: sản phẩm số 1 đang nằm ở tầng cache nào, còn bao lâu hết hạn
- http://localhost:8080/api/metrics: số cache hit, cache miss và truy vấn database

## API

| Endpoint | Kết quả |
|---|---|
| `GET /api/products/:id` | 200: thông tin sản phẩm · 400: id không phải số nguyên dương · 404: không có sản phẩm · 500: lỗi database · 504: quá 5 giây |
| `GET /api/products/:id/cache` | Trạng thái cache của sản phẩm. Chỉ xem, không làm thay đổi cache hay số đếm |
| `GET /api/metrics` | Các bộ đếm, tính từ lúc backend khởi động |
| `POST /api/experiments` | Dashboard dùng để chạy thử, trả số liệu theo từng dòng JSON trong lúc chạy · 400: cấu hình sai · 409: đang có thí nghiệm khác |
| `GET /api/experiments` | Có thí nghiệm nào đang chạy không, đã chạy bao nhiêu lần |
| `GET /api/benchmark` | Kết quả benchmark chính thức mới nhất trong `results/` |
| `GET /api/config` | Cấu hình backend đang dùng: TTL, độ trễ, số kết nối |
| `PUT /api/mode` | Đổi chế độ, body `{"mode":"baseline"}` hoặc `{"mode":"treatment"}` · 400: giá trị sai |
| `GET /health` | 200: PostgreSQL và Redis đều kết nối được · 503: có service lỗi |

Backend tự tạo bảng `products` và thêm 1.000 sản phẩm khi khởi động ([schema.sql](internal/product/schema.sql)). Dữ liệu tính theo công thức cố định nên máy nào cũng giống nhau.

## Cache hoạt động thế nào

1. Tìm trong L1 (bộ nhớ của backend, sống 2 giây). Có thì trả ngay.
2. Không có thì tìm trong L2 (Redis, sống 5 giây). Có thì chép lên L1 rồi trả.
3. Cả hai không có thì truy vấn PostgreSQL, lưu vào L2 và L1 rồi trả.

Header `X-Cache` của response cho biết dữ liệu lấy từ `L1`, `L2`, `DB`, hay `SHARED` (dùng chung kết quả của request khác). Redis lỗi thì API vẫn chạy, lấy dữ liệu từ PostgreSQL.

Sửa dữ liệu trong PostgreSQL xong, API có thể còn trả giá trị cũ tối đa khoảng 7 giây (5 giây ở L2 cộng 2 giây ở L1).

## Hai chế độ thí nghiệm

Khi L1 không có dữ liệu, cả hai chế độ gọi cùng một hàm `load` (hỏi L2, rồi PostgreSQL). Chỉ khác cách gọi ([service.go](internal/cache/service.go)):

- **Baseline:** mỗi request tự gọi `load`. 100 request cùng lúc thì tạo 100 truy vấn.
- **Treatment:** gọi `load` qua Singleflight. Request đầu tiên chạy `load`, các request cùng sản phẩm chờ và dùng chung kết quả.

Request được gộp đếm riêng ở `coalesced`, không tính là cache hit. Đổi số request của lệnh demo: `docker compose run --rm stampede 200`.

Backend khởi động ở chế độ `CACHE_MODE`. Đổi khi đang chạy:

```bash
curl -X PUT -d '{"mode":"treatment"}' http://localhost:8080/api/mode
```

## Dashboard

Mở http://localhost:8080. Trang có hai khu tách biệt:

- **Chạy thử:** chọn chế độ, số request đồng thời, TTL, độ trễ database rồi bấm nút. Backend nạp cache, sau đó cứ 0,5 giây cho một đợt request cùng hỏi một sản phẩm, đủ lâu để cache hết hạn ít nhất một lần. Số liệu là của một lần chạy, đo bên trong backend, **không phải kết quả chính thức**.
- **Benchmark chính thức:** đọc từ `results/`, lấy lần đo mới nhất có đủ 2 kịch bản, 4 mức đồng thời và ít nhất 5 lần đo.

Mỗi lần chạy thử dùng cache và bộ đếm riêng, không ảnh hưởng tới API chính. Nó vẫn dùng chung CPU và database, nên đừng bấm chạy thử trong lúc đo benchmark: phép đo sẽ phát hiện và dừng.

## Benchmark

```bash
docker compose up -d --build --wait
docker compose run --rm --build measure
```

Lệnh này chạy 80 lần đo: 2 kịch bản × 4 mức đồng thời (10, 50, 100, 200) × 2 chế độ × 5 lần. **Đừng gọi API trong lúc đo**: nếu backend nhận request không phải từ k6, phép đo sẽ báo lỗi và dừng.

| Kịch bản | Cách đo |
|---|---|
| Hot Key Expiration | Nạp cache, đợi L1 và L2 tự hết hạn, rồi mỗi người dùng ảo gửi 1 request vào cùng một thời điểm |
| Warm Cache | Nạp cache, rồi các người dùng ảo gửi request liên tục trong 2,5 giây, khi L2 vẫn còn hiệu lực |

Kết quả của mỗi lần chạy nằm trong một thư mục `results/<thời gian UTC>/`:

| File | Nội dung |
|---|---|
| `raw/*.json` | Kết quả thô k6 ghi ra, mỗi lần đo một file |
| `runs.csv` | Mỗi lần đo một dòng |
| `summary.md`, `summary.json` | Trung vị, nhỏ nhất, lớn nhất và tỷ lệ giảm truy vấn |
| `environment.json` | Cấu hình backend, phiên bản k6, số CPU |

Latency không gồm thời gian mở kết nối, vì kết nối được mở sẵn. Chạy thử nhanh: `RUNS=1 LEVELS=10,100 SCENARIOS=hot docker compose run --rm measure`.

Kết quả đã có:

- `results/20261229T081304Z/`: benchmark chính thức, nguồn số liệu của REPORT.md.
- `results/20261229T040221Z/`: một lượt benchmark đầy đủ khác trên cùng máy, dùng để đối chiếu.
- `results/pool-check-50/`, `results/pool-check-90/`: thí nghiệm phụ, 90 request đồng thời với 50 và 90 kết nối PostgreSQL. Chạy lại bằng cách đặt `DB_MAX_CONNS` trong `.env`, `docker compose up -d --wait`, rồi `LEVELS=90 SCENARIOS=hot docker compose run --rm measure`.

## Cấu hình

Không cần tạo `.env` để chạy. Muốn đổi giá trị thì `cp .env.example .env` rồi sửa.

| Biến | Mặc định | Ý nghĩa |
|---|---|---|
| `APP_PORT` | `8080` | Cổng truy cập backend trên máy bạn |
| `POSTGRES_USER`, `POSTGRES_PASSWORD`, `POSTGRES_DB` | `seminar` | Tài khoản và tên database |
| `DB_MAX_CONNS` | `50` | Số kết nối từ backend tới PostgreSQL, được mở sẵn |
| `DB_QUERY_DELAY` | `50ms` | Độ trễ giả lập cho mỗi truy vấn sản phẩm, từ `0` đến `2s` |
| `L1_TTL` | `2s` | Thời gian sống của cache trong bộ nhớ |
| `L2_TTL` | `5s` | Thời gian sống của cache trên Redis |
| `CACHE_MODE` | `baseline` | Chế độ lúc khởi động: `baseline` hoặc `treatment` |

Sửa `.env` xong phải chạy lại `docker compose up -d --build --wait` để áp dụng.

PostgreSQL và Redis không mở cổng ra máy host. Truy cập bằng:

```bash
docker compose exec postgres psql -U seminar -d seminar
docker compose exec redis redis-cli
```

## Lỗi thường gặp

- **`failed to connect to the docker API`**: Docker Desktop chưa chạy. Mở lên rồi thử lại.
- **`port is already allocated`** hoặc **`address already in use`**: cổng 8080 đang bị dùng. Đặt `APP_PORT=8081` trong `.env`.
- **`password authentication failed`** sau khi đổi mật khẩu trong `.env`: PostgreSQL chỉ đọc mật khẩu ở lần khởi tạo đầu tiên. Chạy `docker compose down --volumes` rồi khởi chạy lại (mất dữ liệu cũ).
