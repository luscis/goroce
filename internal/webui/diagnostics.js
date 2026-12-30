function diagnosticPeriod(device) {
  return device.DiagnosticIntervalMS || 2000;
}

// Match checkRate in link_rate.go for raw samples and derived averages.
function overLimit(rate, speed) {
  return speed > 0 && rate > speed * (1.05 + 1e-12);
}

function markRate(text) {
  return `${text} <span class="rateFlag" title="${tr("折算速率超过链路速率的 105%", "Calculated rate exceeds 105% of link speed")}">${tr("异常", "Invalid")}</span>`;
}

function diagnosticCharts(interfaceRates) {
  const windowMS = 5 * 60 * 1000;
  const clock = new Intl.DateTimeFormat(uiLocale, { timeStyle: "medium", hour12: false });
  const number = new Intl.NumberFormat(uiLocale);
  const compact = new Intl.NumberFormat(uiLocale, { maximumFractionDigits: 2 });
  const format = (value) => value == null ? "—" : number.format(value);
  const tickNumber = new Intl.NumberFormat(uiLocale, { maximumSignificantDigits: 4, notation: "compact" });
  function rateUnit(key, value) {
    if (key.endsWith("_pause_duration")) return [1, "µs/s"];
    if (key.endsWith("_packets") || key.endsWith("_ecn_marks") || key.endsWith("_OK")) return [1, "pkt/s"];
    if (!key.endsWith("_bytes")) return [1, "/s"];
    const power = Math.min(4, Math.floor(Math.log10(Math.max(1, value * 8)) / 3));
    return [8 / 1000 ** power, ["bit/s", "kbit/s", "Mbit/s", "Gbit/s", "Tbit/s"][power]];
  }

  function rate(key, value) {
    if (value == null) return "—";
    const [factor, unit] = rateUnit(key, value);
    return compact.format(value * factor) + " " + unit;
  }

  // Round the shared scale in display units. A count axis only has whole ticks.
  function valueScale(key, peak, countUnit) {
    const [factor, unit] = interfaceRates ? rateUnit(key, peak) : [1, countUnit];
    // Avoid an extra interval when unit conversion rounds a tick upward.
    const top = Number((peak * factor).toPrecision(12)) || 1;
    const magnitude = 10 ** Math.floor(Math.log10(top / 4));
    const steps = interfaceRates ? [1, 2, 2.5, 5, 10] : [1, 2, 5, 10];
    const step = steps.map(n => n * magnitude).find(n => n * 4 >= top && (interfaceRates || n >= 1)) || 1;
    const intervals = Math.ceil(top / step);
    const labels = Array.from({length: intervals + 1}, (_, i) =>
      tickNumber.format((intervals - i) * step) + (i === 0 ? " " + unit : ""));
    return { max: intervals * step / factor, labels };
  }

  // Both directions use a common scale. Missing samples break the line.
  function trend(history, keys, {axes = false, showTime = axes, ceiling = 1, unit = ""} = {}) {
    const series = keys.map((key) => history.map((point) => point.delta[key]));
    const values = series.flat().filter((n) => n != null).map(Number);
    if (!values.length) return "";
    const scale = axes ? valueScale(keys[0], Math.max(...values), unit) : null;
    const max = scale?.max ?? Math.max(ceiling, ...values);
    const step = 290 / Math.max(1, history.length - 1);
    const end = history.at(-1).at;
    const span = end - history[0].at;
    const x = i => span ? 292 - (end - history[i].at) * 290 / span : 292;
    const markers = [];
    const paths = series.map((line, i) => {
      let d = "";
      line.forEach((n, j) => {
        if (n == null) return;
        const y = 56 - Number(n) / max * 52;
        if (history[j].invalid?.[keys[i]])
          markers.push(`<circle class="rateOutlier" cx="${x(j).toFixed(2)}" cy="${y.toFixed(2)}" r="2"/>`);
        // A short round-capped segment also marks the first sample.
        d += (line[j - 1] == null ? "M" : "L") + x(j).toFixed(2) + " " + y.toFixed(2) + "h0.01";
      });
      return d ? `<path class="series${i}" d="${d}" vector-effect="non-scaling-stroke"/>` : "";
    });
    let axis = "", tips = "";
    if (showTime) {
      if (!axes) axis = `<div class="row"><small>${history.length > 1 ? clock.format(history[0].at) : ""}</small><small>${clock.format(end)}</small></div>`;
      tips = history.map(({ at, delta, invalid }, i) => {
        if (!keys.some(key => delta[key] != null)) return "";
        const left = i ? (x(i - 1) + x(i)) / 2 : x(i) - step / 2;
        const right = i + 1 < history.length ? (x(i) + x(i + 1)) / 2 : x(i) + step / 2;
        const label = keys.map(key => esc(key) + (interfaceRates
          ? " " + rate(key, delta[key]) + (invalid?.[key] ? tr("（异常）"," (invalid)") : "") : " Δ " + format(delta[key]))).join(" · ");
        return `<rect x="${left.toFixed(2)}" width="${(right-left).toFixed(2)}" height="60" fill="transparent"><title>${clock.format(at)} · ${label}</title></rect>`;
      }).join("");
    }
    let grid = "", labels = "";
    if (axes) {
      const ticks = span >= 4000 ? [0, .25, .5, .75, 1] : span >= 2000 ? [0, .5, 1] : span > 0 ? [0, 1] : [1];
      labels = scale.labels.map(label => `<span>${esc(label)}</span>`).join("");
      const horizontal = scale.labels.map((_, i) => {
        const y = 4 + 52 * i / (scale.labels.length - 1);
        return `<line x1="2" x2="292" y1="${y}" y2="${y}"/>`;
      });
      const vertical = ticks.map(f => `<line x1="${2 + 290*f}" x2="${2 + 290*f}" y1="4" y2="56"/>`);
      grid = `<g class="trendGrid">${horizontal.join("")}${vertical.join("")}</g>`;
      axis = ticks.map(f => `<span class="${f === .25 || f === .75 ? "quarter" : ""}" style="left:${100*f}%">${clock.format(end - span * (1-f))}</span>`).join("");
    }
    const svg = `<svg class="diagTrend" viewBox="0 0 294 60" preserveAspectRatio="none" aria-hidden="true">${grid}${paths.join("")}${markers.join("")}${tips}</svg>`;
    if (!axes) return svg + axis;
    return `<div class="trendAxes"><div class="trendY">${labels}</div>${svg}<div class="trendX">${axis}</div></div>`;
  }

  function update(card, nic, at, seconds, selectedKeys) {
    const sources = ["rx_bytes", "tx_bytes", "rx_packets", "tx_packets"].map(key => nic.Counters?.[key + "_phy"] != null);
    const identity = JSON.stringify([nic.PCI, nic.LinkGbps, nic.RDMA?.Device, nic.RDMA?.Port, ...sources]);
    if (at == null || card.identity !== identity || at <= card.history?.at(-1)?.at) {
      card.identity = identity;
      card.history = [];
      card.previous = null;
    }
    if (!seconds) card.previous = null;
    while (card.history.length && card.history[0].at <= at - windowMS) card.history.shift();
    const raw = nic.RDMA?.Counters ? { ...nic.Counters, ...nic.RDMA.Counters } : nic.Counters || {};
    const keys = selectedKeys || Object.keys(raw);
    const current = Object.create(null), changes = Object.create(null);
    const delta = interfaceRates ? Object.create(null) : changes;
    for (const key of keys) {
      const value = raw[key], before = card.previous?.[key];
      const n = current[key] = value == null ? null : BigInt(value);
      if (n != null && before != null && n >= before) {
        // Preserve exact counter differences before converting to per-second rates.
        changes[key] = n - before;
        if (interfaceRates) delta[key] = Number(changes[key]) / seconds;
      }
    }
    const invalid = {};
    if (interfaceRates && nic.LinkGbps > 0) {
      for (const key of ["rx_bytes","tx_bytes"]) {
        if (overLimit(delta[key] * 8e-9, nic.LinkGbps)) invalid[key] = true;
      }
    }
    // Keep a gap at a new baseline so no line or delta crosses an outage.
    if (card.previous || card.history.length) card.history.push({ at, delta, invalid, changes });
    if (at != null) card.previous = current;
    return { keys, current, delta, invalid, changes };
  }
  function displayRate(key, value, invalid) {
    const text = rate(key, value);
    return invalid?.[key] ? markRate(text) : text;
  }
  return { format, rate, displayRate, trend, update };
}

