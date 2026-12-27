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
    `<form class="network panel">
 <div class="row"><h2>${icon("hca")}${tr("网卡、VLAN 与 IP 地址", "NICs, VLANs and IP addresses")}${panelNote(tr("无损网卡或 Bond 必须使用 VLAN，普通接口可留空。每个 VLAN 单独一行，多个地址用逗号分隔，需包含前缀长度。", "Lossless NICs and bonds require a VLAN. Other NICs can be untagged. Use one row per VLAN and separate addresses with commas. Include a prefix length for each address."))}</h2><small class="netCounts"></small></div>
 <div class="netRows"></div>
 <div class="row netSave"><div class="buttons"><button type="submit" class="add" disabled>${glyph("save")}${tr("保存网络目标", "Save network settings")}</button><button type="button" class="reread">${glyph("reload")}${tr("重新读取", "Reload")}</button></div><small role="status">${tr("读取中…", "Loading…")}</small></div>
 <small>${tr("保存仅更新本地目标，Bond 变更须另行执行。留空的状态和 MTU 保持不变。移除只清除已保存的目标。", "Saving only updates local targets. Apply bond changes separately. Blank status and MTU fields keep their current values. Removing a row only deletes the saved target.")}</small></form>
 ${id ? `<div class="panel netObserved"><div class="row"><h2>${icon("scan")}${tr("最近扫描的网络配置", "Last observed network configuration")}${panelNote(tr("对照已保存的目标，检查节点当前的地址、MTU 和链路状态。", "Compare observed addresses, MTU and link state with saved targets."))}</h2></div><div class="netActual"></div></div>` : ""}`,
  );
  const form = root.querySelector("form.network"),
    rows = form.querySelector(".netRows"),
    submit = form.querySelector('[type="submit"]');
  let revision = 0;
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
        MTU: Number(val("MTU")),
        Up: val("Up") === "" ? null : val("Up") === "up",
        Addresses: addresses(val("Addresses")),
      };
    });
  }
  function update() {
    const links = data();
    form.querySelector(".netCounts").textContent =
      `${parents.size}${tr(" 个接口", " interfaces")} · ${new Set(links.map((l) => l.VLAN).filter(Boolean)).size}${tr(" 个 VLAN", " VLANs")} · ${links.reduce((n, l) => n + l.Addresses.length, 0)}${tr(" 个地址", " IP addresses")}`;
    form.dataset.dirty = "1";
    status(tr("有未保存的修改", "Unsaved changes"));
  }
  function add(group, item = {}) {
    const line = document.createElement("div");
    line.className = "netLine";
    line.innerHTML = `<label>VLAN ID<input name="VLAN" type="number" min="1" max="4094" placeholder="${tr("不打标签", "Untagged")}"></label>
   <label>${tr("管理状态", "Admin state")}<select name="Up"><option value="">${tr("保持不变", "Unchanged")}</option><option value="up">${tr("启用", "Enabled")}</option><option value="down">${tr("禁用", "Disabled")}</option></select></label>
   <label>MTU<input name="MTU" type="number" min="68" max="65535" placeholder="${tr("保持不变", "Unchanged")}"></label>
   <label>${tr("IPv4 / IPv6 地址（CIDR）", "IPv4 / IPv6 addresses (CIDR)")}<input name="Addresses" placeholder="10.20.0.1/24, fd00::1/64" autocomplete="off" spellcheck="false"></label>
   <button type="button" class="removeNet">${tr("移除", "Remove")}</button>`;
    input(line, "VLAN").value = item.VLAN || "";
    input(line, "MTU").value = item.MTU || "";
    input(line, "Up").value = item.Up == null ? "" : item.Up ? "up" : "down";
    input(line, "Addresses").value = (item.Addresses || []).join(", ");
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
    rows.replaceChildren();
    for (const key of new Set([
      ...parents.keys(),
      ...links.map((l) => l.Interface),
    ])) {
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
        const row = add(group);
        input(row, "VLAN").focus();
        update();
      };
      for (const link of target) add(group, link);
      rows.append(group);
    }
    bonds?.render();
  }
  function display(policy) {
    revision = policy.Revision;
    const links = policy.Links;
    bonds?.load(policy);
    drawRows(links);
    update();
    delete form.dataset.dirty;
    status(
      revision
        ? tr("已保存 · 版本 ", "Saved · Revision ") +
            revision +
            tr(" · 请核对最近扫描", " · Check latest scan")
        : tr("尚未保存", "Not saved"),
    );
    if (id) {
      const actual = root.querySelector(".netActual");
      actual.innerHTML = !observed?.length
        ? tr(
            "没有网络配置回读。可使用支持采集的 Linux 节点重新扫描。",
            "No network settings returned. Rescan a supported Linux node.",
          )
        : table(
            [
              tr("网卡 / Bond", "NIC / bond"),
              "VLAN",
              tr("管理状态", "Admin state"),
              "MTU",
              tr("IP 地址", "IP addresses"),
              tr("目标核对", "Comparison"),
            ],
            observed.map((n) => {
              const goal = links.find(
                (l) => l.Interface === n.Interface && l.VLAN === n.VLAN,
              );
              const match =
                goal &&
                (!goal.MTU || goal.MTU === n.MTU) &&
                (goal.Up == null || goal.Up === n.Up) &&
                (goal.Addresses || []).every((a) => n.Addresses?.includes(a));
              return [
                esc(n.Interface),
                n.VLAN || tr("未打标签", "Untagged"),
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
  }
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
