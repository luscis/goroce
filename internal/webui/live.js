function showOverviewCongestion() {
  const link = document.querySelector("#overviewCongestion");
  if (!link) return;
  const count = document.querySelector("#congestionCount");
  link.hidden = !count.classList.contains("hot");
  link.querySelector("span").textContent = count.title;
}

function monitorURL(resource, scope = new URLSearchParams(location.search).get("environment")) {
  const url = new URL("/api/v1/" + resource, location.origin);
  if (scope) url.searchParams.set("environment", scope);
  return url.pathname + url.search;
}

// The navigation outlives individual views. Poll a small scoped summary even
// on inventory pages, without opening a second full telemetry stream.
function watchCongestion() {
  const link = document.querySelector('#navigation a[href="/performance"]');
  const badge = document.createElement("em");
  badge.id = "congestionCount";
  badge.setAttribute("role", "status");
  link.append(badge);
  function show(counts) {
    const n = counts && (counts.Valid || counts.Active) ? counts.Active : null;
    const scoped = new URLSearchParams(location.search).get("environment");
    const label = n === null
      ? tr("拥塞统计不可用", "Congestion count unavailable")
      : (scoped ? tr(`当前环境未恢复的拥塞端口 ${n} 个`, `Open congested ports in this environment: ${n}`) : tr(`全网未恢复的拥塞端口 ${n} 个`, `Open congested ports across the fabric: ${n}`)) +
        tr(`，${counts.Valid}/${counts.Total} 个端口可判定拥塞`, ` · ${counts.Valid}/${counts.Total} ports with congestion data`);
    if (badge.title === label) return;
    badge.title = label;
    badge.setAttribute("aria-label", label);
    badge.classList.toggle("hot", n > 0);
    badge.textContent = n ?? "—";
    showOverviewCongestion();
  }
  let timer, pending;
  async function refresh() {
    clearTimeout(timer);
    const url = monitorURL("performance/congestion");
    if (pending === url || document.hidden) return;
    pending = url;
    try {
      const r = await account.request(url, {
        signal: AbortSignal.timeout(4000),
      });
      const counts = r.ok ? await r.json() : null;
      if (url === pending) show(counts);
    } catch {
      if (url === pending) show(null);
    } finally {
      if (pending !== url) return;
      pending = null;
      if (!document.hidden) timer = setTimeout(refresh, 1500);
    }
  }
  show(null);
  window.addEventListener("monitor-scope", () => {
    show(null);
    refresh();
  });
  document.addEventListener("visibilitychange", refresh);
  refresh();
}
watchCongestion();