function mountDiagnostics(root, device, portNeighbors, signal) {
  const grid = root.querySelector(".diagGrid");
  const down = document.createElement("details");
  down.className = "diagDown";
  down.hidden = true;
  down.innerHTML = '<summary></summary><div class="diagGrid"></div>';
  grid.after(down);
  const downGrid = down.querySelector(".diagGrid");
  const status = root.querySelector("#diagStatus");
  const timestamp = root.querySelector("#diagTime");
  const { format, displayRate, trend, update } = diagnosticCharts(true);
  const cards = new Map();
  function renderRates(plot, card, current, rates) {
    const available = key => current[key] != null;
    const pair = [["rx_bytes", "tx_bytes"], ["rx_packets", "tx_packets"], ["RX_OK", "TX_OK"]]
      .find(keys => keys.some(available));
    const metrics = [
      [tr("包速率", "Packets"), "rx_packets", "tx_packets"],
      [tr("丢弃", "Drops"), "rx_dropped", "tx_dropped"],
      [tr("错误", "Errors"), "rx_errors", "tx_errors"],
      [tr("优先级 3", "Priority 3"), "rx_prio3_bytes", "tx_prio3_bytes"],
      ["PFC 3", "rx_prio3_pause", "tx_prio3_pause"],
      [tr("PFC 暂停时长", "PFC pause duration"), "rx_prio3_pause_duration", "tx_prio3_pause_duration"],
      ["ECN", "rx_ecn_marks", "tx_ecn_marks"],
      ["CNP", "rp_cnp_handled", "np_cnp_sent", [tr("RP 处理", "RP handled"), tr("NP 发送", "NP sent")]],
      ["RoCE", "np_ecn_marked_roce_packets", "roce_adp_retrans", ["ECN", tr("重传", "Retransmits")]],
    ].filter(([,rx,tx]) => available(rx) || available(tx));
    const values = (keys, labels = ["RX", "TX"]) => keys.map((key,i) =>
      `<span class="series${i}">${labels[i]} <b>${displayRate(key, rates[key], card.history.at(-1)?.invalid)}</b></span>`).join("");
    const chart = pair && trend(card.history, pair, {axes:true});
    plot.innerHTML = (pair ? `<div class="row">${values(pair)}</div>` +
      (chart || `<div class="diagEmpty">${tr("暂无连续采样", "Waiting for consecutive samples")}</div>`)
      : tr("此接口未上报流量计数器", "No traffic counters reported")) +
      metrics.filter(([,rx]) => rx !== pair?.[0]).map(([name,rx,tx,labels]) =>
        `<div class="rateRow">${name}${values([rx,tx], labels)}</div>`).join("");
  }

  function renderPort(card, nic, peers, time, seconds) {
    const rd = nic.RDMA;
    const { keys, current, delta, changes } = update(card, nic, time, seconds);
    const state = capacity.state(nic.State);
    const group = state === "free" ? downGrid : grid;
    if (card.el.parentNode !== group) group.append(card.el);
    const info = `<div class="row"><strong>${portHTML(nic.Name)}</strong>
      <span class="diagState ${state}">${esc(nic.State || tr("未知", "Unknown"))}</span></div>
      <div class="diagPeer">${peers(nic.Name)}</div>` +
      (rd ? `<small>RDMA · ${esc([rd.Model, rd.Device, rd.State].filter(Boolean).join(" · "))}</small>` : "");
    if (info !== card.info) {
      card.el.querySelector(".diagInfo").innerHTML = info;
      card.info = info;
    }

    const details = card.el.querySelector("details");
    details.hidden = !keys.length;
    const plot = card.el.querySelector(".diagPlot");
    if (!keys.length) {
      plot.textContent = tr("此接口未上报计数器", "No counters reported");
      return;
    }
    renderRates(plot, card, current, delta);
    details.querySelector("summary").textContent = tr(`计数器 · ${keys.length}`, `Counters · ${keys.length}`);
    const counters = details.querySelector(".counterRows");
    const renderTable = () => {
      if (!details.open) return;
      const history = card.history.map(({ at, changes }) => ({ at, delta: changes }));
      liveTable(counters,
        [tr("计数器", "Counter"), tr("累计值", "Total"), tr("增量", "Delta"), tr("趋势", "Trend")],
        keys.map(key => [esc(key), format(current[key]), format(changes[key]), trend(history, [key]) || "—"]),
      );
    };
    details.ontoggle = renderTable;
    renderTable();
  }

  function render(sample, live, seconds, intermediate) {
    const peers = portNeighbors(usesScanNeighbors(device.Driver) ? device.Snapshot : sample);
    const date = new Date(sample.Time);
    const time = live ? date.getTime() : null;
    const ports = [...(sample.Interfaces || [])];
    ports.sort((a,b) => Number(!!b.RDMA) - Number(!!a.RDMA));
    const names = new Set(ports.map((nic) => nic.Name));
    for (const [name, card] of cards) {
      if (names.has(name)) continue;
      card.el.remove();
      cards.delete(name);
    }
    for (const nic of ports) {
      let card = cards.get(nic.Name);
      if (!card) {
        const el = document.createElement("div");
        el.className = "diagPort";
        el.innerHTML = '<div class="diagInfo"></div><div class="diagPlot"></div>' +
          '<details><summary></summary><div class="counterRows"></div></details>';
        card = { el, history: [] };
        cards.set(nic.Name, card);
      }
      if (intermediate) update(card, nic, time, seconds);
      else renderPort(card, nic, peers, time, seconds);
    }
    if (intermediate) return;
    const count = downGrid.childElementCount;
    down.hidden = count === 0;
    down.querySelector("summary").textContent = tr("已断开接口（Down）", "Down interfaces") + " · " + count;
    timestamp.textContent = tr(`${ports.length} 个接口`, `${ports.length} interfaces`) + " · " +
      (live ? tr("采样 ", "Sample ") : tr("快照 ", "Scan ")) +
      date.toLocaleString(uiLocale, { hour12: false });
  }

  if (device.Snapshot) render(device.Snapshot, false);
  watchDiagnosticSamples(device, status, signal, render);
}

