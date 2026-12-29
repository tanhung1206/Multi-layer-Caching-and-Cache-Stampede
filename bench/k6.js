// Một lần chạy k6 = một lần đo: một kịch bản, một chế độ, một mức concurrency.
// cmd/measure gọi file này nhiều lần và tổng hợp kết quả.
import http from 'k6/http';
import { sleep } from 'k6';
import { Counter, Gauge, Trend } from 'k6/metrics';

const API = __ENV.API_URL;
const SCENARIO = __ENV.SCENARIO; // "warm" hoặc "hot"
const MODE = __ENV.MODE; // "baseline" hoặc "treatment"
const VUS = Number(__ENV.VUS);

const PREPARE_MS = 1000; // thời gian để mọi VU mở sẵn kết nối trước giờ hẹn
const WARM_DURATION_MS = 2500; // ngắn hơn L2 TTL, nên cache luôn còn hiệu lực

export const options = {
  scenarios: {
    main: { executor: 'per-vu-iterations', vus: VUS, iterations: 1, maxDuration: '60s' },
  },
  summaryTrendStats: ['min', 'med', 'p(95)', 'p(99)', 'max', 'count'],
};

// Chỉ ghi các request sản phẩm trong lúc đo, không lẫn request chuẩn bị.
const latency = new Trend('latency_ms');
const requests = new Counter('product_requests');
const errors = new Counter('product_errors');
const startOffset = new Trend('start_offset_ms'); // so với giờ hẹn
const endOffset = new Trend('end_offset_ms');
const newConnections = new Counter('new_connections'); // kỳ vọng 0: kết nối đã mở sẵn

const COUNTERS = ['requests', 'l1_hits', 'l1_misses', 'l2_hits', 'l2_misses', 'l2_errors', 'db_queries', 'coalesced'];
const server = {};
for (const name of COUNTERS) server[name] = new Gauge('server_' + name);
const demoExperiments = new Gauge('demo_experiments'); // kỳ vọng 0

const PRODUCT = API + '/api/products/1';

function getJSON(path) {
  const res = http.get(API + path);
  if (res.status !== 200) throw new Error(`GET ${path}: HTTP ${res.status}`);
  return res.json();
}

export function setup() {
  const res = http.put(API + '/api/mode', JSON.stringify({ mode: MODE }));
  if (res.status !== 200) throw new Error(`set mode: HTTP ${res.status}`);

  // Bắt đầu mọi lần đo từ cùng trạng thái: cache vừa được nạp mới hoàn toàn.
  waitUntilExpired();
  if (http.get(PRODUCT).status !== 200) throw new Error('cannot load product');
  if (SCENARIO === 'hot') waitUntilExpired();

  // Thí nghiệm trên dashboard dùng chung CPU và database, sẽ làm sai số đo.
  const demo = getJSON('/api/experiments');
  if (demo.running) throw new Error('a dashboard experiment is running');

  return { before: getJSON('/api/metrics'), demoStarted: demo.started, startAt: Date.now() + PREPARE_MS };
}

// Đợi L1 và L2 hết hạn tự nhiên theo TTL, không xóa cache bằng tay.
function waitUntilExpired() {
  for (;;) {
    const c = getJSON('/api/products/1/cache');
    if (!c.l1.cached && !c.l2.cached) return;
    sleep(Math.max(c.l1.ttl_ms, c.l2.ttl_ms, 10) / 1000);
  }
}

export default function (data) {
  http.get(API + '/api/metrics'); // mở sẵn kết nối, không đụng tới cache
  sleep(Math.max(0, data.startAt - Date.now()) / 1000);

  if (SCENARIO === 'hot') {
    request(data.startAt);
    return;
  }
  while (Date.now() < data.startAt + WARM_DURATION_MS) request(data.startAt);
}

function request(startAt) {
  startOffset.add(Date.now() - startAt);
  const res = http.get(PRODUCT);
  endOffset.add(Date.now() - startAt);

  const ok = res.status === 200;
  requests.add(1);
  errors.add(ok ? 0 : 1);
  if (ok) latency.add(res.timings.duration); // không gồm thời gian mở kết nối
  newConnections.add(res.timings.connecting > 0 ? 1 : 0);
}

export function teardown(data) {
  const after = getJSON('/api/metrics');
  for (const name of COUNTERS) server[name].add(after[name] - data.before[name]);
  demoExperiments.add(getJSON('/api/experiments').started - data.demoStarted);
}

export function handleSummary(data) {
  return { [__ENV.OUT]: JSON.stringify(data, null, 2) };
}
