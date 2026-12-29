'use strict';

const MODES = ['baseline', 'treatment'];
const NAMES = { baseline: 'Baseline', treatment: 'Treatment' };
const $ = (id) => document.getElementById(id);
const css = (name) => getComputedStyle(document.documentElement).getPropertyValue(name).trim();
const num = (v, digits = 0) => v.toLocaleString('vi-VN', { minimumFractionDigits: digits, maximumFractionDigits: digits });
const percent = (v) => (v == null ? '–' : num(v * 100, 2) + '%');
const seconds = (ms) => num(ms / 1000, 1) + ' giây';

function el(tag, text, className) {
  const e = document.createElement(tag);
  if (text != null) e.textContent = text;
  if (className) e.className = className;
  return e;
}

/* ---------- Bảng ---------- */

function row(cells, tag = 'td') {
  const tr = el('tr');
  cells.forEach((c, i) => {
    const cell = el(i === 0 ? 'th' : tag);
    cell.append(c);
    tr.append(cell);
  });
  return tr;
}

function modeLabel(mode) {
  const span = el('span');
  span.append(el('i', null, 'key ' + mode), NAMES[mode]);
  return span;
}

/* ---------- Biểu đồ ---------- */

// Đường dọc bám theo vị trí con trỏ trên biểu đồ theo thời gian.
const crosshair = {
  id: 'crosshair',
  beforeDatasetsDraw(chart) {
    const active = chart.tooltip?.getActiveElements?.() ?? [];
    if (!chart.options.plugins.crosshair || !active.length) return;
    const { ctx, chartArea } = chart;
    ctx.save();
    ctx.strokeStyle = css('--axis');
    ctx.beginPath();
    ctx.moveTo(active[0].element.x, chartArea.top);
    ctx.lineTo(active[0].element.x, chartArea.bottom);
    ctx.stroke();
    ctx.restore();
  },
};

// Ghi giá trị trên đầu mỗi cột; cột của Treatment thấp tới mức khó thấy.
const capLabels = {
  id: 'capLabels',
  afterDatasetsDraw(chart) {
    const digits = chart.options.plugins.capLabels?.digits;
    if (digits == null) return;
    const { ctx } = chart;
    ctx.save();
    ctx.fillStyle = css('--ink');
    ctx.font = '13px system-ui, sans-serif';
    ctx.textAlign = 'center';
    chart.data.datasets.forEach((d, i) => chart.getDatasetMeta(i).data.forEach((bar, j) => {
      ctx.fillText(num(d.data[j], digits), bar.x, bar.y - 6);
    }));
    ctx.restore();
  },
};

// Chừa khoảng trống giữa chú giải và biểu đồ.
const legendGap = {
  id: 'legendGap',
  beforeInit(chart) {
    const fit = chart.legend.fit;
    chart.legend.fit = function () { fit.call(this); this.height += 12; };
  },
};

Chart.register(crosshair, capLabels, legendGap);
Chart.defaults.font.family = 'system-ui, -apple-system, "Segoe UI", sans-serif';
Chart.defaults.font.size = 13;
Chart.defaults.maintainAspectRatio = false;

const charts = [];

function makeChart(id, type, xTitle, unit, extra) {
  const chart = new Chart($(id), {
    type,
    data: {
      labels: [],
      datasets: MODES.map((mode) => ({
        label: NAMES[mode], data: [], mode,
        borderWidth: type === 'line' ? 2 : 0,
        fill: type === 'line',
        pointRadius: 0, pointHoverRadius: 5, pointHoverBorderWidth: 2,
        borderJoinStyle: 'round',
        borderRadius: 4, maxBarThickness: 24, barPercentage: 0.92, categoryPercentage: 0.6,
      })),
    },
    options: {
      animation: false,
      interaction: { mode: 'index', intersect: false },
      layout: { padding: { top: 8 } },
      scales: {
        x: { grid: { display: false }, title: { display: true, text: xTitle }, ticks: { maxRotation: 0, autoSkipPadding: 16 } },
        y: { beginAtZero: true, border: { display: false }, ticks: { precision: 0, maxTicksLimit: 6, callback: (v) => num(v) } },
      },
      plugins: {
        legend: { align: 'start', labels: { boxWidth: 12, boxHeight: 12, useBorderRadius: true, borderRadius: 3 } },
        tooltip: { callbacks: { label: (c) => ` ${num(c.parsed.y, unit === 'ms' ? 1 : 0)} ${unit}  ${c.dataset.label}` } },
        ...extra,
      },
    },
  });
  charts.push(chart);
  return chart;
}

