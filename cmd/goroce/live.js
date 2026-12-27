function mountLive(data, signal) {
  const panel = document.querySelector("#live");
  if (!panel) return;
  const $ = (selector) => panel.querySelector(selector);
  const params = new URLSearchParams(location.search),
    id = +params.get("id");
  const get = async (url) => {
    const r = await account.request("/api/v1/" + url, { cache: "no-store" });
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
      ? `<a href="/${byName.has(n) ? "switches" : "servers"}?id=${d.ID}&tab=diag">${esc(n)}</a>`
      : esc(n);
  };
  const options = hosts.map((h) => `<option>${esc(h.Name)}</option>`).join("");
  panel.innerHTML = `<div class="row"><h2>${icon("diag")}${tr("实时性能", "Live performance")}${panelNote(tr("每秒采集一次仿真端口数据，异常端点优先显示。", "Simulation ports are sampled every second. Affected endpoints appear first."))}</h2><small id="health">${tr("正在读取采样…", "Loading samples\u2026")}</small></div>
<div id="notices"></div>
${paths ? `<details open><summary>${icon("reverse")}${tr("双向路径核对", "Bidirectional paths")}${panelNote(tr("比较两台主机之间的正向与反向路径。", "Compare forward and reverse paths between hosts."))}</summary><div class="actions"><select aria-label="${tr("源主机", "Source host")}" id="source">${options}</select><button id="reverse">${glyph("reverse")}${tr("交换方向", "Reverse")}</button><select aria-label="${tr("目标主机", "Destination host")}" id="dest">${options}</select></div><div id="routes"></div></details>` : ""}
<details ${device ? "open" : ""}><summary>${icon("chart")}${tr("端口性能与接线", "Port metrics and cabling")}${panelNote(tr("查看端口速率、拥塞计数与对端接线。", "Inspect rates, congestion and port connections."))}</summary><div id="metrics"></div></details>
<details id="history"><summary>${icon("bell")}${tr("告警与事件", "Alerts and events")}${panelNote(tr("按时间追踪全网最近 100 条告警、状态变化和恢复记录。", "Review the latest 100 fabric events, including alerts and recovery."))}</summary><div id="log"></div></details>
<details id="ops"><summary>${icon("tune")}${tr("端口与无损变更 · 仿真 A 平面", "Port and lossless changes · Simulated plane A")}${panelNote(tr("预览、审批或回滚仿真端口变更。", "Preview, approve or roll back simulated changes."))}</summary><p>${tr("DSCP 26 应映射到队列 3。请从「网络接口」或「无损参数」页生成变更，由独立审批人审核。执行和回滚前需人工确认 A 平面已排空。", "DSCP 26 maps to queue 3. Propose changes from Interfaces or Lossless settings. An independent reviewer must approve them. Confirm plane A is drained before applying or rolling back.")}</p>
<form id="control" class="actions"><select id="subject" aria-label="${tr("端口", "Port")}"></select><button>${glyph("preview")}${tr("预览队列修复", "Preview queue repair")}</button></form><p id="previewStatus" role="status"></p><div id="proposals"></div><details><summary>${icon("history")}${tr("审计记录", "Audit log")}${panelNote(tr("追踪变更的操作者、审批人和执行结果。", "Trace each change, reviewer and outcome."))}</summary><div id="audit"></div></details></details>`;
  if (global) {
    panel.querySelector("h2").innerHTML =
      icon("chart") +
      tr("全网端口", "Fabric ports") +
      panelNote(
        tr(
          "按秒采集端口数据，优先显示异常端点。",
          "Port samples update every second, with affected endpoints first.",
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
  let snapshot = {},
    last = "";
  const num = (n) => Number(n).toFixed(2);
  const warn = (x) => !["正常", "无流量"].includes(x.Status);
  const translatedStatus = {
    正常: "Healthy",
    无流量: "No traffic",
    未知: "Unknown",
    "PFC 事件": "PFC event",
    "DSCP 26 队列漂移": "DSCP 26 queue mismatch",
    接线不符: "Cabling mismatch",
    持续拥塞: "Persistent congestion",
    无损队列丢弃: "Lossless queue drops",
  };
  const text = (x) =>
    `<span style="color:${warn(x) ? "#ffba76" : "#5cd8b4"}">${esc(english ? translatedStatus[x.Status] || x.Status : x.Status)}</span>`;
  function impactButton(x) {
    if (!x.Impact || !x.EventID) return "";
    const label = tr("拥塞快照", "Snapshot");
    const n = x.Snapshot?.Ranking?.length;
    const count = n
      ? tr(`${n} 条贡献路径`, `${n} contributing paths`)
      : tr(`${x.Impact.Paths} 条候选路径`, `${x.Impact.Paths} candidate paths`);
    return ` <button type="button" data-impact="${x.EventID}">${label} · ${count}</button>`;
  }
  function contributionPath(p, x, id, rank) {
    const hops = p.Path.split(" → ");
    if (hops.length < 3) return esc(p.Path);
    const endpoint = (host, nic) => {
      const label = nic?.Netdev || tr("网卡待确认", "NIC unknown");
      const hint = nic
        ? [nic.Card, nic.Bond, nic.LeafPort].filter(Boolean).join(" · ")
        : "";
      return `<span class="pathHost" title="${esc(hint)}">${esc(host)}<small>${esc(label)}</small></span>`;
    };
    const query = new URLSearchParams({device:x.Name, port:x.Port, snapshot:id, rank});
    return `<a class="txPath" href="/topology?${esc(query.toString())}" title="${tr("在拓扑中高亮这条路径", "Highlight this path in topology")}">${endpoint(hops[0], p.SourceNIC)}
      <span class="pathHops">→ ${esc(hops.slice(1, -1).join(" → "))} →</span>
      ${endpoint(hops.at(-1), p.DestinationNIC)}</a>`;
  }
  function alertRates(s) {
    const speed = Number(s.LinkGbps);
    const source = s.LegacySpeed
      ? tr("按原仿真规格", "Legacy lab model")
      : tr("仿真链路", "Simulated link");
    const rate = (value, kind, title) => {
      const usage = speed > 0 ? num(value * 100 / speed) + "%" : "—";
      return `<div><small>${title}</small>
        <strong class="${kind}">${num(value)} Gbps</strong>
        <small>${tr("利用率", "Utilization")} ${usage}</small></div>`;
    };
    return `<div class="alertRates">
      <div><small>${tr("端口链路速率", "Port link speed")}</small>
      <strong>${speed > 0 ? speed + " Gbps" : "—"}</strong><small>${source}</small></div>
      ${rate(s.RXGbps, "rx", tr("告警时接收速率 (RX)", "RX at alert"))}
      ${rate(s.TXGbps, "tx", tr("告警时发送速率 (TX)", "TX at alert"))}
    </div>`;
  }
  function topologyPort(device, port, snapshot, label) {
    if (!device || !port) return "—";
    const query = new URLSearchParams({device, port});
    if (snapshot) query.set("snapshot", snapshot);
    return `<a class="topologyPort" href="/topology?${esc(query.toString())}" title="${tr("在拓扑中定位端口", "Locate port in topology")}">${esc(label || device + " " + port)}</a>`;
  }
  function alertPort(x, full = false) {
    if (x.EventID && x.Impact)
      return topologyPort(x.Name, x.Port, x.EventID, full ? null : x.Port);
    return full ? toDevice(x.Name) + "　" + esc(x.Port) : esc(x.Port);
  }
  function trafficView(x, id) {
    const s = x.Snapshot;
    if (!s) return "";
    const volume = (n) => n >= 1e9 ? num(n / 1e9) + " GB" : num(n / 1e6) + " MB";
    const duration = +s.Seconds.toFixed(2);
    const peak = Math.max(1, ...s.Buckets.flatMap((b) => [b.TX, b.RX]));
    const bar = (v, kind) =>
      `<div class="rate ${kind}"><i style="width:${100 * v / peak}%"></i>${num(v)}</div>`;
    const chart = s.Buckets.map((b, i) => {
      const label = i === 0 ? duration : s.Buckets.length - i;
      return `<div class="bucket"><small>−${label} s</small>${bar(b.RX,"rx")}${bar(b.TX,"tx")}</div>`;
    }).join("");
    const ranked = s.Ranking || [];
    const covered = ranked.reduce((sum, p) => sum + p.Bytes, 0);
    const percent = (n) => s.TXBytes ? 100 * n / s.TXBytes : 0;
    const ranking = ranked.length
      ? table(
          ["#", tr("发送路径", "TX path"), tr("发送量", "TX volume"), tr("平均发送速率", "Mean TX rate"), tr("发送占比", "TX share")],
          ranked.map((p, i) => [
            i + 1, contributionPath(p, x, id, i + 1), volume(p.Bytes), num(p.Bytes * 8e-9 / s.Seconds) + " Gbps",
            `<span class="share"><i style="width:${percent(p.Bytes)}%"></i>${num(percent(p.Bytes))}%</span>`,
          ]),
        )
      : `<small>${tr("缺少连续的逐路径计数，仅显示端口流量。", "Continuous per-path counters unavailable. Showing port totals only.")}</small>`;
    return `<div class="snapshotMeta">${esc(new Date(s.At).toLocaleString(uiLocale, {hour12:false}))} · ${tr("仿真采样", "Simulation")} · ${topologyPort(s.Peer, s.Remote, id)} · ${tr("队列", "Queue")} ${s.Queue} · ${tr("深度", "Depth")} ${s.Depth} · ECN ${num(s.ECN)}% · P99 ${s.P99} μs</div>
      ${alertRates(s)}
      <div class="windowTitle"><strong>${tr(`告警前 ${duration} 秒`, `${duration} s before alert`)}</strong>
      <span class="rx">${tr("接收总量", "Total received")} (RX) ${volume(s.RXBytes)}</span>
      <span class="tx">${tr("发送总量", "Total sent")} (TX) ${volume(s.TXBytes)}</span>
      <small>${tr("逐秒速率（Gbps）", "Rate per interval (Gbps)")}</small></div>
      <div class="buckets">${chart}</div>
      <small class="trafficUnits">${tr(
        "1 GB = 1,000 MB。以 8 Gbps 的速率传输 1 秒，累计流量为 1 GB。",
        "1 GB = 1,000 MB. Transmitting at 8 Gbps for one second transfers 1 GB.",
      )}</small>
      <div class="windowTitle"><strong>${tr("路径贡献排名", "Top contributors")} · ${ranked.length}</strong>
        <small>${tr("按发送字节排序", "By TX bytes")} · ${tr("覆盖", "Coverage")} ${num(percent(covered))}%</small></div>
      ${ranking}
      ${s.NICSource === "current" ? `<small class="nicOrigin">${tr("此快照未记录网卡，两端接口按当前监控拓扑推算。", "NICs were not recorded in this snapshot. Interfaces are inferred from the current monitoring topology.")}</small>` : ""}`;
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
          Examples.map((p) => [esc(p.A) + " ↔ " + esc(p.B), p.Paths + " / " + p.PlanePaths]),
        )
      : tr("未找到经过该端口的活动主机间路径。", "No active host-to-host paths found through this port.");
    dialog.innerHTML = `<div class="row">
      <h2 id="impactTitle">${icon("chart")}${tr("拥塞快照", "Congestion snapshot")} · ${topologyPort(x.Name, x.Port, id)} · ${esc(x.Plane)}</h2>
      <button>${tr("关闭", "Close")}</button></div>
      <div class="snapshotBody">${trafficView(x, id)}
      <details><summary>${tr("拓扑推算", "Topology estimate")} · ${summary}</summary>
      <small>${tr("正反向合计一次。候选路径只表示可能经过该端口。", "Both directions count once. Candidate routes may traverse this port.")}</small>
      ${examples}</details></div>`;
    dialog.querySelector("button").onclick = () => dialog.close();
    dialog.onclose = () => dialog.remove();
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
              x.Port,
              x.Status,
              translatedStatus[x.Status],
              x.Valid ? tr("队列 ", "Queue ") + x.Queue : "",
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
      terms = input.value.toLowerCase().trim().split(/\s+/).filter(Boolean);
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
  const showEvents = liveSearch(
    $("#log"),
    "eventSearch",
    tr("搜索告警与事件", "Search alerts and events"),
    tr("搜索设备、接口、时间或告警类型", "Device, port, time or alert type"),
    (x) => [new Date(x.Time).toLocaleTimeString(uiLocale)],
  );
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
        rows.push([domain(c), esc(a + " / " + netdev(c)), esc(bondLabel(c))]);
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
          esc(a + " → " + b),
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
        const hops = [
          a + " / " + netdev(c),
          c.Leaf,
          ...(c.Leaf === d.Leaf
            ? []
            : [
                common.join(" / ") || tr("无共同 Spine", "No common spine"),
                d.Leaf,
              ]),
          b + " / " + netdev(d),
        ];
        const checks = [
          getPort(a, netdev(c)),
          getPort(b, netdev(d)),
          getPort(c.Leaf, switchPort(c.Leaf, c.LeafPort)),
          getPort(d.Leaf, switchPort(d.Leaf, d.LeafPort)),
        ];
        if (c.Leaf !== d.Leaf)
          for (const u of [...starts, ...ends].filter((u) =>
            common.includes(u.Spine),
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
                    ? esc(x.Name + " " + x.Port) + " " + text(x)
                    : tr("未知", "Unknown"),
                )
                .join("<br>")
            : c.Leaf !== d.Leaf && !common.length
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
    if (global)
      rows.sort(
        (a, b) =>
          Number(warn(b)) - Number(warn(a)) ||
          collator.compare(a.Name, b.Name) ||
          collator.compare(a.Port, b.Port),
      );
    $("#health").dataset.state = !rows.length
      ? "idle"
      : bad.length
        ? "warning"
        : "ok";
    $("#health").textContent =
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
          `<div>${alertPort(x, true)}　${text(x)}${impactButton(x)}　${esc(x.Expected)}　${!x.Valid ? tr("检查采集连接", "Check the collector connection") : x.Queue !== 3 ? tr("队列 ", "Queue ") + x.Queue + " → 3" : x.Congested ? tr("核对 ECN 阈值、队列积压与发送速率", "Check ECN thresholds, queue depth and send rate") : x.Drop ? tr("检查 PFC、缓存和无损优先级", "Check PFC, buffers and priority") : ""}</div>`,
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
          tr("设备", "Device"),
          tr("接口", "Interface"),
          tr("平面", "Plane"),
          tr("计划对端", "Expected peer"),
          tr("发现对端", "Observed peer"),
          tr("链路速率", "Link speed"),
          tr("收 / 发 Gbps", "RX / TX Gbps"),
          "ECN %",
          tr("队列", "Queue"),
          tr("丢弃 / PFC", "Drops / PFC"),
          tr("重传", "Retransmits"),
          "P99 μs",
          tr("状态", "Status"),
        ],
        (x) => [
          toDevice(x.Name),
          alertPort(x),
          badge(x.Plane),
          esc(x.Expected),
          x.Valid ? esc(x.Peer + " " + x.Remote) : "—",
          x.LinkGbps > 0 ? Number(x.LinkGbps) + " Gbps" : "—",
          x.Valid ? num(x.RX) + " / " + num(x.TX) : "—",
          x.Valid ? num(x.ECN) : "—",
          x.Valid ? x.Queue : "—",
          x.Valid
            ? x.Counters.queue_drops + " / " + x.Counters.pfc_frames
            : "—",
          x.Counters?.retrans ?? "—",
          x.Valid ? x.p99_us : "—",
          text(x) + impactButton(x),
        ],
      );
    if (paths) return;
    const select = $("#subject");
    for (const x of rows) {
      if (x.Plane !== "A") continue;
      const value = JSON.stringify({ Name: x.Name, Port: x.Port });
      if (subjects.has(value)) continue;
      subjects.add(value);
      select.add(new Option(x.Name + " · " + x.Port, value));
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
          esc(c.SwitchAfter ? c.Name : c.Name + " " + c.Port),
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
          esc(e.change.Name),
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
  const stream = new EventSource("/api/v1/performance/stream");
  stream.onmessage = (e) => {
    received = Date.now();
    Object.assign(snapshot, JSON.parse(e.data));
    render();
  };
  function stale() {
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
    if (Date.now() - received > 2600) stale();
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
  async function update() {
    clearTimeout(poll);
    if (signal.aborted || !$("#history").open || polling) return;
    polling = true;
    try {
      const events = await get("events");
      if (signal.aborted) return;
      showEvents(
        events.filter((x) => !device || x.Name === device.Name),
        [
          tr("采集时间", "Sample time"),
          tr("设备", "Device"),
          tr("接口", "Interface"),
          tr("状态", "Status"),
          tr("队列", "Queue"),
          "ECN %",
        ],
        (x) => [
          new Date(x.Time).toLocaleTimeString(uiLocale),
          toDevice(x.Name),
          alertPort(x),
          text(x) + impactButton(x),
          x.Valid ? x.Queue : "—",
          x.Valid ? num(x.ECN) : "—",
        ],
      );
    } catch {
      showEvents(null);
      $("#log").textContent = tr("事件读取失败", "Could not load events");
    }
    polling = false;
    if (!signal.aborted && $("#history").open) poll = setTimeout(update, 1500);
  }
  $("#history").ontoggle = update;
}