function mountLive(data, signal, groups = []) {
  const panel = document.querySelector("#live");
  if (!panel) return;
  const $ = (selector) => panel.querySelector(selector);
  const params = new URLSearchParams(location.search),
    id = +params.get("id");
  const scope = params.get("environment");
  const names = new Map(groups.map(g => [g.ID, g.Label || g.Members[0]]));
  const envName = x => names.get(x.EnvironmentID) ||
    (x.EnvironmentID?.startsWith("label:") ? x.EnvironmentID.slice(6) : tr("未分组", "Unassigned"));
  const get = async (url) => {
    const r = await account.request(monitorURL(url, scope), { cache: "no-store", signal });
    if (!r.ok) throw Error(await account.errorText(r));
    return r.json();
  };
  const global = path === "/performance";
  const paths = path === "/topology";
  const device =
    ["/servers", "/switches"].includes(path) && data.find((d) => d.ID === id);
  if (!global && !paths && !device) {
    panel.remove();
    return;
  }
  if (
    device &&
    !hosts.some((h) => h.Name === device.Name) &&
    !byName.has(device.Name)
  ) {
    panel.remove();
    return;
  }
  const byID = new Map(data.map((d) => [d.Name, d]));
  const toDevice = (n) => {
    const d = byID.get(n);
    return d
      ? `<a href="/${d.Driver.startsWith("linux-") ? "servers" : "switches"}?id=${d.ID}&tab=performance">${deviceHTML(n)}</a>`
      : deviceHTML(n);
  };
  const options = hosts.map((h) => `<option value="${esc(h.Name)}">${esc(deviceLabel(h.Name))}</option>`).join("");
  panel.innerHTML = `<div class="row"><h2>${icon("diag")}${tr("实时性能", "Live performance")}${panelNote(tr("每秒采集一次仿真端口数据，异常端点优先显示。", "Simulation ports are sampled every second. Affected endpoints appear first."))}</h2><small id="health">${tr("正在读取采样…", "Loading samples\u2026")}</small></div>
<div id="notices"></div>
${paths ? `<details open><summary>${icon("reverse")}${tr("双向路径核对", "Bidirectional paths")}${panelNote(tr("比较两台主机之间的正向与反向路径。", "Compare forward and reverse paths between hosts."))}</summary><div class="actions"><select aria-label="${tr("源主机", "Source host")}" id="source">${options}</select><button id="reverse">${glyph("reverse")}${tr("交换方向", "Reverse")}</button><select aria-label="${tr("目标主机", "Destination host")}" id="dest">${options}</select></div><div id="routes"></div></details>` : ""}
<details ${device ? "open" : ""}><summary>${icon("chart")}${tr("端口性能与接线", "Port metrics and cabling")}${panelNote(tr("查看端口速率、拥塞计数与对端接线。", "Inspect rates, congestion and port connections."))}</summary><div id="metrics"></div></details>
<details id="history"><summary>${icon("bell")}${tr("告警与事件", "Alerts and events")} <b id="openCongestion"></b>${panelNote(tr("查看最近 100 条事件，可单独筛选拥塞或 PFC。", "Review the latest 100 events or filter by congestion or PFC."))}</summary><div id="log"></div></details>
<details id="ops"><summary>${icon("tune")}${tr("端口与无损变更 · 仿真 A 平面", "Port and lossless changes · Simulated plane A")}${panelNote(tr("预览、审批或回滚仿真端口变更。", "Preview, approve or roll back simulated changes."))}</summary><p>${tr("DSCP 26 应映射到队列 3。请从「网络接口」或「无损参数」页生成变更，由独立审批人审核。执行和回滚前需人工确认 A 平面已排空。", "DSCP 26 maps to queue 3. Propose changes from Interfaces or Lossless settings. An independent reviewer must approve them. Confirm plane A is drained before applying or rolling back.")}</p>
<form id="control" class="actions"><select id="subject" aria-label="${tr("端口", "Port")}"></select><button>${glyph("preview")}${tr("预览队列修复", "Preview queue repair")}</button></form><p id="previewStatus" role="status"></p><div id="proposals"></div><details><summary>${icon("history")}${tr("审计记录", "Audit log")}${panelNote(tr("追踪变更的操作者、审批人和执行结果。", "Trace each change, reviewer and outcome."))}</summary><div id="audit"></div></details></details>`;
  if (!labMode || scope) $("#ops").hidden = true;
  if (global) {
    $("#metrics").parentElement.before($("#history"));
    panel.querySelector("h2").innerHTML =
      icon("chart") +
      (scope ? esc(names.get(scope) || scope) + " · " + tr("端口性能", "Port performance") : tr("全网端口", "Fabric ports")) +
      panelNote(
        tr(
          "ECN 按方向显示本周期增量、每秒速率、占同向总包数的比例和累计值。新增标记即告警，连续 1、2、3 个周期分别为 L1 提示、L2 警告、L3 严重。恢复前保留最高等级。",
          "ECN shows interval marks, marks/s, share of all packets in that direction and total marks. New marks trigger L1 (notice), then L2 (warning) and L3 (critical) on consecutive intervals. The peak level is retained until recovery.",
        ),
      );
    $("#metrics").parentElement.open = true;
  }
  if (paths) {
    panel.querySelector("h2").innerHTML =
      icon("reverse") +
      tr("路径巡检", "Path checks") +
      panelNote(
        tr(
          "根据实时采样核对双向路径。",
          "Check both directions using current port samples.",
        ),
      );
    for (const el of [
      $("#notices"),
      $("#metrics").parentElement,
      $("#history"),
      $("#ops"),
    ])
      el.hidden = true;
    $("#dest").selectedIndex = Math.floor(hosts.length / 2);
    $("#reverse").onclick = () => {
      const a = $("#source"),
        b = $("#dest");
      [a.value, b.value] = [b.value, a.value];
      render();
    };
    $("#source").onchange = $("#dest").onchange = () => render();
  }
  let snapshot = Object.create(null),
    last = "";
  const num = (n) => Number(n).toFixed(2);
  const warn = (x) => !["正常", "无流量", "采样中", "无损配置告警解除"].includes(x.Status);
  const translatedStatus = {
    "无损配置不一致": "Lossless settings mismatch",
    "无损配置告警解除": "Lossless settings alert cleared",
    "疑似网卡混用": "Possible shared NIC traffic",
    "网卡混用已恢复": "Shared NIC alert cleared",
    正常: "Healthy",
    采样中: "Sampling",
    无流量: "No traffic",
    未知: "Unknown",
    "PFC 事件": "PFC alert",
    "DSCP 26 队列漂移": "DSCP 26 queue mismatch",
    接线不符: "Cabling mismatch",
    持续拥塞: "Persistent congestion",
    无损队列丢弃: "Lossless queue drops",
  };
  function hcaComparison(o) {
    if (!o?.RXTraffic && !o?.TXTraffic) return "";
    return [["RX", o.RXTraffic], ["TX", o.TXTraffic]].map(([direction, t]) => {
      if (!t?.Valid) return direction + " —";
      const share = t.PortGbps ? num(t.RDMAPercent) + "%" : "—";
      return direction + " " + tr("全口", "Port") + " " + num(t.PortGbps) + " Gbps · RDMA " +
        num(t.RDMAGbps) + " Gbps (" + share + ") · " + tr("差额", "Gap") + " " +
        num(t.GapGbps) + " Gbps" + (t.Mixed ? " · " + tr("疑似网卡混用", "Possible shared NIC traffic") : "");
    }).join(" / ");
  }
  function markLabel(key) {
    if (key === "np_ecn_marked_roce_packets") return "HCA RX";
    if (key === "tx_ecn_marks") return tr("交换机 TX", "Switch TX");
    if (key === "rx_ecn_marks") return tr("交换机 RX", "Switch RX");
    return "RX";
  }
  function congestionLevel(x) {
    return ["", tr("L1 提示", "L1 notice"), tr("L2 警告", "L2 warning"), tr("L3 严重", "L3 critical")][x.CongestionLevel] || "";
  }
  function congestionLabel(x) {
    const source = (x.Snapshot?.Observation || x.Physical)?.MarkSource;
    const level = congestionLevel(x);
    return (level ? tr("拥塞", "Congestion") + " · " + level : tr("持续拥塞", "Persistent congestion")) + (source ? " · " + markLabel(source) + " ECN" : "");
  }
  function pfcDirection(x) {
    const inferred = x.PFCInferred ? tr(" · 推断", " · Inferred") : "";
    switch (x.PFCDirection) {
      case "RX": return tr("接收 (RX)", "Receive (RX)") + inferred;
      case "TX": return tr("发送 (TX)", "Send (TX)") + inferred;
      case "RX/TX": return tr("双向 (RX/TX)", "Both (RX/TX)");
      default: return tr("方向未知", "Unknown direction");
    }
  }
  const pfcLabel = x => tr("PFC 告警", "PFC alert") + " · " + pfcDirection(x);
  function text(x) {
    if (x.Physical && !x.Physical.CongestionKnown && x.Status === "正常")
      return tr("拥塞未知", "Congestion unknown");
    const label = x.Status === "PFC 事件" ? pfcLabel(x)
      : x.Status === "持续拥塞" ? congestionLabel(x)
      : english ? translatedStatus[x.Status] || x.Status : x.Status;
    return `<span style="color:${warn(x) ? "#ffba76" : "#5cd8b4"}">${esc(label)}</span>`;
  }
  function incidentLabel(x) {
    if (x.CongestionState === "active") return congestionLabel(x);
    const label = x.CongestionState === "recovered" ? tr("拥塞已恢复", "Congestion resolved")
      : tr("拥塞状态未知", "Congestion status unknown");
    return congestionLevel(x) ? label + " · " + congestionLevel(x) : label;
  }
  function incidentBadge(x) {
    const state = ["active", "recovered"].includes(x.CongestionState) ? x.CongestionState : "unknown";
    const time = x.RecoveredAt ? new Date(x.RecoveredAt).toLocaleString(uiLocale, {hour12:false}) : "";
    const hint = time ? tr("首次确认恢复 ", "First observed clear ") + time
      : state === "unknown" ? tr("缺少有效的当前采样或恢复记录", "Current sample or recovery record unavailable") : "";
    return `<span class="incidentState ${state}" title="${esc(hint)}">${incidentLabel(x)}</span>`;
  }
  function pfcButton(x) {
    if (!x.PFCEventID) return "";
    // Congestion and drops can occupy the primary status on the same sample.
    const label = x.Status === "PFC 事件" ? "" : ` <strong class="alertTag">${pfcLabel(x)}</strong>`;
    return label + ` <button type="button" data-pfc="${x.PFCEventID}">${tr("PFC 详情", "PFC details")}</button>`;
  }
  function eventStatus(x) {
    if (x.QoSDifferences?.length) {
      const prefix = x.Status === "无损配置告警解除" ? tr("此前差异 · ", "Previous mismatch · ") : "";
      return text(x) + `<br><small>${prefix}${esc(qosDifferenceText(x.QoSDifferences))}</small>`;
    }
    if (!x.Congested) return text(x) + pfcButton(x);
    const overlapping = x.Status === "持续拥塞" ? "" : " · " + text(x);
    return incidentBadge(x) + overlapping + impactButton(x) + pfcButton(x);
  }
  function impactButton(x) {
    if (!x.Impact || !x.EventID) return "";
    const label = tr("拥塞快照", "Snapshot");
    const n = x.Snapshot?.CandidateCount;
    const count = n
      ? tr(`${n} 个候选入口`, `${n} candidate inputs`)
      : tr(`${x.Impact.Paths} 条候选路径`, `${x.Impact.Paths} candidate paths`);
    return ` <button type="button" data-impact="${x.EventID}">${label} · ${count}</button>`;
  }
  const hopLabel = (hop) => hop.replace(/^(.+?)(?::([0-9]+))?$/, (_, name, port) => endpointLabel(name, port));
  function contributionPath(p, x, id, rank) {
    const hops = p.Path.split(" → ");
    if (hops.length < 3) return esc(hops.map(hopLabel).join(" → "));
    const endpoint = (host, nic) => {
      const label = nic?.Netdev || tr("网卡待确认", "NIC unknown");
      const hint = nic
        ? [nic.Card, nic.Bond, nic.LeafPort].filter(Boolean).join(" · ")
        : "";
      return `<span class="pathHost" title="${esc(hint)}">${deviceHTML(host)}<small>${esc(label)}</small></span>`;
    };
    const query = new URLSearchParams({device:x.Name, port:x.Port, snapshot:id, rank});
    return `<a class="txPath" href="/topology?${esc(query.toString())}" title="${tr("核对模拟路径", "Inspect simulated path")}">${endpoint(hops[0], p.SourceNIC)}
      <span class="pathHops">→ ${esc(hops.slice(1, -1).map(hopLabel).join(" → "))} →</span>
      ${endpoint(hops.at(-1), p.DestinationNIC)}</a>`;
  }
  function checkedRate(rate, speed, flagged = false) {
    const value = snapshotRate(rate);
    return rate != null && (flagged || overLimit(rate, speed)) ? markRate(value) : value;
  }
  function snapshotRate(gbps) {
    if (gbps == null) return "—";
    if (gbps === 0) return "0 bps";
    if (gbps < 1e-6) return num(gbps * 1e9) + " bps";
    if (gbps < 0.001) return num(gbps * 1e6) + " Kbps";
    if (gbps < 1) return num(gbps * 1e3) + " Mbps";
    return num(gbps) + " Gbps";
  }
  // Also check archived observations, which predate this warning.
  function counterConflict(s, direction) {
    const o = s.Observation;
    return o?.Bytes && s[direction + "Gbps"] === 0 && Number(o[direction + "Marks"]?.Delta) > 0;
  }
  function waitingForCycles(s) {
    return s.PostPending && Date.now() - Date.parse(s.At) < Math.max(10000, 4000 * s.BucketSeconds);
  }
  function cycleTime(s, i, end = i + 1) {
    const offset = j => {
      const seconds = s.Buckets.slice(Math.min(j, 3), Math.max(j, 3)).reduce((d, b) => d + b.Seconds, 0);
      return (j < 3 ? "−" : j > 3 ? "+" : "") + +seconds.toFixed(2);
    };
    return s.Buckets[i]?.Seconds ? offset(i) + " … " + offset(end) + " s"
      : tr(i < 3 ? "前 " + (3-i) : "后 " + (i-2), i < 3 ? "Before " + (3-i) : "After " + (i-2));
  }
  function alertRates(s, x) {
    const o = s.Observation;
    const speed = Number(s.LinkGbps);
    // Use the observed duration, including partial coverage on startup.
    // The two follow-up buckets must never change the pre-alert rate.
    const pre = o?.Bytes && s.TriggerIndex === 3 ? s.Buckets.slice(0, 3) : [];
    const duration = pre.reduce((v, b) => v + b.Seconds, 0);
    const seconds = +duration.toFixed(2);
    const rate = (value, kind) => {
      const key = kind.toUpperCase();
      if (o && !o.Bytes) return `<div><small>${key}</small><strong>—</strong></div>`;
      if (duration) value = pre.reduce((sum, b) => sum + b[key] * b.Seconds, 0) / duration;
      const label = duration ? tr(`触发前 ${seconds} 秒均值`, `${seconds} s pre-alert mean`) : tr("触发采样", "Trigger sample");
      if (o && overLimit(value, speed)) return `<div><small>${key} · ${label}</small><strong class="${kind}">—</strong>
        <small>${tr("计数超出链路容量", "Counters exceed capacity")}</small></div>`;
      const usage = speed > 0 ? `<small>${num(value * 100 / speed)}%</small>` : "";
      const text = !duration && counterConflict(s, key) ? "—" : o ? checkedRate(value, speed) : num(value) + " Gbps";
      return `<div><small>${key} · ${label}</small>
        <strong class="${kind}">${text}</strong>${usage}</div>`;
    };
    const marks = o?.MarkSource === "tx_ecn_marks" ? o.TXMarks : o?.RXMarks;
    const share = !o || o.ECNKnown;
    const ecnLabel = o?.MarkSource ? markLabel(o.MarkSource) + " · ECN" : tr("ECN 标记占比", "ECN share");
    const ecnValue = share ? num(s.ECN) + "%" : marks?.Delta != null ? "+" + BigInt(marks.Delta).toLocaleString(uiLocale) : "—";
    const queue = (!o || o.DepthKnown)
      ? `<div><small>${tr("队列", "Queue")} ${(o ? !o.QueueKnown : x.Physical && x.Counters?.queue == null) ? "—" : s.Queue} · ${tr("深度", "Depth")}</small><strong class="alertTag">${s.Depth}</strong></div>` : "";
    const conflict = ["TX", "RX"].filter(key => counterConflict(s, key)).join("/");
    const warning = conflict ? `<div class="snapshotMeta counterConflict">${tr(
      `触发采样中 ${conflict} 字节未增加，ECN 标记却有增加。无法确认该时段的实际速率或是否停发。`,
      `${conflict} bytes did not advance while ECN marks increased. The trigger sample cannot establish the actual rate or a traffic stop.`
    )}</div>` : "";
    const reading = (key) => {
      const value = s[key + "Gbps"];
      return value === 0 ? "Δ 0 B" : checkedRate(value, speed);
    };
    // Older snapshots retain the exact mark delta and rate, but no interval.
    const elapsed = s.ByCycle ? s.Buckets[2]?.Seconds
      : marks?.PerSecond > 0 ? Number(marks.Delta) / marks.PerSecond : 0;
    const interval = elapsed ? " · " + elapsed.toFixed(3) + " s" : "";
    const reason = x.CongestionLevel
      ? tr("首个有效周期新增 ECN 标记即告警", "First valid interval with new ECN marks")
      : o?.MarkSource
      ? tr("连续 3 个周期新增 ECN 标记", "New ECN marks in 3 consecutive intervals")
      : tr("连续 3 次 ECN ≥ 10% 且队列深度 > 0", "ECN ≥ 10% and queue depth > 0 for 3 samples");
    const explanation = o?.MarkSource
      ? tr("仅凭 ECN 标记无法定位拥塞点或确认本端队列积压。", "ECN marks alone cannot locate congestion or confirm a local backlog.")
      : tr("触发告警时链路可能尚未满载。", "The link may still have spare capacity at the trigger.");
    const meta = [x.Plane && tr("平面 ", "Plane ") + x.Plane, !x.Physical && s.P99 != null ? "P99 " + s.P99 + " μs" : ""].filter(Boolean);
    const raw = duration ? `<div>${tr("触发采样", "Trigger sample")}${interval} · TX ${reading("TX")} · RX ${reading("RX")}</div>` : "";
    const hca = hcaComparison(o);
    return `<div class="alertRates${queue ? "" : " threeRates"}">
      <div><small>${ecnLabel}</small><strong class="alertTag">${ecnValue}</strong></div>
      ${queue}${rate(s.TXGbps, "tx")}${rate(s.RXGbps, "rx")}
    </div>${warning}
    <details class="sampleDetails">
      <summary class="alertReason">${tr("触发依据", "Trigger rule")}<span>${reason}</span>${speed > 0 ? `<small>${tr("链路", "Link")} ${speed} Gbps</small>` : ""}</summary>
      <div class="sampleData">
        ${raw}${o ? markSummary(o) : ""}
        ${hca ? `<div>${esc(hca)}</div>` : ""}
        ${meta.length ? `<div>${esc(meta.join(" · "))}</div>` : ""}
        <span>${explanation}</span>
      </div>
    </details>`;
  }
  function topologyPort(device, port, label) {
    if (!device || !port) return "—";
    const query = new URLSearchParams({device, port});
    return `<a class="topologyPort" href="/topology?${esc(query.toString())}" title="${tr("在拓扑中定位端口", "Locate port in topology")}">${label ? portHTML(label) : endpointHTML(device, port)}</a>`;
  }
  function alertPort(x, full = false) {
    if (x.EventID && x.Impact)
      return topologyPort(x.Name, x.Port, full ? null : x.Port);
    return full ? toDevice(x.Name) + " · " + portHTML(x.Port) : portHTML(x.Port);
  }
  function deviceFlow(x, s, id, dialog) {
    if (s.Observation && !s.Ports?.length) return "";
    if (!s.Ports?.length)
      return `<p>${tr("旧快照未保存同设备各端口的同期统计，无法推测入口。", "This older snapshot lacks device-wide counters for the same interval.")}</p>`;
    const duration = s.AnalysisSeconds || s.Seconds;
    const speed = snapshotRate;
    const rate = (bytes) => speed(bytes * 8e-9 / duration);
    function series(p, key) {
      if (!p.Valid) return "—";
      const bytes = key === "RX" ? p.RXBytes : p.TXBytes;
      const average = checkedRate(bytes * 8e-9 / duration, p.LinkGbps);
      const title = p.LinkGbps ? ` · ${num(bytes * 8e-7 / duration / p.LinkGbps)}%` : "";
      const bars = (p.Buckets || []).map((b) => {
        const invalid = overLimit(b[key], p.LinkGbps);
        const tip = `${+b.Seconds.toFixed(3)} s · ${key} ${speed(b[key])}${invalid ? tr(" · 异常", " · Invalid") : ""}`;
        const height = Math.min(100, b[key] * 100 / (p.LinkGbps || Math.max(1, ...p.Buckets.map((v) => v[key]))));
        return `<span title="${tip}" class="${invalid ? "rateOutlier" : ""}" style="height:${height}%"></span>`;
      }).join("");
      return `<span class="${key.toLowerCase()}">${average}${title}<span class="portTrend">${bars}</span></span>`;
    }
    const stops = {
      nic: tr("已到物理网卡", "Physical NIC reached"),
      depth: tr("已达回溯深度上限，未定位到网卡", "Trace depth limit reached before a NIC"),
      limit: tr("候选分支较多，未继续展开", "Branch limit reached, upstream not explored"),
      cycle: tr("重复设备，停止追溯", "Repeated device, trace stopped"),
      missing: tr("上游缺少同期计数", "Missing upstream counters for this window"),
      peer: tr("两端接线不一致", "Peer records disagree"),
      disjoint: tr("上游发送与本路径没有共同活跃时段", "No shared active interval with upstream TX"),
      noInput: tr("上游未找到符合条件的入口", "No eligible input upstream"),
    };
    const end = new Date(s.AnalysisSeconds ? s.AnalysisAt : s.At);
    const stamp = (t) => new Date(t).toLocaleTimeString(uiLocale, {hour12:false, hour:"2-digit", minute:"2-digit", second:"2-digit", fractionalSecondDigits:3});
    const recent = s.TriggerIndex === 3;
    const paired = !recent && s.Observation && s.BucketSeconds === 2 && duration === 4 &&
      Date.parse(s.AnalysisAt) === Date.parse(s.At) + 2000;
    const lastInterval = paired || (!recent && s.Observation && s.BucketSeconds === 2 && duration === 2);
    const change = (p, key) => p?.Valid && p.Buckets?.length === 2
      ? speed(p.Buckets[0][key]) + " → " + speed(p.Buckets[1][key]) : "—";
    const timing = (lastInterval ? tr("推断窗口", "Inference window") : tr("共同分析窗口", "Common window")) + " " + stamp(+end-duration*1000) + " – " + stamp(end) + " · " + +duration.toFixed(3) + " s";
    const intro = recent ? tr(
      "入口与出口必须在触发时或之前同时活跃。优先比较触发周期相对前期均速的同步增量，再比较出口峰值前后的升降。",
      "Inputs must overlap the exit at or before the trigger. Compare joint increases over the prior mean, then changes around the exit peak."
    ) : lastInterval ? tr(
      "仅考虑触发前 2 秒内与出口同时活跃的入口。分别比较入口 RX 和出口 TX 在触发前的增长和触发后的下降，优先展示两个阶段都吻合的入口。每个阶段按两端较小的变化量比较。缺失不计分，排序不代表概率。",
      "Inputs must overlap exit traffic before the trigger. Rank by matching growth and decline, then by the smaller change on each side summed over matching phases. Missing evidence adds no weight. Ranks are not probabilities.",
    ) : tr(
      "按时间段比较入口 RX 和出口 TX，优先展示没有其他出口发送的重叠时段较长的入口，再比较总重叠时长。实机同分时优先显示与出口同向变化的入口，再比较接收量。编号不代表概率。",
      "Inputs with longer overlaps without competing exits appear first, then longer total overlaps. On physical ports, matching trends and higher RX break ties. Numbers do not indicate probability.",
    );
    function device(name, output, rows, options, prefix) {
      const valid = rows.filter((p) => p.Valid);
      const invalidExit = !prefix && s.Buckets.some(b => b.TXOverLimit || b.RXOverLimit);
      const totals = (key) => rate(valid.reduce((sum, p) => sum + p[key], 0));
      const ports = new Map(rows.map((p) => [p.Port, p]));
      // All ports share the same duration, so byte totals rank mean rates.
      const sorted = [...rows].sort((a, b) =>
        Number(b.Port === output) - Number(a.Port === output) ||
        Number(b.Valid) - Number(a.Valid) ||
        b.RXBytes - a.RXBytes || b.TXBytes - a.TXBytes ||
        a.Port.localeCompare(b.Port, "en", {numeric: true}));
      const tag = prefix ? tr("出口", "Exit") : tr("告警", "Alert");
      const candidates = new Set(options.map((o) => o.Port));
      function portTag(port) {
        if (port === output) return `<strong class="${prefix ? "exitTag" : "alertTag"}">${tag}</strong> `;
        return candidates.has(port) ? `<strong class="inputTag">${tr("候选", "Candidate")}</strong> ` : "";
      }
      const traffic = table(
        [tr("本端口", "Local port"), tr("采样对端", "Sampled peer"), tr("平均接收 RX ↓", "Mean RX ↓"), tr("平均发送 TX", "Mean TX"),
          ...(paired ? [tr("RX 前 → 后", "RX before → after"), tr("TX 前 → 后", "TX before → after")] : []),
          tr("采样状态", "Evidence")],
        sorted.map((p) => [
          portTag(p.Port) + topologyPort(name, p.Port, p.Port),
          endpointHTML(p.Peer, p.Remote),
          series(p, "RX"), series(p, "TX"),
          ...(paired ? [change(p, "RX"), change(p, "TX")] : []),
          p.Reconstructed ? tr("按归档周期重算", "Recomputed from archived intervals")
          : !p.Valid && p.Port === output && invalidExit ? tr("单周期超限", "Interval above line rate")
          : !p.Valid ? tr("窗口不完整", "Incomplete") : !p.Matched ? tr("接线待核对", "Check peer") : p.Drops ? tr("有丢包", "Drops") : tr("完整", "Complete"),
        ]),
      );
      const title = x.IsSwitch ? tr("交换机端口流量", "Switch traffic") : tr("服务器网卡流量", "Server NIC traffic");
      const coverage = tr(`${valid.length}/${rows.length} 个监控端口计数完整`, `${valid.length}/${rows.length} monitored ports cover this window`);
      const summary = valid.length ? ` · RX ${totals("RXBytes")} · TX ${totals("TXBytes")}` : "";
      const counters = `<details class="portDetails"${x.IsSwitch ? " open" : ""}><summary>${title} · ${rows.length}</summary>
        <div class="windowTitle"><strong>${esc(deviceLabel(name))}</strong><small>${coverage}${summary}</small></div>
        <small>${timing}</small><div class="portTraffic">${traffic}</div></details>`;
      if (!x.IsSwitch)
        return `<p>${tr("服务器网卡独立收发，无法仅凭网卡计数推断转发路径。", "NIC counters alone cannot identify the forwarding path.")}</p>` + counters;
      if (ports.get(output)?.Reconstructed) {
        const inputs = options.map(o => {
          const p = ports.get(o.Port);
          return `<div class="ingressOption"><strong>${portHTML(o.Port)}</strong> · ${endpointHTML(p.Peer, p.Remote)}
            · ${tr("入口平均 RX", "Mean input RX")} ${rate(p.RXBytes)}
            · ${tr("收发重叠", "Overlap")} ${+o.Overlap.toFixed(3)} s</div>`;
        });
        return `<div class="windowTitle"><strong>${tr("同期候选入口", "Concurrent candidate inputs")} · ${inputs.length}</strong></div>
          <p>${tr("旧快照按 5% 容差和共同窗口重算出口速率。仅列出告警前有重叠、收发变化方向吻合的候选入口，按平均 RX 排序。归档缺少完整接线证据，无法确认转发路径和贡献比例。",
            "Exit rates were recomputed over the common window with 5% tolerance. Inputs with pre-alert overlap and matching rate changes are sorted by mean RX. Archived links cannot establish the paths or traffic shares.")}</p>
          ${inputs.join("")}` + counters;
      }
      const count = prefix ? options.length : s.CandidateCount || options.length;
      let content = `<div class="windowTitle"><strong>${tr("可能的上游路径", "Possible upstream paths")} · ${count}</strong>
        ${count > 1 ? `<small>${tr("编号不代表概率", "Numbers do not indicate probability")}</small>` : ""}</div>`;
      if (s.TraceLimited && !prefix)
        content += `<small>${tr("候选较多，已按证据排序，部分上游分支未展开。", "Candidates ranked by evidence. Some upstream branches were not expanded.")}</small>`;
      if (recent && !prefix && !s.Buckets[3]?.Seconds)
        content += `<small>${waitingForCycles(s)
          ? tr("初判 · 等待告警后两个周期", "Preliminary · waiting for two follow-up intervals")
          : tr("告警后数据缺失，仅依据告警前样本。", "Follow-up missing. Using pre-alert samples only.")}</small>`;
      if (lastInterval && !prefix)
        content += `<small>${paired
          ? tr("对比触发前后各 2 秒的入口 RX 和出口 TX。", "Compare input RX and exit TX over the 2 s before and after the trigger.")
          : tr("仅有触发前 2 秒的数据，当前为初判。", "Preliminary analysis from the 2 s before the trigger.")}</small>`;
      if (!options.length) {
        const exit = ports.get(output);
        const reason = !exit?.Valid && invalidExit
          ? tr("出口单周期速率超限（超过线速的 105%），无法可靠对齐入口与出口流量。", "An exit interval exceeded 105% of line rate. Ingress and egress traffic cannot be aligned reliably.")
          : !exit?.Valid ? tr("出口计数未覆盖分析窗口。", "Exit counters do not cover the analysis window.")
          : !exit.Peer || !exit.Remote ? tr("快照缺少出口对端信息。", "The snapshot lacks exit peer details.")
          : !exit.Matched ? tr("采样期间未能确认出口接线与监控拓扑一致。", "The exit link could not be verified against the monitoring topology throughout the window.")
          : !exit.TXBytes ? tr("出口在窗口内没有发送流量。", "No traffic was transmitted at this exit.")
          : tr("未找到接线匹配且与出口同期收发的入口。", "No verified input had RX activity in the same intervals as the exit's TX.");
        return content + `<p>${reason}</p>` + counters;
      }
      function branch(o, i) {
        const p = ports.get(o.Port);
        const number = prefix + (i + 1);
        const path = `<span class="pathStep">${endpointHTML(p.Peer, p.Remote)}</span>
          <span class="pathStep pathInput"><span class="pathArrow">→</span> ${endpointHTML(name, p.Port)} <span class="inputTag">${tr("候选入口", "Candidate input")}</span></span>
          <span class="pathStep pathOutput"><span class="pathArrow">⇢</span> ${portHTML(output)}
            <span class="${prefix ? "exitTag" : "alertTag"}">${prefix ? tr("上游出口", "Upstream exit") : tr("拥塞出口", "Congested exit")}</span></span>`;
        // Report what the conditional bounds establish, never a probability.
        const support = !o.Range || o.Incomplete || o.PeerTXBytes == null || o.PeerTXBytes !== p.RXBytes
          ? tr("证据不足", "Insufficient evidence")
          : o.Range.Min > 0 ? tr("模型支持有贡献", "Positive lower bound")
          : tr("可能无贡献", "Zero contribution possible");
        const growth = o.Before?.RX > 0 && o.Before.TX > 0;
        const atTrigger = !prefix && counterConflict(s, "TX") ? null : o.AtTrigger;
        const decline = [atTrigger, o.After].some(d => d?.RX < 0 && d.TX < 0);
        const signed = v => (v > 0 ? "+" : v < 0 ? "−" : "") + speed(Math.abs(v));
        const phase = (label, d) => `<small>${label} · ${d
          ? "RX " + signed(d.RX) + " · TX " + signed(d.TX)
          : tr("缺少完整采样", "Incomplete samples")}</small>`;
        const trend = o.Before || o.After || atTrigger
          ? growth && decline ? tr("同步增长后回落", "Matched rise and fall")
            : growth ? tr("同步增长", "Both rising")
            : decline ? tr("同步下降", "Both falling") : ""
          : {
          rising: tr("同步增长", "Both rising"), falling: tr("同步下降", "Both falling"),
          flat: tr("至少一侧持平", "At least one side unchanged"), opposite: tr("变化方向相反", "Opposite directions"),
        }[o.Trend];
        const overlap = +o.Overlap.toFixed(2);
        const evidence = tr(`入口平均 RX ${rate(p.RXBytes)}，收发重叠 ${overlap} 秒。`,
          `Mean input RX ${rate(p.RXBytes)}. Overlap ${overlap} s.`);
        const other = tr(`其他活跃出口 ${o.OtherExits} 个，合计平均 TX ${rate(o.OtherTXBytes)}。`,
          `${o.OtherExits} other possible exits transmitted a combined average of ${rate(o.OtherTXBytes)}.`);
        const caveat = o.Incomplete ? tr("部分端口缺少计数或接线信息。", "Some counters or peer records are missing.")
          : o.Uncontested === 0 ? tr("每个重叠时段均有其他出口发送。", "Other exits were active in every overlapping interval.")
          : tr(`其中 ${+o.Uncontested.toFixed(2)} 秒未见其他可能出口发送。`, `No other exit transmitted during ${+o.Uncontested.toFixed(2)} s of overlap.`);
        const peer = o.PeerTXBytes == null ? "" : tr("对端 TX ", "Peer TX ") + rate(o.PeerTXBytes) +
          (o.PeerTXBytes !== p.RXBytes ? tr("（与入口 RX 不一致）", " (differs from input RX)") : "");
        const bounds = o.Range ? tr("对告警出口的条件范围 ", "Conditional range at alert exit ") + rate(o.Range.Min) + " – " + rate(o.Range.Max)
          : tr("贡献范围未知", "Share unknown");
        const query = new URLSearchParams({device:x.Name, port:x.Port, snapshot:id, branch:number});
        const link = o.Stop === "peer" ? `<span class="flowPath">${path}</span>`
          : `<a class="flowPath" href="/topology?${esc(query.toString())}" title="${tr("在拓扑中查看这条推测路径", "View hypothesis in topology")}">${path}</a>`;
        const stop = o.Stop ? `<small class="traceStop">${stops[o.Stop]}${o.Stop === "nic" && !peer ? tr("，网卡发送计数缺失", ", NIC TX unavailable") : ""}</small>` : "";
        const upstream = o.Upstream?.length || (o.Stop === "noInput" && s.Devices?.[p.Peer]?.length)
          ? `<details class="upstream" data-branch="${number}"><summary>${tr("展开上游", "Inspect upstream")} · ${tr(`${o.Upstream?.length || 0} 个候选入口`, `${o.Upstream?.length || 0} candidate inputs`)}</summary></details>` : "";
        return `<div class="ingressOption">
          <details class="evidence"><summary><strong>${tr("可能性", "Possibility")} ${number}</strong>
            ${link}<span class="inputRate">${tr("入口平均 RX", "Mean input RX")} <b>${rate(p.RXBytes)}</b></span>
            <span class="traceSupport">${support}</span></summary>
            ${o.TriggerRise ? phase(tr("触发周期较此前均速", "Trigger vs prior mean"), o.TriggerRise) : ""}
            ${trend ? `<small>${trend}</small>` : ""}
            ${paired ? `<small>${tr("入口 RX", "Input RX")} ${change(p, "RX")} · ${tr("出口 TX", "Exit TX")} ${change(ports.get(output), "TX")}</small>` : ""}
            ${recent && o.PeakBefore ? `<small>${tr("出口峰值区间", "Exit peak interval")} ${s.ByCycle ? cycleTime(s, 3-o.PeakBefore) : `−${o.PeakBefore} … ${1-o.PeakBefore} s`}</small>` +
              (o.Before ? phase(tr("峰值较首个周期", "Peak vs first interval"), o.Before) : "") +
              (atTrigger ? phase(tr("触发前末周期较峰值", "Last pre-alert interval vs peak"), atTrigger) : "") +
              (o.After ? phase(tr("触发后均值较峰值", "Post-alert mean vs peak"),o.After) : "") : ""}
            ${lastInterval ? phase(tr("触发前较基线", "Before vs baseline"), o.Before) +
              phase(tr("触发后较触发前", "After vs before"), o.After) : ""}
            <small>${evidence} ${caveat} ${other}</small>
            <small>${[peer,bounds].filter(Boolean).join(" · ")}</small>${stop}
          </details>${upstream}</div>`;
      }
      content += options.slice(0,3).map(branch).join("");
      if (options.length > 3)
        content += `<details class="moreInputs"><summary>${tr(`其余 ${options.length-3} 个候选入口`, `${options.length-3} more inputs`)}</summary>${options.slice(3).map((o,i)=>branch(o,i+3)).join("")}</details>`;
      return content + counters;
    }
    // Build only the expanded device tables. A parallel uplink can lead to
    // the same frozen switch via several independent branches.
    if (dialog.branchToggle) dialog.removeEventListener("toggle", dialog.branchToggle, true);
    dialog.branchToggle = (event) => {
      const el = event.target;
      if (!el.open || !el.dataset.branch || el.childElementCount > 1) return;
      let rows = s.Ports, options = s.Options, peer;
      for (const n of el.dataset.branch.split(".")) {
        const o = options[n-1];
        peer = rows.find((p) => p.Port === o.Port);
        rows = s.Devices[peer.Peer];
        options = o.Upstream || [];
      }
      el.insertAdjacentHTML("beforeend", device(peer.Peer, peer.Remote, rows, options, el.dataset.branch + "."));
    };
    dialog.addEventListener("toggle", dialog.branchToggle, true);
    const note = tr("→ 表示流量方向，⇢ 表示推测转发。最多回溯 6 台交换机，到物理网卡停止。条件范围假设单播、无丢包且缓存总量不变，各分支不可相加。", "→ shows traffic direction and ⇢ indicates inferred forwarding. Trace up to six switches, stopping at a NIC. Bounds assume unicast, no loss and unchanged buffering. Do not add branch ranges.");
    const flow = device(x.Name, x.Port, s.Ports, s.Options || [], "");
    return flow + (x.IsSwitch && s.Options?.length && !s.Ports.some(p => p.Reconstructed)
      ? `<details class="modelNotes"><summary>${tr("推断方法与限制", "Inference assumptions")}</summary><p>${intro}</p><p>${note}</p></details>` : "");
  }
  const volume = (n) => n >= 1e9 ? num(n / 1e9) + " GB" : num(n / 1e6) + " MB";
  // A hardware counter update can straddle CLI reads. Only display a
  // combined value for the entire span, never assign it to each cycle.
  // Do not modify the measurements used for the pre-alert mean or trace.
  function groupedTraffic(s, exceeded) {
    const bars = [];
    const labels = s.Buckets.map((b, i) =>
      `<div class="bucket${i >= 3 ? " afterAlert" : ""}" style="grid-column:${i+1};grid-row:1"><small>${cycleTime(s,i)}</small></div>`
    ).join("");
    for (const key of ["RX", "TX"]) {
      const bad = b => exceeded(b, key);
      const pre = s.Buckets.slice(0, 3).some(bad);
      const post = s.Buckets.slice(3).some(bad);
      const groups = new Map();
      function combine(start, end) {
        const rows = s.Buckets.slice(start, end);
        if (!rows.every(b => b.Seconds > 0)) return false;
        const seconds = rows.reduce((v,b) => v + b.Seconds, 0);
        const rate = rows.reduce((v,b) => v + b[key] * b.Seconds, 0) / seconds;
        if (overLimit(rate, s.LinkGbps)) return false;
        groups.set(start, {end, rate});
        return true;
      }
      // Prefer separate pre/post windows. If the two follow-ups still
      // exceed the limit, include the trigger interval for display only.
      if (pre) combine(0, 3);
      if (post && !combine(3, 5) && !pre) combine(2, 5);
      for (let i = 0; i < s.Buckets.length;) {
        const b = s.Buckets[i];
        const {end, rate} = groups.get(i) || {end: i+1, rate: b.Seconds && !bad(b) ? b[key] : null};
        bars.push({key, start:i, end, rate});
        i = end;
      }
    }
    const peak = Math.max(1, ...bars.map(b => b.rate ?? 0));
    const cells = bars.map(({key,start,end,rate}) => {
      const span = end - start;
      const pending = !s.Buckets[start].Seconds && start >= 3 && waitingForCycles(s);
      const label = span > 1 ? key + " · " + tr(`${span} 周期均值`, `${span}-interval mean`) + " · " : "";
      const value = pending ? tr("采样中", "Pending") : snapshotRate(rate);
      const bar = rate == null ? "" : `<i style="width:${100*rate/peak}%"></i>`;
      return `<div class="rate ${key.toLowerCase()}${span > 1 ? " combined" : ""}"
        style="grid-row:${key==="RX" ? 2 : 3};grid-column:${start+1} / span ${span}"
        title="${key} · ${cycleTime(s,start,end)}">${bar}${label}${value}</div>`;
    }).join("");
    return {html:labels + cells, combined:bars.some(b => b.end-b.start > 1)};
  }
  function trafficTrend(s) {
    const recent = s.TriggerIndex === 3;
    const physical = !recent && s.BucketSeconds === 2;
    const duration = +s.Seconds.toFixed(2);
    const exceeded = (b, key) => b[key + "OverLimit"] || overLimit(b[key], s.LinkGbps);
    const invalid = ["RX", "TX"].filter(key => s.Buckets.some(b => exceeded(b, key)));
    const grouped = invalid.length && recent && s.ByCycle && s.Observation && s.Buckets.length === 5 && s.LinkGbps > 0
      ? groupedTraffic(s, exceeded) : null;
    const peak = Math.max(1, ...s.Buckets.flatMap(b => [b.TX, b.RX]));
    const mean = s.Seconds > 0 ? invalid.map(key => {
      const rate = s[key+"Bytes"] * 8e-9 / s.Seconds;
      return `${key} ${tr("全窗口均值", "window mean")} ${overLimit(rate,s.LinkGbps) ? "—" : snapshotRate(rate)}`;
    }).join(" · ") : "";
    const warning = invalid.length ? `<div class="snapshotMeta">${tr(
      `标注异常的折算值超过 ${s.LinkGbps} Gbps 线速的 105%，不能代表实际线速。`,
      `Flagged rates exceed 105% of the ${s.LinkGbps} Gbps link speed and do not reflect actual throughput.`
    )} ${mean}</div>` : "";
    const measured = recent && s.Observation;
    const cell = (b, key) => {
      const value = b[key];
      const text = measured ? snapshotRate(value) : num(value);
      return `<div class="rate ${key.toLowerCase()}"><i style="width:${100 * value / peak}%"></i>${exceeded(b,key) ? markRate(text) : text}</div>`;
    };
    const chart = s.Buckets.map((b, i) => {
      const post = recent ? i >= 3 : physical && i === 4;
      const label = recent ? ["−3 … −2", "−2 … −1", "−1 … 0", "0 … +1", "+1 … +2"][i] : physical ? ["−8 … −6", "−6 … −4", "−4 … −2", "−2 … 0", "0 … +2"][i]
        : "−" + (i === 0 ? duration : s.Buckets.length - i);
      const pending = post && waitingForCycles(s);
      const values = (recent || physical) && !b.Seconds
        ? `<small class="missingRate">${pending ? tr("采样中", "Pending") : "—"}</small>`
        : cell(b,"RX") + cell(b,"TX");
      return `<div class="bucket${post ? " afterAlert" : ""}"><small>${s.ByCycle ? cycleTime(s,i) : label + " s"}</small>${values}</div>`;
    }).join("");
    const title = s.ByCycle ? tr("流量趋势 · 触发前 3 个周期 / 触发后 2 个周期", "Traffic · 3 intervals before / 2 after trigger")
      : recent ? tr("流量趋势 · 触发前 3 秒 / 触发后 2 秒", "Traffic · 3 s before / 2 s after trigger") : physical ? tr("流量趋势 · 触发前 8 秒 / 触发后 2 秒", "Traffic · 8 s before / 2 s after trigger")
      : tr(`告警前 ${duration} 秒流量趋势`, `Traffic in the ${duration} s before the alert`);
    const legend = s.ByCycle ? tr(`按实际周期计算均速 · 已覆盖 ${duration} 秒`, `Mean rates per actual interval · ${duration} s covered`) + (measured ? "" : " · Gbps")
      : measured ? tr("按采样重叠时间估算每秒均速", "Estimated one-second means by sample overlap")
      : physical ? tr(`每 2 秒平均速率（Gbps）· 已覆盖 ${duration} 秒`, `2 s mean rates (Gbps) · ${duration} s covered`)
      : tr("逐秒速率（Gbps）", "Rate per interval (Gbps)");
    const preTX = s.ByCycle && !s.Buckets.slice(0, 3).some(b => exceeded(b, "TX")) ? Math.max(...s.Buckets.slice(0, 3).map(b => b.TX)) : 0;
    const peakIndex = s.Buckets.findIndex(b => b.TX === preTX);
    const peakNote = preTX > 0 ? `<span class="tx">${tr("触发前 TX 峰值", "Pre-alert peak TX")} ${snapshotRate(preTX)} · ${cycleTime(s, peakIndex)}</span>` : "";
    const issue = invalid.length && !grouped ? `<span class="counterConflict">${invalid.join("/")} ${tr("采样异常", "invalid sample")}</span>` : "";
    const plot = `<div class="buckets${measured || s.ByCycle ? " measured" : ""}">${chart}</div>`;
    const trend = grouped ? `<div class="buckets measured grouped">${grouped.html}</div>
      <div class="snapshotMeta">${mean}<span>${tr(
        `部分单周期折算值超过 ${s.LinkGbps} Gbps 线速的 105%。${grouped.combined ? "合并区间按总字节增量和实际时长计算。" : ""}无法核实的速率显示为「—」。`,
        `Some interval rates exceed 105% of the ${s.LinkGbps} Gbps link speed. ${grouped.combined ? "Combined rates use total bytes and elapsed time. " : ""}A dash indicates an unverified rate.`
      )}</span></div>
      <details class="rawTraffic"><summary>${tr("查看逐周期原始折算值", "View original interval rates")}</summary>${plot}</details>` : plot + warning;
    return `<summary>${title}${issue}</summary>
      ${s.LegacySpeed ? `<small>${tr("链路速率按原仿真规格估算", "Link speed estimated from the legacy lab model")}</small>` : ""}
      <div class="windowTitle">
      <span class="rx">${tr("接收总量", "Total received")} (RX) ${volume(s.RXBytes)}</span>
      <span class="tx">${tr("发送总量", "Total sent")} (TX) ${volume(s.TXBytes)}</span>
      ${peakNote}<small>${legend}</small></div>
      ${trend}`;
  }
  let refreshTrend;
  function trafficView(x, id, dialog) {
    const s = x.Snapshot;
    if (!s) return `<p>${tr("此事件没有流量快照。", "No traffic snapshot for this event.")}</p>`;
    const ranked = s.Ranking || [];
    const covered = ranked.reduce((sum, p) => sum + p.Bytes, 0);
    const percent = (n) => s.TXBytes ? 100 * n / s.TXBytes : 0;
    const ranking = table(
      ["#", tr("发送路径", "TX path"), tr("发送量", "TX volume"), tr("平均发送速率", "Mean TX rate"), tr("发送占比", "TX share")],
      ranked.map((p, i) => [
        i + 1, contributionPath(p, x, id, i + 1), volume(p.Bytes), num(p.Bytes * 8e-9 / s.Seconds) + " Gbps",
        `<span class="share"><i style="width:${percent(p.Bytes)}%"></i>${num(percent(p.Bytes))}%</span>`,
      ]),
    );
    const start = new Date(s.At), recovered = x.RecoveredAt && new Date(x.RecoveredAt);
    const end = recovered && (start.toDateString() === recovered.toDateString()
      ? recovered.toLocaleTimeString(uiLocale, {hour12:false}) : recovered.toLocaleString(uiLocale, {hour12:false}));
    return `<div class="snapshotMeta">${incidentBadge(x)}<time class="congestionTime" datetime="${esc(s.At)}">${tr("触发", "Triggered")} ${esc(start.toLocaleString(uiLocale, {hour12:false}))}</time>
      ${end ? `<time datetime="${esc(x.RecoveredAt)}">${tr("确认恢复", "Clear observed")} ${esc(end)}</time>` : ""}
      ${s.Peer && s.Remote ? `<span class="snapshotPeer">${tr("对端", "Peer")} ${topologyPort(s.Peer, s.Remote)}</span>` : ""}</div>
      ${s.OtherMarkedExits?.length ? `<div class="snapshotMeta">${tr("同周期其他新增标记出口", "Other exits with new marks in this interval")} · ${s.OtherMarkedExits.map(portHTML).join(tr("、", ", "))} · ${tr("各出口的候选贡献上限不能相加。", "Do not sum candidate upper bounds across exits.")}</div>` : ""}
      ${alertRates(s, x)}
      <details class="alertTrend" open ${s.Observation && !s.Observation.Bytes ? "hidden" : ""}>${trafficTrend(s)}</details>
      <div class="flowEvidence">${deviceFlow(x, s, id, dialog)}</div>
      ${ranked.length ? `<details class="simPaths"><summary>${tr("模拟器逐路径计数", "Simulator path counters")} · ${ranked.length}</summary>
      <small>${tr("仅供对照，未用于推测入口。模拟计数覆盖", "For comparison only. Excluded from ingress analysis. Coverage")} ${num(percent(covered))}%</small>
      ${ranking}
      ${s.NICSource === "current" ? `<small class="nicOrigin">${tr("此快照未记录网卡，两端接口按当前监控拓扑推算。", "NICs were not recorded in this snapshot. Interfaces are inferred from the current monitoring topology.")}</small>` : ""}</details>` : ""}`;
  }
  function pfcWaiting(x) {
    const d = x.PFCDetail;
    return d.Buckets?.length < 5 && waitingForCycles({PostPending:true, At:x.Time, BucketSeconds:d.BucketSeconds});
  }
  function pfcView(x) {
    const d = x.PFCDetail, buckets = d.Buckets || [], trigger = buckets[2];
    const count = v => v == null ? "—" : BigInt(v).toLocaleString(uiLocale);
    const directions = [
      ["RXFrames", "RX · P3", d.RXTotal],
      ["TXFrames", "TX · P3", d.TXTotal],
      ["Frames", tr("合计", "Total"), d.Total],
    ].filter(([key,,total]) => total != null || buckets.some(b => b?.[key] != null));
    const measures = directions.map(([key, label, total]) => {
      const v = trigger?.[key];
      const rate = v == null ? "" : `<small>${num(Number(v)/trigger.Seconds)} ${tr("帧/s","frames/s")}</small>`;
      return `<div><small>PFC ${label}</small><strong class="alertTag">${v == null ? "—" : "+" + count(v)}</strong>${rate}
        <small>${tr("累计", "Cumulative")} ${count(total)}</small></div>`;
    });
    const durations = [
      ["TXDurationUS", "µs", d.TXDurationTotalUS],
      ["TXDurationRaw", tr("原始值", "raw"), d.TXDurationTotalRaw],
    ].filter(([key,,total]) => total != null || buckets.some(b => b?.[key] != null));
    for (const [key, unit, total] of durations) {
      const v = trigger?.[key];
      measures.push(`<div><small>${tr("PFC 发送暂停时长", "PFC Send duration")} · P3</small>
        <strong class="alertTag">${v == null ? "—" : "+" + count(v) + " " + unit}</strong>
        <small>${tr("累计", "Cumulative")} ${count(total)} ${unit}</small></div>`);
    }
    const bytes = x.Physical ? x.Physical.Bytes : x.Valid;
    for (const key of ["RX","TX"])
      measures.push(`<div><small>${tr("触发时", "At trigger")} ${key}</small><strong>${checkedRate(bytes ? x[key] : null, x.LinkGbps)}</strong></div>`);
    const meta = `<div class="snapshotMeta"><time class="congestionTime" datetime="${esc(x.Time)}">${tr("触发", "Triggered")} ${eventTime(x)}</time>
      <strong class="alertTag">${tr("本端方向", "Local direction")} · ${pfcDirection(x)}</strong>
      <span>${tr("对端", "Peer")} ${topologyPort(x.Peer, x.Remote)}</span>
      ${trigger ? `<span>${tr("采样时长", "Interval")} ${+trigger.Seconds.toFixed(3)} s</span>` : ""}
      </div><div class="alertRates">${measures.join("")}</div>`;
    if (x.PFCInferred) return meta + `<p>${tr("旧告警未保存触发周期的增量。仅一个方向的累计帧数非零，且与总帧数一致，方向据此推断。", "This older alert has no interval changes. Only one direction has a nonzero frame count that matches the total, so the direction is inferred.")}</p>`;
    if (!trigger) return meta + `<p>${tr("旧事件未保存逐周期采样，无法还原 PFC 增量和前后趋势。","This older event lacks interval samples. PFC changes and trends are unavailable.")}</p>`;
    const counters = directions.map(([key,label]) => [key, "PFC " + label]);
    for (const [key, unit] of durations) counters.push([key, tr("发送暂停时长", "TX duration") + " (" + unit + ")"]);
    for (const col of [["RXMarks","ECN RX"],["TXMarks","ECN TX"],["Drops",tr("队列丢弃","Queue drops")]])
      if (buckets.some(b => b?.[col[0]] != null)) counters.push(col);
    const labels = tr(["前 3","前 2","前 1 · 触发","后 1","后 2"],["Before 3","Before 2","Before 1 · Trigger","After 1","After 2"]);
    const table = scrollTable(
      [tr("周期", "Interval"),tr("时长","Duration"),"RX","TX",...counters.map(c => c[1])],
      labels.map((label,i) => {
        const b = buckets[i];
        const pending = i >= buckets.length && pfcWaiting(x);
        return [i === 2 ? `<strong class="alertTag">${label}</strong>` : label,
          b ? +b.Seconds.toFixed(3) + " s" : pending ? tr("采样中", "Pending") : "—",
          checkedRate(b?.Bytes ? b.RX : null, x.LinkGbps), checkedRate(b?.Bytes ? b.TX : null, x.LinkGbps),
          ...counters.map(([key]) => count(b?.[key]))];
      }),
    );
    const notes = [];
    if (trigger.RXFrames > 0) notes.push(tr("本端收到 PFC，建议核对本端发送速率和对端接收队列。","PFC received. Check local TX and the peer receive queue."));
    if (trigger.TXFrames > 0 || x.PFCSend) notes.push(tr("本端发出 PFC，建议核对本端接收队列和对端发送速率。","PFC sent. Check the local receive queue and peer TX."));
    if (trigger.Frames > 0) notes.push(tr("合计计数不区分方向。","The aggregate counter has no direction."));
    if (trigger.TXDurationRaw != null) notes.push(tr("设备未标明暂停时长单位，显示原始计数增量。", "The device omits the duration unit. Values are raw counter changes."));
    else if (trigger.TXDurationUS == null) notes.push(tr("帧数无法确定暂停时长。","Frame counts cannot establish pause duration."));
    return meta + `<p class="alertReason">${notes.join(" ")}</p>
      <strong>${tr("监控统计 · 触发前 3 个周期 / 触发后 2 个周期","Monitoring · 3 intervals before / 2 after trigger")}</strong>
      <div class="pfcCycles">${table}</div>
      <small>${tr("RX、TX 为周期平均速率，计数为本周期增量。— 表示数据不足。","RX and TX are interval averages. Counts are interval changes. A dash indicates missing data.")}</small>`;
  }

  function congestionView(x, id, dialog) {
    const { Paths, Pairs, Hosts, Examples } = x.Impact;
    const summary = tr(
      `${Paths} 条候选路径 · ${Pairs} 对主机 · ${Hosts} 台服务器`,
      `${Paths} candidate paths · ${Pairs} host pairs · ${Hosts} servers`,
    );
    const examples = Examples?.length
      ? table(
          [tr("主机对示例", "Example host pairs"), tr("经过该端口 / 涉及该平面的总路径", "Via port / total involving this plane")],
          Examples.map((p) => [esc(deviceLabel(p.A)) + " ↔ " + esc(deviceLabel(p.B)), p.Paths + " / " + p.PlanePaths]),
        )
      : tr("未找到经过该端口的活动主机间路径。", "No active host-to-host paths found through this port.");
    return `${trafficView(x, id, dialog)}
      <details class="impactScope"><summary>${tr("拓扑推算", "Topology estimate")}</summary>
      <p>${summary}</p>
      <small>${tr("正反向合计一次。候选路径只表示可能经过该端口。", "Both directions count once. Candidate routes may traverse this port.")}</small>
      ${examples}</details>`;
  }
  async function showImpact(id, pfc = false) {
    let x;
    try {
      x = await get("events/" + encodeURIComponent(id));
      if (pfc ? !x.PFCDetail : !x.Impact) throw Error();
    } catch {
      if (!signal.aborted)
        $("#health").textContent = pfc ? tr("无法读取 PFC 告警", "PFC alert unavailable") : tr("无法读取拥塞快照", "Snapshot unavailable");
      return;
    }
    if (signal.aborted || $("dialog.snapshot")) return;
    const dialog = document.createElement("dialog");
    dialog.className = pfc ? "snapshot" : "snapshot congestion";
    dialog.setAttribute("aria-labelledby", "impactTitle");
    dialog.innerHTML = `<div class="snapshotView"><div class="row">
      <h2 id="impactTitle">${icon("chart")}${pfc ? tr("PFC 告警详情", "PFC alert details") : tr("拥塞快照", "Congestion snapshot")} · ${topologyPort(x.Name, x.Port)}${pfc && x.Plane ? " · " + esc(x.Plane) : ""}</h2>
      <div class="snapshotActions"><button class="snapshotFull"></button>
      <button class="snapshotClose" autofocus>${tr("关闭", "Close")}</button></div></div>
      <div class="snapshotBody">${pfc ? pfcView(x) : congestionView(x,id,dialog)}</div></div>`;
    // A modal dialog cannot itself enter native fullscreen. Keep its content
    // mounted when switching modes so open branches and scroll position survive.
    const view = dialog.querySelector(".snapshotView");
    const full = dialog.querySelector(".snapshotFull");
    const expanded = () => document.fullscreenElement === view || dialog.classList.contains("expanded");
    function updateFull() {
      const active = expanded();
      const label = active ? tr("退出全屏", "Exit full screen") : tr("全屏", "Full screen");
      full.innerHTML = glyph(active ? "exit" : "full") + `<span>${label}</span>`;
      full.setAttribute("aria-label", label);
      full.title = label;
    }
    function restore() {
      if (document.fullscreenElement === view) return document.exitFullscreen();
      dialog.classList.remove("expanded");
      updateFull();
    }
    view.onfullscreenchange = updateFull;
    full.onclick = async () => {
      if (expanded()) return restore();
      if (view.requestFullscreen) {
        try {
          await view.requestFullscreen();
          return;
        } catch {}
      }
      dialog.classList.add("expanded");
      updateFull();
    };
    updateFull();
    dialog.oncancel = (e) => {
      if (!expanded()) return;
      e.preventDefault();
      restore();
    };
    dialog.querySelector(".snapshotClose").onclick = () => dialog.close();
    let followUp;
    if (pfc && pfcWaiting(x)) {
      // A burst can have ended by the next read. Refresh the archived event
      // independently of the port's current status and newer incident IDs.
      async function refreshPFC() {
        if (signal.aborted || !dialog.open) return;
        try {
          x = await get("events/" + encodeURIComponent(id));
        } catch {}
        if (signal.aborted || !dialog.open) return;
        dialog.querySelector(".snapshotBody").innerHTML = pfcView(x);
        if (pfcWaiting(x)) followUp = setTimeout(refreshPFC, 1000);
      }
      followUp = setTimeout(refreshPFC, 1000);
    } else if (!pfc && (x.Snapshot?.PostPending || x.CongestionState === "active")) {
      refreshTrend = () => {
        const current = snapshot[x.Name]?.find(p => p.Port === x.Port && p.EventID === x.EventID);
        if (current?.CongestionLevel > (x.CongestionLevel || 0)) {
          x.CongestionLevel = current.CongestionLevel;
          dialog.querySelector(".incidentState").textContent = incidentLabel(x);
        }
        if (!x.Snapshot?.PostPending) return;
        const next = current?.Snapshot || x.Snapshot;
        if (waitingForCycles(next)) return;
        dialog.querySelector(".alertTrend").innerHTML = trafficTrend(next);
        const flow = dialog.querySelector(".flowEvidence");
        const expanded = flow.querySelector(":scope > .portDetails")?.open;
        flow.innerHTML = deviceFlow(x, next, id, dialog);
        const ports = flow.querySelector(":scope > .portDetails");
        if (ports && expanded !== undefined) ports.open = expanded;
        x.Snapshot = next;
        if (!current || next.PostPending || x.CongestionLevel === 3) refreshTrend = null;
      };
      refreshTrend();
    }
    dialog.onclose = () => {
      clearTimeout(followUp);
      refreshTrend = null;
      if (document.fullscreenElement === view) document.exitFullscreen();
      dialog.remove();
    };
    panel.append(dialog);
    dialog.showModal();
  }
  // Load only the selected port. The live stream stays independent of
  // how many points are retained or how many ports the user can see.
  function showPortTrend(name, port) {
    const dialog = document.createElement("dialog");
    dialog.className = "snapshot portTrend";
    dialog.setAttribute("aria-labelledby", "trendTitle");
    dialog.innerHTML = `<div class="snapshotView"><div class="row">
      <h2 id="trendTitle">${icon("chart")}${tr("最近 5 分钟", "Last 5 minutes")} · ${topologyPort(name, port)}</h2>
      <button autofocus>${tr("关闭", "Close")}</button></div>
      <div class="snapshotBody"></div></div>`;
    const body = dialog.querySelector(".snapshotBody");
    const rates = diagnosticCharts(true), counts = diagnosticCharts(false);
    const url = "performance/trend?" + new URLSearchParams({device:name, port});
    let timer;
    function draw(samples) {
      const history = samples.map(({At, Bytes, RX, TX, RXOverLimit, TXOverLimit, ...counters}) => ({
        invalid: {rx_bytes:RXOverLimit, tx_bytes:TXOverLimit},
        at: At, delta: { ...counters, rx_bytes: Bytes ? RX * 125000000 : null, tx_bytes: Bytes ? TX * 125000000 : null }
      }));
      const packets = tr("包", "packets"), frames = tr("帧", "frames");
      const plot = (label, keys, unit) => {
        const chart = unit ? counts : rates;
        const svg = chart.trend(history, keys, {axes:true, unit});
        if (!svg) return "";
        const legend = keys.map((key, i) => {
          const value = history.at(-1).delta[key];
          const formatted = chart === rates ? rates.displayRate(key, value, history.at(-1).invalid) : counts.format(value == null ? null : BigInt(value));
          return `<span class="series${i}">${keys.length === 2 ? (i ? "TX " : "RX ") : ""}<b>${formatted}</b></span>`;
        });
        return `<div class="diagPlot"><div class="row"><strong>${label}</strong>${legend.join("")}</div>${svg}</div>`;
      };
      body.innerHTML = plot(tr("收发速率", "Traffic"), ["rx_bytes", "tx_bytes"])
        + plot(tr("ECN 标记增量", "ECN marks Δ"), ["RXMarks", "TXMarks"], packets)
        + plot(tr("PFC 帧增量 · P3", "PFC frames Δ · P3"), ["RXFrames", "TXFrames"], frames)
        + plot(tr("PFC 合计增量", "Total PFC frames Δ"), ["Frames"], frames)
        + plot(tr("队列丢弃增量", "Queue drops Δ"), ["Drops"], packets)
        || tr("暂无连续有效采样", "Waiting for consecutive samples");
    }
    async function refresh() {
      if (!dialog.open || signal.aborted) return;
      try {
        if (!document.hidden) draw(await get(url));
      } catch {
        body.textContent = tr("端口趋势暂不可用", "Port history unavailable");
      }
      if (dialog.open && !signal.aborted) timer = setTimeout(refresh, 2000);
    }
    dialog.querySelector("button").onclick = () => dialog.close();
    dialog.onclose = () => { clearTimeout(timer); dialog.remove(); };
    panel.append(dialog);
    dialog.showModal();
    refresh();
  }
  panel.addEventListener("click", (event) => {
    const trend = event.target.closest("[data-port-trend]");
    if (trend) return showPortTrend(trend.dataset.device, trend.dataset.portTrend);
    const pfc = event.target.closest("[data-pfc]");
    if (pfc) return showImpact(pfc.dataset.pfc, true);
    const button = event.target.closest("[data-impact]");
    if (button) showImpact(button.dataset.impact);
  }, { signal });
  if (global && params.has("pfc")) showImpact(params.get("pfc"), true);
  else if (global && params.has("snapshot")) showImpact(params.get("snapshot"));
  // Keep inputs outside the table. Only a changed query returns to page 1.
  function liveSearch(target, id, label, hint, extraFields) {
    const bar = document.createElement("div");
    bar.className = "inventorySearch liveSearch";
    bar.innerHTML = `<label>${icon("search")}<input type="search" id="${id}" aria-label="${label}" aria-controls="${target.id}" placeholder="${hint}" autocomplete="off"></label><small role="status"></small>`;
    target.before(bar);
    const input = bar.querySelector("input"),
      summary = bar.querySelector("small");
    let terms = [],
      source = null,
      titles,
      format;
    function draw(reset = false) {
      if (source === null) return;
      const found = terms.length
        ? source.filter((x) => {
            const fields = [
              x.Name,
              envName(x),
              x.Port,
              x.CongestionState && x.Status === "持续拥塞" ? "" : x.Status,
              x.CongestionState && x.Status === "持续拥塞" ? "" : translatedStatus[x.Status],
              queue(x) === "—" ? "" : tr("队列 ", "Queue ") + x.Queue,
              x.PFC || x.PFCEventID ? pfcLabel(x) : "",
              ...extraFields(x),
            ]
              .join(" ")
              .toLowerCase();
            return terms.every((word) => fields.includes(word));
          })
        : source;
      const count = found.length + " / " + source.length;
      const message = found.length
        ? tr("匹配 " + count + " 条", count + " matches")
        : terms.length
          ? tr("没有匹配的记录", "No matching records")
          : tr("暂无记录", "No records");
      if (summary.textContent !== message) summary.textContent = message;
      liveTable(target, titles, found.map(format), reset);
    }
    input.oninput = () => {
      terms = deviceSearchText(input.value).toLowerCase().trim().split(/\s+/).filter(Boolean);
      draw(true);
    };
    return (rows, headers, row) => {
      source = rows;
      if (rows === null) {
        summary.textContent = "";
        return;
      }
      titles = headers;
      format = row;
      draw();
    };
  }
  const showMetrics = liveSearch(
    $("#metrics"),
    "metricsSearch",
    tr("搜索端口性能与接线", "Search port metrics and cabling"),
    tr(
      "搜索设备、接口、对端、平面或状态",
      "Device, port, peer, plane or status",
    ),
    (x) => [congestionLevel(x), x.Expected, x.Peer, x.Remote, tr("平面 ", "Plane ") + x.Plane],
  );
  const eventTime = (x) => new Date(x.Time).toLocaleString(uiLocale, {hour12: false});
  const showEvents = liveSearch(
    $("#log"),
    "eventSearch",
    tr("搜索告警与事件", "Search alerts and events"),
    tr("搜索设备、接口、时间或告警类型", "Device, port, time or alert type"),
    (x) => [eventTime(x), x.Congested ? incidentLabel(x) : "", x.Peer, x.Remote],
  );
  const filters = ["congestion", "pfc", "qos"].map(type => {
    const button = document.createElement("button");
    button.id = type + "Only";
    button.type = "button";
    button.textContent = type === "qos" ? tr("仅看无损配置", "Lossless settings only")
      : type === "pfc" ? tr("仅看 PFC", "PFC only") : tr("仅看拥塞", "Congestion only");
    button.setAttribute("aria-pressed", "false");
    button.value = type;
    return button;
  });
  const eventFilter = () => filters.find(b => b.getAttribute("aria-pressed") === "true")?.value || "";
  $("#eventSearch").closest(".liveSearch").prepend(...filters);
  const getPort = (n, p) => snapshot[n]?.find((x) => x.Port === p);
  function routes(reset = false) {
    const a = $("#source").value,
      b = $("#dest").value;
    if (a === b) {
      $("#routes").textContent = tr(
        "请选择不同的服务器",
        "Select two different servers",
      );
      return;
    }
    const rows = [];
    // Group physical cables by switch pair. Inspect each participating
    // cable once, even if many parallel combinations use the same hop.
    const up = new Map();
    for (const u of uplinks) {
      if (byName.get(u.Leaf)?.Role === "core") {
        if (!up.has(u.Spine)) up.set(u.Spine,new Map());
        const peers = up.get(u.Spine);
        if (!peers.has(u.Leaf)) peers.set(u.Leaf,[]);
        peers.get(u.Leaf).push(u);
      }
      if (!up.has(u.Leaf)) up.set(u.Leaf, new Map());
      const neighbors = up.get(u.Leaf);
      if (!neighbors.has(u.Spine)) neighbors.set(u.Spine, []);
      neighbors.get(u.Spine).push(u);
    }
    for (const c of access.filter((c) => c.Name === a)) {
      if (c.Bond && c.MemberState !== "active") {
        rows.push([domain(c), esc(endpointLabel(a, netdev(c))), esc(bondLabel(c))]);
        continue;
      }
      const targets = access.filter(
        (d) =>
          d.Name === b &&
          d.Rail === c.Rail && d.Plane === c.Plane &&
          (!d.Bond || d.MemberState === "active"),
      );
      if (!targets.length)
        rows.push([
          domain(c),
          esc(deviceLabel(a) + " → " + deviceLabel(b)),
          tr("未发现同轨道活动端口", "No active ports on this rail"),
        ]);
      for (const d of targets) {
        const middle = [], links = new Set();
        const cross = acrossPods(c, d);
        const include = (...groups) => {
          for (const group of groups) for (const u of group) links.add(u);
        };
        if (c.Leaf !== d.Leaf) {
          const ends = up.get(d.Leaf) || new Map();
          const common = [];
          for (const [left, start] of up.get(c.Leaf) || []) {
            if (!cross && ends.has(left)) {
              common.push(deviceLabel(left));
              include(start, ends.get(left));
            }
            if (!cross) continue;
            for (const [core, ascent] of up.get(left) || []) {
              if (byName.get(core)?.Role !== "core") continue;
              for (const [right, end] of ends) {
                if (left === right) continue;
                for (const [peer,descent] of up.get(right) || []) {
                  const transit = peer === core ? [] : up.get(core)?.get(peer);
                  if (!transit) continue;
                  const hops = peer === core ? [core] : [core,peer];
                  middle.push([left,...hops,right].map(deviceLabel).join(" → "));
                  include(start,ascent,transit,descent,end);
                }
              }
            }
          }
          if (common.length) middle.unshift(common.join(" / "));
        }
        const unreachable = c.Leaf !== d.Leaf && !middle.length;
        if (!middle.length)
          middle.push(cross ? tr("无跨 Pod 的 Core 路径", "No inter-Pod Core path") : tr("无共同 Spine", "No common spine"));
        const paths = middle.map((hop) => [
          endpointLabel(a, netdev(c)),
          deviceLabel(c.Leaf),
          ...(c.Leaf === d.Leaf ? [] : [hop, deviceLabel(d.Leaf)]),
          endpointLabel(b, netdev(d)),
        ].map(esc).join(" → "));
        const checks = [
          getPort(a, netdev(c)),
          getPort(b, netdev(d)),
          getPort(c.Leaf, switchPort(c.Leaf, c.LeafPort)),
          getPort(d.Leaf, switchPort(d.Leaf, d.LeafPort)),
        ];
        for (const u of links)
          checks.push(
            getPort(u.Leaf, switchPort(u.Leaf, u.LeafPort)),
            getPort(u.Spine, switchPort(u.Spine, u.SpinePort)),
          );
        const bad = checks.filter((x) => !x || warn(x));
        rows.push([
          domain(c),
          paths.join("<br>") + (railNetworks.size ? `<br><small>${esc(plannedAddress(c))} → ${esc(plannedAddress(d))}</small>` : ""),
          unreachable ? tr("不可达", "Unreachable") : bad.length
            ? bad
                .map((x) =>
                  x
                    ? esc(endpointLabel(x.Name, x.Port)) + " " + text(x)
                    : tr("未知", "Unknown"),
                )
                .join("<br>")
            : cross ? tr("接线正常，需核实跨 Pod 路由", "Cabling healthy, verify inter-Pod routing") : tr("正常", "Healthy"),
        ]);
      }
    }
    liveTable(
      $("#routes"),
      [
        tr("轨道 / 平面", "Rail / plane"),
        tr(
          "候选路径 · 含等价上联",
          "Candidate paths including equal-cost uplinks",
        ),
        tr("巡检", "Health"),
      ],
      rows,
      reset,
    );
  }
  const subjects = new Set();
  const collator = new Intl.Collator(undefined, { numeric: true });
  // Expected is stored as a single "device port" string.
  function expectedPeer(x) {
    if (!x.Expected) return "—";
    const split = x.Expected.lastIndexOf(" ");
    return split < 0 ? esc(x.Expected) : endpointHTML(x.Expected.slice(0, split), x.Expected.slice(split + 1));
  }
  function queue(x) {
    return x.Valid && (!x.Physical || x.Counters?.queue != null) ? x.Queue : "—";
  }
  function markSummary(o) {
    return [o.RXMarks, o.TXMarks].filter(Boolean).map(m => {
      const total = BigInt(m.Total).toLocaleString(uiLocale);
      const rate = m.Delta == null ? "—" : `+${esc(m.Delta)} · ${num(m.PerSecond)} pkt/s`;
      const share = m.Percent == null ? "—" : num(m.Percent) + "%";
      return `<div title="${esc(m.Counter)}">${markLabel(m.Counter)} ${rate} · ${share}
        <br><small>${tr("累计", "Total")} ${total}</small></div>`;
    }).join("");
  }
  function ecn(x) {
    if (x.Physical?.RXMarks || x.Physical?.TXMarks) return markSummary(x.Physical);
    return (x.Physical ? x.Physical.ECNKnown : x.Valid) ? num(x.ECN) + "%" : "—";
  }
  function throughput(x) {
    if (!x.Valid) return "—";
    if (x.Physical && !x.Physical.Bytes && !x.Physical.Packets) return "—";
    if (x.Physical && !x.Physical.Bytes)
      return num(x.Physical.RXpps) + " / " + num(x.Physical.TXpps) + " pkt/s";
    if (x.Physical?.RXOverLimit || x.Physical?.TXOverLimit)
      return checkedRate(x.RX, x.LinkGbps) + " / " + checkedRate(x.TX, x.LinkGbps);
    const peak = Math.max(x.RX, x.TX);
    if (x.Physical && peak > 0 && peak < 0.01) {
      const factor = peak < 0.00001 ? 1e6 : 1e3;
      return num(x.RX * factor) + " / " + num(x.TX * factor) + (factor === 1e6 ? " Kbps" : " Mbps");
    }
    return num(x.RX) + " / " + num(x.TX) + " Gbps";
  }
  function render() {
    const all = Object.values(snapshot).flat();
    const rows = all.filter((x) =>
      device
        ? x.Name === device.Name
        : path === "/switches"
          ? byName.has(x.Name)
          : path === "/servers"
            ? !byName.has(x.Name)
            : true,
    );
    const bad = rows.filter(warn);
    const byCongestion = (a, b) => Number(b.Congested) - Number(a.Congested) ||
      (b.CongestionLevel || 0) - (a.CongestionLevel || 0);
    bad.sort(byCongestion);
    const open = rows.filter((x) => x.Congested).length;
    const count = $("#openCongestion");
    count.classList.toggle("hot", open > 0);
    const known = rows.filter(x => x.Physical ? x.Physical.CongestionKnown : x.Valid).length;
    count.textContent = open || known
      ? tr(`当前拥塞 ${open} · 可判定 ${known}/${rows.length}`, `Open congestion: ${open} · Coverage ${known}/${rows.length}`)
      : tr("拥塞状态未知", "Congestion unknown");
    if (global)
      rows.sort(
        (a, b) =>
          byCongestion(a, b) ||
          Number(warn(b)) - Number(warn(a)) ||
          collator.compare(a.Name, b.Name) ||
          collator.compare(a.Port, b.Port),
      );
    $("#health").dataset.state = !rows.length
      ? "idle"
      : bad.length
        ? "warning"
        : "ok";
    $("#health").textContent = !rows.length ? tr("当前范围暂无端口采样", "No port samples in this scope") :
      rows.filter((x) => x.Valid).length +
      " / " +
      rows.length +
      tr(" 端点有效 · ", " valid endpoints \u00b7 ") +
      bad.length +
      tr(" 条需关注", " need attention");
    const notices = bad
      .slice(0, 5)
      .map(
        (x) =>
          `<div>${alertPort(x, true)}　${text(x)}${impactButton(x)}${pfcButton(x)}　${expectedPeer(x)}　${x.Physical?.RXTraffic?.Mixed || x.Physical?.TXTraffic?.Mixed ? esc(hcaComparison(x.Physical)) : !x.Valid ? tr("检查采集连接", "Check the collector connection") : !x.Physical && x.Queue !== 3 ? tr("队列 ", "Queue ") + x.Queue + " → 3" : x.Congested && x.Snapshot?.Observation?.MarkSource ? tr("对照沿途交换机 TX 和接收端 HCA 的标记增量", "Compare switch TX marks along the path with HCA RX marks") : x.Congested ? tr("核对 ECN 阈值、队列积压与发送速率", "Check ECN thresholds, queue depth and send rate") : x.Drop ? tr("检查 PFC、缓存和无损优先级", "Check PFC, buffers and priority") : ""}</div>`,
      )
      .join("");
    if (last !== notices) {
      $("#notices").innerHTML = notices;
      last = notices;
    }
    if (paths) routes();
    if ($("#metrics").parentElement.open)
      showMetrics(
        rows,
        [
          ...(global && !scope ? [tr("环境", "Environment")] : []),
          tr("设备", "Device"),
          tr("接口", "Interface"),
          tr("平面", "Plane"),
          tr("计划对端", "Expected peer"),
          tr("发现对端", "Observed peer"),
          tr("链路速率", "Link speed"),
          tr("收 / 发速率", "RX / TX rates"),
          tr("ECN 标记", "ECN marks"),
          tr("队列", "Queue"),
          tr("队列丢弃 / PFC", "Queue drops / PFC"),
          tr("重传", "Retransmits"),
          labMode ? "P99 μs" : tr("收 / 发丢弃", "RX / TX drops"),
          tr("状态", "Status"),
        ],
        (x) => [
          ...(global && !scope ? [esc(envName(x))] : []),
          toDevice(x.Name),
          alertPort(x),
          x.Plane ? badge(x.Plane) : "—",
          expectedPeer(x),
          x.Valid && x.Peer ? endpointHTML(x.Peer, x.Remote) : "—",
          x.LinkGbps > 0 ? Number(x.LinkGbps) + " Gbps" : esc(x.Physical?.Speed || "—"),
          throughput(x) + ` <button type="button" data-device="${esc(x.Name)}" data-port-trend="${esc(x.Port)}">${tr("5 分钟趋势", "5 min trend")}</button>` + (hcaComparison(x.Physical)
            ? `<details><summary>${tr("全口 / RDMA", "Port / RDMA")}</summary><small>${esc(hcaComparison(x.Physical))}</small></details>` : ""),
          ecn(x),
          queue(x),
          x.Valid
            ? (x.Counters.queue_drops ?? "—") + " / " + (x.Counters.pfc_frames ?? "—")
            : "—",
          x.Counters?.retrans ?? "—",
          labMode ? (x.Valid && !x.Physical ? x.p99_us : "—")
            : (x.Counters?.rx_dropped ?? "—") + " / " + (x.Counters?.tx_dropped ?? "—"),
          text(x) + impactButton(x) + pfcButton(x),
        ],
      );
    if (paths || !labMode || scope) return;
    const select = $("#subject");
    for (const x of rows) {
      if (x.Physical || x.Plane !== "A") continue;
      const value = JSON.stringify({ Name: x.Name, Port: x.Port });
      if (subjects.has(value)) continue;
      subjects.add(value);
      select.add(new Option(endpointLabel(x.Name, x.Port), value));
    }
    if (device) $("#ops").hidden = !select.options.length;
  }
  let recordVersion = 0;
  async function records() {
    const version = ++recordVersion;
    const [changes, audit] = await Promise.all([get("changes"), get("audit")]);
    if (signal.aborted || version !== recordVersion) return;
    liveTable(
      $("#proposals"),
      [
        tr("编号", "ID"),
        tr("设备 / 端口", "Device / port"),
        tr("无损参数变更", "Lossless settings"),
        tr("状态", "Status"),
        tr("写入", "Writes"),
        tr("操作", "Actions"),
      ],
      changes
        .filter(
          (c) => c.State !== "inject" && (!device || device.Name === c.Name),
        )
        .map((c) => [
          c.ID,
          esc(endpointLabel(c.Name, c.SwitchAfter ? "" : c.Port)),
          c.BondAfter
            ? esc(bondSummary(c.BondBefore))+"<br>→ "+esc(bondSummary(c.BondAfter))
            : c.SwitchAfter
            ? switchChangeText(c)
            : c.QoSAfter
            ? esc(qosText(c.QoSBefore, c.QoSBefore.NP != null)) +
              "<br>→ " +
              esc(qosText(c.QoSAfter, c.QoSAfter.NP != null, true))
            : tr("队列 ", "Queue ") + c.Before + " → " + c.After,
          esc(c.State),
          c.Writes,
          (
            {
              pending: ["approve", tr("审批", "Approve")],
              approved: ["apply", tr("执行", "Apply")],
              applied: ["rollback", tr("回滚", "Roll back")],
              unknown: ["reconcile", tr("回读", "Read back")],
              applying: ["reconcile", tr("回读", "Read back")],
              reverting: ["reconcile", tr("回读", "Read back")],
            }[c.State] || []
          )
            .map((item, i, arr) =>
              i
                ? ""
                : `<button data-action="${item}" data-id="${c.ID}">${glyph(item)}${arr[1]}</button>`,
            )
            .join(""),
        ]),
    );
    liveTable(
      $("#audit"),
      [
        tr("时间", "Time"),
        tr("角色", "Role"),
        tr("编号", "ID"),
        tr("设备", "Device"),
        tr("状态", "Status"),
        tr("说明", "Details"),
      ],
      audit
        .filter((e) => !device || e.change.Name === device.Name)
        .map((e) => [
          new Date(e.at).toLocaleString(uiLocale),
          esc(e.actor),
          e.change.ID,
          esc(deviceLabel(e.change.Name)),
          esc(e.change.State),
          esc(e.change.Detail),
        ]),
    );
  }
  async function preview(items) {
    const status = $("#previewStatus"),
      button = $("#control button");
    if (button.disabled) return;
    button.disabled = true;
    status.classList.remove("failure");
    status.textContent = tr("正在核对端口…", "Checking ports…");
    let pending = 0,
      unchanged = 0;
    try {
      for (const item of items) {
        const r = await account.request("/api/v1/lab/preview", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(item),
          signal,
        });
        if (!r.ok)
          throw Error(
            r.status === 403
              ? tr(
                  "预览需要无损参数权限，请联系管理员。",
                  "QoS permission is required.",
                )
              : item.Port + " · " + (await account.errorText(r)),
          );
        const result = await r.json();
        if (result.State === "no-op") unchanged++;
        else pending++;
      }
      status.textContent = tr(
        `预览完成 · ${pending} 条待审批，${unchanged} 条无需变更。未下发设备。`,
        `Preview complete · ${pending} pending, ${unchanged} unchanged. No device writes.`,
      );
    } catch (e) {
      if (signal.aborted) return;
      status.classList.add("failure");
      status.textContent =
        tr(
          `已完成 ${pending + unchanged} 条，预览中止 · `,
          `${pending + unchanged} completed. Preview stopped · `,
        ) + e.message;
    } finally {
      button.disabled = false;
      if (!signal.aborted) await records();
    }
  }
  async function act(req) {
    if (["apply", "rollback"].includes(req.Action)) {
      const applying = req.Action === "apply";
      const confirmed = await actionDialog({
        title: applying ? tr("执行仿真变更", "Apply lab change") : tr("回滚仿真变更", "Roll back lab change"),
        warning: tr(
          "请确认 A 平面的业务已排空。",
          "Confirm traffic has been drained from plane A.",
        ),
        action: applying ? tr("确认执行", "Apply") : tr("确认回滚", "Roll back"),
      });
      if (!confirmed || signal.aborted) return;
      req.Drained = true;
    }
    const dialog = document.createElement("dialog");
    dialog.innerHTML = `<form method="dialog"><h2>${icon("key")}${req.Action === "approve" ? tr("审批人", "Reviewer") : tr("操作人", "Operator")}${tr("认证", " authentication")}</h2><input type="password" autocomplete="off" required aria-label="${tr("角色令牌", "Role token")}" placeholder="${tr("角色令牌", "Role token")}"><button value="ok">${glyph("ok")}${tr("确认", "Confirm")}</button><button formnovalidate>${glyph("close")}${tr("取消", "Cancel")}</button></form>`;
    document.body.append(dialog);
    dialog.onclose = async () => {
      const token = dialog
        .querySelector("input")
        .value.trim()
        .replace(/^Bearer\s+/i, "");
      dialog.remove();
      if (dialog.returnValue !== "ok") return;
      const r = await fetch("/api/v1/lab", {
        method: "POST",
        redirect: "error",
        headers: {
          Authorization: "Bearer " + token,
          "Content-Type": "application/json",
        },
        body: JSON.stringify(req),
      });
      if (!r.ok) {
        const message =
          r.status === 401 || r.status === 403
            ? req.Action === "approve"
              ? tr(
                  "请使用独立的仿真审批人令牌（reviewer）。",
                  "Use the lab reviewer token.",
                )
              : tr(
                  "请使用仿真操作人令牌（operator）。",
                  "Use the lab operator token.",
                )
            : await account.errorText(r);
        if (!signal.aborted)
          await actionDialog({ title: tr("仿真操作失败", "Lab action failed"), message });
        return;
      }
      await records();
    };
    dialog.showModal();
  }
  window.addEventListener(
    "qos-plan",
    (e) => {
      if (!device || device.Name !== e.detail.Name) return;
      $("#ops").open = true;
      $("#ops").scrollIntoView({ block: "start" });
      preview(e.detail.changes.map((c) => ({ ...c, Action: "plan" })));
    },
    { signal },
  );
  $("#control").onsubmit = (e) => {
    e.preventDefault();
    if ($("#subject").value)
      preview([{ Action: "plan", ...JSON.parse($("#subject").value) }]);
  };
  $("#proposals").onclick = (e) => {
    if (e.target.dataset.action)
      act({ Action: e.target.dataset.action, ID: +e.target.dataset.id });
  };
  $("#ops").ontoggle = () => {
    if ($("#ops").open) records();
  };
  let received = Date.now();
  const stream = new EventSource(monitorURL("performance/stream", scope));
  stream.onopen = () => { snapshot = Object.create(null); };
  stream.onmessage = (e) => {
    received = Date.now();
    const batch = JSON.parse(e.data);
    if (!Object.keys(batch).length && Object.keys(snapshot).length) return;
    Object.assign(snapshot, batch);
    refreshTrend?.();
    render();
  };
  function stale() {
    $("#openCongestion").textContent = "";
    $("#health").dataset.state = "idle";
    $("#health").textContent = tr(
      "未知 · 无法读取采样",
      "Unknown \u00b7 Samples unavailable",
    );
    showMetrics(null);
    $("#metrics").textContent = tr("采集不可用", "Collector unavailable");
    $("#notices").textContent = "";
    last = "";
    if (paths) $("#routes").textContent = tr("未知", "Unknown");
  }
  stream.onerror = () => {
    stale();
    account.check();
  };
  const timer = setInterval(() => {
    if (Date.now() - received > 6000) stale();
  }, 500);
  let poll;
  signal.addEventListener(
    "abort",
    () => {
      stream.close();
      clearInterval(timer);
      clearTimeout(poll);
    },
    { once: true },
  );
  let polling = false;
  for (const button of filters) button.onclick = () => {
    const active = eventFilter();
    for (const b of filters) b.setAttribute("aria-pressed", String(b === button && active !== b.value));
    $("#log").replaceChildren();
    showEvents(null);
    update();
  };
  async function update() {
    clearTimeout(poll);
    if (signal.aborted || !$("#history").open || polling) return;
    polling = true;
    const filter = eventFilter();
    try {
      const events = await get(filter ? "events?type=" + filter : "events");
      if (signal.aborted || filter !== eventFilter()) return;
      showEvents(
        events.filter((x) => !device || x.Name === device.Name),
        [
          tr("采集时间", "Sample time"),
          ...(global && !scope ? [tr("环境", "Environment")] : []),
          tr("设备", "Device"),
          tr("接口", "Interface"),
          tr("状态", "Status"),
          tr("队列", "Queue"),
          tr("ECN 标记", "ECN marks"),
        ],
        (x) => [
          `<time${x.Congested ? ' class="congestionTime"' : ""} datetime="${esc(x.Time)}">${eventTime(x)}</time>`,
          ...(global && !scope ? [esc(envName(x))] : []),
          toDevice(x.Name),
          alertPort(x),
          eventStatus(x) + (x.Status.includes("网卡混用") ? `<br><small>${esc(hcaComparison(x.Physical))}</small>` : ""),
          queue(x),
          ecn(x),
        ],
      );
    } catch {
      if (signal.aborted || filter !== eventFilter()) return;
      showEvents(null);
      $("#log").textContent = tr("事件读取失败", "Could not load events");
    } finally {
      polling = false;
      if (!signal.aborted && $("#history").open)
        poll = setTimeout(update, filter === eventFilter() ? 1500 : 0);
    }
  }
  $("#history").ontoggle = update;
  const initialFilter = filters.find(b => b.value === params.get("alerts"));
  if (global && initialFilter) {
    initialFilter.setAttribute("aria-pressed", "true");
    $("#history").open = true;
  }
}

