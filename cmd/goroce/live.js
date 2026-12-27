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
          `<div>${toDevice(x.Name)}　${esc(x.Port)}　${text(x)}　${esc(x.Expected)}　${!x.Valid ? tr("检查采集连接", "Check the collector connection") : x.Queue !== 3 ? tr("队列 ", "Queue ") + x.Queue + " → 3" : x.Congested ? tr("核对 ECN 阈值、队列积压与发送速率", "Check ECN thresholds, queue depth and send rate") : x.Drop ? tr("检查 PFC、缓存和无损优先级", "Check PFC, buffers and priority") : ""}</div>`,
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
          esc(x.Port),
          badge(x.Plane),
          esc(x.Expected),
          x.Valid ? esc(x.Peer + " " + x.Remote) : "—",
          x.Valid ? num(x.RX) + " / " + num(x.TX) : "—",
          x.Valid ? num(x.ECN) : "—",
          x.Valid ? x.Queue : "—",
          x.Valid
            ? x.Counters.queue_drops + " / " + x.Counters.pfc_frames
            : "—",
          x.Counters?.retrans ?? "—",
          x.Valid ? x.p99_us : "—",
          text(x),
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
          c.SwitchAfter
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
      if (
        !confirm(
          tr(
            "已确认 A 平面排空并执行此变更？",
            "Is plane A drained and ready for this change?",
          ),
        )
      )
        return;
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
        alert(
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
            : await account.errorText(r),
        );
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
          esc(x.Port),
          text(x),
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
