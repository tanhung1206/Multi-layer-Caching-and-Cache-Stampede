#!/bin/sh
# Tự gọi API vào đúng lúc L1 và L2 hết hạn, rồi in ra dữ liệu được lấy từ đâu.
# Mọi con số đều đọc từ backend đang chạy.
set -eu
API=http://app:8080

field() { sed -n "s/.*\"$1\":\([0-9]*\).*/\1/p"; }
db_queries() { curl -sf $API/api/metrics | field db_queries; }
# ttl l1|l2: số mili giây còn lại của sản phẩm 1 ở tầng đó
ttl() { curl -sf $API/api/products/1/cache | sed "s/.*\"$1\":{\([^}]*\)}.*/\1/" | sed 's/.*"ttl_ms":\([0-9]*\).*/\1/'; }
wait_expired() { sleep "$(ttl "$1" | awk '{print ($1 + 100) / 1000}')"; }

# call "mô tả": gọi API một lần và in một dòng kết quả
call() {
	out=$(curl -sf -o /dev/null -w '%header{x-cache} %{time_total}' $API/api/products/1)
	source=${out% *}
	[ "$source" = DB ] && source=PostgreSQL
	ms=$(echo "${out#* }" | awk '{printf "%.1f", $1 * 1000}')
	printf '%-12s %6s ms   %-14s   %s\n' "$source" "$ms" "$(($(db_queries) - start))" "$1"
}

echo "Đang chờ cache cũ hết hạn..."
wait_expired l1
wait_expired l2
start=$(db_queries)

echo
echo "LẤY TỪ       THỜI GIAN   SỐ TRUY VẤN DB   TÌNH HUỐNG"
echo "---------------------------------------------------------------------"
call "Lần đầu, chưa có gì trong cache"
call "Gọi lại ngay"
wait_expired l1
call "L1 vừa hết hạn, L2 vẫn còn"
wait_expired l1
wait_expired l2
call "Cả L1 và L2 đều hết hạn"

before=$(db_queries)
i=0
while [ $i -lt 100 ]; do
	curl -sf -o /dev/null $API/api/products/1
	i=$((i + 1))
done
echo
echo "Gọi liên tiếp 100 lần nữa: PostgreSQL chỉ bị truy vấn thêm $(($(db_queries) - before)) lần."