// The controller samples independently of open browsers. Both views request
// an overlapping point so a missing cursor resets history after a restart.
function pollTraffic(signal, names, update) {
  let timer, last, pending = false;
  const url = new URL(monitorURL("performance/traffic"), location.origin);
  for (const name of names) url.searchParams.append("device", name);
  async function refresh() {
    clearTimeout(timer);
    if (pending || signal.aborted || document.hidden) return;
    pending = true;
    try {
      if (last == null) url.searchParams.delete("since");
      else url.searchParams.set("since", last);
      const r = await account.request(url.pathname + url.search, {signal:AbortSignal.any([signal, AbortSignal.timeout(5000)])});
      if (!r.ok) throw Error();
      const points = await r.json();
      if (!signal.aborted) last = update(points);
    } catch {
      if (!signal.aborted) last = update(null);
    } finally {
      pending = false;
      if (!signal.aborted && !document.hidden) timer = setTimeout(refresh, 2000);
    }
  }
  signal.addEventListener("abort", () => clearTimeout(timer), {once:true});
  document.addEventListener("visibilitychange", refresh, {signal});
  refresh();
}

function mergeTraffic(history, points, seconds) {
  const last = history.at(-1)?.At;
  if (last == null || points[0]?.At !== last) return points;
  history.pop();
  history.push(...points);
  const cutoff = history.at(-1).At - seconds;
  while (history[0].At < cutoff) history.shift();
  return history;
}