function applyTheme() {
  for (const chart of charts) {
    for (const d of chart.data.datasets) {
      const color = css('--' + d.mode);
      d.borderColor = color;
      d.backgroundColor = chart.config.type === 'line' ? color + '1a' : color;
      d.pointHoverBackgroundColor = color;
      d.pointHoverBorderColor = css('--surface');
    }
    const { x, y } = chart.options.scales;
    x.ticks.color = y.ticks.color = x.title.color = css('--ink-2');
    x.border = { color: css('--axis') };
    y.grid = { color: css('--grid') };
    chart.options.plugins.legend.labels.color = css('--ink-2');
    chart.update();
  }
}

const timeline = makeChart('timeline', 'line', 'Giây kể từ lúc bắt đầu', 'truy vấn', { crosshair: true });
const benchDB = makeChart('bench-db', 'bar', 'Request đồng thời', 'truy vấn', { capLabels: { digits: 0 } });
const benchP95 = makeChart('bench-p95', 'bar', 'Request đồng thời', 'ms', { capLabels: { digits: 0 } });
matchMedia('(prefers-color-scheme: dark)').addEventListener('change', applyTheme);

/* ---------- Chạy thử ---------- */

// Kết quả mới nhất của từng chế độ: { params, waves: [số truy vấn], result }
const runs = { baseline: null, treatment: null };
let abort = null;

const sameSettings = (a, b) =>
  ['concurrency', 'l1_ttl_ms', 'l2_ttl_ms', 'db_query_delay_ms'].every((k) => a[k] === b[k]);

$('controls').addEventListener('submit', async (event) => {
  event.preventDefault();
  const form = new FormData(event.target);
  const settings = {
    concurrency: Number(form.get('concurrency')),
    l1_ttl_ms: Number(form.get('l1')) * 1000,
    l2_ttl_ms: Number(form.get('l2')) * 1000,
    db_query_delay_ms: Number(form.get('delay')),
  };
  const modes = form.get('mode') === 'both' ? MODES : [form.get('mode')];

  // Chỉ giữ kết quả cũ để so sánh nếu nó dùng cùng cấu hình.
  for (const mode of MODES) {
    if (modes.includes(mode) || (runs[mode] && !sameSettings(runs[mode].params, settings))) runs[mode] = null;
  }
  setRunning(true);
  render(); // bỏ ngay số liệu của cấu hình cũ khỏi màn hình
  $('status').textContent = 'Đang chuẩn bị…';
  abort = new AbortController();
  try {
    for (const mode of modes) await runExperiment({ mode, ...settings }, abort.signal);
    $('status').textContent = 'Đã chạy xong.';
  } catch (error) {
    $('status').textContent = error.name === 'AbortError' ? 'Đã dừng.' : 'Lỗi: ' + error.message;
  } finally {
    // Kết quả dở dang không được dùng để so sánh.
    for (const mode of MODES) if (runs[mode] && !runs[mode].result) runs[mode] = null;
    setRunning(false);
    render();
  }
});
$('stop').addEventListener('click', () => abort?.abort());

function setRunning(running) {
  for (const input of $('controls').querySelectorAll('input')) input.disabled = running;
  $('run').hidden = running;
  $('stop').hidden = !running;
  if (!running) document.querySelector('[data-node=db]').classList.remove('hot');
}