function mountHCATraffic(grid, device, signal) {
  const header = document.createElement("div");
  header.className = "row hcaTrafficHeader";
  header.innerHTML = `<span>${tr("网口流量趋势 · 同卡共用刻度", "Port traffic · Shared scale per HCA")}</span><small role="status"></small>`;
  grid.before(header);
  const status = header.querySelector("small");
  const { displayRate, trend, update } = diagnosticCharts(true);
  const keys = ["rx_bytes", "tx_bytes"];
  const labels = (rates, invalid) => keys.map((key, i) =>
    `<span class="series${i}">${i ? "TX" : "RX"} <b>${displayRate(key, rates[key], invalid)}</b></span>`).join("");
  const cards = [...grid.querySelectorAll(".hcaSlot")].map(slot => {
    const ports = [...slot.querySelectorAll("[data-hca-port]")].map(el => {
      const plot = document.createElement("div");
      plot.className = "hcaTraffic";
      el.after(plot);
      return { name: el.dataset.hcaPort, plot };
    });
    const total = document.createElement("div");
    total.className = "hcaTotal";
    if (ports.length > 1) slot.querySelector(".cardPort").before(total);
    return { ports, total };
  });

  watchDiagnosticSamples(device, status, signal, (sample, live, seconds, intermediate) => {
    const time = live ? Date.parse(sample.Time) : null;
    const byName = new Map(sample.Interfaces.map(nic => [nic.Name, nic]));
    for (const { ports, total } of cards) {
      const sum = { rx_bytes: 0, tx_bytes: 0 };
      let ceiling = 1;
      for (const port of ports) {
        const nic = byName.get(port.name) || {};
        const { delta, invalid } = update(port, nic, time, seconds, keys);
        if (intermediate) continue;
        port.rates = delta;
        port.invalid = invalid;
        for (const key of keys) {
          // A partial sum can hide a missing port or counter reset.
          sum[key] = sum[key] == null || delta[key] == null || invalid[key] ? null : sum[key] + delta[key];
          for (const point of port.history) ceiling = Math.max(ceiling, point.delta[key] ?? 0);
        }
      }
      if (intermediate) continue;
      if (ports.length > 1) total.innerHTML = tr("合计", "Total") + labels(sum);
      for (const port of ports) {
        const chart = trend(port.history, keys, {showTime:true, ceiling});
        port.plot.innerHTML = `<div class="hcaRates">${labels(port.rates, port.invalid)}</div>` +
          (chart || `<div class="diagEmpty">${tr("暂无连续采样", "Waiting for consecutive samples")}</div>`);
      }
    }
  });
}

