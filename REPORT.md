**Repository:** _(nhóm điền link GitHub công khai vào đây trước khi nộp)_

# C5: Multi-layer caching và cache stampede

## 1. Câu hỏi và câu trả lời

> Khi một hot key hết hạn ở cả L1 và L2 cache, kỹ thuật Request Coalescing giúp giảm bao nhiêu truy vấn xuống database và ảnh hưởng như thế nào đến response latency?

- **Truy vấn database:** N request đồng thời tạo N truy vấn khi không gộp request và chỉ 1 truy vấn khi có gộp. Với 200 request: 200 → 1, giảm 99,5%. Mọi lần đo đều cho cùng kết quả.
- **Latency:** với 200 request, p95 giảm từ 218,6 ms (213,5–224,4) xuống 59,4 ms (53,9–65,3), tức 72,8%. Với 10 và 50 request, chưa thấy khác biệt rõ.
- **Lý do:** Gộp request không làm truy vấn nhanh hơn. Nó giúp request không phải xếp hàng chờ kết nối database, nên latency chỉ giảm khi số request vượt số kết nối (mục 5).

## 2. Hệ thống và hai chế độ

Backend dùng cache-aside [1] với hai tầng: L1 trong bộ nhớ của backend (TTL 2 giây), L2 trên Redis (TTL 5 giây, đặt lúc ghi key [2]), rồi mới tới PostgreSQL. Khi một key được hỏi nhiều hết hạn ở cả hai tầng, mọi request đến cùng lúc đều đi xuống database. Đó là cache stampede.

| | Baseline | Treatment |
|---|---|---|
| Khi L1 không có dữ liệu | Mỗi request tự hỏi L2 rồi database | Request đầu tiên hỏi L2 rồi database, các request cùng key chờ và dùng chung kết quả |

Treatment gộp request bằng `golang.org/x/sync/singleflight`, thư viện bảo đảm mỗi key chỉ có một lượt gọi đang chạy tại một thời điểm [3]. Hai chế độ nằm trong cùng một chương trình, gọi cùng một hàm, và chỉ khác một nhánh `if` trong `internal/cache/service.go`.

**Giữ cố định cho cả hai chế độ:** source code, máy, dữ liệu, TTL, độ trễ database, 50 kết nối PostgreSQL và 200 kết nối Redis mở sẵn. Số kết nối được đặt cụ thể vì mặc định của pgx phụ thuộc số CPU của máy [4].

## 3. Thiết lập

| Mục | Giá trị |
|---|---|
| Máy | Apple M5, 10 CPU, 16 GB RAM, macOS 26.4.1 |
| Docker | Docker Engine 29.4.1 (được cấp 10 CPU, khoảng 8 GB RAM), Compose 5.1.3 |
| Phần mềm | Go 1.27.5, PostgreSQL 18.7, Redis 8.12.2, k6 2.4.0, pgx 5.14.1, go-redis 9.24.1, x/sync 0.25.0 |
| Dữ liệu | 1.000 sản phẩm sinh bằng công thức cố định; mọi request hỏi cùng sản phẩm số 1 |
| Độ trễ database | 50 ms mỗi truy vấn, giả lập bằng `pg_sleep` [5] trong câu SQL nên kết nối bị giữ như một truy vấn chậm thật |
| Tải | 10, 50, 100, 200 request đồng thời |

## 4. Cách đo

- **Hot Key Expiration** (trả lời câu hỏi): nạp cache, đợi L1 và L2 tự hết hạn, rồi mỗi người dùng ảo của k6 gửi 1 request vào cùng một thời điểm đã hẹn.
- **Warm Cache** (đối chứng): cache còn hiệu lực, các người dùng ảo gửi request liên tục trong 2,5 giây.

Mỗi ô đo 5 lần, tổng cộng 80 lần. Hai chế độ chạy xen kẽ và đổi thứ tự mỗi vòng. Số liệu dưới đây là **trung vị (nhỏ nhất–lớn nhất)** của 5 lần.

Latency đo từ phía k6, gồm gửi, chờ và nhận, không gồm thời gian mở kết nối [6]. Số truy vấn do backend đếm. Phép đo tự dừng nếu số request của k6 và backend lệch nhau. Chạy lại bằng:

```bash
docker compose up -d --build --wait
docker compose run --rm --build measure   # khoảng 11 phút
```

## 5. Kết quả

**Hot Key Expiration** (nguồn: `results/20261229T081304Z/`, không request nào lỗi)

| Request đồng thời | Truy vấn DB, Baseline → Treatment | Giảm | p95 Baseline (ms) | p95 Treatment (ms) | p95 thay đổi |
|---:|---:|---:|---:|---:|---:|
| 10 | 10 → 1 | 90,0% | 54,0 (53,1–55,9) | 56,2 (55,2–58,7) | +4,1% |
| 50 | 50 → 1 | 98,0% | 59,0 (57,6–60,2) | 56,6 (55,9–60,0) | −3,9% |
| 100 | 100 → 1 | 99,0% | 111,8 (110,8–113,6) | 59,3 (54,6–61,1) | **−47,0%** |
| 200 | 200 → 1 | 99,5% | 218,6 (213,5–224,4) | 59,4 (53,9–65,3) | **−72,8%** |

Ở mức 200 request, p50 cũng giảm từ 138,1 ms (135,0–139,0) xuống 58,0 ms (52,9–62,7).

