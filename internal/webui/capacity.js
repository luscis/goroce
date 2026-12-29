// List and detail views share the same physical device counts.
const capacity = (() => {
  const GiB = 2 ** 30;
  const labels = {
    used: tr("已使用", "Used"),
    free: tr("空闲", "Free"),
    unknown: tr("未知", "Unknown"),
  };
  const fmt = (n) => Number(n.toFixed(1));
  function bytes(n) {
    if (n == null) return "—";
    const unit =
      n >= 1024 * GiB ? 4 : n >= GiB ? 3 : n >= 2 ** 20 ? 2 : n >= 1024 ? 1 : 0;
    return (
      fmt(n / 1024 ** unit) + " " + ["B", "KiB", "MiB", "GiB", "TiB"][unit]
    );
  }
  function state(s) {
    const key = (s || "")
      .replace(/^\d+:\s*/, "")
      .trim()
      .toLowerCase();
    if (["up", "u", "connected", "active"].includes(key)) return "used";
    if (
      [
        "down",
        "d",
        "notconnect",
        "disconnected",
        "xcvrabsen",
        "sfpabsent",
      ].includes(key)
    )
      return "free";
    return "unknown";
  }
  function counts(items, total = items.length) {
    const used = items.filter((i) => i.status === "used").length;
    const unknown = items.filter((i) => i.status === "unknown").length;
    return {
      items,
      total,
      used,
      free: total == null ? null : total - used - unknown,
      unknown,
    };
  }
  function observed(s, server) {
    if (!s?.Interfaces) return { items: [] };
    const peers = new Map(
      (s.Neighbors || []).map((n) => [n.Local, endpointLabel(n.Remote, n.Port)]),
    );
    const groups = new Map();
    // A bonded HCA may expose its RDMA device on only one PCI function.
    // Identify physical cards first, then include their other network ports.
    const cardKey = i => i.Card || (i.PCI || i.RDMA?.PCI || "").replace(/\.\d+$/, "") ||
      (i.RDMA && (i.RDMA.Device || i.Name));
    if (server) {
      for (const i of s.Interfaces) {
        if (!i.RDMA || i.VirtualFunction) continue;
        const key = cardKey(i);
        if (!groups.has(key)) groups.set(key, { name: key, model: i.RDMA.Model, ports: [] });
      }
    }
    for (const i of s.Interfaces) {
      const key = server ? cardKey(i) : i.Name;
      if (server && (i.VirtualFunction || !groups.has(key))) continue;
      if (!server) groups.set(key, { name: key, ports: [] });
      const link = state(i.State);
      groups.get(key).ports.push({
        name: i.Name,
        description: i.Description,
        peer: peers.get(i.Name),
        status: link === "unknown" ? state(i.RDMA?.State) : link,
        raw: i.State || i.RDMA?.State,
      });
    }
    const items = [...groups.values()];
    for (const item of items) {
      item.status = item.ports.some((p) => p.status === "used")
        ? "used"
        : item.ports.every((p) => p.status === "free")
          ? "free"
          : "unknown";
    }
    return counts(items);
  }
  function plannedSwitch(sw, wiring) {
    const connected = new Map(
      wiring.map(([n, peer, port]) => [n, endpointLabel(peer, port)]),
    );
    return counts(
      Array.from({ length: sw.Ports }, (_, i) => ({
        name: plannedPortName(sw, i + 1),
        status: connected.has(i + 1) ? "used" : "free",
        ports: [{ peer: connected.get(i + 1) }],
      })),
    );
  }
  function plannedHost(host, spec) {
    const cards = new Map();
    for (const c of host.Connections) {
      if (!cards.has(c.Card))
        cards.set(c.Card, {
          name: c.Card,
          model: "R" + c.Rail,
          status: "used",
          ports: [],
        });
      cards.get(c.Card).ports.push({
        name: netdev(c),
        peer: endpointLabel(c.Leaf, switchPort(c.Leaf, c.LeafPort)),
        status: "used",
      });
    }
    return counts([...cards.values()], spec?.HCAs || null);
  }
  function plannedHardware(spec) {
    if (!spec) return;
    return {
      CPUs: spec.CPUs,
      MemTotal: spec.MemoryGiB * GiB,
      DiskTotal: spec.DiskGiB * GiB,
    };
  }
  function resources(hw) {
    const {
      CPUs,
      CPUModel,
      CPUBusy,
      MemTotal,
      MemAvailable,
      Disks,
      DiskTotal,
    } = hw || {};
    const total = Disks?.length
      ? Disks.reduce((n, d) => n + d.Total, 0)
      : DiskTotal;
    const free =
      Disks?.length && Disks.every((d) => d.Free != null)
        ? Disks.reduce((n, d) => n + d.Free, 0)
        : null;
    const storage = (name, n, f, info, remaining = labels.free) => ({
      remaining,
      name,
      total: n ? bytes(n) : "—",
      info,
      ratio: n && f != null && f <= n ? (n - f) / n : null,
      used: f == null ? null : bytes(n - f),
      free: bytes(f),
    });
    return [
      {
        name: "CPU",
        remaining: labels.free,
        total: CPUs
          ? CPUs + tr(" 线程", CPUs === 1 ? " thread" : " threads")
          : "—",
        info: CPUModel || tr("逻辑处理器", "Logical processors"),
        ratio: CPUBusy == null ? null : CPUBusy / 100,
        used: CPUBusy + "%",
        free: fmt(100 - CPUBusy) + "%",
      },
      storage(
        tr("内存", "Memory"),
        MemTotal,
        MemAvailable,
        tr("系统内存", "System memory"),
        tr("可用", "Available"),
      ),
      storage(
        tr("磁盘", "Disk"),
        total,
        free,
        Disks?.length
          ? Disks.length +
              tr(
                " 个可写文件系统",
                Disks.length === 1
                  ? " writable file system"
                  : " writable file systems",
              )
          : tr("本地存储", "Local storage"),
      ),
    ];
  }
  function bar(ratio) {
    if (ratio == null || !Number.isFinite(ratio)) return "";
    return `<div class="capacityBar"><i style="width:${Math.max(0, Math.min(100, ratio * 100))}%"></i></div>`;
  }
  function cells(c, server, hw) {
    const columns = server
      ? resources(hw).map(
          (r) =>
            `<span title="${esc(r.info)}">${r.total}</span>${r.ratio == null ? "" : `<small>${tr("已用", "Used")} ${r.used}</small><small>${r.remaining} ${r.free}</small>`}`,
        )
      : [];
    return [
      ...columns,
      c.total ?? "—",
      `<b class="usedCount">${c.used ?? "—"}</b>${c.total ? bar(c.used / c.total) : ""}`,
      (c.free ?? "—") +
        (c.unknown ? `<small>${labels.unknown} ${c.unknown}</small>` : ""),
    ];
  }
  function titles(server) {
    return [
      ...(server
        ? [
            "CPU",
            tr("内存", "Memory"),
            tr("磁盘", "Disk"),
            tr("HCA 总数", "Total HCAs"),
          ]
        : [tr("端口总数", "Total ports")]),
      tr("已使用", "Used"),
      tr("空闲", "Free"),
    ];
  }
  function hardware(hw, planned, simulated) {
    const note = planned
      ? tr(
          "规划容量 · 无使用率快照",
          "Planned capacity. No usage data is available.",
        )
      : simulated
        ? tr(
            "CPU、内存与磁盘用量为仿真示例。",
            "CPU, memory and disk usage are simulated.",
          )
        : !hw
          ? tr(
              "未采集 · 请重新扫描或检查 Python 3",
              "No hardware data. Rescan the server or check Python 3.",
            )
          : tr(
              "最近扫描 · CPU 为采样占用率",
              "Latest scan. CPU usage is measured over the sampling interval.",
            );
    return `<div class="row specTitle"><h2>${icon("cpu")}${tr("硬件规格", "Hardware")}${panelNote(note)}</h2></div>
    <div class="hardware">${resources(hw)
      .map(
        (r, i) => `<div>
    <div class="row"><strong>${icon(["cpu", "memory", "disk"][i])}${r.name}</strong><b>${r.total}</b></div>
    ${bar(r.ratio)}
    ${r.ratio == null ? "" : `<div class="row"><span>${tr("已用", "Used")} ${r.used}</span><span>${r.remaining} ${r.free}</span></div>`}
    <small>${esc(r.info)}</small></div>`,
      )
      .join("")}</div>
    ${
      hw?.Disks?.length
        ? `<details class="mounts"><summary>${icon("disk")}${tr("磁盘挂载点", "Mount points")} · ${hw.Disks.length}${panelNote(tr("按挂载路径查看容量和剩余空间。", "Check total and free space by mount point."))}</summary>${table(
            [
              tr("挂载点", "Mount point"),
              tr("总量", "Total"),
              tr("已使用", "Used"),
              tr("空闲", "Free"),
            ],
            hw.Disks.map((d) => [
              esc(d.Mount),
              bytes(d.Total),
              bytes(d.Free == null ? null : d.Total - d.Free),
              bytes(d.Free),
            ]),
          )}</details>`
        : ""
    }`;
  }
  function port(p, planned, short) {
    const label = [
      p.name,
      p.ports[0].description,
      planned ? tr("规划", "Planned") : p.ports[0].raw,
      labels[p.status],
      p.ports[0].peer,
    ]
      .filter(Boolean)
      .join(" · ");
    return `<button type="button" class="socket ${p.status}" data-socket="${esc(p.name)}" title="${esc(label)}" aria-label="${esc(label)}">${esc(short)}</button>`;
  }
  function sockets(items, planned) {
    // Multiple slots or breakout lanes can share a trailing port number.
    const ports = items.map(p => ({p, number: p.name.match(/\d+$/)?.[0]}));
    const numbered = ports.every(v => v.number) &&
      new Set(ports.map(v => Number(v.number))).size === ports.length;
    if (numbered) ports.sort((a, b) => a.number - b.number);
    return ports.map(({p, number}) =>
      port(p, planned, numbered ? number : p.name.replace(/^(?:Eth(?:ernet)?|Ten-GigabitEthernet|GigabitEthernet)(?=\d)/i, ""))
    ).join("");
  }
  function card(c, peer) {
    return `<div class="hcaSlot ${c.status}"><div class="row"><strong>${icon("hca")}${esc(c.model || "HCA")}</strong><span>${labels[c.status]}</span></div>
      <small>${esc(c.name)}</small>
      ${c.ports.map((p) => `<div class="cardPort ${p.status}" data-hca-port="${esc(p.name)}"><i></i>${esc(p.name)}<small>${peer ? peer(p.name) : esc(p.peer || p.raw || labels[p.status])}</small></div>`).join("")}</div>`;
  }
  function diagram(
    c,
    server,
    hw,
    { planned = false, simulated = false, peer, name } = {},
  ) {
    const info = planned
      ? tr("按规划接线统计", "Based on planned connections.")
      : server
        ? tr(
            "按物理卡去重，任一端口在线即为已使用",
            "Each physical HCA counts once. A card is in use if any port is up.",
          )
        : tr(
            "按链路状态统计，离线不代表未接线",
            "Based on link state. A down port may still have a cable.",
          );
    const title = server
      ? tr("HCA 分布", "HCA layout")
      : tr("端口分布", "Port layout");
    const grid = server
      ? c.items.map((c) => card(c, peer)).join("")
      : sockets(c.items, planned);
    const layout = server || c.items.length < 2 ? "" :
      `<div class="portLayout" role="group" aria-label="${title}" data-device="${esc(name)}">
        <button type="button" data-rows="1">${tr("单排", "1 row")}</button>
        <button type="button" data-rows="2">${tr("双排", "2 rows")}</button>
        ${c.items.length >= 4 ? `<button type="button" data-rows="4">${tr("四排", "4 rows")}</button>` : ""}
      </div>`;
    return `<div class="specs">
    ${server ? '<div class="panel specCard">' + hardware(hw, planned, simulated) + "</div>" : ""}
    <div class="panel specCard">
    <div class="row specTitle"><h2>${icon(server ? "hca" : "ports")}${title}${panelNote(info)}</h2>${layout}</div>
    <div class="rack"><div class="row"><strong>${icon("overview")}${server ? tr("HCA 总数", "Total HCAs") : tr("端口总数", "Total ports")}　${c.total ?? "—"}</strong><div class="legend">${[
      "used",
      "free",
      "unknown",
    ]
      .filter((k) => k !== "unknown" || c.unknown)
      .map(
        (k) => `<span class="${k}"><i></i>${labels[k]}　${c[k] ?? "—"}</span>`,
      )
      .join("")}</div></div>
    ${grid ? `<div class="${server ? "hcaGrid" : "portGrid"}">${grid}</div>` : `<p>${c.total === 0 ? (server ? tr("未发现 HCA", "No HCAs detected") : tr("未发现端口", "No ports detected")) : tr("暂无数据，请先扫描设备", "No data yet. Scan the device first.")}</p>`}
    ${planned && server && c.free ? `<small>${tr(`另有 ${c.free} 张 HCA 未分配`, `Unassigned HCAs: ${c.free}`)}</small>` : ""}
    </div></div></div>`;
  }
  function bindPorts(root, portAction) {
    const rack = root.querySelector(".portGrid");
    if (!rack) return;
    const layout = rack.closest(".specCard").querySelector(".portLayout");
    if (layout) {
      const key = "goroce.portRows." + layout.dataset.device;
      const choices = [...layout.querySelectorAll("[data-rows]")];
      function arrange(rows) {
        rack.style.setProperty("--port-rows", rows);
        for (const button of choices)
          button.setAttribute("aria-pressed", button.dataset.rows === rows);
      }
      const saved = localStorage.getItem(key);
      const count = rack.childElementCount;
      const defaultRows = count < 16 ? "1" : count <= 32 ? "2" : "4";
      arrange(choices.some(b => b.dataset.rows === saved) ? saved : defaultRows);
      layout.onclick = e => {
        const rows = e.target.dataset.rows;
        if (!rows) return;
        arrange(rows);
        localStorage.setItem(key, rows);
        rack.querySelector(".selected")?.scrollIntoView({block:"nearest", inline:"nearest"});
      };
    }
    const hint = document.createElement("small");
    hint.className = "portHint";
    hint.textContent = tr(
      "选择端口查看状态与对端",
      "Select a port to see its status and peer.",
    );
    rack.after(hint);
    const show = (e) => {
      if (!e.target.matches(".socket")) return;
      hint.textContent = e.target.title;
      if (portAction) hint.insertAdjacentHTML("beforeend", portAction(e.target.dataset.socket));
      rack.querySelector(".selected")?.classList.remove("selected");
      e.target.classList.add("selected");
    };
    // Keep the chosen socket stable while moving to its details button.
    let pinned = false;
    rack.onclick = e => {
      pinned = !!portAction && e.target.matches(".socket");
      show(e);
    };
    rack.onfocusin = show;
    rack.onmouseover = e => { if (!pinned) show(e); };
  }
  return {
    bindPorts,
    state,
    observed,
    plannedSwitch,
    plannedHost,
    plannedHardware,
    cells,
    titles,
    diagram,
  };
})();