function watchDiagnosticSamples(device, status, signal, render) {
  const period = diagnosticPeriod(device);
  if (device.ConnectionStatus === "pending") {
    status.textContent = tr("等待节点完成加入", "Waiting for the node to join");
    return;
  }
  if (!currentUser.Permissions.some((p) => p === "admin" || p === "scan")) {
    status.textContent = tr("实时采样需要扫描权限。", "Live sampling requires scan permission.");
    return;
  }
  let pending = false, lastTime, timer, stopped = false;
  function showCollection(sample) {
    const q = sample.Collection;
    if (!q) return;
    status.textContent += tr(
      ` · 采集组 ${q.Group} · 耗时 ${q.ReadMS} ms · 按时 ${q.OnTime}/${q.Planned} · 跳过 ${q.Skipped} · 失败 ${q.Failed}`,
      ` · Group ${q.Group} · Read ${q.ReadMS} ms · On time ${q.OnTime}/${q.Planned} · Skipped ${q.Skipped} · Failed ${q.Failed}`);
    if (q.Degraded) status.textContent += tr(" · 采集延迟", " · Collection delayed");
    if (sample.PFCMissing) status.textContent += tr(" · PFC 读取失败", " · PFC unavailable");
  }
  async function poll() {
    if (stopped || pending || document.hidden || signal.aborted) return;
    pending = true;
    try {
      const response = await account.request(`/api/v1/devices/${device.ID}/diagnostics`, { signal });
      if (response.status === 503) {
        lastTime = undefined;
        status.textContent = tr("等待控制器首次采样。", "Waiting for the first controller sample.");
        return;
      }
      if (!response.ok) throw Error(response.statusText);
      const sample = await response.json();
      if (signal.aborted || document.hidden) return;
      if (sample.Revision !== device.Revision) {
        stopped = true;
        clearInterval(timer);
        status.textContent = tr("设备信息已变更，请刷新页面。", "Device changed. Refresh the page.");
        return;
      }
      if (sample.Stale) {
        render(sample, false);
        lastTime = undefined;
        status.classList.add("failure");
        status.textContent = tr("显示上次成功采样，等待后台更新。", "Showing the last good sample. Waiting for an update.");
        showCollection(sample);
        return;
      }
      let elapsed, consecutive;
      for (const point of [...(sample.Previous || []), sample]) {
        const now = Date.parse(point.Time);
        if (now <= lastTime) continue;
        elapsed = now - lastTime;
        consecutive = !point.Reset && elapsed >= period / 2 && elapsed <= period * 1.5;
        render(point, true, consecutive ? elapsed / 1000 : undefined, point !== sample);
        lastTime = now;
      }
      if (elapsed === undefined) return;
      status.classList.remove("failure");
      status.textContent = !sample.Interfaces.length
        ? tr("无可用接口", "No interfaces available")
        : consecutive
          ? tr(`本次间隔 ${(elapsed / 1000).toFixed(1)} 秒 · — 表示缺失或计数器已重置`,
               `Interval ${(elapsed / 1000).toFixed(1)} s · — means unavailable or reset`)
          : tr("已建立基线，等待下一次采样。", "Baseline ready. Waiting for the next sample.");
      showCollection(sample);
    } catch {
      if (signal.aborted) return;
      lastTime = undefined;
      status.classList.add("failure");
      status.textContent = tr("采样失败，保留上次数据，正在重试。", "Sample failed. Showing last data while retrying.");
    } finally {
      pending = false;
    }
  }
  status.textContent = tr("正在采样…", "Sampling…");
  function restart() {
    clearInterval(timer);
    lastTime = undefined;
    if (document.hidden || stopped) return;
    timer = setInterval(poll, period);
    poll();
  }
  signal.addEventListener("abort", () => clearInterval(timer), { once: true });
  document.addEventListener("visibilitychange", restart, { signal });
  restart();
}
