#!/bin/sh
# Tái hiện cache stampede: đợi L1 và L2 hết hạn, rồi cho nhiều request vào cùng lúc.
# Chạy lần lượt hai chế độ và in bảng so sánh. Mọi con số đọc từ backend đang chạy.
# Đây là demo một lần chạy, không phải benchmark.
set -eu
API=http://app:8080
N=${1:-100}
case $N in '' | *[!0-9]* | 0) echo "Số request phải là số nguyên dương"; exit 1 ;; esac
[ "$N" -le 200 ] || { echo "Tối đa 200 request"; exit 1; }

metric() { curl -sf $API/api/metrics | sed -n "s/.*\"$1\":\([0-9]*\).*/\1/p"; }
ttl() { curl -sf $API/api/products/1/cache | sed "s/.*\"$1\":{\([^}]*\)}.*/\1/" | sed 's/.*"ttl_ms":\([0-9]*\).*/\1/'; }
wait_expired() { sleep "$(ttl "$1" | awk '{print ($1 + 100) / 1000}')"; }
set_mode() { curl -sf -o /dev/null -X PUT -d "{\"mode\":\"$1\"}" $API/api/mode; }

original=$(curl -sf $API/api/metrics | sed 's/.*"mode":"\([a-z]*\)".*/\1/')
trap 'set_mode "$original"' EXIT

# run MODE: in "truy_vấn gộp lỗi nhanh_nhất trung_vị chậm_nhất"
run() {
	set_mode "$1"
	curl -sf -o /dev/null $API/api/products/1 # nạp cache, giống hệt nhau cho cả hai chế độ
	wait_expired l1
	wait_expired l2
	db=$(metric db_queries)
	co=$(metric coalesced)
	curl -s -Z --parallel-immediate --parallel-max "$N" -o /dev/null \
		-w '%{http_code} %{time_total}\n' "$API/api/products/1?request=[1-$N]" >/tmp/out || true
	errors=$(awk -v n="$N" '$1 == 200 {ok++} END {print n - ok}' /tmp/out)
	times=$(awk '{print $2 * 1000}' /tmp/out | sort -n |
		awk '{t[NR] = $1} END {m = NR % 2 ? t[(NR + 1) / 2] : (t[NR / 2] + t[NR / 2 + 1]) / 2; printf "%.0f %.0f %.0f", t[1], m, t[NR]}')
	echo "$(($(metric db_queries) - db)) $(($(metric coalesced) - co)) $errors $times"
}

echo "$N request cùng hỏi sản phẩm số 1, đúng lúc L1 và L2 vừa hết hạn."
echo "Đang chạy, mỗi chế độ phải chờ cache hết hạn khoảng 5 giây..."
b=$(run baseline)
t=$(run treatment)

echo "$b $t" | awk -v n="$N" '{
	print ""
	print "                                  Baseline       Treatment"
	print "                            (không chống)  (Singleflight)"
	print "----------------------------------------------------------"
	row("Truy vấn xuống PostgreSQL ", $1, $7, "")
	row("Request được gộp          ", $2, $8, "")
	row("Request bị lỗi            ", $3, $9, "")
	row("Thời gian nhanh nhất      ", $4, $10, " ms")
	row("Thời gian trung vị        ", $5, $11, " ms")
	row("Thời gian chậm nhất       ", $6, $12, " ms")
	print ""
	if ($1 > 0) printf "Singleflight giảm %.1f%% số truy vấn xuống PostgreSQL (từ %d còn %d).\n", ($1 - $7) * 100 / $1, $1, $7
}
function row(label, x, y, unit) { printf "%s %14s %15s\n", label, x unit, y unit }'
