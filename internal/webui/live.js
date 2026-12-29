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
      ? `<a href="/${d.Driver.startsWith("linux-") ? "servers" : "switches"}?id=${d.ID}&tab=diag">${deviceHTML(n)}</a>`
      : deviceHTML(n);
  };
  const options = hosts.map((h) => `<option value="${esc(h.Name)}">${esc(deviceLabel(h.Name))}</option>`).join("");
  panel.innerHTML = `<div class="row"><h2>${icon("diag")}${tr("实时性能", "Live performance")}${panelNote(tr("每秒采集一次仿真端口数据，异常端点优先显示。", "Simulation ports are sampled every second. Affected endpoints appear first."))}</h2><small id="health">${tr("正在读取采样…", "Loading samples\u2026")}</small></div>
<div id="notices"></div>
${paths ? `<details open><summary>${icon("reverse")}${tr("双向路径核对", "Bidirectional paths")}${panelNote(tr("比较两台主机之间的正向与反向路径。", "Compare forward and reverse paths between hosts."))}</summary><div class="actions"><select aria-label="${tr("源主机", "Source host")}" id="source">${options}</select><button id="reverse">${glyph("reverse")}${tr("交换方向", "Reverse")}</button><select aria-label="${tr("目标主机", "Destination host")}" id="dest">${options}</select></div><div id="routes"></div></details>` : ""}
<details ${device ? "open" : ""}><summary>${icon("chart")}${tr("端口性能与接线", "Port metrics and cabling")}${panelNote(tr("查看端口速率、拥塞计数与对端接线。", "Inspect rates, congestion and port connections."))}</summary><div id="metrics"></div></details>
<details id="history"><summary>${icon("bell")}${tr("告警与事件", "Alerts and events")} <b id="openCongestion"></b>${panelNote(tr("查看当前范围内最近 100 条事件或拥塞告警。", "Review the latest 100 events in this scope or the last 100 congestion alerts."))}</summary><div id="log"></div></details>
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
          "ECN 按方向显示本周期增量、每秒速率、占同向总包数的比例和累计值。缺少队列深度时，连续 3 个有效周期新增标记会触发告警。",
          "ECN shows interval marks, marks/s, share of all packets in that direction and total marks. Without queue depth, marks in three consecutive valid intervals trigger an alert.",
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
    "PFC 事件": "PFC event",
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
  function congestionLabel(x) {
    const source = (x.Snapshot?.Observation || x.Physical)?.MarkSource;
    return tr("持续拥塞", "Persistent congestion") + (source ? " · " + markLabel(source) + " ECN" : "");
  }
  const text = (x) =>
    x.Physical && !x.Physical.CongestionKnown && x.Status === "正常"
      ? tr("拥塞未知", "Congestion unknown")
      : `<span style="color:${warn(x) ? "#ffba76" : "#5cd8b4"}">${esc(x.Status === "持续拥塞" ? congestionLabel(x) : english ? translatedStatus[x.Status] || x.Status : x.Status)}</span>`;
  function incidentLabel(x) {
    if (x.CongestionState === "active") return congestionLabel(x);
    if (x.CongestionState === "recovered") return tr("拥塞已恢复", "Congestion resolved");
    return tr("拥塞状态未知", "Congestion status unknown");
  }
  function incidentBadge(x) {
    const state = ["active", "recovered"].includes(x.CongestionState) ? x.CongestionState : "unknown";
    const time = x.RecoveredAt ? new Date(x.RecoveredAt).toLocaleString(uiLocale, {hour12:false}) : "";
    const hint = time ? tr("首次确认恢复 ", "First observed clear ") + time
      : state === "unknown" ? tr("缺少有效的当前采样或恢复记录", "Current sample or recovery record unavailable") : "";
    return `<span class="incidentState ${state}" title="${esc(hint)}">${incidentLabel(x)}</span>`;
  }
  function eventStatus(x) {
    if (x.QoSDifferences?.length) {
      const prefix = x.Status === "无损配置告警解除" ? tr("此前差异 · ", "Previous mismatch · ") : "";
      return text(x) + `<br><small>${prefix}${esc(qosDifferenceText(x.QoSDifferences))}</small>`;
    }
    if (!x.Congested) return text(x);
    const overlapping = x.Status === "持续拥塞" ? "" : " · " + text(x);
    return incidentBadge(x) + overlapping + impactButton(x);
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
  function alertRates(s, x) {
    const o = s.Observation;
    const speed = Number(s.LinkGbps);
    const rate = (value, kind) => {
      if (o && !o.Bytes) return `<div><small>${kind.toUpperCase()}</small><strong>—</strong></div>`;
      const usage = speed > 0 ? `<small>${num(value * 100 / speed)}%</small>` : "";
      return `<div><small>${kind.toUpperCase()}</small>
        <strong class="${kind}">${num(value)} Gbps</strong>${usage}</div>`;
    };
    const marks = o?.MarkSource === "tx_ecn_marks" ? o.TXMarks : o?.RXMarks;
    const evidence = o?.MarkSource
      ? `<div><small>${markLabel(o.MarkSource)} · ECN</small><strong class="alertTag">+${esc(marks.Delta)}</strong><small>${num(marks.PerSecond)} pkt/s</small></div>`
      : `<div><small>${tr("队列", "Queue")} ${(o ? !o.QueueKnown : x.Physical && x.Counters?.queue == null) ? "—" : s.Queue} · ${tr("深度", "Depth")}</small><strong class="alertTag">${s.Depth}</strong></div>`;
    return `<div class="alertRates">
      <div><small>${tr("ECN 标记占比", "ECN share")}</small><strong class="alertTag">${o && !o.ECNKnown ? "—" : num(s.ECN) + "%"}</strong></div>
      ${evidence}
      ${rate(s.TXGbps, "tx")}${rate(s.RXGbps, "rx")}
    </div>`;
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
    const speed = (gbps) => {
      if (gbps > 0 && gbps < 0.001) return num(gbps * 1e6) + " Kbps";
      if (gbps > 0 && gbps < 0.01) return num(gbps * 1e3) + " Mbps";
      return num(gbps) + " Gbps";
    };
    const rate = (bytes) => speed(bytes * 8e-9 / duration);
    function series(p, key) {
      if (!p.Valid) return "—";
      const bytes = key === "RX" ? p.RXBytes : p.TXBytes;
      const title = p.LinkGbps ? ` · ${num(bytes * 8e-7 / duration / p.LinkGbps)}%` : "";
      const bars = (p.Buckets || []).map((b) => {
        const tip = `${+b.Seconds.toFixed(3)} s · ${key} ${speed(b[key])}`;
        const height = Math.min(100, b[key] * 100 / (p.LinkGbps || Math.max(1, ...p.Buckets.map((v) => v[key]))));
        return `<span title="${tip}" style="height:${height}%"></span>`;
      }).join("");
      return `<span class="${key.toLowerCase()}">${rate(bytes)}${title}<span class="portTrend">${bars}</span></span>`;
    }
    const stops = {
      nic: tr("已到物理网卡", "Physical NIC reached"),
      depth: tr("已达三级上限，未定位到网卡", "Three-switch limit reached before a NIC"),
      cycle: tr("重复设备，停止追溯", "Repeated device, trace stopped"),
      missing: tr("上游缺少同期计数", "Missing upstream counters for this window"),
      peer: tr("两端接线不一致", "Peer records disagree"),
      disjoint: tr("上游发送与本路径没有共同活跃时段", "No shared active interval with upstream TX"),
      noInput: tr("上游未找到符合条件的入口", "No eligible input upstream"),
    };
    const end = new Date(s.AnalysisSeconds ? s.AnalysisAt : s.At);
    const stamp = (t) => new Date(t).toLocaleTimeString(uiLocale, {hour12:false, hour:"2-digit", minute:"2-digit", second:"2-digit", fractionalSecondDigits:3});
    const paired = s.Observation && s.BucketSeconds === 2 && duration === 4 &&
      Date.parse(s.AnalysisAt) === Date.parse(s.At) + 2000;
    const lastInterval = paired || (s.Observation && s.BucketSeconds === 2 && duration === 2);
    const change = (p, key) => p?.Valid && p.Buckets?.length === 2
      ? speed(p.Buckets[0][key]) + " → " + speed(p.Buckets[1][key]) : "—";
    const timing = (lastInterval ? tr("推断窗口", "Inference window") : tr("共同分析窗口", "Common window")) + " " + stamp(+end-duration*1000) + " – " + stamp(end) + " · " + +duration.toFixed(3) + " s";
    const intro = lastInterval ? tr(
      "仅考虑触发前 2 秒内与出口同时活跃的入口。分别比较入口 RX 和出口 TX 在触发前的增长和触发后的下降，优先展示两个阶段都吻合的入口。每个阶段按两端较小的变化量比较。缺失不计分，排序不代表概率。",
      "Inputs must overlap exit traffic before the trigger. Rank by matching growth and decline, then by the smaller change on each side summed over matching phases. Missing evidence adds no weight. Ranks are not probabilities.",
    ) : tr(
      "按时间段比较入口 RX 和出口 TX，优先展示没有其他出口发送的重叠时段较长的入口，再比较总重叠时长。实机同分时优先显示与出口同向变化的入口，再比较接收量。编号不代表概率。",
      "Inputs with longer overlaps without competing exits appear first, then longer total overlaps. On physical ports, matching trends and higher RX break ties. Numbers do not indicate probability.",
    );
    function device(name, output, rows, options, prefix) {
      const valid = rows.filter((p) => p.Valid);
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
      const traffic = scrollTable(
        [tr("本端口", "Local port"), tr("采样对端", "Sampled peer"), tr("平均接收 RX ↓", "Mean RX ↓"), tr("平均发送 TX", "Mean TX"),
          ...(paired ? [tr("RX 前 → 后", "RX before → after"), tr("TX 前 → 后", "TX before → after")] : []),
          tr("采样状态", "Evidence")],
        sorted.map((p) => [
          portTag(p.Port) + topologyPort(name, p.Port, p.Port),
          endpointHTML(p.Peer, p.Remote),
          series(p, "RX"), series(p, "TX"),
          ...(paired ? [change(p, "RX"), change(p, "TX")] : []),
          !p.Valid ? tr("窗口不完整", "Incomplete") : !p.Matched ? tr("接线待核对", "Check peer") : p.Drops ? tr("有丢包", "Drops") : tr("完整", "Complete"),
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
      const count = prefix ? options.length : s.CandidateCount || options.length;
      let content = `<div class="windowTitle"><strong>${tr("可能的上游路径", "Possible upstream paths")} · ${count}</strong>
        ${count > 1 ? `<small>${tr("编号不代表概率", "Numbers do not indicate probability")}</small>` : ""}</div>`;
      if (lastInterval && !prefix)
        content += `<small>${paired
          ? tr("对比触发前后各 2 秒的入口 RX 和出口 TX。", "Compare input RX and exit TX over the 2 s before and after the trigger.")
          : tr("仅有触发前 2 秒的数据，当前为初判。", "Preliminary analysis from the 2 s before the trigger.")}</small>`;
      if (!options.length) {
        const exit = ports.get(output);
        const reason = !exit?.Valid ? tr("出口计数未覆盖分析窗口。", "Exit counters do not cover the analysis window.")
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
          <span class="pathStep"><span class="pathArrow">→</span> ${endpointHTML(name, p.Port)} <span class="inputTag">${tr("候选入口", "Candidate input")}</span></span>
          <span class="pathStep"><span class="pathArrow">⇢</span> ${portHTML(output)}
            <span class="${prefix ? "exitTag" : "alertTag"}">${prefix ? tr("上游出口", "Upstream exit") : tr("拥塞出口", "Congested exit")}</span></span>`;
        // Report what the conditional bounds establish, never a probability.
        const support = !o.Range || o.Incomplete || o.PeerTXBytes == null || o.PeerTXBytes !== p.RXBytes
          ? tr("证据不足", "Insufficient evidence")
          : o.Range.Min > 0 ? tr("模型支持有贡献", "Positive lower bound")
          : tr("可能无贡献", "Zero contribution possible");
        const growth = o.Before?.RX > 0 && o.Before.TX > 0;
        const decline = o.After?.RX < 0 && o.After.TX < 0;
        const signed = v => (v > 0 ? "+" : v < 0 ? "−" : "") + speed(Math.abs(v));
        const phase = (label, d) => `<small>${label} · ${d
          ? "RX " + signed(d.RX) + " · TX " + signed(d.TX)
          : tr("缺少完整采样", "Incomplete samples")}</small>`;
        const trend = o.Before || o.After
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
            ${link}<span class="traceSupport">${trend ? trend + " · " : ""}${support}</span></summary>
            ${paired ? `<small>${tr("入口 RX", "Input RX")} ${change(p, "RX")} · ${tr("出口 TX", "Exit TX")} ${change(ports.get(output), "TX")}</small>` : ""}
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
    const note = tr("→ 表示流量方向，⇢ 表示推测转发。最多追溯三级交换机，到物理网卡停止。条件范围假设单播、无丢包且缓存总量不变，各分支不可相加。", "→ shows traffic direction and ⇢ indicates inferred forwarding. Trace up to three switches, stopping at a NIC. Bounds assume unicast, no loss and unchanged buffering. Do not add branch ranges.");
    const flow = device(x.Name, x.Port, s.Ports, s.Options || [], "");
    return flow + (x.IsSwitch && s.Options?.length
      ? `<details class="modelNotes"><summary>${tr("推断方法与限制", "Inference assumptions")}</summary><p>${intro}</p><p>${note}</p></details>` : "");
  }
  const volume = (n) => n >= 1e9 ? num(n / 1e9) + " GB" : num(n / 1e6) + " MB";
  function trafficTrend(s) {
    const physical = s.BucketSeconds === 2;
    const duration = +s.Seconds.toFixed(2);
    const peak = Math.max(1, ...s.Buckets.flatMap((b) => [b.TX, b.RX]));
    const bar = (v, kind) =>
      `<div class="rate ${kind}"><i style="width:${100 * v / peak}%"></i>${num(v)}</div>`;
    const chart = s.Buckets.map((b, i) => {
      const post = physical && i === 4;
      const label = physical ? ["−8 … −6", "−6 … −4", "−4 … −2", "−2 … 0", "0 … +2"][i]
        : "−" + (i === 0 ? duration : s.Buckets.length - i);
      const pending = post && s.PostPending && Date.now() - Date.parse(s.At) < 10000;
      const values = physical && !b.Seconds
        ? `<small>${pending ? tr("采样中", "Pending") : "—"}</small>`
        : bar(b.RX,"rx") + bar(b.TX,"tx");
      return `<div class="bucket${post ? " afterAlert" : ""}"><small>${label} s</small>${values}</div>`;
    }).join("");
    const title = physical ? tr("流量趋势 · 触发前 8 秒 / 触发后 2 秒", "Traffic · 8 s before / 2 s after trigger")
      : tr(`告警前 ${duration} 秒流量趋势`, `Traffic in the ${duration} s before the alert`);
    const legend = physical ? tr(`每 2 秒平均速率（Gbps）· 已覆盖 ${duration} 秒`, `2 s mean rates (Gbps) · ${duration} s covered`)
      : tr("逐秒速率（Gbps）", "Rate per interval (Gbps)");
    return `<summary>${title}</summary>
      ${s.LegacySpeed ? `<small>${tr("链路速率按原仿真规格估算", "Link speed estimated from the legacy lab model")}</small>` : ""}
      <div class="windowTitle">
      <span class="rx">${tr("接收总量", "Total received")} (RX) ${volume(s.RXBytes)}</span>
      <span class="tx">${tr("发送总量", "Total sent")} (TX) ${volume(s.TXBytes)}</span>
      <small>${legend}</small></div>
      <div class="buckets">${chart}</div>`;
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
    return `<div class="snapshotMeta">${incidentBadge(x)}<time class="congestionTime" datetime="${esc(s.At)}">${tr("触发", "Triggered")} ${esc(new Date(s.At).toLocaleString(uiLocale, {hour12:false}))}</time>
      ${x.RecoveredAt ? `<span>${tr("确认恢复", "Clear observed")} ${esc(new Date(x.RecoveredAt).toLocaleString(uiLocale, {hour12:false}))}</span>` : ""}
      <span>${tr("对端", "Peer")} ${topologyPort(s.Peer, s.Remote)}</span></div>
      ${alertRates(s, x)}
      ${hcaComparison(s.Observation) ? `<div class="snapshotMeta">${esc(hcaComparison(s.Observation))}</div>` : ""}
      ${s.Observation ? `<div class="snapshotMeta">${markSummary(s.Observation)}</div>` : ""}
      <div class="alertReason"><span>${s.Observation?.MarkSource ? tr(
        "连续 3 个有效采样周期均有新增 ECN 标记。仅凭该端口的标记无法定位拥塞点或确认本端队列积压。",
        "New ECN marks in three consecutive valid intervals. These counters alone cannot locate the congestion or confirm a local backlog.",
      ) : tr(
        "连续 3 次采样 ECN ≥ 10% 且队列深度 > 0，告警不代表链路已满载。",
        "Three samples with ECN ≥ 10% and queue depth > 0. This does not establish saturation.",
      )}</span><span>${s.LinkGbps > 0 ? s.LinkGbps + " Gbps · " : ""}P99 ${x.Physical ? "—" : s.P99 + " μs"}</span></div>
      <details class="alertTrend" open ${s.Observation && !s.Observation.Bytes ? "hidden" : ""}>${trafficTrend(s)}</details>
      <div class="flowEvidence">${deviceFlow(x, s, id, dialog)}</div>
      ${ranked.length ? `<details class="simPaths"><summary>${tr("模拟器逐路径计数", "Simulator path counters")} · ${ranked.length}</summary>
      <small>${tr("仅供对照，未用于推测入口。模拟计数覆盖", "For comparison only. Excluded from ingress analysis. Coverage")} ${num(percent(covered))}%</small>
      ${ranking}
      ${s.NICSource === "current" ? `<small class="nicOrigin">${tr("此快照未记录网卡，两端接口按当前监控拓扑推算。", "NICs were not recorded in this snapshot. Interfaces are inferred from the current monitoring topology.")}</small>` : ""}</details>` : ""}`;
  }
  async function showImpact(id) {
    let x;
    try {
      x = await get("events/" + encodeURIComponent(id));
      if (!x.Impact) throw Error();
    } catch {
      if (!signal.aborted)
        $("#health").textContent = tr("无法读取拥塞快照", "Snapshot unavailable");
      return;
    }
    if (signal.aborted || $("dialog.snapshot")) return;
    const { Paths, Pairs, Hosts, Examples } = x.Impact;
    const dialog = document.createElement("dialog");
    dialog.className = "snapshot";
    dialog.setAttribute("aria-labelledby", "impactTitle");
    const summary = tr(
      `${Paths} 条候选路径 · ${Pairs} 对主机 · ${Hosts} 台服务器`,
      `${Paths} candidate paths · ${Pairs} host pairs · ${Hosts} servers`,
    );
    const examples = Examples?.length
      ? table(
          [tr("主机对示例", "Example host pairs"), tr("经过该端口 / 平面内总路径", "Via port / total in plane")],
          Examples.map((p) => [esc(deviceLabel(p.A)) + " ↔ " + esc(deviceLabel(p.B)), p.Paths + " / " + p.PlanePaths]),
        )
      : tr("未找到经过该端口的活动主机间路径。", "No active host-to-host paths found through this port.");
    dialog.innerHTML = `<div class="snapshotView"><div class="row">
      <h2 id="impactTitle">${icon("chart")}${tr("拥塞快照", "Congestion snapshot")} · ${topologyPort(x.Name, x.Port)} · ${esc(x.Plane)}</h2>
      <div class="snapshotActions"><button class="snapshotFull"></button>
      <button class="snapshotClose">${tr("关闭", "Close")}</button></div></div>
      <div class="snapshotBody">${trafficView(x, id, dialog)}
      <details class="impactScope"><summary>${tr("拓扑推算", "Topology estimate")}</summary>
      <p>${summary}</p>
      <small>${tr("正反向合计一次。候选路径只表示可能经过该端口。", "Both directions count once. Candidate routes may traverse this port.")}</small>
      ${examples}</details></div></div>`;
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
    if (x.Snapshot?.PostPending) {
      refreshTrend = () => {
        const current = snapshot[x.Name]?.find(p => p.Port === x.Port && p.EventID === x.EventID)?.Snapshot;
        const next = current || x.Snapshot;
        if (next.PostPending && Date.now() - Date.parse(next.At) < 10000) return;
        dialog.querySelector(".alertTrend").innerHTML = trafficTrend(next);
        const flow = dialog.querySelector(".flowEvidence");
        const expanded = flow.querySelector(":scope > .portDetails")?.open;
        flow.innerHTML = deviceFlow(x, next, id, dialog);
        const ports = flow.querySelector(":scope > .portDetails");
        if (ports && expanded !== undefined) ports.open = expanded;
        refreshTrend = null;
      };
      refreshTrend();
    }
    dialog.onclose = () => {
      refreshTrend = null;
      if (document.fullscreenElement === view) document.exitFullscreen();
      dialog.remove();
    };
    panel.append(dialog);
    dialog.showModal();
  }
  panel.addEventListener("click", (event) => {
    const button = event.target.closest("[data-impact]");
    if (button) showImpact(button.dataset.impact);
  }, { signal });
  if (global && params.has("snapshot")) showImpact(params.get("snapshot"));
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
    (x) => [x.Expected, x.Peer, x.Remote, tr("平面 ", "Plane ") + x.Plane],
  );
  const eventTime = (x) => new Date(x.Time).toLocaleString(uiLocale, {hour12: false});
  const showEvents = liveSearch(
    $("#log"),
    "eventSearch",
    tr("搜索告警与事件", "Search alerts and events"),
    tr("搜索设备、接口、时间或告警类型", "Device, port, time or alert type"),
    (x) => [eventTime(x), x.Congested ? incidentLabel(x) : ""],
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
  function routes() {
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
    for (const c of access.filter((c) => c.Name === a)) {
      if (c.Bond && c.MemberState !== "active") {
        rows.push([domain(c), esc(endpointLabel(a, netdev(c))), esc(bondLabel(c))]);
        continue;
      }
      const targets = access.filter(
        (d) =>
          d.Name === b &&
          d.Rail === c.Rail &&
          d.Plane === c.Plane &&
          (!d.Bond || d.MemberState === "active"),
      );
      if (!targets.length)
        rows.push([
          domain(c),
          esc(deviceLabel(a) + " → " + deviceLabel(b)),
          tr("未发现同平面活动端口", "No active ports in this plane"),
        ]);
      for (const d of targets) {
        const starts = uplinks.filter((u) => u.Leaf === c.Leaf),
          ends = uplinks.filter((u) => u.Leaf === d.Leaf);
        const common = [
          ...new Set(
            starts
              .filter((u) => ends.some((v) => v.Spine === u.Spine))
              .map((u) => u.Spine),
          ),
        ];
        // A Core may connect the two sets of Spines without a common Spine.
        const viaCore = [];
        const coreLinks = new Set();
        if (!common.length && c.Leaf !== d.Leaf && cores) {
          const toward = (links) => uplinks.filter((u) => links.some((v) => v.Spine === u.Leaf));
          const right = toward(ends);
          for (const l of toward(starts)) {
            for (const r of right) {
              if (l.Spine !== r.Spine) continue;
              viaCore.push([l.Leaf, l.Spine, r.Leaf].map(deviceLabel).join(" → "));
              coreLinks.add(l);
              coreLinks.add(r);
            }
          }
        }
        const hops = [
          endpointLabel(a, netdev(c)),
          deviceLabel(c.Leaf),
          ...(c.Leaf === d.Leaf
            ? []
            : [
                common.map(deviceLabel).join(" / ") || [...new Set(viaCore)].join(" / ") || tr("无共同 Spine", "No common spine"),
                deviceLabel(d.Leaf),
              ]),
          endpointLabel(b, netdev(d)),
        ];
        const checks = [
          getPort(a, netdev(c)),
          getPort(b, netdev(d)),
          getPort(c.Leaf, switchPort(c.Leaf, c.LeafPort)),
          getPort(d.Leaf, switchPort(d.Leaf, d.LeafPort)),
        ];
        if (c.Leaf !== d.Leaf)
          for (const u of [...starts, ...ends, ...coreLinks].filter((u) =>
            common.includes(u.Spine) || coreLinks.has(u) || [...coreLinks].some((v) => v.Leaf === u.Spine),
          ))
            checks.push(
              getPort(u.Leaf, switchPort(u.Leaf, u.LeafPort)),
              getPort(u.Spine, switchPort(u.Spine, u.SpinePort)),
            );
        const bad = checks.filter((x) => !x || warn(x));
        rows.push([
          domain(c),
          hops.map(esc).join(" → "),
          bad.length
            ? bad
                .map((x) =>
                  x
                    ? esc(endpointLabel(x.Name, x.Port)) + " " + text(x)
                    : tr("未知", "Unknown"),
                )
                .join("<br>")
            : c.Leaf !== d.Leaf && !common.length && !viaCore.length
              ? tr("不可达", "Unreachable")
              : tr("正常", "Healthy"),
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
    bad.sort((a, b) => Number(b.Congested) - Number(a.Congested));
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
          Number(b.Congested) - Number(a.Congested) ||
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
          `<div>${alertPort(x, true)}　${text(x)}${impactButton(x)}　${expectedPeer(x)}　${x.Physical?.RXTraffic?.Mixed || x.Physical?.TXTraffic?.Mixed ? esc(hcaComparison(x.Physical)) : !x.Valid ? tr("检查采集连接", "Check the collector connection") : !x.Physical && x.Queue !== 3 ? tr("队列 ", "Queue ") + x.Queue + " → 3" : x.Congested && x.Snapshot?.Observation?.MarkSource ? tr("对照沿途交换机 TX 和接收端 HCA 的标记增量", "Compare switch TX marks along the path with HCA RX marks") : x.Congested ? tr("核对 ECN 阈值、队列积压与发送速率", "Check ECN thresholds, queue depth and send rate") : x.Drop ? tr("检查 PFC、缓存和无损优先级", "Check PFC, buffers and priority") : ""}</div>`,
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
          throughput(x) + (hcaComparison(x.Physical)
            ? `<details><summary>${tr("全口 / RDMA", "Port / RDMA")}</summary><small>${esc(hcaComparison(x.Physical))}</small></details>` : ""),
          ecn(x),
          queue(x),
          x.Valid
            ? (x.Counters.queue_drops ?? "—") + " / " + (x.Counters.pfc_frames ?? "—")
            : "—",
          x.Counters?.retrans ?? "—",
          labMode ? (x.Valid && !x.Physical ? x.p99_us : "—")
            : (x.Counters?.rx_dropped ?? "—") + " / " + (x.Counters?.tx_dropped ?? "—"),
          text(x) + impactButton(x),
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

// Only the dashboard requests history. The controller keeps collecting it
// while the user visits inventory or drills into a particular port.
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
  const { rate } = diagnosticCharts(true);
  const speed = v => rate("rx_bytes", v == null ? null : v * 1e9 / 8);
  const clock = new Intl.DateTimeFormat(uiLocale, {timeStyle:"medium", hour12:false});
  const time = at => clock.format(at * 1000);
  const loading = tr("等待端口采样…", "Waiting for port samples…");
  let history = [], seconds = +find('[data-seconds][aria-pressed="true"]').dataset.seconds;

  function draw() {
    const end = history.at(-1)?.At;
    const samples = history.filter(p => p.At >= end - seconds);
    const inspectors = [];
    for (const group of groups) drawGroup(group, samples, end, inspectors);
  }

  function drawGroup({key, title, coverage, summary, chart}, samples, end, inspectors) {
    const points = samples.map(p => ({at:p.At, ...p[key]}));
    const last = points.at(-1);
    const valid = points.filter(p => p.Valid);
    const peak = k => valid.length ? Math.max(...valid.map(p => p[k])) : null;
    const count = last ? `${last.Valid} / ${last.Total}` : "—";
    coverage.textContent = tr(`有效端口 ${count}`, `Reporting ports ${count}`);
    summary.innerHTML = ["RX","TX"].map(k => `<div class="${k}">
      <span>${k}</span><strong>${speed(last?.Valid ? last[k] : null)}</strong>
      <small>${tr("峰值", "Peak")} ${speed(peak(k))}</small></div>`).join("");
    if (!valid.length) {
      chart.textContent = !last ? loading : !last.Total
        ? tr("当前范围没有这类端口", "No ports in this group")
        : tr("暂无有效速率，等待连续的字节计数采样", "Waiting for consecutive byte counters");
      return;
    }
    const top = Math.max(peak("RX"), peak("TX")) * 1.1 || 1e-9;
    const start = end - seconds;
    const x = p => (p.at - start) / seconds * 1000;
    function line(k) {
      let d = "", prev;
      for (const p of points) {
        if (!p.Valid) { prev = null; continue; }
        d += (prev && p.at - prev.at <= 3 ? "L" : "M") +
          x(p).toFixed(2) + " " + (104 - 100*p[k]/top).toFixed(2) + "h0.01";
        prev = p;
      }
      return `<path class="${k}" d="${d}" vector-effect="non-scaling-stroke"/>`;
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
      const label = time(p.at) + (p.Valid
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
      inspect(points.reduce((i,p,j) => Math.abs(t-p.at) < Math.abs(t-points[i].at) ? j : i, 0));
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

  let timer, pending = false;
  const url = new URL(monitorURL("performance/traffic"), location.origin);
  async function refresh() {
    clearTimeout(timer);
    if (pending || signal.aborted || document.hidden) return;
    pending = true;
    try {
      const last = history.at(-1)?.At;
      if (last == null) url.searchParams.delete("since");
      else url.searchParams.set("since", last);
      const r = await account.request(url.pathname + url.search, {signal:AbortSignal.any([signal, AbortSignal.timeout(5000)])});
      if (!r.ok) throw Error();
      const points = await r.json();
      if (last != null && points[0]?.At === last) {
        history.pop();
        history.push(...points);
        const cutoff = history.at(-1).At - 3600;
        while (history[0].At < cutoff) history.shift();
      } else {
        history = points;
      }
      if (!find("output:not([hidden]), .trafficChart:focus-within")) draw();
    } catch {
      if (!signal.aborted) {
        history = [];
        draw();
        for (const {chart} of groups)
          chart.textContent = tr("流量采样暂不可用，正在重试…", "Traffic data unavailable. Retrying…");
      }
    } finally {
      pending = false;
      if (!signal.aborted && !document.hidden) timer = setTimeout(refresh, 2000);
    }
  }
  signal.addEventListener("abort", () => clearTimeout(timer), {once:true});
  document.addEventListener("visibilitychange", refresh, {signal});
  draw();
  refresh();
}