async function runExperiment(params, signal) {
  const response = await fetch('/api/experiments', {
    method: 'POST',
    headers: { 'Content-Type': 'application/json' },
    body: JSON.stringify(params),
    signal,
  });
  if (response.status === 409) throw new Error('đang có một thí nghiệm khác chạy, hãy đợi nó xong.');
  if (!response.ok) throw new Error((await response.json()).error);

  const run = (runs[params.mode] = { params, waves: [], result: null });
  for await (const event of readLines(response.body)) {
    if (event.type === 'start') {
      run.total = event.waves;
      run.interval = event.interval_ms;
    } else if (event.type === 'tick') {
      run.waves.push(event.wave_db_queries);
      $('status').textContent = `Đang chạy ${NAMES[params.mode]}: ${seconds((event.wave + 1) * run.interval)} / ${seconds(run.total * run.interval)}`;
      renderArchitecture(params, event);
      renderTimeline();
    } else if (event.type === 'result') {
      run.result = event;
      render();
    } else if (event.type === 'error') {
      throw new Error('thí nghiệm thất bại, xem log của backend.');
    }
  }
  if (!run.result) throw new Error('mất kết nối tới backend.');
}

// Backend gửi mỗi sự kiện trên một dòng JSON.
async function* readLines(body) {
  const reader = body.pipeThrough(new TextDecoderStream()).getReader();
  let buffer = '';
  for (;;) {
    const { done, value } = await reader.read();
    if (done) return;
    buffer += value;
    const lines = buffer.split('\n');
    buffer = lines.pop();
    for (const line of lines) if (line) yield JSON.parse(line);
  }
}

function renderArchitecture(params, tick) {
  $('arch-mode').textContent = '– ' + NAMES[params.mode];
  for (const node of document.querySelectorAll('[data-value]')) node.textContent = num(tick.metrics[node.dataset.value]);

  const treatment = params.mode === 'treatment';
  document.querySelector('[data-node=singleflight]').classList.toggle('off', !treatment);
  document.querySelector('[data-sf-state]').textContent = treatment ? 'đang bật' : 'tắt ở Baseline';

  for (const layer of ['l1', 'l2']) {
    const { cached, ttl_ms: ttl } = tick.cache[layer];
    document.querySelector(`[data-ttl=${layer}]`).style.width = (ttl / params[layer + '_ttl_ms']) * 100 + '%';
    document.querySelector(`[data-ttl-text=${layer}]`).textContent = cached ? `còn ${seconds(ttl)}` : 'đã hết hạn';
  }
  const queries = tick.wave_db_queries;
  document.querySelector('[data-node=db]').classList.toggle('hot', queries > 0);
  document.querySelector('[data-db-state]').textContent = queries > 0 ? `+${num(queries)} truy vấn cùng lúc` : 'đang rảnh';
}

function renderTimeline() {
  const reference = runs.baseline ?? runs.treatment;
  if (!reference?.total) return;
  timeline.data.labels = Array.from({ length: reference.total }, (_, i) => num((i * reference.interval) / 1000, 1));
  timeline.data.datasets.forEach((d) => { d.data = runs[d.mode]?.waves ?? []; });
  timeline.update();
}

function render() {
  renderTimeline();
  const { baseline: b, treatment: t } = runs;

  const table = [row(['Giây', ...MODES.map(modeLabel)], 'th')];
  timeline.data.labels.forEach((label, i) => {
    table.push(row([label, ...MODES.map((m) => (runs[m]?.waves[i] == null ? '–' : num(runs[m].waves[i])))]));
  });
  $('timeline-table').replaceChildren(...table);

  const line = (label, get) => row([label, ...MODES.map((m) => (runs[m]?.result ? get(runs[m].result, runs[m]) : '–'))]);
  const group = (label) => { const tr = row([label]); tr.className = 'group'; tr.firstChild.colSpan = 3; return tr; };
  const expired = (key, unit, digits) => (r) => (r.expired?.[key] == null ? '–' : num(r.expired[key], digits) + unit);
  $('compare').replaceChildren(
    row(['', ...MODES.map(modeLabel)], 'th'),
    line('Truy vấn PostgreSQL', (r) => num(r.metrics.db_queries)),
    line('Nhiều nhất trong 0,5 giây', (r, run) => num(Math.max(...run.waves))),
    line('Request được gộp', (r) => num(r.metrics.coalesced)),
    line('Request bị lỗi', (r) => `${num(r.errors)} / ${num(r.metrics.requests)}`),
    group('Cache'),
    line('L1 hit / miss', (r) => `${num(r.metrics.l1_hits)} / ${num(r.metrics.l1_misses)}`),
    line('L2 hit / miss', (r) => `${num(r.metrics.l2_hits)} / ${num(r.metrics.l2_misses)}`),
    line('Tỷ lệ hit chung', (r) => percent(r.metrics.overall_hit_rate)),
    group('Riêng những đợt request rơi vào lúc cache hết hạn'),
    line('Latency p50', expired('p50_ms', ' ms', 1)),
    line('Latency p95', expired('p95_ms', ' ms', 1)),
    line('Latency p99', expired('p99_ms', ' ms', 1)),
    line('Throughput', expired('throughput_rps', ' request/giây', 0)),
  );

  const comparable = b?.result && t?.result && b.result.metrics.db_queries > 0;
  $('headline').hidden = !comparable;
  if (comparable) {
    const before = b.result.metrics.db_queries;
    const after = t.result.metrics.db_queries;
    const change = ((before - after) / before) * 100;
    $('headline').textContent = after < before
      ? `Singleflight giảm truy vấn PostgreSQL từ ${num(before)} xuống ${num(after)} (giảm ${num(change, 1)}%).`
      : `Lần này Singleflight không giảm được truy vấn: ${num(before)} so với ${num(after)}.`;
  }
}