**Ở 10 và 50 request, không kết luận chế độ nào nhanh hơn.** Khoảng dao động của hai chế độ chồng lên nhau. Trong một lượt benchmark đầy đủ khác trên cùng máy (`results/20261229T040221Z/`), chênh lệch ở mức 10 request còn đổi chiều: Baseline 59,2 ms, Treatment 55,6 ms. Ở mức 100 và 200, lượt đó cho kết quả tương tự: 112,3 → 61,4 ms và 219,8 → 63,4 ms.

**Warm Cache:** cả hai chế độ tạo 0 truy vấn và p95 gần như bằng nhau, ví dụ 2,6 ms (2,5–2,7) và 2,6 ms (2,5–2,9) ở mức 200. Chưa đo được chi phí của Singleflight khi cache còn hiệu lực.

**Vì sao latency chỉ giảm từ mức 100?** Backend có 50 kết nối PostgreSQL. Ở Baseline, 200 truy vấn phải chia thành 4 lượt, mỗi lượt khoảng 55 ms, nên request cuối chờ khoảng 220 ms, gần với số đo được. Để kiểm tra, chúng tôi giữ 90 request và chỉ đổi số kết nối (5 lần mỗi ô, `results/pool-check-50/` và `results/pool-check-90/`):

| Số kết nối PostgreSQL | p95 Baseline (ms) | p95 Treatment (ms) |
|---:|---:|---:|
| 50 | 117,8 (112,3–119,1) | 59,7 (56,9–63,5) |
| 90 | 65,4 (62,3–76,6) | 59,7 (55,9–61,2) |

Khi đủ kết nối, phần lớn chênh lệch biến mất, dù Baseline vẫn tạo 90 truy vấn còn Treatment chỉ 1. Vậy phần lớn latency giảm được là thời gian xếp hàng.

## 6. Đánh đổi

- **Lỗi và chậm cũng bị dùng chung.** Nếu lượt gọi duy nhất thất bại hoặc chậm, mọi request đang chờ nó đều bị ảnh hưởng. Ở Baseline, mỗi request có truy vấn riêng.
- **Chỉ có tác dụng trong một tiến trình.** Mỗi backend có một nhóm Singleflight riêng, nên khi chạy nhiều backend, mỗi backend vẫn có thể tạo 1 truy vấn.
- **Code phức tạp hơn.** Phải tách lượt gọi chung khỏi request đầu tiên, nếu không thì client đó ngắt kết nối sẽ làm hỏng kết quả của các request đang chờ.
- **Không làm dữ liệu mới hơn.** Cả hai chế độ đều có thể trả dữ liệu cũ tối đa khoảng 7 giây (TTL của L2 cộng L1).

## 7. Khuyến nghị

**Nên dùng** khi có key được hỏi nhiều, truy vấn chậm, và số request đồng thời có thể vượt số kết nối database. Nên bọc cả bước hỏi L2, không chỉ database: khi chỉ bọc database, test của chúng tôi bắt được 2 truy vấn thay vì 1.

**Không nên dùng, hoặc không đáng dùng, khi:**

- mục tiêu duy nhất là giảm latency mà số request đồng thời luôn thấp hơn số kết nối: ở 10 và 50 request, chúng tôi không đo được lợi ích;
- các request hiếm khi hỏi cùng một key, vì không có gì để gộp;
- kết quả phụ thuộc người gọi (quyền, giỏ hàng) mà key không phân biệt người dùng, vì sẽ trả nhầm dữ liệu;
- thao tác là ghi và mỗi lần gọi phải được thực hiện riêng;
- cần đúng 1 truy vấn trên toàn hệ thống nhiều backend. Khi đó cần cơ chế khác, ví dụ khóa phân tán; chúng tôi không đo cách này.

## 8. Giới hạn

- k6, backend, Redis và PostgreSQL chạy chung một máy, không có độ trễ mạng thật và có tranh chấp CPU.
- Độ trễ 50 ms là giả lập và cố định. Database thật còn chậm đi khi quá tải, điều này chưa được đo.
- Chỉ đo một backend, một hot key và các request đến cùng một thời điểm.
- Với 10 request mỗi lần đo, p95 gần như là giá trị lớn nhất nên dễ dao động.
- Số ms phụ thuộc máy, độ trễ và số kết nối đã chọn. Chúng tôi kỳ vọng máy khác vẫn cho N → 1 truy vấn và latency giảm khi số request vượt số kết nối, nhưng mới đo trên một máy.

## 9. Nguồn (đọc ngày 2026-12-29)

1. Microsoft, Cache-Aside pattern: https://learn.microsoft.com/en-us/azure/architecture/patterns/cache-aside
2. Redis, lệnh SET (tùy chọn EX, PX): https://redis.io/docs/latest/commands/set/
3. Go, package singleflight: https://pkg.go.dev/golang.org/x/sync/singleflight
4. pgx, package pgxpool (`MaxConns`): https://pkg.go.dev/github.com/jackc/pgx/v5/pgxpool
5. PostgreSQL 18, Delaying Execution (`pg_sleep`): https://www.postgresql.org/docs/18/functions-datetime.html#FUNCTIONS-DATETIME-DELAY
6. Grafana k6, `Response.timings`: https://grafana.com/docs/k6/latest/javascript-api/k6-http/response/