const trafficRate = diagnosticCharts(true).rate;
const trafficSpeed = v => trafficRate("rx_bytes", v == null ? null : v * 1e9 / 8);

function trafficSeries(points, seconds) {
  const valid = points.filter(p => p.Valid);
  const peak = k => valid.length ? Math.max(...valid.map(p => p[k])) : null;
  const end = points.at(-1)?.At;
  const top = Math.max(peak("RX"), peak("TX")) * 1.1 || 1e-9;
  const start = end - seconds;
  const x = p => (p.At - start) / seconds * 1000;
  function line(k) {
    let d = "", prev;
    for (const p of points) {
      if (!p.Valid) { prev = null; continue; }
      d += (prev && p.At - prev.At <= 3 ? "L" : "M") +
        x(p).toFixed(2) + " " + (104 - 100*p[k]/top).toFixed(2) + "h0.01";
      prev = p;
    }
    return `<path class="${k}" d="${d}" vector-effect="non-scaling-stroke"/>`;
  }
  return { valid: valid.length > 0, peak, top, start, end, x, line };
}

function deviceTrafficHeading(server) {
  const source = server ? tr("HCA 物理端口", "Physical HCA ports") : tr("交换机端口", "Switch ports");
  const note = tr("每 2 秒汇总一次，实线为接收，虚线为发送。", "Every 2 seconds. Solid RX, dashed TX.");
  return `<span title="${source} · ${note}">${tr("近 5 分钟流量", "Traffic · 5 min")}</span>`;
}

