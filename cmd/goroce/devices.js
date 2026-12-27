function mountDevices(initial, signal) {
  const modal = $("#popup"),
    body = $("#body"),
    copy = $("#copy"),
    assets = $("#assets");
  if (!$("#close svg"))
    $("#close").insertAdjacentHTML("afterbegin", glyph("close"));
  const api = "/api/v1/devices";
  let devices = [];
  const choices =
    path === "/servers"
      ? ["linux-inventory", "linux-ssh", "linux-managed"]
      : ["fakenos", "sonic-ssh"];
  function popup(symbol, title, html) {
    if (signal.aborted) return;
    const json = symbol === "json";
    $("#caption").innerHTML = icon(symbol) + esc(title);
    body.innerHTML = html;
    copy.hidden = !json;
    copy.innerHTML = glyph("copy") + tr("复制 JSON", "Copy JSON");
    copy.style.display = json ? "" : "none";
    if (!modal.open) modal.showModal();
  }
  $("#close").onclick = () => modal.close();
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(body.textContent);
      copy.innerHTML = glyph("copy") + tr("已复制", "Copied");
    } catch {
      copy.innerHTML = glyph("copy") + tr("请手动复制", "Copy manually");
    }
  };
  function showJSON(title, obj) {
    popup(
      "json",
      title,
      "<pre>" + esc(JSON.stringify(obj, null, 2)) + "</pre>",
    );
  }
  $("#json").onclick = () =>
    showJSON(tr("拓扑 JSON · ", "Topology JSON \u00b7 ") + fabricTitle(), {
      source: discovered ? "discovered" : "planned",
      fabric: plan,
    });
  signal.addEventListener(
    "abort",
    () => {
      if (modal.open) modal.close();
      body.replaceChildren();
    },
    { once: true },
  );
  if (path === "/performance") return;
  async function request(url, method = "GET", data) {
    signal.throwIfAborted();
    const r = await account.request(url, {
      method,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(data),
    });
    signal.throwIfAborted();
    if (!r.ok) throw new Error(await account.errorText(r));
    return r.status === 204 ? null : r.json();
  }
  function error(e) {
    popup(
      "alert",
      tr("操作未完成", "Operation failed"),
      '<p class="failure">' + esc(e.message) + "</p>",
    );
  }
  function invite() {
    popup(
      "key",
      tr("节点主动加入", "Register a node"),
      `<form>
    <label>${tr("节点管理地址", "Node address")}<input name="Target" required placeholder="${tr("10.0.0.21 或 node01:22", "10.0.0.21 or node01:22")}" maxlength="255"></label>
    <label>${tr("设备名称（可选）", "Device name (optional)")}<input name="Name" maxlength="100" placeholder="${tr("默认使用管理地址", "Defaults to the management address")}"></label>
    <small>${tr("每份注册文件仅限一台节点，10 分钟内有效。重新签发会使同名或同地址的旧文件失效。", "Each file is valid for one node for 10 minutes. Reissuing invalidates files for the same name or address.")}</small>
    <p class="failure"></p>
    <div class="actions"><button type="button" id="cancel">${glyph("close")}${tr("取消", "Cancel")}</button>
    <button class="add" type="submit">${glyph("key")}${tr("下载注册文件", "Download registration file")}</button></div></form>`,
    );
    const form = body.querySelector("form");
    $("#cancel").onclick = () => modal.close();
    form.onsubmit = async (e) => {
      e.preventDefault();
      const button = form.querySelector("[type=submit]");
      button.disabled = true;
      try {
        const v = await request(
          "/api/v1/invitations",
          "POST",
          Object.fromEntries(new FormData(form)),
        );
        if (!form.isConnected || !modal.open) return;
        const link = document.createElement("a");
        const file =
          (v.Name.replace(/[^a-zA-Z0-9_-]+/g, "-").slice(0, 60) || "node") +
          ".join";
        link.download = file;
        link.href = URL.createObjectURL(
          new Blob([JSON.stringify(v)], { type: "application/octet-stream" }),
        );
        link.click();
        setTimeout(() => URL.revokeObjectURL(link.href), 5000);
        const cmd = "goroce join -file ./" + file;
        const port = v.Controller.split(":").pop();
        const loopback = /^(127\.|\[::1\])/.test(v.Controller);
        popup(
          "scan",
          tr("等待节点加入", "Waiting for the node to join"),
          `<p>${esc(v.Name)} · ${esc(v.Target)}</p>
        <small>${tr("通过可信渠道将文件传到节点，以采集账户执行下方命令。文件有效至", "Transfer the file securely to the node and run the command as the collector. Expires at")} ${esc(new Date(v.Expires).toLocaleTimeString(uiLocale))}</small>
        <pre>${esc(cmd)}</pre><div class="actions"><button id="copyJoin">${glyph("copy")}${tr("复制命令", "Copy command")}</button></div>
        <small>${tr("注册入口", "Registration endpoint")} · ${esc(v.Controller)}</small>
        ${loopback ? `<p>${tr("当前仅本机可达。远端节点需先通过 SSH 转发注册端口，或为控制器配置 -join-addr 后重新签发。", "Only local connections are allowed. Forward the registration port over SSH or configure -join-addr and issue a new file.")}</p><pre>ssh -NT -L ${port}:127.0.0.1:${port} user@${tr("控制器", "controller")}</pre>` : ""}
        <details><summary>${icon("key")}${tr("控制器公钥与指纹", "Controller public key and fingerprint")}${panelNote(tr("在节点授权前核对控制器身份。", "Verify the controller before granting node access."))}</summary><pre>${esc(v.PublicKey)}\n${esc(v.Fingerprint)}</pre></details>
        <p id="joinState" role="status">${tr("等待注册 · 加入后自动回连 SSH 并采集 HCA 信息并执行接线发现。", "Waiting for registration. The controller will connect over SSH to discover HCAs and LLDP neighbors.")}</p>`,
        );
        $("#copyJoin").onclick = async (e) => {
          const b = e.currentTarget;
          try {
            await navigator.clipboard.writeText(cmd);
            b.textContent = tr("已复制", "Copied");
          } catch {
            b.textContent = tr("请手动复制", "Copy manually");
          }
        };
        const state = $("#joinState");
        const query = new URLSearchParams({ name: v.Name, target: v.Target });
        const wait = async () => {
          if (!modal.open || !state.isConnected) return;
          try {
            const status = await request("/api/v1/join-status?" + query);
            if (!modal.open || !state.isConnected) return;
            if (status.ID) {
              state.innerHTML =
                (status.Ready
                  ? tr(
                      "已接管，首次采集成功",
                      "Connected. First scan complete.",
                    )
                  : tr(
                      "已登记，等待 SSH 回连。若采集失败请检查节点后重试扫描。",
                      "Registered. Waiting for SSH. If the scan fails, check the node and retry.",
                    )) +
                ` <a href="/servers?id=${status.ID}">${tr("查看节点", "View node")}</a>`;
              if (status.Ready || !state.dataset.seen) await load();
              state.dataset.seen = "yes";
              if (status.Ready) return;
            }
          } catch {
            state.textContent = tr(
              "正在重新连接控制器…",
              "Reconnecting to the controller…",
            );
          }
          if (Date.now() < Date.parse(v.Expires)) setTimeout(wait, 3000);
          else if (!state.dataset.seen)
            state.textContent = tr(
              "注册文件已过期，请重新签发。",
              "Registration file expired. Issue a new file.",
            );
        };
        setTimeout(wait, 2000);
      } catch (err) {
        form.querySelector(".failure").textContent = err.message;
      } finally {
        button.disabled = false;
      }
    };
  }
  function edit(device) {
    const d = device || {};
    const joined = d.Driver === "linux-managed";
    popup(
      device ? "edit" : "add",
      device
        ? tr("编辑接入设备", "Edit device")
        : isServer
          ? tr("新增服务器", "Add server")
          : tr("新增交换机", "Add switch"),
      `<form>
  <label>${tr("设备名称", "Device name")}<input required maxlength="100" name="Name" value="${esc(d.Name || "")}"></label>
  <label>Driver<select name="Driver">${choices
    .filter((m) => (joined ? m === d.Driver : m !== "linux-managed"))
    .map((m) => `<option ${m === d.Driver ? "selected" : ""}>${m}</option>`)
    .join("")}</select></label>
  <label>${tr("接入目标", "Management target")}<input required name="Target" ${joined ? "readonly" : ""} value="${esc(d.Target || "")}" placeholder="${tr("SSH 别名或 user@host，FakeNOS 使用 host:port", "SSH alias or user@host, host:port for FakeNOS")}"></label>
  <p id="hint"></p><p class="failure"></p><div class="actions"><button type="button" id="cancel">${glyph("close")}${tr("取消", "Cancel")}</button><button class="add" type="submit">${glyph("save")}${tr("保存并扫描", "Save and scan")}</button></div></form>`,
    );
    const form = body.querySelector("form");
    const hint = () =>
      ($("#hint").textContent = {
        "linux-managed": tr(
          "由节点主动加入，管理地址和 SSH 主机公钥已绑定。更换节点请删除后重新签发。",
          "Registration binds the node address and SSH host key. To replace the node, remove it and issue a new file.",
        ),
        "linux-inventory": tr(
          "通过 SSH 和 Python 3 采集 CPU、内存、磁盘、网卡、RDMA 与接线发现信息。使用本机已信任的 SSH 主机。",
          "Collect CPU, memory, disk, NIC, RDMA and LLDP data over SSH with Python 3. Use a trusted host.",
        ),
        "linux-ssh": tr(
          "远端需提供 goroce probe，另用 Python 3 采集硬件规格。",
          "The remote host needs goroce probe and Python 3 for hardware inventory.",
        ),
        "sonic-ssh": tr(
          "读取 SONiC 接口计数，暂不提供接线发现。",
          "Read SONiC interface counters. LLDP discovery is unavailable.",
        ),
        fakenos: tr(
          "FakeNOS cisco_nxos 模拟器。认证与主机密钥由服务端环境变量提供。",
          "FakeNOS cisco_nxos simulator. The controller environment provides credentials and host keys.",
        ),
      }[form.elements.Driver.value]);
    form.elements.Driver.onchange = hint;
    hint();
    $("#cancel").onclick = () => modal.close();
    form.onsubmit = async (e) => {
      e.preventDefault();
      const button = form.querySelector("button[type=submit]");
      button.disabled = true;
      try {
        const saved = await request(
          api + (d.ID ? "/" + d.ID : ""),
          d.ID ? "PUT" : "POST",
          Object.fromEntries(new FormData(form)),
        );
        modal.close();
        await load();
        await scan(saved.ID);
      } catch (err) {
        if (modal.open)
          form.querySelector(".failure").textContent = err.message;
        else error(err);
      } finally {
        button.disabled = false;
      }
    };
  }
  let neighborIndex = new Map();
  function peerLink(name, port, label = name) {
    const peer = neighborIndex.get(name);
    if (!peer)
      return `<span title="${tr("未录入的邻居", "Neighbor not in inventory")}">${esc(label)}</span>`;
    const query = new URLSearchParams({
      id: peer.ID,
      tab: peer.Driver.startsWith("linux-") ? "network" : "ports",
    });
    if (port) query.set("port", port);
    const path = peer.Driver.startsWith("linux-") ? "/servers" : "/switches";
    return `<a class="peerLink" href="${path}?${esc(query.toString())}" title="${esc([name, port].filter(Boolean).join(" · "))}">${esc(label)}</a>`;
  }
  // Index by physical port so two members of the same bond retain distinct peers.
  function portNeighbors(s) {
    const reports = new Map();
    for (const n of s?.Neighbors || []) {
      if (!reports.has(n.Local)) reports.set(n.Local, []);
      reports.get(n.Local).push(n);
    }
    const available = s?.LLDP && s.LLDP !== "unavailable";
    return (name) =>
      reports
        .get(name)
        ?.map((n) =>
          peerLink(
            n.Remote,
            n.Port,
            [n.Remote, n.Port].filter(Boolean).join(" · "),
          ),
        )
        .join("<br>") ||
      (available
        ? tr("未发现邻居", "No neighbor")
        : tr("接线发现不可用", "LLDP unavailable"));
  }
  function interfaceTable(s) {
    const peers = portNeighbors(s);
    return table(
      [
        tr("接口", "Interface"),
        tr("状态", "Status"),
        tr("接线发现 · 对端设备 / 端口", "LLDP peer / port"),
        "MAC",
        ...(isServer
          ? [
              "PCI",
              "HCA",
              tr("RDMA 端口", "RDMA port"),
              tr("Bond / 模式", "Bond / mode"),
              tr("成员状态", "Member state"),
            ]
          : []),
      ],
      (s.Interfaces || []).map((i) => [
        esc(i.Name),
        esc(i.State || tr("未知", "Unknown")),
        peers(i.Name),
        esc(i.MAC || "—"),
        ...(isServer
          ? [
              esc(i.PCI || "—"),
              esc(i.RDMA?.Model || "—"),
              i.RDMA
                ? esc(
                    [i.RDMA.Device, i.RDMA.Port].filter(Boolean).join("/") ||
                      "—",
                  )
                : "—",
              i.Bond
                ? esc([i.Bond, i.BondMode].filter(Boolean).join(" / "))
                : "—",
              esc(
                {
                  active: tr("活动", "Active"),
                  backup: tr("备用", "Standby"),
                  inactive: tr("未聚合", "Detached"),
                  down: tr("断开", "Down"),
                }[i.MemberState] ||
                  i.MemberState ||
                  "—",
              ),
            ]
          : []),
      ]),
    );
  }
  function highlightInterface(ports, port) {
    if (!port) return;
    const pages = assets.querySelector(".detailCard gr-pages");
    if (!pages) return;
    const index = ports.findIndex((i) => i.Name === port);
    if (index < 0) {
      const note = document.createElement("p");
      note.className = "failure";
      note.textContent =
        port +
        " · " +
        tr("当前快照未发现此接口", "Interface not found in the latest scan");
      pages.before(note);
      return;
    }
    pages.show(Math.floor(index / pageSize));
    const row = pages.rows[index];
    row.setAttribute("aria-current", "true");
    requestAnimationFrame(() => {
      if (row.isConnected) row.scrollIntoView({ block: "nearest" });
    });
  }
  const isServer = path === "/servers";
  function specs(s) {
    // Legacy lab endpoints simulate RDMA and LLDP only. Keep the example
    // profile separate from collected snapshots and raw JSON.
    if (s?.LLDP === "simulated" && !s.Hardware)
      return {
        CPUs: 32,
        CPUModel: tr("仿真示例 · 逻辑处理器", "Simulated logical processors"),
        CPUBusy: 25,
        MemTotal: 128 * 2 ** 30,
        MemAvailable: 80 * 2 ** 30,
        Disks: [{ Mount: "/", Total: 512 * 2 ** 30, Free: 352 * 2 ** 30 }],
      };
    return s?.Hardware;
  }
  function draw(s) {
    return capacity.diagram(
      capacity.observed(s, isServer),
      isServer,
      specs(s),
      { simulated: s?.LLDP === "simulated", peer: portNeighbors(s) },
    );
  }
  function details(d) {
    const s = d.Snapshot;
    if (!s) return;
    popup(
      "view",
      d.Name + tr(" · 接口发现", " · Interface discovery"),
      draw(s) +
        card(
          "view",
          tr("网络接口", "Interfaces"),
          interfaceTable(s),
          esc(new Date(s.Time).toLocaleString(uiLocale)),
        ) +
        '<button id="raw">' +
        glyph("json") +
        tr("快照 JSON", "Snapshot JSON") +
        "</button>",
    );
    capacity.bindPorts(body);
    $("#raw").onclick = () => showJSON(d.Name, s);
  }
  async function scan(id) {
    const btn = assets.querySelector('[data-scan="' + id + '"]');
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = glyph("scan") + tr("扫描中…", "Scanning…");
    }
    try {
      await request(api + "/" + id + "/scan", "POST");
      await load();
      const d = devices.find((o) => o.ID === id);
      if (!id && d && !modal.open) details(d);
    } catch (e) {
      error(e);
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.innerHTML = glyph("scan") + tr("扫描", "Scan");
      }
    }
  }
  let params = new URLSearchParams(location.search);
  const id = Number(params.get("id"));
  function detailNav(tabs, tab, url, actions = "") {
    const symbols = {
      overview: "overview",
      ports: "view",
      network: "view",
      performance: "chart",
      qos: "tune",
      diag: "diag",
    };
    return `<div class="detailNav"><div class="tabs" role="navigation" aria-label="${tr("设备详情", "Device details")}">${Object.entries(
      tabs,
    )
      .map(
        ([key, label]) =>
          `<a class="${tab === key ? "on" : ""}" ${tab === key ? 'aria-current="page"' : ""} href="${url(key)}">${glyph(symbols[key])}${label}</a>`,
      )
      .join("")}</div>${actions}</div>`;
  }
  const cardNotes = {
    view: isServer
      ? tr(
          "按物理口核对 HCA、Bond 成员与对端接线。",
          "Check each physical port, its HCA, bond membership and LLDP peer.",
        )
      : tr(
          "核对交换机端口状态与对端接线。",
          "Check switch port status and LLDP peers.",
        ),
    info: tr(
      "查看管理目标、采集驱动和最近一次成功扫描。",
      "Review the management target, driver and last successful scan.",
    ),
    diag: tr(
      "选择接口，检查链路状态、邻居和计数器。",
      "Select an interface to inspect link state, neighbors and counters.",
    ),
    chart: tr(
      "显示最近一次扫描的累计值，缺失项标为不可用。",
      "Cumulative counters from the last scan. Missing values are unavailable.",
    ),
  };
  const card = (symbol, title, html, note = "") =>
    `<div class="panel detailCard"><div class="row"><h2>${icon(symbol)}${title}${panelNote(cardNotes[symbol])}</h2><small>${note}</small></div>${html}</div>`;
  const performanceTab = tr("实时性能", "Live performance");
  const networkTab = tr("网络接口", "Interfaces");
  let subscription;
  signal.addEventListener("abort", () => subscription?.abort(), { once: true });
  function devicePage(d) {
    $("#stats").hidden = true;
    subscription?.abort();
    const live = $("#live");
    if (live) {
      assets.after(live);
      live.hidden = true;
      live.replaceChildren();
    }
    $("#content").hidden = true;
    const s = d.Snapshot,
      ports = s?.Interfaces || [];

    const tabs = {
      overview: tr("概览", "Overview"),
      ...(isServer ? { network: networkTab } : { ports: networkTab }),
      qos: tr("无损参数", "Lossless settings"),
      performance: performanceTab,
      diag: tr("诊断", "Diagnostics"),
    };
    const requested = ["ports", "lldp"].includes(params.get("tab"))
      ? isServer
        ? "network"
        : "ports"
      : params.get("tab");
    const tab = Object.hasOwn(tabs, requested) ? requested : "overview";
    const url = (key) => path + "?id=" + d.ID + "&tab=" + key;
    $("h1").innerHTML =
      `<a href="${path}">← ${active.title}</a> ${icon(path === "/servers" ? 2 : 1)} ${esc(d.Name)}`;
    $("#pageDesc").textContent =
      d.Driver +
      " · " +
      d.Target +
      " · " +
      (tab === "performance"
        ? tr(
            "查看当前设备的端口采样、接线和告警。",
            "Port telemetry, cabling and alerts for this device.",
          )
        : tab === "network"
          ? tr(
              "核对物理接口和 Bond 成员，配置 VLAN、地址及 MTU。",
              "Review physical interfaces and Bond members, configure VLANs, addresses and MTU.",
            )
          : tab === "diag"
            ? tr(
                "检查接口流量、丢弃和拥塞计数。",
                "Inspect traffic, drops and congestion counters by interface.",
              )
            : tr(
                "查看设备信息、接口和接线发现。",
                "Review device details, interfaces and LLDP neighbors.",
              ));
    document.title = d.Name + " · GoRoCE";
    $(".top small").textContent = tr("设备 ID　", "Device ID ") + d.ID;
    $("#json").onclick = () => showJSON(d.Name, d);
    const rdma = ports.filter((i) => i.RDMA);
    const up = ports.filter((i) => capacity.state(i.State) === "used").length;
    const metrics = [
      ...(isServer
        ? [
            ["ports", tr("接口总数", "Interfaces"), ports.length],
            ["link", tr("链路 UP", "Links up"), up],
            ["hca", tr("RDMA 端口", "RDMA ports"), rdma.length],
          ]
        : []),
      ["lldp", tr("接线发现", "LLDP neighbors"), s?.Neighbors?.length ?? "—"],
    ];
    const grid = `<div class="metrics">${metrics.map(([symbol, k, v]) => `<article><small>${icon(symbol)}${k}</small><b>${s ? v : "—"}</b></article>`).join("")}</div>`;
    let html = "";
    if (tab === "overview")
      html =
        (isServer ? grid : "") +
        draw(s) +
        card(
          "info",
          tr("设备信息", "Device information"),
          `<dl>${[
            [tr("接入目标", "Management target"), d.Target],
            ...(!isServer
              ? [
                  [
                    tr("接线发现", "LLDP neighbors"),
                    s?.Neighbors?.length ?? "—",
                  ],
                ]
              : []),
            ...[...new Set(ports.map((i) => i.Bond).filter(Boolean))].map(
              (b) => [
                b,
                ports
                  .filter((i) => i.Bond === b)
                  .map((i) => i.Name + " · " + bondLabel(i))
                  .join(" / "),
              ],
            ),
            [tr("驱动", "Driver"), d.Driver],
            ...(d.Driver === "linux-managed"
              ? [
                  [
                    tr("节点接入", "Registration"),
                    s
                      ? tr(
                          "已接管 · 最近采集成功",
                          "Managed · Last scan successful",
                        )
                      : tr(
                          "已登记 · 等待首次采集，检查 SSH 后重试扫描",
                          "Registered · Awaiting first scan. Check SSH and retry.",
                        ),
                  ],
                ]
              : []),
            [
              tr("数据来源", "Data source"),
              d.Driver === "fakenos"
                ? tr("FakeNOS 模拟器", "FakeNOS simulator")
                : s?.LLDP === "simulated"
                  ? tr("Linux 仿真", "Linux simulation")
                  : tr("设备采集", "Device scan"),
            ],
            [
              tr("最近采集", "Last scan"),
              s
                ? new Date(s.Time).toLocaleString(uiLocale)
                : tr("尚未采集", "Not yet scanned"),
            ],
            [tr("接线发现", "LLDP"), s?.LLDP || tr("不可用", "Unavailable")],
          ]
            .map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`)
            .join("")}</dl>`,
        );
    const interfacesTab = tab === "ports" || tab === "network";
    if (tab === "performance") {
      if (
        !live ||
        (!hosts.some((h) => h.Name === d.Name) && !byName.has(d.Name))
      ) {
        html = card(
          "chart",
          performanceTab,
          tr(
            "当前设备尚未启用性能采集。",
            "Telemetry is unavailable for this device.",
          ),
        );
      }
    } else if (!s && tab !== "overview")
      html = tr(
        "<p>扫描设备后查看详情</p>",
        "<p>Scan the device to view details.</p>",
      );
    else if (interfacesTab) html = interfaceTable(s);
    else if (tab === "diag")
      html = `<div class="row"><label>${tr("接口", "Interface")} <select id="iface">${ports.map((i, j) => `<option value="${j}" ${i === rdma[0] ? "selected" : ""}>${esc(i.Name)}</option>`).join("")}</select></label><small>${tr("最近快照", "Last snapshot")} · ${esc(new Date(s.Time).toLocaleString(uiLocale))}</small></div><div id="result"></div>`;
    if (interfacesTab)
      html = card(
        "view",
        tabs[tab],
        html,
        tr(ports.length + " 个接口", "Interfaces: " + ports.length),
      );
    else if (tab === "diag") {
      html =
        card(
          "diag",
          tr("接口诊断", "Interface diagnostics"),
          html.replace('<div id="result"></div>', ""),
        ) + '<div id="result"></div>';
    }
    assets.innerHTML =
      detailNav(
        tabs,
        tab,
        url,
        `<div class="buttons"><button data-scan="${d.ID}">${glyph("scan")}${tr("重新扫描", "Rescan")}</button><button data-edit="${d.ID}">${glyph("edit")}${tr("编辑", "Edit")}</button><button class="danger" data-delete="${d.ID}">${glyph("delete")}${tr("删除", "Delete")}</button></div>`,
      ) +
      `<div class="detailpage ${tab === "qos" ? "panel qosCard" : ""}">${html}</div>`;
    capacity.bindPorts(assets);
    if (interfacesTab) highlightInterface(ports, params.get("port"));
    if (tab === "performance" && live && !html) {
      assets.querySelector(".detailpage").append(live);
      live.hidden = false;
      subscription = new AbortController();
      mountLive(devices, subscription.signal);
    }
    if (tab === "network" && s) {
      const peers = new Map(
        (s.Neighbors || []).map((n) => [n.Local, n.Remote + " · " + n.Port]),
      );
      mountNetwork(assets.querySelector(".detailpage"), {
        id: d.ID,
        name: d.Name,
        request,
        interfaces: ports.map((n) => ({ ...n, peer: peers.get(n.Name) })),
        observed: s.Networks,
      });
    }
    if (tab === "qos" && s) {
      const peers = new Map(
        (s.Neighbors || []).map((n) => [n.Local, n.Remote + " · " + n.Port]),
      );
      mountQoS(assets.querySelector(".detailpage"), {
        id: d.ID,
        name: d.Name,
        server: isServer,
        request,
        interfaces: (isServer ? rdma : ports).map((i) => ({
          ...i,
          peer: peers.get(i.Name),
        })),
      });
    }
    if ($("#iface")) {
      const render = () => {
        const nic = ports[$("#iface").value];
        if (!nic) {
          $("#result").textContent = tr(
            "无可用接口",
            "No interfaces available",
          );
          return;
        }
        const stats = { ...nic.Counters, ...nic.RDMA?.Counters };
        const notes = [];
        if (/^(down|d|notconnect|xcvrAbsen)$/i.test(nic.State))
          notes.push(
            tr(
              "接口未连接，无法验证业务流量。",
              "Link down. Traffic cannot be verified.",
            ),
          );
        if (nic.RDMA)
          notes.push(
            "RDMA " + esc(nic.RDMA.State) + " · " + esc(nic.RDMA.Model),
          );
        if (!s.LLDP || s.LLDP === "unavailable")
          notes.push(tr("接线发现不可用。", "LLDP discovery is unavailable."));
        else if (!s.Neighbors?.some((n) => n.Local === nic.Name))
          notes.push(
            tr(
              "该接口暂无接线发现记录。",
              "No LLDP neighbor reported on this interface.",
            ),
          );
        const pairs = Object.entries(stats);
        $("#result").innerHTML = card(
          "chart",
          esc(nic.Name) + " · " + esc(nic.State),
          (notes.length ? "<p>" + notes.join("　") + "</p>" : "") +
            (pairs.length
              ? table(
                  [
                    tr("计数器", "Counter"),
                    tr("累计值", "Cumulative value"),
                    tr("可用性", "Availability"),
                  ],
                  pairs.map(([k, v]) => [
                    esc(k),
                    v == null ? "—" : esc(v),
                    v == null
                      ? tr("缺失", "Missing")
                      : tr("已读取", "Available"),
                  ]),
                )
              : tr(
                  "<p>此驱动未提供该接口的计数器。</p>",
                  "<p>This driver does not report counters for this interface.</p>",
                )),
          tr(pairs.length + " 项计数器", "Counters: " + pairs.length),
        );
      };
      $("#iface").onchange = render;
      render();
    }
  }
  function bindSelection(list) {
    const checks = [...assets.querySelectorAll("[data-select]")],
      all = $("#all");
    if (!all) return;
    const selected = () =>
      checks.filter((el) => el.checked).map((el) => Number(el.dataset.select));
    const current = () => checks.filter((el) => !el.closest("tr").hidden);
    function update() {
      const n = selected().length;
      const page = current(),
        onPage = page.filter((el) => el.checked).length;
      all.checked = page.length > 0 && onPage === page.length;
      all.indeterminate = onPage > 0 && onPage < page.length;
      $("#selection").textContent =
        tr("已选 ", "Selected ") + n + " / " + list.length;
      $("#batch").disabled = !n;
    }
    all.closest("gr-pages").addEventListener("pagechange", update);
    all.onchange = () => {
      current().forEach((el) => (el.checked = all.checked));
      update();
    };
    checks.forEach((el) => (el.onchange = update));
    $("#batch").onclick = async () => {
      const ids = selected(),
        fail = [];
      assets.inert = true;
      try {
        for (const [i, key] of ids.entries()) {
          $("#selection").textContent =
            `${tr("扫描中", "Scanning")} ${i + 1} / ${ids.length}`;
          try {
            await request(api + "/" + key + "/scan", "POST");
          } catch (e) {
            if (account.leaving) throw e;
            fail.push(list.find((d) => d.ID === key).Name + " · " + e.message);
          }
        }
        await load();
        popup(
          "batch",
          tr("批量扫描完成", "Batch scan complete"),
          `<p>${tr("成功", "Succeeded")} ${ids.length - fail.length} · ${tr("失败", "Failed")} ${fail.length}</p>` +
            fail.map((e) => `<p class="failure">${esc(e)}</p>`).join(""),
        );
      } catch (e) {
        error(e);
      } finally {
        assets.inert = false;
      }
    };
    update();
    return update;
  }
  const favoriteKey = "goroce.favorite." + path;
  function actionsFor(d) {
    const favorite = localStorage.getItem(favoriteKey);
    const actions = {
      scan: tr("扫描", "Scan"),
      view: tr("接口", "Interface"),
      diag: tr("诊断", "Diagnostics"),
      edit: tr("编辑", "Edit"),
    };
    const action = (key) =>
      `<button data-${key}="${d.ID}" ${key === "view" && !d.Snapshot ? "disabled" : ""}>${glyph(key)}${actions[key]}</button>`;
    return `<div class="buttons">${Object.hasOwn(actions, favorite) ? action(favorite) : ""}<button popovertarget="more-${d.ID}" data-more="${d.ID}" aria-label="${esc(d.Name)} ${tr("更多操作", "More actions")}" title="${tr("更多操作", "More actions")}">${glyph("more")}</button></div><div popover id="more-${d.ID}" class="moreMenu">${Object.keys(
      actions,
    )
      .map(
        (key) =>
          `<div class="actionItem">${action(key)}<button data-fav="${key}" aria-pressed="${key === favorite}" title="${key === favorite ? tr("取消收藏", "Unpin ") : tr("收藏到列表", "Pin ")}${actions[key]}">${glyph("star")}</button></div>`,
      )
      .join(
        "",
      )}<button class="danger" data-delete="${d.ID}">${glyph("delete")}${tr("删除", "Delete")}</button></div>`;
  }
  async function load() {
    const fresh = await request(api);
    if (signal.aborted) return;
    devices = fresh;
    render();
  }
  function render() {
    if ($("#live") && path !== "/topology") $("#live").hidden = true;
    neighborIndex = new Map(devices.map((d) => [d.Name, d]));
    if (path === "/") {
      assets.innerHTML = `<div class="row panel strip"><h2>${icon(3)}${tr("接入设备", "Enrolled devices")}　${devices.length}${panelNote(tr("包括尚未确认接线的设备。", "Includes devices with unverified links."))}</h2><a href="/switches">${tr("交换机", "Switches")} <b>${devices.filter((d) => d.Driver === "sonic-ssh" || d.Driver === "fakenos").length}</b></a><a href="/servers">${tr("服务器", "Servers")} <b>${devices.filter((d) => d.Driver.startsWith("linux")).length}</b></a><a href="/topology">${icon("lldp")}${tr("接线发现 · 邻居记录", "LLDP reports")} <b>${devices.reduce((n, d) => n + (d.Snapshot?.Neighbors?.length || 0), 0)}</b></a><small>${tr("含模拟设备", "Includes simulated devices")}</small></div>`;
      return;
    }
    if (path === "/topology") {
      const scanned = devices.filter((d) => d.Snapshot);
      const servers = scanned.filter((d) => d.Driver.startsWith("linux"));
      const steps = discovered
        ? `<div class="row panel strip"><h2>${icon("lldp")}${tr("接线发现", "Cable discovery")}${panelNote(tr("改线后先扫描两端，再重新计算。", "Rescan both ends before recalculating."))}</h2><a href="/servers">${icon(2)} ① ${tr("服务器扫描", "Servers scanned")} <b>${servers.length}</b></a><a href="/switches">${icon(1)} ② ${tr("交换机扫描", "Switches scanned")} <b>${scanned.length - servers.length}</b></a><small>③ ${tr("物理链路", "Physical links")} ${access.length + uplinks.length}</small><small>④ ${planes.length} ${tr("个平面", "planes")} · ${rails.length} ${tr("条轨道", "rails")}</small><button id="recompute" title="${tr("根据最新扫描快照重新计算", "Recompute from current scans")}">${glyph("reload")}${tr("重新计算", "Recompute")}</button></div>`
        : "";
      assets.innerHTML = steps;
      const known = new Set();
      function addLink(a, port, b, remote) {
        known.add(JSON.stringify([a, port, b, remote]));
        known.add(JSON.stringify([b, remote, a, port]));
      }
      for (const c of access)
        addLink(c.Name, netdev(c), c.Leaf, switchPort(c.Leaf, c.LeafPort));
      for (const u of uplinks)
        addLink(
          u.Leaf,
          switchPort(u.Leaf, u.LeafPort),
          u.Spine,
          switchPort(u.Spine, u.SpinePort),
        );
      const reports = devices.flatMap((d) =>
        (d.Snapshot?.Neighbors || []).map((n) => ({
          d,
          n,
          matched: known.has(
            JSON.stringify([d.Name, n.Local, n.Remote, n.Port]),
          ),
        })),
      );
      const outside = reports.filter((r) => !r.matched).length;
      const raw = document.createElement("details");
      raw.className = "panel";
      raw.id = "neighborReports";
      const note = tr(
        `最近扫描按上报方向计数。一条接线可有两条记录。全网 ${reports.length - outside} 条与拓扑匹配，${outside} 条未匹配。`,
        `Latest reports from all devices, one per direction. ${reports.length - outside} match the topology, ${outside} unmatched.`,
      );
      raw.innerHTML = `<summary>${icon("lldp")}${tr("接线发现 · 原始邻居记录", "Raw LLDP reports")} · ${reports.length}${panelNote(note)}</summary>`;
      raw.addEventListener("toggle", () => {
        if (!raw.open || raw.querySelector("gr-pages")) return;
        raw.insertAdjacentHTML(
          "beforeend",
          table(
            english
              ? [
                  "Device",
                  "Local port",
                  "Neighbor",
                  "Remote port",
                  "Topology",
                  "Last scan",
                ]
              : [
                  "设备",
                  "本端接口",
                  "邻居",
                  "远端接口",
                  "拓扑核对",
                  "最近扫描",
                ],
            reports
              .sort((a, b) => Number(a.matched) - Number(b.matched))
              .map(({ d, n, matched }) => [
                peerLink(d.Name, n.Local),
                peerLink(d.Name, n.Local, n.Local),
                peerLink(n.Remote, n.Port),
                peerLink(n.Remote, n.Port, n.Port),
                matched ? tr("已匹配", "Matched") : tr("未匹配", "Unmatched"),
                esc(new Date(d.Snapshot.Time).toLocaleString(uiLocale)),
              ]),
          ),
        );
      });
      $("#content").append(raw);
      if (discovered)
        $("#recompute").onclick = () =>
          navigate(new URL(location.href), "refresh");
      return;
    }
    const list = devices.filter((d) => choices.includes(d.Driver));
    if (params.has("plan") && !discovered) {
      const name = params.get("plan");
      const device = isServer
        ? hosts.find((h) => h.Name === name)
        : byName.get(name);
      if (device) {
        $("#stats").hidden = true;
        $("#content").hidden = true;
        $("h1").innerHTML =
          `<a href="${path}">← ${active.title}</a> ${icon(isServer ? 2 : 1)} ${esc(name)}`;
        $("#pageDesc").textContent = tr(
          "规划详情 · 使用情况按接线清单计算，未采集实时负载",
          "Planned device · Usage is based on planned cabling. No live utilization data.",
        );
        const spec = device.Spec || plan.ServerDefaults;
        const count = isServer
          ? capacity.plannedHost(device, spec)
          : capacity.plannedSwitch(device, connections.get(name));
        const url = path + "?plan=" + encodeURIComponent(name);
        const qos = params.get("tab") === "qos";
        const network =
          isServer && ["network", "ports"].includes(params.get("tab"));
        const performance = params.get("tab") === "performance";
        assets.innerHTML =
          detailNav(
            {
              overview: tr("概览", "Overview"),
              ...(isServer ? { network: networkTab } : {}),
              qos: tr("无损参数", "Lossless settings"),
              performance: performanceTab,
            },
            performance
              ? "performance"
              : network
                ? "network"
                : qos
                  ? "qos"
                  : "overview",
            (key) => (key === "overview" ? url : url + "&tab=" + key),
            `<a class="routeLink" href="/topology?device=${encodeURIComponent(name)}">${glyph("topology")}${tr("查看拓扑", "View topology")}</a>`,
          ) +
          (network || performance
            ? '<div class="detailpage"></div>'
            : qos
              ? '<div class="detailpage panel qosCard"></div>'
              : '<div class="detailpage">' +
                capacity.diagram(
                  count,
                  isServer,
                  capacity.plannedHardware(spec),
                  { planned: true },
                ) +
                "</div>");
        if (performance) {
          const entry = list.find((item) => item.Name === name);
          const content = entry
            ? `<a href="${path}?id=${entry.ID}&tab=performance">${icon("chart")}${tr("查看同名接入设备的实时性能", "View telemetry for the enrolled device with this name")}</a>`
            : tr(
                "规划设备尚未接入，暂无实时采样。",
                "No enrolled device with this name.",
              );
          assets.querySelector(".detailpage").innerHTML = card(
            "chart",
            performanceTab,
            content,
          );
          return;
        }
        if (network)
          mountNetwork(assets.querySelector(".detailpage"), {
            name,
            request,
            interfaces: device.Connections.map((c) => ({
              Name: netdev(c),
              Bond: c.Bond,
              BondMode: c.BondMode,
              Card: c.Card,
              peer:
                "R" +
                c.Rail +
                " · " +
                c.Leaf +
                " · " +
                switchPort(c.Leaf, c.LeafPort),
            })),
          });
        else if (qos)
          mountQoS(assets.querySelector(".detailpage"), {
            name,
            server: isServer,
            request,
            interfaces: isServer
              ? count.items.flatMap((c) =>
                  c.ports.map((i) => ({ Name: i.name, peer: i.peer })),
                )
              : count.items.map((i) => ({
                  Name: i.name,
                  peer: i.ports[0].peer,
                })),
          });
        else capacity.bindPorts(assets);
        return;
      }
    }
    if (id) {
      const d = list.find((item) => item.ID === id);
      if (d) devicePage(d);
      else
        assets.innerHTML = `<a href="${path}">${tr("设备不存在，返回列表", "Device not found. Return to the list")}</a>`;
      return;
    }
    const priorSearch = $("#deviceSearch")?.value ?? params.get("q") ?? "";
    const priorPage = assets.querySelector("gr-pages")?.page ?? 0;
    assets.innerHTML =
      `<div class="panel"><div class="row"><h2>${icon(path === "/servers" ? 2 : 1)} ${tr("接入设备", "Enrolled devices")} · ${list.length}${panelNote(isServer ? tr("签发节点注册文件，查看已接入服务器的 HCA 和采集状态。", "Issue registration files and review server HCAs and scan status.") : tr("管理交换机接入，核对端口使用量与最近扫描时间。", "Manage switches and review port usage and the latest scan."))}</h2><div class="actions"><small id="selection"></small><div class="buttons"><button id="batch" disabled>${glyph("batch")}${tr("批量扫描", "Batch scan")}</button><button id="add" class="add">${glyph("add")}${isServer ? tr("签发注册文件", "Issue registration file") : tr("新增交换机", "Add switch")}</button></div></div></div>
      <div class="inventorySearch"><input id="deviceSearch" type="search" autocomplete="off" aria-label="${isServer ? tr("搜索服务器", "Search servers") : tr("搜索交换机", "Search switches")}" placeholder="${tr("搜索名称、管理地址、接口或对端", "Search name, address, interface or peer")}"><small id="searchSummary" role="status"></small></div>` +
      (list.length
        ? table(
            [
              `<input type="checkbox" id="all" aria-label="${tr("全选本页设备", "Select all devices on this page")}" title="${tr("全选本页设备", "Select all devices on this page")}">`,
              tr("设备 / 接入目标", "Device / target"),
              ...capacity.titles(isServer),
              ...(isServer ? [tr("接口", "Interface")] : []),
              tr("接线发现", "LLDP neighbors"),
              tr("上次采集", "Last scan"),
              tr("操作", "Actions"),
            ],
            list.map((d) => [
              `<input type="checkbox" data-select="${d.ID}" aria-label="${tr("选择", "Select")} ${esc(d.Name)}">`,
              `<a href="${path}?id=${d.ID}">${esc(d.Name)}</a><small>${esc(d.Target)}</small><small title="${esc(d.Driver)}">${d.Driver === "linux-managed" ? (d.Snapshot ? tr("已接管 · SSH", "Managed · SSH") : tr("已登记 · 待回连", "Registered · Awaiting SSH")) : d.Snapshot?.LLDP === "simulated" ? tr("Linux · 仿真示例", "Linux · Simulated") : esc(d.Driver)}</small>`,
              ...capacity.cells(
                capacity.observed(d.Snapshot, isServer),
                isServer,
                specs(d.Snapshot),
              ),
              ...(isServer ? [d.Snapshot?.Interfaces?.length ?? "—"] : []),
              d.Snapshot?.Neighbors?.length
                ? peerLink(d.Name, null, String(d.Snapshot.Neighbors.length))
                : (d.Snapshot?.Neighbors?.length ?? "—"),
              d.Snapshot
                ? `${esc(new Date(d.Snapshot.Time).toLocaleDateString(uiLocale))}<small>${esc(new Date(d.Snapshot.Time).toLocaleTimeString(uiLocale, { hour12: false }))}</small>`
                : tr("待扫描", "Pending scan"),
              actionsFor(d),
            ]),
          )
        : tr(
            "<p>接入后自动扫描。</p>",
            "<p>Devices are scanned automatically after enrollment.</p>",
          )) +
      "</div>";
    if (discovered && list.length) {
      const scans = list
        .filter((d) => d.Snapshot?.Interfaces)
        .map((d) => capacity.observed(d.Snapshot, isServer));
      const sum = (key) =>
        scans.length ? scans.reduce((n, c) => n + c[key], 0) : "—";
      const note = tr(
        list.length - scans.length + " 台待扫描",
        "Pending scan: " + (list.length - scans.length),
      );
      const summary = [
        [
          isServer ? tr("服务器", "Servers") : tr("交换机", "Switches"),
          list.length,
          note,
        ],
        [
          isServer
            ? tr("HCA 总数", "Total HCAs")
            : tr("端口总数", "Total ports"),
          sum("total"),
          tr("最近扫描", "Latest scan"),
        ],
        [
          tr("已使用", "Used"),
          sum("used"),
          isServer
            ? tr("至少一个端口在线", "At least one port up")
            : tr("链路在线", "Link up"),
        ],
        [
          tr("空闲", "Free"),
          sum("free"),
          scans.length
            ? tr(
                "另有 " + sum("unknown") + " 个状态未知",
                "Unknown: " + sum("unknown"),
              )
            : tr("等待采集", "Awaiting scan"),
        ],
      ];
      $("#stats").innerHTML = summary
        .map(
          ([label, n, note], i) =>
            `<article><small>${icon([isServer ? 2 : 1, isServer ? "hca" : "ports", "link", "view"][i])}${label}</small><b>${n}</b><small>${note}</small></article>`,
        )
        .join("");
    }
    if (!list.length && $(".planned")) $(".planned").open = true;
    const search = $("#deviceSearch");
    const enrolled = assets.querySelector("gr-pages"),
      planned = $(".planned gr-pages");
    const index = list.map((d) => ({
      name: d.Name.toLowerCase(),
      fields: [
        d.Name,
        d.Driver,
        d.Target,
        ...(d.Snapshot?.Interfaces || []).flatMap((i) => [
          i.Name,
          i.MAC,
          i.PCI,
          i.Bond,
          i.RDMA?.Device,
          i.RDMA?.Model,
        ]),
        ...(d.Snapshot?.Neighbors || []).flatMap((n) => [
          n.Local,
          n.Remote,
          n.Port,
        ]),
        ...(d.Snapshot?.Networks || []).flatMap((n) => n.Addresses || []),
      ]
        .join(" ")
        .toLowerCase(),
    }));
    const planIndex = planned?.rows.map((row) => ({
      name: row.cells[0].textContent.toLowerCase(),
      fields: Array.from(row.cells, (c) => c.textContent)
        .join(" ")
        .toLowerCase(),
    }));
    const updateSelection = bindSelection(list);
    const filter = () => {
      const q = search.value.trim();
      enrolled?.filter(q, index);
      planned?.filter(q, planIndex);
      const n = enrolled?.filtered.length || 0,
        m = planned?.filtered.length || 0;
      if (enrolled) {
        const keep = new Set(enrolled.filtered);
        for (const c of assets.querySelectorAll("[data-select]:checked")) {
          if (!keep.has(c.closest("tr"))) c.checked = false;
        }
        updateSelection();
      }
      $("#searchSummary").textContent = !q
        ? ""
        : n + m === 0
          ? tr("没有匹配的设备", "No matching devices")
          : tr(
              "接入设备 " +
                n +
                " · " +
                (discovered ? "发现接线 " : "规划清单 ") +
                m,
              "Enrolled " +
                n +
                " · " +
                (discovered ? "Discovered " : "Planned ") +
                m,
            );
      if (planned) {
        $("#plannedCount").textContent = q ? m + " / " + planIndex.length : "";
        if (q && !n && m) $(".planned").open = true;
      }
    };
    search.value = priorSearch;
    search.oninput = () => {
      filter();
      const url = new URL(location.href);
      if (search.value.trim()) url.searchParams.set("q", search.value.trim());
      else url.searchParams.delete("q");
      history.replaceState(history.state, "", url);
    };
    if (priorSearch) filter();
    enrolled?.show(priorPage);
    $("#add").onclick = isServer ? invite : () => edit();
  }
  assets.onclick = async (e) => {
    const b = e.target.dataset;
    if (b.more) {
      const menu = $("#more-" + b.more),
        box = e.target.getBoundingClientRect();
      menu.style.left = Math.max(0, box.right - 145) + "px";
      menu.style.top =
        Math.max(
          0,
          box.bottom + 215 > innerHeight ? box.top - 208 : box.bottom + 4,
        ) + "px";
      return;
    }
    e.target.closest(".moreMenu")?.hidePopover();
    if (b.fav) {
      if (localStorage.getItem(favoriteKey) === b.fav)
        localStorage.removeItem(favoriteKey);
      else localStorage.setItem(favoriteKey, b.fav);
      for (const el of assets.querySelectorAll("[data-more]")) {
        const item = devices.find((d) => String(d.ID) === el.dataset.more);
        el.closest("td").innerHTML = actionsFor(item);
      }
      return;
    }
    if (b.diag) {
      navigate(new URL(path + "?id=" + b.diag + "&tab=diag", location.href));
      return;
    }
    const d = devices.find(
      (item) => item.ID === Number(b.scan || b.view || b.edit || b.delete),
    );
    if (!d) return;
    if (b.scan) await scan(d.ID);
    if (b.edit) edit(d);
    if (b.view) details(d);
    if (
      b.delete &&
      confirm(
        tr("从接入清单删除 ", "Remove ") +
          d.Name +
          tr(" 及采集快照？", " and its snapshots from inventory? ") +
          (d.Driver === "linux-managed"
            ? tr(
                "请同时在节点移除带 GoRoCE-managed 标记的公钥授权。",
                "Remove the authorized key marked GoRoCE-managed from the node as well.",
              )
            : tr(
                "设备配置不会改变。",
                "The device configuration will remain unchanged.",
              )),
      )
    ) {
      try {
        await request(api + "/" + d.ID, "DELETE");
        if (id) {
          location.href = path;
          return;
        }
        await load();
      } catch (err) {
        error(err);
      }
    }
  };
  devices = initial;
  render();
  return () => {
    params = new URLSearchParams(location.search);
    render();
  };
}
