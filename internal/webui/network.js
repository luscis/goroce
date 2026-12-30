function vlanIdentity(link) {
  if (!link?.VLAN) return "";
  return [link.VLANDevice, link.Alias && tr("别名 ", "Alias ") + link.Alias]
    .filter(Boolean).join(" · ");
}

// The parent of a tagged or untagged address is the Bond, not a slave NIC.
function mountNetwork(root, ctx) {
  const { id, name, request, interfaces, observed } = ctx;
  const parents = new Map();
  for (const nic of interfaces) {
    const parent = nic.Bond || nic.Name;
    if (!parents.has(parent)) parents.set(parent, []);
    parents.get(parent).push(nic);
  }
  if (!parents.size) {
    root.append(
      tr(
        "未发现网卡，请先扫描服务器。",
        "No NICs detected. Scan the server first.",
      ),
    );
    return;
  }
  const endpoint =
    "/api/v1/network?" +
    new URLSearchParams({ ...(id ? { id } : { plan: plan.Name }), name });
  root.insertAdjacentHTML(
    "beforeend",
    `${id ? `<div class="panel netObserved"><div class="row"><h2>${icon("scan")}${tr("最近扫描的网络配置", "Last observed network configuration")}${panelNote(tr("对照已保存的目标，检查节点当前的地址、MTU 和链路状态。", "Compare observed addresses, MTU and link state with saved targets."))}</h2><small class="scanCounts"></small></div><div class="netActual"></div></div>` : ""}
 <form class="network panel">
 <div class="row"><h2>${icon("hca")}${tr("网络配置目标", "Network targets")}${panelNote(tr("VLAN 可选，留空表示不打标签。无损设置作用于物理口（PF）。每个 VLAN 单独一行，多个地址用逗号分隔，需包含前缀长度。", "Leave VLAN blank for untagged traffic. Lossless settings apply to physical functions (PFs). Use one row per VLAN and separate addresses with commas. Include a prefix length for each address."))}</h2><small class="netCounts"></small></div>
 <div class="netRows"></div>
 <div class="row netSave"><div class="buttons"><button type="submit" class="add" disabled>${glyph("save")}${tr("保存网络目标", "Save network settings")}</button><button type="button" class="reread">${glyph("reload")}${tr("重新读取", "Reload")}</button></div><small role="status">${tr("读取中…", "Loading…")}</small></div>
 <small>${tr("保存仅更新本地目标，Bond 变更须另行执行。留空的状态和 MTU 保持不变。移除只清除已保存的目标。", "Saving only updates local targets. Apply bond changes separately. Blank status and MTU fields keep their current values. Removing a row only deletes the saved target.")}</small></form>`,
  );
  if (id && ctx.device?.Snapshot?.NetworkServices)
    root.querySelector(".netActual").insertAdjacentHTML("beforebegin", networkServiceSummary(ctx.device.Snapshot));
  const form = root.querySelector("form.network"),
    rows = form.querySelector(".netRows"),
    submit = form.querySelector('[type="submit"]');
  let revision = 0;
  const scanned = new Map();
  for (const link of observed || []) {
    if (!scanned.has(link.Interface)) scanned.set(link.Interface, []);
    scanned.get(link.Interface).push(link);
  }
  // Scanned addresses include OS-managed link-local addresses. They are
  // useful for inspection, but cannot be saved as network targets.
  const initialLinks = [];
  const standalone = new Set(interfaces.filter(i => !i.Bond).map(i => i.Name));
  for (const [key, links] of scanned) {
    if (!parents.has(key)) continue;
    for (const link of links) {
      const ips = (link.Addresses || []).filter(
        (ip) => !/^(?:fe[89ab][0-9a-f]:|169\.254\.|::1?\/|127\.|0\.0\.0\.0\/)/i.test(ip),
      );
      if (link.VLAN || ips.length) initialLinks.push({ ...link, Addresses: ips });
    }
  }
  const configuredNICs = new Set(initialLinks.map(n => n.Interface));
  const unconfigured = key => standalone.has(key) && !configuredNICs.has(key);
  const status = (text, bad = false) => {
    const note = form.querySelector("[role=status]");
    note.textContent = text;
    note.classList.toggle("failure", bad);
  };
  const addresses = (v) => v.split(/[,\s，]+/).filter(Boolean);
  const input = (row, key) => row.querySelector('[name="' + key + '"]');
  function data() {
    return [...rows.querySelectorAll(".netLine")].map((row) => {
      const val = (key) => input(row, key).value;
      return {
        Interface: row.closest("fieldset").dataset.nic,
        VLAN: Number(val("VLAN")),
        VLANDevice: val("VLAN") ? val("VLANDevice").trim() : "",
        MTU: Number(val("MTU")),
        Up: val("Up") === "" ? null : val("Up") === "up",
        Addresses: addresses(val("Addresses")),
      };
    });
  }
  function counts(links) {
    const vlans = new Set(links.map((l) => l.VLAN).filter(Boolean)).size;
    const ips = links.reduce((n, l) => n + (l.Addresses?.length || 0), 0);
    return `${vlans}${tr(" 个 VLAN", " VLANs")} · ${ips}${tr(" 个地址", " IP addresses")}`;
  }
  function showCounts(links, prefilled = false) {
    form.querySelector(".netCounts").textContent =
      (prefilled ? tr("扫描预填 · 尚未保存 · ", "From scan · Not saved · ") : tr("目标 · ", "Targets · ")) + counts(links);
  }
  function update() {
    showCounts(data());
    form.dataset.dirty = "1";
    status(tr("有未保存的修改", "Unsaved changes"));
  }
  function add(group, item = {}) {
    const line = document.createElement("div");
    line.className = "netLine";
    line.innerHTML = `<label>VLAN ID<input name="VLAN" type="number" min="1" max="4094" placeholder="${tr("不打标签", "Untagged")}"></label>
   <label class="netDevice">${tr("VLAN 设备名称", "VLAN device name")}<input name="VLANDevice" autocomplete="off" spellcheck="false" title="${tr("留空使用父接口.VLAN ID，例如 bond0.120", "Leave blank for parent.VLAN ID, e.g. bond0.120")}"></label>
   <label>${tr("管理状态", "Admin state")}<select name="Up"><option value="">${tr("保持不变", "Unchanged")}</option><option value="up">${tr("启用", "Enabled")}</option><option value="down">${tr("禁用", "Disabled")}</option></select></label>
   <label>MTU<input name="MTU" type="number" min="68" max="65535" placeholder="${tr("保持不变", "Unchanged")}"></label>
   <label class="netAddresses">${tr("IPv4 / IPv6 地址（CIDR）", "IPv4 / IPv6 addresses (CIDR)")}<input name="Addresses" placeholder="10.20.0.1/24, fd00::1/64" autocomplete="off" spellcheck="false"></label>
   <button type="button" class="removeNet">${tr("移除", "Remove")}</button>
   <small class="netCurrent" hidden></small>
   <small class="netRoutes"></small>`;
    input(line, "VLAN").value = item.VLAN || "";
    input(line, "MTU").value = item.MTU || "";
    input(line, "Up").value = item.Up == null ? "" : item.Up ? "up" : "down";
    input(line, "Addresses").value = (item.Addresses || []).join(", ");
    const identity = line.querySelector(".netCurrent");
    const routes = line.querySelector(".netRoutes");
    const device = input(line, "VLANDevice");
    let editedName;
    function showDevice() {
      const tag = Number(input(line, "VLAN").value);
      const parent = group.dataset.nic;
      device.disabled = !tag;
      device.placeholder = tag ? parent + "." + tag : tr("先填写 VLAN ID", "Enter VLAN ID first");
      const initial = tag === item.VLAN ? item.VLANDevice || "" : "";
      device.value = tag ? editedName ?? initial : "";
      const name = device.value.trim() || device.placeholder;
      device.setCustomValidity(tag && name.length > 15
        ? tr("设备名称最多 15 个字符，请填写较短的名称", "Specify a device name of up to 15 characters") : "");
      const matches = (scanned.get(parent) || []).filter(n => n.VLAN === tag);
      const link = tag && matches.length === 1 ? matches[0] : null;
      identity.textContent = link && (link.Alias || (link.VLANDevice && link.VLANDevice !== name))
        ? tr("最近扫描 · ", "Last scan · ") + vlanIdentity(link) : "";
      identity.hidden = !identity.textContent;
      routes.replaceChildren();
      if (!link?.VLANDevice || !link.ConnectedRoutes?.length) return;
      routes.append(tr("直连路由（最近扫描）", "Connected routes (last scan)"));
      for (const route of link.ConnectedRoutes) {
        const code = document.createElement("code");
        code.textContent = `${route.Destination} dev ${link.VLANDevice} proto kernel scope link src ${route.Source}`;
        routes.append(code);
      }
    }
    device.oninput = () => {
      editedName = device.value;
      showDevice();
    };
    input(line, "VLAN").oninput = showDevice;
    showDevice();
    line.querySelector("button").onclick = () => {
      line.remove();
      update();
    };
    group.append(line);
    return line;
  }
  const bonds =
    id && ctx.device
      ? mountBonds(form, ctx, data, (net) => {
          drawRows(net);
          update();
        })
      : null;
  function drawRows(links) {
    if (bonds) {
      const members = bonds.members();
      parents.clear();
      for (const i of interfaces) {
        const b = members.get(i.Name);
        const key = b?.Name || i.Name;
        if (!parents.has(key)) parents.set(key, []);
        parents.get(key).push({ ...i, Bond: b?.Name, BondMode: b?.Mode });
      }
    }
    const unused = document.createElement("details");
    unused.className = "unusedNICs";
    unused.open = rows.querySelector(".unusedNICs")?.open || false;
    const summary = document.createElement("summary");
    unused.append(summary);
    let up = 0;
    rows.replaceChildren();
    const configured = new Set(links.map((l) => l.Interface));
    const keys = [...new Set([...parents.keys(), ...configured])];
    keys.sort((a, b) => Number(configured.has(b)) - Number(configured.has(a)));
    for (const key of keys) {
      const members = parents.get(key);
      const target = links.filter((l) => l.Interface === key);
      const group = document.createElement("fieldset");
      group.dataset.nic = key;
      const hint = members
        ?.map((n) =>
          [n.Bond ? n.Name + " · " + n.BondMode : "", n.Card, n.peer]
            .filter(Boolean)
            .join(" · "),
        )
        .filter(Boolean)
        .join(" / ");
      group.innerHTML = `<legend>${icon("view")}${esc(key)}</legend><div class="row"><small>${members ? esc(hint || members[0].MAC || tr("物理网卡", "Physical NIC")) : tr("接口已不存在，请移除过期目标", "Interface no longer present. Remove the obsolete target.")}</small><button class="addNet" type="button" ${members ? "" : "disabled"}>${glyph("add")}${tr("添加配置", "Add configuration")}</button></div>`;
      group.querySelector(".addNet").onclick = () => {
        if (group.parentElement === unused) {
          rows.insertBefore(group, unused);
          if (members[0].State === "up") up--;
          updateSummary();
        }
        const row = add(group);
        input(row, "VLAN").focus();
        update();
      };
      for (const link of scanned.get(key) || []) {
        // Show the baseline beside saved targets, including intentionally
        // empty ones. Never insert observed rows into an existing policy.
        if (!revision && target.some((l) => l.VLAN === link.VLAN)) continue;
        const current = document.createElement("small");
        current.className = "netCurrent";
        current.textContent = [
          tr("最近扫描", "Last scan"),
          link.VLAN ? "VLAN " + link.VLAN : tr("父接口 ", "Parent ") + key,
          vlanIdentity(link),
          link.Up == null ? "" : link.Up ? tr("启用", "Enabled") : tr("禁用", "Disabled"),
          link.MTU ? "MTU " + link.MTU : "",
          ...(link.Addresses || []),
        ].filter(Boolean).join(" · ");
        group.append(current);
      }
      for (const link of target) add(group, link);
      if (id && members?.length === 1 && !members[0].Bond && !target.length && unconfigured(key)) {
        if (members[0].State === "up") up++;
        unused.append(group);
      } else rows.append(group);
    }
    function updateSummary() {
      const count = unused.childElementCount - 1;
      summary.textContent = tr("未配置 VLAN 或 IP 的独立网卡", "Standalone NICs without VLAN or IP") +
        " · " + count + tr(" 张，链路 UP ", " NICs, links up ") + up;
      if (!count) unused.remove();
    }
    if (unused.childElementCount > 1) {
      rows.append(unused);
      updateSummary();
    }
    bonds?.render();
  }
  function display(policy) {
    revision = policy.Revision;
    const links = policy.Links;
    bonds?.load(policy);
    const prefilled = !revision && !links.length && initialLinks.length > 0;
    const displayed = prefilled ? initialLinks : links;
    drawRows(displayed);
    showCounts(displayed, prefilled);
    delete form.dataset.dirty;
    status(
      revision
        ? tr("已保存 · 版本 ", "Saved · Revision ") +
            revision +
            tr(" · 请核对最近扫描", " · Check latest scan")
        : prefilled ? tr("已按最近扫描结果预填，点击保存后才会写入控制器。", "Prefilled from the last scan. Save to set local targets.")
          : tr("尚未保存", "Not saved"),
    );
    if (id) showObserved(links);
  }
  function showObserved(links) {
    const actual = root.querySelector(".netActual");
    root.querySelector(".scanCounts").textContent = observed?.length ? counts(observed) : "";
    if (!observed?.length) {
      actual.innerHTML = tr(
        "没有网络配置回读。可使用支持采集的 Linux 节点重新扫描。",
        "No network settings returned. Rescan a supported Linux node.",
      );
      return;
    }
    const render = entries => table(
      [
        tr("网卡 / Bond", "NIC / bond"),
        "VLAN",
        tr("VLAN 设备 / 别名", "VLAN device / alias"),
        tr("管理状态", "Admin state"),
        "MTU",
        tr("IP 地址", "IP addresses"),
        tr("目标核对", "Comparison"),
      ],
      entries.sort((a, b) => rank(b) - rank(a)).map((n) => {
        const goal = links.find(
          (l) => l.Interface === n.Interface && l.VLAN === n.VLAN,
        );
        const match =
          goal &&
          (!goal.VLAN || !n.VLANDevice || (goal.VLANDevice || goal.Interface + "." + goal.VLAN) === n.VLANDevice) &&
          (!goal.MTU || goal.MTU === n.MTU) &&
          (goal.Up == null || goal.Up === n.Up) &&
          (goal.Addresses || []).every((a) => n.Addresses?.includes(a));
        return [
          esc(n.Interface),
          n.VLAN || tr("未打标签", "Untagged"),
          esc(vlanIdentity(n) || "—"),
          n.Up == null
            ? tr("未知", "Unknown")
            : n.Up
              ? tr("启用", "Enabled")
              : tr("禁用", "Disabled"),
          n.MTU || "—",
          n.Addresses?.map(esc).join("<br>") || "—",
          !goal
            ? "—"
            : match
              ? tr("匹配", "Match")
              : tr("有差异", "Mismatch"),
        ];
      }),
    );
    const targets = new Set(links.map(l => l.Interface));
    const active = [], unused = [];
    for (const n of observed) {
      (unconfigured(n.Interface) && !targets.has(n.Interface) ? unused : active).push(n);
    }
    actual.innerHTML = (active.length ? render(active) : "") + (unused.length
      ? `<details class="unusedNICs"><summary>${tr("未配置 VLAN 或 IP 的独立网卡", "Standalone NICs without VLAN or IP")} · ${unused.length}</summary>${render(unused)}</details>`
      : "");
    for (const l of links)
      if (
        observed?.length &&
        !observed.some(
          (n) => n.Interface === l.Interface && n.VLAN === l.VLAN,
        )
      ) {
        const msg = document.createElement("p");
        msg.className = "failure";
        msg.textContent = `${tr("未发现目标接口", "Target interface not found")} · ${l.Interface} · ${l.VLAN ? "VLAN " + l.VLAN : tr("未打标签", "Untagged")}`;
        actual.append(msg);
      }
  }
  function rank(n) {
    return n.Addresses?.length ? 2 : n.VLAN ? 1 : 0;
  }
  // The latest scan remains readable even if policy access is unavailable.
  if (id) showObserved([]);
  async function sync(put) {
    if (form.inert) return;
    const payload = put
      ? { Revision: revision, Links: data(), Bonds: bonds?.goals() }
      : undefined;
    form.inert = true;
    status(put ? tr("正在保存…", "Saving…") : tr("读取中…", "Loading…"));
    try {
      const policy = await request(endpoint, put ? "PUT" : "GET", payload);
      display(policy);
      submit.disabled = bonds && !bonds.allowed;
    } catch (e) {
      status(e.message, true);
    } finally {
      form.inert = false;
    }
  }
  form.oninput = update;
  form.onsubmit = (e) => {
    e.preventDefault();
    sync(true);
  };
  form.querySelector(".reread").onclick = () => sync(false);
  sync(false);
}