function deviceTrafficCell(name) {
  return `<div class="deviceTraffic" data-device="${esc(name)}">—</div>`;
}

function drawDeviceTraffic(cell, points) {
  const { valid, peak, line } = trafficSeries(points, 300);
  const last = points.at(-1);
  if (!valid) {
    cell.textContent = last?.Total ? tr("等待采样", "Awaiting samples") : tr("暂无数据", "No data");
    cell.removeAttribute("title");
    return;
  }
  const ports = tr("有效端口", "Reporting ports") + ` ${last.Valid}/${last.Total}`;
  cell.title = ports + "\n" + tr("近 5 分钟峰值", "5 min peak") +
    ` · RX ${trafficSpeed(peak("RX"))} · TX ${trafficSpeed(peak("TX"))}`;
  cell.innerHTML = `<svg viewBox="0 0 1000 108" preserveAspectRatio="none" aria-hidden="true">
    <path class="grid" d="M0 104H1000M250 4V104M500 4V104M750 4V104"/>
    ${line("RX")}${line("TX")}</svg>` +
    ["RX", "TX"].map(k => `<span class="${k}">${k} <b>${trafficSpeed(last.Valid ? last[k] : null)}</b></span>`).join("");
}

function mountDeviceTraffic(enrolled, planned, search, signal) {
  const details = planned && planned.closest("details");
  let page, cells = [];
  function show() {
    const visible = [];
    for (const pages of [enrolled, details?.open && planned]) {
      if (!pages) continue;
      const start = pages.page * pageSize;
      for (const row of pages.filtered.slice(start, start + pageSize))
        visible.push(row.querySelector(".deviceTraffic"));
    }
    if (visible.length === cells.length && visible.every((cell, i) => cell === cells[i])) return;
    page?.abort();
    cells = visible;
    if (!cells.length) return;
    page = new AbortController();
    const names = new Set(cells.map(cell => cell.dataset.device));
    const histories = new Map();
    pollTraffic(AbortSignal.any([signal, page.signal]), names, data => {
      let cursor;
      for (const name of names) {
        const points = mergeTraffic(histories.get(name) || [], data?.[name] || [], 300);
        histories.set(name, points);
        if (points.length) cursor = points.at(-1).At;
      }
      for (const cell of cells) {
        if (data) drawDeviceTraffic(cell, histories.get(cell.dataset.device));
        else {
          cell.removeAttribute("title");
          cell.textContent = tr("暂不可用", "Unavailable");
        }
      }
      return cursor;
    });
  }
  for (const pages of [enrolled, planned]) {
    if (pages) pages.addEventListener("pagechange", show, {signal});
  }
  if (details) details.addEventListener("toggle", show, {signal});
  // A new search can replace rows without changing the page number or count.
  search.addEventListener("input", show, {signal});
  show();
}