/* ---------- Benchmark chính thức ---------- */

async function loadBenchmark() {
  const response = await fetch('/api/benchmark');
  if (response.status === 404) {
    $('bench-info').textContent = 'Chưa có kết quả. Chạy "docker compose run --rm measure" rồi tải lại trang.';
    return;
  }
  if (!response.ok) throw new Error('HTTP ' + response.status);
  const { name, environment: e, cells } = await response.json();
  const k6 = e.k6_version.match(/v[\d.]+/)?.[0] ?? e.k6_version;
  $('bench-info').textContent =
    `Đo lúc ${new Date(e.started_at).toLocaleString('vi-VN')}, ${e.runs_per_cell} lần cho mỗi trường hợp, k6 ${k6}. ` +
    `L1 TTL ${seconds(e.backend.l1_ttl_ms)}, L2 TTL ${seconds(e.backend.l2_ttl_ms)}, độ trễ database ${e.backend.db_query_delay_ms} ms, ` +
    `${e.backend.db_max_conns} kết nối PostgreSQL. Dữ liệu thô: results/${name}.`;
  $('bench').hidden = false;

  const levels = e.concurrency_levels;
  const find = (scenario, mode, vus) => cells.find((c) => c.scenario === scenario && c.mode === mode && c.vus === vus);
  for (const [chart, metric] of [[benchDB, 'db_queries'], [benchP95, 'p95_ms']]) {
    chart.data.labels = levels.map(String);
    chart.data.datasets.forEach((d) => { d.data = levels.map((n) => find('hot', d.mode, n).stats[metric].median); });
    chart.update();
  }

  const stat = (s, digits, scale = 1) => {
    if (!s) return '–';
    const f = (v) => num(v * scale, digits);
    return s.min === s.max ? f(s.median) : `${f(s.median)} (${f(s.min)}–${f(s.max)})`;
  };
  const fill = (id, scenario) => $(id).replaceChildren(
    row(['Đồng thời', 'Chế độ', 'Truy vấn DB', 'Hit chung (%)', 'p50 (ms)', 'p95 (ms)', 'p99 (ms)', 'Request/giây', 'Lỗi (%)'], 'th'),
    ...levels.flatMap((n) => MODES.map((mode) => {
      const s = find(scenario, mode, n).stats;
      return row([String(n), modeLabel(mode), stat(s.db_queries, 0), stat(s.overall_hit_rate, 3, 100),
        stat(s.p50_ms, 1), stat(s.p95_ms, 1), stat(s.p99_ms, 1), stat(s.throughput_rps, 0), stat(s.error_rate, 2, 100)]);
    })),
  );
  fill('bench-hot', 'hot');
  fill('bench-warm', 'warm');
}

applyTheme();
render();
loadBenchmark().catch((error) => { $('bench-info').textContent = 'Không tải được kết quả benchmark: ' + error.message; });
