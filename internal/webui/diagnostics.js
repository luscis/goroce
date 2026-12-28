function diagnosticPeriod(device) {
  return device.DiagnosticIntervalMS || 2000;
}

function diagnosticCharts(interfaceRates) {
  const number = new Intl.NumberFormat(uiLocale);
  const compact = new Intl.NumberFormat(uiLocale, { maximumFractionDigits: 2 });
  const format = (value) => value == null ? "—" : number.format(value);
  function bytes(value) {
    if (value == null) return "—";
    const n = Number(value);
    const power = Math.min(6, Math.floor(Math.log2(Math.max(1, n)) / 10));
    return compact.format(n / 1024 ** power) + " " +
      ["B", "KiB", "MiB", "GiB", "TiB", "PiB", "EiB"][power];
  }

  function rate(key, value) {
    if (value == null) return "—";
    if (key.endsWith("_packets") || key.endsWith("_ecn_marks") || key.endsWith("_OK")) return compact.format(value) + " pkt/s";
    if (!key.endsWith("_bytes")) return compact.format(value) + " /s";
    const bits = value * 8;
    const power = Math.min(4, Math.floor(Math.log10(Math.max(1, bits)) / 3));
    return compact.format(bits / 1000 ** power) + " " + ["bit/s", "kbit/s", "Mbit/s", "Gbit/s", "Tbit/s"][power];
  }

  // Both directions use a common scale. Missing samples break the line.
  function trend(history, keys, showTime = false, ceiling = 1) {
    const series = keys.map((key) => history.map((point) => point.delta[key]));
    const values = series.flat().filter((n) => n != null).map(Number);
    if (!values.length) return "";
    const max = Math.max(ceiling, ...values);
    const step = 290 / Math.max(1, history.length - 1);
    const x = (i) => 292 - (history.length - 1 - i) * step;
    const paths = series.map((line, i) => {
      let d = "";
      line.forEach((n, j) => {
        if (n == null) return;
        const y = 56 - Number(n) / max * 52;
        // A short round-capped segment also marks the first sample.
        d += (line[j - 1] == null ? "M" : "L") + x(j).toFixed(2) + " " + y.toFixed(2) + "h0.01";
      });
      return d ? `<path class="series${i}" d="${d}" vector-effect="non-scaling-stroke"/>` : "";
    });
    let axis = "", tips = "";
    if (showTime) {
      axis = `<div class="row"><small>${history.length > 1 ? history[0].time : ""}</small><small>${history.at(-1).time}</small></div>`;
      tips = history.map(({ time, delta }, i) => {
        const label = keys.map(key => esc(key) + (interfaceRates
          ? " " + rate(key, delta[key]) : " Δ " + format(delta[key]))).join(" · ");
        return `<rect x="${x(i) - step / 2}" width="${step}" height="60" fill="transparent"><title>${time} · ${label}</title></rect>`;
      }).join("");
    }
    return `<svg class="diagTrend" viewBox="0 0 294 60" preserveAspectRatio="none" aria-hidden="true">${paths.join("")}${tips}</svg>` + axis;
  }

  function update(card, nic, time, seconds, selectedKeys) {
    const sources = ["rx_bytes", "tx_bytes", "rx_packets", "tx_packets"].map(key => nic.Counters?.[key + "_phy"] != null);
    const identity = JSON.stringify([nic.PCI, nic.RDMA?.Device, nic.RDMA?.Port, ...sources]);
    if (!seconds || card.identity !== identity) {
      card.identity = identity;
      card.history = [];
      card.previous = null;
    }
    const raw = nic.RDMA?.Counters ? { ...nic.Counters, ...nic.RDMA.Counters } : nic.Counters || {};
    const keys = selectedKeys || Object.keys(raw);
    const current = Object.create(null), delta = Object.create(null);
    for (const key of keys) {
      const value = raw[key], before = card.previous?.[key];
      const n = current[key] = value == null ? null : BigInt(value);
      if (n != null && before != null && n >= before)
        delta[key] = interfaceRates ? Number(n - before) / seconds : n - before;
    }
    if (card.previous) {
      card.history.push({ delta, time });
      if (card.history.length > 30) card.history.shift();
    }
    if (time) card.previous = current;
    return { keys, current, delta };
  }
  return { format, bytes, rate, trend, update };
}