function mountTraffic(signal) {
  const panel = document.createElement("div");
  panel.id = "traffic";
  panel.className = "panel";
  $("#stats").after(panel);
  panel.innerHTML = `<div class="row">
    <h2>${icon("chart")}${tr("流量趋势", "Traffic trends")}
      ${panelNote(tr("每 2 秒汇总接收和发送速率，缺失时留空。", "RX and TX rates every 2 seconds. Gaps indicate missing data."))}</h2>
    <div class="actions">
      <div class="buttons" role="group" aria-label="${tr("时间范围", "Time range")}">
        <button data-seconds="300" aria-pressed="true">${tr("5 分钟", "5 min")}</button>
        <button data-seconds="900" aria-pressed="false">${tr("15 分钟", "15 min")}</button>
        <button data-seconds="3600" aria-pressed="false">${tr("60 分钟", "60 min")}</button>
      </div>
      <a href="/performance">${tr("实时性能", "Live performance")} ↗</a>
    </div></div>
    <div class="trafficGroups"></div>`;
  const find = s => panel.querySelector(s);
  const groups = [
    ["Servers", tr("HCA 网卡", "HCA ports"), tr("仅统计 HCA 物理端口", "Physical HCA ports only")],
    ["Switches", tr("交换机端口", "Switch ports"), tr("跨多跳流量会重复计入", "Counts traffic at each hop")],
  ].map(([key, title, note]) => {
    const group = document.createElement("div");
    group.dataset.traffic = key;
    group.innerHTML = `<div class="row"><strong>${title}</strong><small></small></div>
      <div class="trafficSummary"></div><div class="trafficChart"></div>
      <small class="trafficNote">${note}</small>`;
    find(".trafficGroups").append(group);
    return { key, title, coverage: group.querySelector("small"),
      summary: group.querySelector(".trafficSummary"), chart: group.querySelector(".trafficChart") };
  });
  const speed = trafficSpeed;
  const clock = new Intl.DateTimeFormat(uiLocale, {timeStyle:"medium", hour12:false});
  const time = at => clock.format(at * 1000);
  const loading = tr("等待端口采样…", "Waiting for port samples…");
  let history = [], seconds = +find('[data-seconds][aria-pressed="true"]').dataset.seconds;

  function draw() {
    const end = history.at(-1)?.At;
    const samples = history.filter(p => p.At >= end - seconds);
    const inspectors = [];
    for (const group of groups) drawGroup(group, samples, inspectors);
  }

  function drawGroup({key, title, coverage, summary, chart}, samples, inspectors) {
    const points = samples.map(p => ({At:p.At, ...p[key]}));
    const last = points.at(-1);
    const { valid, peak, top, start, end, x, line } = trafficSeries(points, seconds);
    const count = last ? `${last.Valid} / ${last.Total}` : "—";
    coverage.textContent = tr(`有效端口 ${count}`, `Reporting ports ${count}`);
    summary.innerHTML = ["RX","TX"].map(k => `<div class="${k}">
      <span>${k}</span><strong>${speed(last?.Valid ? last[k] : null)}</strong>
      <small>${tr("峰值", "Peak")} ${speed(peak(k))}</small></div>`).join("");
    if (!valid) {
      chart.textContent = !last ? loading : !last.Total
        ? tr("当前范围没有这类端口", "No ports in this group")
        : tr("暂无有效速率，等待连续的字节计数采样", "Waiting for consecutive byte counters");
      return;
    }
    const ticks = [0, .25, .5, .75, 1].map(f => `<span>${time(start + seconds * f)}</span>`).join("");
    chart.innerHTML = `<div class="trafficScale">${[1,.5,0].map(f => `<span>${speed(top*f)}</span>`).join("")}</div>
      <div class="trafficPlot">
        <svg viewBox="0 0 1000 108" preserveAspectRatio="none" aria-hidden="true">
          <path class="grid" d="M0 4H1000M0 54H1000M0 104H1000"/>
          ${line("RX")}${line("TX")}
        </svg>
        <div class="trafficAxis">${ticks}</div>
        <output hidden></output>
        <input type="range" min="0" max="${points.length-1}" value="${points.length-1}"
          aria-label="${title} · ${tr("查看采样时刻", "Inspect sample time")}">
      </div>`;
    const plot = chart.querySelector(".trafficPlot"), cursor = chart.querySelector("input"), tip = chart.querySelector("output");
    // Both panels share timestamps even when one group has missing rates.
    inspectors.push(i => {
      tip.hidden = i == null;
      if (tip.hidden) return;
      const p = points[i];
      const label = time(p.At) + (p.Valid
        ? ` · RX ${speed(p.RX)} · TX ${speed(p.TX)} · ${p.Valid}/${p.Total}`
        : tr(" · 无采样", " · No data"));
      cursor.value = i;
      cursor.setAttribute("aria-valuetext", label);
      tip.textContent = label;
      plot.style.setProperty("--at", x(p)/10 + "%");
    });
    const inspect = i => inspectors.forEach(show => show(i));
    cursor.onpointermove = e => {
      const t = start + seconds * e.offsetX / cursor.clientWidth;
      inspect(points.reduce((i,p,j) => Math.abs(t-p.At) < Math.abs(t-points[i].At) ? j : i, 0));
    };
    cursor.onfocus = cursor.oninput = () => inspect(+cursor.value);
    cursor.onblur = cursor.onpointerleave = () => {
      inspect(null);
      if (history.at(-1)?.At !== end && !cursor.matches(":focus")) draw();
    };
  }
  panel.querySelectorAll("[data-seconds]").forEach(button => button.onclick = () => {
    find('[aria-pressed="true"]').setAttribute("aria-pressed","false");
    button.setAttribute("aria-pressed","true");
    seconds = +button.dataset.seconds;
    draw();
  });

  draw();
  pollTraffic(signal, [], points => {
    history = mergeTraffic(history, points || [], 3600);
    if (!points || !find("output:not([hidden]), .trafficChart:focus-within")) draw();
    if (!points) {
      for (const {chart} of groups)
        chart.textContent = tr("流量采样暂不可用，正在重试…", "Traffic data unavailable. Retrying…");
    }
    return history.at(-1)?.At;
  });
}