function mountDiagnostics(root, device, portNeighbors, signal, interfaceRates = false) {
  const grid = root.querySelector(".diagGrid");
  const down = document.createElement("details");
  down.className = "diagDown";
  down.hidden = true;
  down.innerHTML = '<summary></summary><div class="diagGrid"></div>';
  grid.after(down);
  const downGrid = down.querySelector(".diagGrid");
  const status = root.querySelector("#diagStatus");
  const timestamp = root.querySelector("#diagTime");
  const { format, bytes, rate, trend, update } = diagnosticCharts(interfaceRates);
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
      ["ECN", "rx_ecn_marks", "tx_ecn_marks"],
      ["CNP", "rp_cnp_handled", "np_cnp_sent", [tr("处理", "Handled"), tr("发送", "Sent")]],
      ["RoCE", "np_ecn_marked_roce_packets", "roce_adp_retrans", ["ECN", tr("重传", "Retransmits")]],
    ].filter(([,rx,tx]) => available(rx) || available(tx));
    const values = (keys, labels = ["RX", "TX"]) => keys.map((key,i) =>
      `<span class="series${i}">${labels[i]} <b>${rate(key, rates[key])}</b></span>`).join("");
    const chart = pair && trend(card.history, pair, true);
    plot.innerHTML = (pair ? `<div class="row">${values(pair)}</div>` +
      (chart || `<div class="diagEmpty">${tr("暂无连续采样", "Waiting for consecutive samples")}</div>`)
      : tr("此接口未上报流量计数器", "No traffic counters reported")) +
      metrics.filter(([,rx]) => rx !== pair?.[0]).map(([name,rx,tx,labels]) =>
        `<div class="rateRow">${name}${values([rx,tx], labels)}</div>`).join("");
  }

  function renderPort(card, nic, peers, time, seconds) {
    const rd = nic.RDMA;
    const { keys, current, delta } = update(card, nic, time, seconds);
    const state = capacity.state(nic.State);
    const group = state === "free" ? downGrid : grid;
    if (card.el.parentNode !== group) group.append(card.el);
    const info = `<div class="row"><strong>${portHTML(nic.Name)}</strong>
      <span class="diagState ${state}">${esc(nic.State || tr("未知", "Unknown"))}</span></div>
      <div class="diagPeer">LLDP · ${peers(nic.Name)}</div>` +
      (rd ? `<small>RDMA · ${esc([rd.Model, rd.Device, rd.State].filter(Boolean).join(" · "))}</small>` : "");
    if (info !== card.info) {
      card.el.querySelector(".diagInfo").innerHTML = info;
      card.info = info;
    }

    const details = card.el.querySelector("details");
    details.hidden = interfaceRates || !keys.length;
    const plot = card.el.querySelector(".diagPlot");
    if (!keys.length) {
      plot.textContent = tr("此接口未上报计数器", "No counters reported");
      return;
    }
    if (interfaceRates) return renderRates(plot, card, current, delta);
    const pair = [["rx_bytes", "tx_bytes"], ["rx_packets", "tx_packets"], ["RX_OK", "TX_OK"]]
      .find((pair) => pair.some((key) => current[key] != null));
    const shown = pair || [keys.find((key) => current[key] != null) || keys[0]];
    const labels = shown.map((key, i) => {
      const isBytes = key.endsWith("_bytes");
      const label = pair ? (i ? "TX" : "RX") + (isBytes ? "" : tr(" 包", " packets")) : key;
      return `<span class="series${i}">${esc(label)} Δ <b>${(isBytes ? bytes : format)(delta[key])}</b></span>`;
    });
    plot.innerHTML = `<div class="row">${labels.join("")}</div>` +
      (trend(card.history, shown, true) || `<div class="diagEmpty">${tr("暂无增量", "No delta yet")}</div>`);
    details.querySelector("summary").textContent = tr(`计数器 · ${keys.length}`, `Counters · ${keys.length}`);
    const table = details.querySelector(".tableScroll");
    const renderTable = () => {
      if (!details.open) return;
      table.innerHTML = `<table><thead><tr>
        <th>${tr("计数器", "Counter")}</th><th>${tr("累计值", "Total")}</th>
        <th>${tr("增量", "Delta")}</th><th>${tr("趋势", "Trend")}</th>
        </tr></thead><tbody>${keys.map((key) => `<tr>
        <td>${esc(key)}</td><td>${format(current[key])}</td>
        <td>${format(delta[key])}</td><td>${trend(card.history, [key]) || "—"}</td>
        </tr>`).join("")}</tbody></table>`;
    };
    details.ontoggle = renderTable;
    renderTable();
  }

  function render(sample, live, seconds) {
    const peers = portNeighbors(["onyx-ssh", "nxos-ssh"].includes(device.Driver) ? device.Snapshot : sample);
    const date = new Date(sample.Time);
    const time = live ? date.toLocaleTimeString(uiLocale, { hour12: false }) : null;
    const ports = [...(sample.Interfaces || [])];
    if (interfaceRates) ports.sort((a,b) => Number(!!b.RDMA) - Number(!!a.RDMA));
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
          '<details><summary></summary><div class="tableScroll"></div></details>';
        card = { el, history: [] };
        cards.set(nic.Name, card);
      }
      renderPort(card, nic, peers, time, seconds);
    }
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
  const { rate, trend, update } = diagnosticCharts(true);
  const keys = ["rx_bytes", "tx_bytes"];
  const labels = rates => keys.map((key, i) =>
    `<span class="series${i}">${i ? "TX" : "RX"} <b>${rate(key, rates[key])}</b></span>`).join("");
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

  watchDiagnosticSamples(device, status, signal, (sample, live, seconds) => {
    const time = live ? new Date(sample.Time).toLocaleTimeString(uiLocale, { hour12: false }) : null;
    const byName = new Map(sample.Interfaces.map(nic => [nic.Name, nic]));
    for (const { ports, total } of cards) {
      const sum = { rx_bytes: 0, tx_bytes: 0 };
      let ceiling = 1;
      for (const port of ports) {
        const nic = byName.get(port.name) || {};
        const { delta } = update(port, nic, time, seconds, keys);
        port.rates = delta;
        for (const key of keys) {
          // A partial sum can hide a missing port or counter reset.
          sum[key] = sum[key] == null || delta[key] == null ? null : sum[key] + delta[key];
          for (const point of port.history) ceiling = Math.max(ceiling, point.delta[key] ?? 0);
        }
      }
      if (ports.length > 1) total.innerHTML = tr("合计", "Total") + labels(sum);
      for (const port of ports) {
        const chart = trend(port.history, keys, true, ceiling);
        port.plot.innerHTML = `<div class="hcaRates">${labels(port.rates)}</div>` +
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
      const now = Date.parse(sample.Time);
      if (sample.Stale) {
        render(sample, false);
        lastTime = undefined;
        status.classList.add("failure");
        status.textContent = tr("显示上次成功采样，等待后台更新。", "Showing the last good sample. Waiting for an update.");
        return;
      }
      if (now === lastTime) return;
      const elapsed = now - lastTime;
      const consecutive = elapsed >= period / 2 && elapsed <= period * 1.5;
      render(sample, true, consecutive ? elapsed / 1000 : undefined);
      lastTime = now;
      status.classList.remove("failure");
      status.textContent = !sample.Interfaces.length
        ? tr("无可用接口", "No interfaces available")
        : consecutive
          ? tr(`本次间隔 ${(elapsed / 1000).toFixed(1)} 秒 · — 表示缺失或计数器已重置`,
               `Interval ${(elapsed / 1000).toFixed(1)} s · — means unavailable or reset`)
          : tr("已建立基线，等待下一次采样。", "Baseline ready. Waiting for the next sample.");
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
