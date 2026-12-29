function changeVLANList(current, delta, add) {
  function parse(raw) {
    const ids = new Set();
    for (const part of raw.split(",")) {
      const match = /^([1-9]\d{0,3})(?:-([1-9]\d{0,3}))?$/.exec(part.trim());
      const start = Number(match?.[1]), end = Number(match?.[2] || start);
      if (!match || end < start || end > 4094) throw Error(tr("请填写 1–4094 的 VLAN 编号或范围。","Enter VLAN IDs or ranges from 1 to 4094."));
      for (let id=start;id<=end;id++) ids.add(id);
    }
    return ids;
  }
  const ids = !current.trim() || current==="none" ? new Set() : parse(current);
  for (const id of parse(delta)) add ? ids.add(id) : ids.delete(id);
  const sorted = [...ids].sort((a,b)=>a-b), ranges = [];
  for (let i=0;i<sorted.length;i++) {
    const first=sorted[i];
    while (sorted[i+1]===sorted[i]+1) i++;
    ranges.push(first===sorted[i]? first : first+"-"+sorted[i]);
  }
  if (!ranges.length) throw Error(tr("Trunk 至少保留一个 VLAN。","Keep at least one VLAN in the trunk."));
  return ranges.join(",");
}

function supportsPortApply(driver) {
  return ["nvidia-msn2010-cb2f", "cisco-93180yc-fx3", "maipu-nss5820-54xqfp", huaweiDriver, comwareDriver].includes(switchModel(driver));
}

function aggregationText(v) {
  if (!v?.LACP) return "";
  if (v.LACP === "off") return tr("关闭", "Off");
  const modes = {
    active: "Active", passive: "Passive",
    static: tr("静态聚合", "Static"), manual: tr("手工聚合", "Manual"),
    lacp: "LACP", "lacp-static": "LACP Static", "lacp-dynamic": "LACP Dynamic",
  };
  const group = v.Aggregate || (["manual", "lacp", "lacp-static", "lacp-dynamic"].includes(v.LACP) ? "Eth-Trunk" : "Po");
  return modes[v.LACP] ? `${modes[v.LACP]} · ${group}${v.Group ?? 0}` : "";
}

function portVLANText(v, pvidSeparator = " · ") {
  if (!v?.Mode) return "";
  if (v.Mode === "access" && v.Allowed) return `Access · ${v.VLANs} · ${tr("允许", "Allowed")} ${v.Allowed}`;
  if (v.Mode === "routed") return tr("三层接口", "Routed port");
  if (v.Mode === "member") return tr("聚合成员", "Aggregate member");
  if (v.Mode === "hybrid" && v.Tagged)
    return `Hybrid · Tagged ${v.Tagged} · Untagged ${v.Untagged}${pvidSeparator}PVID ${v.PVID}`;
  const mode = { access:"Access", trunk:"Trunk", hybrid:"Hybrid" }[v.Mode];
  return mode ? `${mode} · ${v.VLANs}${v.PVID ? pvidSeparator + "PVID " + v.PVID : ""}` : "";
}
function switchPortText(v, pvidSeparator) {
  return [
    { on: tr("开启", "On"), off: tr("关闭", "Off"), rx: tr("仅接收", "Receive only"), tx: tr("仅发送", "Transmit only") }[v?.LLDP] || "",
    aggregationText(v),
    portVLANText(v, pvidSeparator),
  ];
}
function switchChangeText(c) {
  return Object.keys(c.SwitchAfter)
    .map((name) => {
      const format = (v) =>
        switchPortText(v)
          .map((x, i) => ["LLDP ", "LACP ", "VLAN "][i] + x)
          .join(" · ");
      return `<b>${esc(name)}</b> ${esc(format(c.SwitchBefore[name]))}<br>→ ${esc(format(c.SwitchAfter[name]))}`;
    })
    .join("<br>");
}
function portActionsHTML(name, index, features) {
  const id = "port-actions-" + index, label = tr("更多操作", "More actions");
  const symbols = { lldp:"lldp", lacp:"link", vlan:"topology" };
  return `<div class="portActions">
    <button data-port-shortcut hidden disabled></button>
    <button data-port-more popovertarget="${id}" aria-label="${esc(name)} ${label}" title="${label}" disabled>${glyph("more")}</button>
    <div popover class="moreMenu" id="${id}">
      ${features.map(k => `<div class="actionItem">
        <button data-edit-port="${k}" disabled>${glyph(symbols[k])}${k.toUpperCase()}</button>
        <button data-pin-port="${k}">${glyph("star")}</button></div>`).join("")}
    </div>
  </div>`;
}

function mountSwitchPorts(root, d, request, popup, modal, lab) {
  const pages = root.querySelector("gr-pages"), rows = pages.rows;
  const names = d.Snapshot.Interfaces.map(i => i.Name);
  const allowed = permission => currentUser.Permissions.some(p => p === "admin" || p === permission);
  const canEdit = !readOnlyPorts(d) && allowed("network");
  const hardware = supportsPortApply(d.Driver) || d.Driver === e550Driver;
  const features = portFeatures(d);
  const pvidCapable = [comwareDriver,huaweiDriver,"maipu-nss5820-54xqfp","cisco-93180yc-fx3"].includes(switchModel(d.Driver));
  const stateText = (v, pvidSeparator) => switchPortText(v?.Mode === "trunk" && pvidCapable ? {...v,PVID:v.PVID||1} : v, pvidSeparator);
  const favoriteKey = "goroce.favorite.switchPort";
  let favorite = localStorage.getItem(favoriteKey);
  function renderFavorite() {
    for (const row of rows) {
      const shortcut = row.querySelector("[data-port-shortcut]");
      shortcut.hidden = !features.includes(favorite);
      shortcut.textContent = shortcut.hidden ? "" : favorite.toUpperCase();
      for (const star of row.querySelectorAll("[data-pin-port]")) {
        const key = star.dataset.pinPort, active = key === favorite;
        const title = (active ? tr("取消收藏 ", "Unpin ") : tr("收藏到列表 ", "Pin ")) + key.toUpperCase();
        star.title = title;
        star.setAttribute("aria-label", title);
        star.setAttribute("aria-pressed", String(active));
      }
    }
  }
  const toolbar = document.createElement("div");
  toolbar.className = "row switchPorts";
  toolbar.innerHTML = `<div class="buttons">
    ${features.map(k => `<button data-configure="${k}" disabled>${glyph("tune")}${canEdit ? tr("配置 ", "Configure ") : tr("查看 ", "View ")}${k.toUpperCase()}</button>`).join("")}
    <button data-page-pick>${tr("选择本页", "Select page")}</button>
    <button data-clear-pick>${tr("清空选择", "Clear selection")}</button>
    <button data-stage hidden>${glyph("preview")}${tr("生成仿真变更", "Preview lab change")}</button></div><small role="status"></small>`;
  pages.before(toolbar);
  const stage = toolbar.querySelector("[data-stage]"), status = toolbar.querySelector("[role=status]");
  const boxes = rows.map(row => row.querySelector("[data-pick-port]"));
  const base = `/api/v1/devices/${d.ID}/ports`, endpoint = base + "?name=" + encodeURIComponent(d.Name);
  let policy, observed = new Map(), busy = false;
  const selected = () => names.filter((_, i) => boxes[i].checked);
  const canRead = hardware && allowed("scan");
  const simulator = lab && d.Driver === "fakenos";
  function message(text, bad = false) {
    status.textContent = text;
    status.classList.toggle("failure", bad);
  }
  function selection() {
    const ports = selected();
    for (const b of toolbar.querySelectorAll("[data-configure]"))
      b.disabled = busy || !policy || !ports.length || !(canEdit || canRead);
    stage.hidden = !canEdit || !ports.length || !ports.every(p => observed.get(p)?.Plane === "A" && observed.get(p)?.Switch);
    stage.disabled = busy || !policy || !ports.every(p => policy.Ports[p]);
    const note = !canEdit ? tr("只读", "Read only")
      : hardware ? tr("LLDP、LACP 和 VLAN 可分别回读、预览和下发。", "Read, preview and apply LLDP, LACP or VLAN separately.")
      : observed.size ? tr("上行为仿真回读，下行为已保存目标", "Lab reading above saved target")
      : tr("仅保存目标，不下发真机", "Targets only. No hardware writes.");
    message(tr(`已选 ${ports.length} 个端口`, `Selected ${ports.length} ports`) + " · " + note);
  }
  pages.addEventListener("interfacefilter", () => {
    const matches = new Set(pages.filtered);
    boxes.forEach((box, i) => {
      if (!matches.has(rows[i])) box.checked = false;
    });
    if (policy) selection();
  });
  function render() {
    rows.forEach((row,i) => {
      const name = names[i], current = stateText(observed.get(name)?.Switch, "\n"), target = switchPortText(policy.Ports[name], "\n");
      row.querySelectorAll("[data-port-value]").forEach((cell,j) => {
        cell.textContent = current[j] || "—";
        if (!target[j]) return;
        const note = document.createElement("small");
        note.textContent = tr("目标 ", "Target ") + target[j];
        const actual = observed.get(name)?.Switch, goal = policy.Ports[name];
        const match = j === 1 ? actual?.LACP === goal.LACP && (actual?.Group || 0) === (goal.Group || 0)
          : j === 2 ? actual?.Mode === goal.Mode && actual?.VLANs === goal.VLANs && (!goal.PVID || (actual.PVID||1) === goal.PVID) : current[j] === target[j];
        note.className = match ? "portMatch" : "portTarget";
        cell.append(note);
      });
      for (const b of row.querySelectorAll("[data-edit-port],[data-port-more],[data-port-shortcut]"))
        b.disabled = busy || !(canEdit || canRead);
    });
    root.dispatchEvent(new Event("portvalues"));
    selection();
  }
  function observe(feature, ports, data) {
    for (const name of ports) {
      const state = { ...observed.get(name)?.Switch };
      if (feature === "lldp") {
        delete state.LLDP;
        if (data?.Global === false) state.LLDP = "off";
      } else if (feature === "lacp") { delete state.LACP; delete state.Group; delete state.Aggregate; }
      else { delete state.Mode; delete state.VLANs; delete state.PVID; delete state.Allowed; delete state.Tagged; delete state.Untagged; delete state.ReadOnly; }
      if (feature === "lacp" && data?.MemberVLANs?.[name]) {
        for (const key of ["Mode","VLANs","PVID","Allowed","Tagged","Untagged","ReadOnly"]) delete state[key];
        Object.assign(state, data.MemberVLANs[name]);
      }
      Object.assign(state, data?.Ports?.[name]);
      observed.set(name, { Switch: state });
    }
    render();
  }
  async function apply(feature, ports, options) {
    const url = base + "/" + feature + "/apply";
    const body = { DeviceRevision: d.Revision, Revision: policy.Revision, Ports: ports, ...options };
    const review = createSwitchCommandDialog(tr("下发 ", "Apply ") + feature.toUpperCase(), deviceLabel(d.Name));
    const index = features.indexOf(feature);
    busy = true;
    selection();
    message(tr("正在回读并生成命令…", "Reading settings and preparing commands…"));
    let text, failed = false;
    try {
      const plan = await request(url, "POST", body);
      if (!root.isConnected) return;
      observe(feature, ports, plan);
      const enableGlobal = feature === "lldp" && plan.Global === false && ports.some(name=>policy.Ports[name]?.LLDP==="on");
      const diff = ports.map(name => {
        const before = plan.Ports?.[name], target = { ...policy.Ports[name] };
        if (feature === "vlan" && target.Mode === "trunk" && !target.PVID) target.PVID = before?.PVID;
        return name + "   " + (stateText(before)[index] || "—") + " → " + stateText(target)[index];
      });
      if (enableGlobal) diff.unshift(tr("全局 LLDP   关闭 → 开启", "Global LLDP   Off → On"));
      if (feature === "lacp" && switchModel(d.Driver) === "nvidia-msn2010-cb2f" && plan.Global === false)
        diff.unshift(body.EnableLACP ? tr("全局 LACP   关闭 → 开启（整台交换机）","Global LACP   Off → On (switch-wide)") : tr("全局 LACP 已关闭。本次只配置成员，不会开启协议协商。","Global LACP is off. This changes membership without enabling negotiation."));
      if (plan.GroupVLAN) diff.unshift(tr("聚合口 VLAN","Aggregate VLAN") + " · " + portVLANText(plan.GroupVLAN));
      review.output.textContent = [...diff, "", ...(plan.Commands || [])].join("\n");
      if (!plan.Commands?.length) {
        text = tr("回读与目标一致，无需下发。", "The switch already matches the saved target.");
        review.progress(text);
        return;
      }
      const warning = body.EnableLACP && plan.Global === false
        ? tr("将开启整台交换机的 LACP，其他已配置的聚合组也可能开始协商。", "Enabling LACP switch-wide may start negotiation on other groups.")
        : body.MigrateVLAN
        ? tr("迁移实时 VLAN，按设备要求清理独立配置。核验后清除所选物理口的 VLAN 目标，移出成员时 VLAN 保留在聚合口。", "Move live VLANs to the group and reset standalone settings as required. Verification clears physical VLAN targets. Removing members keeps the group VLAN.")
        : enableGlobal
        ? tr("将开启整台交换机的 LLDP，并开启所选端口的收发。其他端口也可能按现有配置开始收发 LLDP 报文。", "This enables LLDP switch-wide and enables both directions on the selected ports. Other ports may also start advertising or receiving LLDP under their current settings.")
        : feature === "lldp"
        ? tr("仅修改所选端口的 LLDP 收发状态。关闭后邻居可能暂时保留。", "Only selected ports change. Neighbors can remain until they expire.")
        : feature === "lacp"
        ? tr("加入、切换或移出聚合组可能中断流量，请确认对端配置一致。移出成员会保留逻辑聚合接口。", "Membership changes may interrupt traffic. Check the peer configuration. Removing a member keeps the logical aggregate.")
        : tr("VLAN 变更可能中断业务或管理连接。Trunk 允许列表将替换为目标列表。请确认目标 VLAN 已创建，端口已排空。", "VLAN changes may interrupt traffic or management access. The target replaces the trunk allowed list. Verify that the VLANs exist and the ports are drained.");
      const extra = body.MigrateVLAN && body.EnableLACP ? tr("将迁移 VLAN 并清除物理口 VLAN 目标。"," VLANs will move to the group and physical VLAN targets will be cleared.") : "";
      if (!await review.confirm(warning + extra + tr("仅修改运行配置，中断时可能部分生效。", " Running configuration may be partially updated if interrupted.")) || !root.isConnected) {
        text = tr("已取消，未下发。", "Cancelled without applying.");
        return;
      }
      review.progress(tr("正在下发并回读…", "Applying and verifying…"));
      const verified = await request(url, "POST", { ...body, Confirm:true, Digest:plan.Digest });
      if (verified.State === "queued") {
        account.trackTask(verified, (msg, bad) => {
          if (root.isConnected) message(msg, bad);
          if (bad) review.failure(msg);
          else review.progress(msg);
        }, async result => {
          if (!root.isConnected || d.Revision > result.DeviceRevision) return;
          d.Revision = result.DeviceRevision;
          if (result.Revision) policy = await request(endpoint);
          observe(feature, ports, result);
        });
        text = tr("已提交任务 #", "Submitted task #") + verified.ID;
        return;
      }
      if (verified.DeviceRevision) d.Revision = verified.DeviceRevision;
      observe(feature, ports, verified);
      text = (enableGlobal ? tr("已回读确认全局 LLDP 和所选端口收发均已开启。", "Verified global LLDP and both directions on the selected ports.")
        : tr("已回读确认所选端口配置。", "Verified the selected ports.")) +
        (feature === "lldp" ? tr("邻居信息在下次扫描时更新。", " Neighbors refresh on the next scan.") : "");
      review.progress(text);
    } catch (err) {
      failed = true;
      observe(feature, ports, null);
      text = err.message;
      review.failure(text);
    } finally {
      busy = false;
      render();
      if (text) message(text, failed);
    }
  }
  function edit(feature, ports) {
    if (!policy || busy || !ports.length) return;
    const label = feature.toUpperCase(), index = features.indexOf(feature);
    const read = canRead || simulator;
    const write = canRead && canEdit && allowed("apply");
    const saved = name => policy.Ports[name];
    const actual = name => observed.get(name)?.Switch;
    const value = (source, name) => (source===actual ? stateText : switchPortText)(source(name))[index];
    const hasTarget = ports.some(name => value(saved, name));
    const legacyLACP = feature === "lacp" && d.Driver === huaweiDriver &&
      ports.some(name => saved(name)?.LACP?.startsWith("lacp-"));
    const describe = source => ports.map(name => name + " " + (value(source, name) || "—")).join(" · ");
    const mixed = source => new Set(ports.map(name => value(source, name))).size > 1;
    const pick = `<option value="">${tr("请选择", "Select")}</option>`;
    const off = `<option value="off">${tr("关闭", "Off")}</option>`;
    const migrate = write && feature === "lacp" && supportsPortApply(d.Driver);
    const globalLACP = write && feature === "lacp" && switchModel(d.Driver) === "nvidia-msn2010-cb2f";
    let enabled, memberVLANs;
    const fields = {
      lldp: `<label>LLDP<select name="LLDP" required>${pick}<option value="on">${tr("开启收发", "Transmit and receive")}</option>${off}</select></label>`,
      lacp: `<div class="portPair"><label>LACP<select name="LACP" required>${pick}${d.Driver===huaweiDriver ? '<option value="lacp">LACP</option>' : '<option value="active">Active</option><option value="passive">Passive</option>'}${off}</select></label>
        <label hidden>${tr("聚合组编号", "Port-channel ID")}<input name="Group" type="number" min="1" max="4096" required></label></div>
        ${migrate ? `<label class="lacpOption" hidden><input type="checkbox" name="MigrateVLAN">${tr("将成员 VLAN 和 PVID 迁移到聚合口（仅 DOWN 口）","Move member VLANs and PVID to the aggregate (down ports only)")}</label>` : ""}
        ${globalLACP ? `<label class="lacpOption" hidden><input type="checkbox" name="EnableLACP">${tr("同时开启整台交换机的 LACP","Also enable LACP switch-wide")}</label>` : ""}`,
      vlan: `<div class="portPair"><label>${tr("VLAN 模式", "VLAN mode")}<select name="Mode" required>${pick}<option value="access">Access</option><option value="trunk">Trunk</option></select></label>
        <label hidden><span></span><input name="VLANs" maxlength="512" required></label>
        ${pvidCapable ? `<label hidden>Trunk PVID<input name="PVID" type="number" min="1" max="4094" placeholder="${tr("保留当前值","Keep current")}"></label>` : ""}</div>
        <div class="portPair" data-vlan-edit hidden><label>${tr("增删 VLAN","Add or remove VLANs")}<input name="Delta" maxlength="512" placeholder="10,20-25"></label>
        <div class="buttons"><button type="button" data-include>${tr("加入列表","Add")}</button><button type="button" data-exclude>${tr("移出列表","Remove")}</button></div></div>`,
    };
    const hints = {
      lldp: tr("关闭仅作用于所选端口。", "Disabling LLDP affects only the selected ports."),
      lacp: d.Driver === huaweiDriver
        ? tr("此型号使用 mode lacp。已有 Access 或 Trunk 配置时可勾选迁移，系统不会清除其他配置。", "This model uses mode lacp. Select migration to preserve access or trunk VLANs. Other settings are never cleared.")
        : simulator ? tr("同组至少需要两个端口，模式和 VLAN 须一致。", "Select at least two members with matching LACP mode and VLAN settings.")
        : tr("同组成员的模式和 VLAN 须一致，关闭可移出聚合组。", "Use matching mode and VLANs within a group. Off removes membership."),
      vlan: tr("Access 填写一个 VLAN，Trunk 填写允许列表，例如 120,130-135。", "Enter one access VLAN or an allowed trunk list such as 120,130-135.") + (pvidCapable ? tr(" PVID 留空保留原值，填 1 恢复默认。"," Leave PVID blank to preserve it, or enter 1 to reset." ) : ""),
    };
    popup("tune", tr("端口配置 · ", "Port settings · ") + label,
      `<form id="portEditor" data-feature="${feature}">
        <div class="portNames"><strong>${esc(deviceLabel(d.Name))}</strong> · ${esc(ports.join(", "))}</div>
        <div class="portReading" role="status"></div>
        <button type="button" data-retry hidden>${tr("重新读取", "Retry read")}</button>
        ${read && hasTarget ? `<div class="portSaved">${tr("已保存目标", "Saved target")} · ${esc(describe(saved))}
          ${legacyLACP ? tr("（旧目标不适用，请重新选择 LACP）"," (Unsupported target. Select LACP again.)") : ""}
          ${canEdit && !legacyLACP && !mixed(saved) ? `<button type="button" data-use-target>${tr("填入目标", "Use target")}</button>` : ""}</div>` : ""}
        ${canEdit ? fields[feature] : ""}
        <small>${canEdit ? hints[feature] + " " : ""}${write ? tr("下发前将预览命令并要求确认。", "Review and confirm commands before applying.") : tr("此处不下发真机。", "No hardware changes here.")}</small>
        ${write ? `<button type="button" data-reset-port>${feature==="vlan" ? tr("恢复 Access VLAN 1","Reset to access VLAN 1") : feature==="lldp" ? tr("关闭端口 LLDP","Disable LLDP") : tr("移出聚合组","Remove from group")}</button>` : ""}
        <div class="failure" role="alert"></div>
        <div class="actions">
        ${canEdit ? `<button class="danger" type="button" data-remove>${tr("清除目标", "Clear target")}</button>` : ""}
        <button type="button" data-cancel>${tr("取消", "Cancel")}</button>
        ${canEdit ? `<button type="submit">${tr("保存目标", "Save target")}</button>` : ""}
        ${write ? `<button class="add" type="submit" data-apply-${feature}>${tr("保存并预览下发", "Save and preview")}</button>` : ""}
        </div></form>`);
    const form = modal.querySelector("#portEditor"), f = form.elements;
    const preview = form.querySelector(".add"), remove = form.querySelector("[data-remove]");
    form.querySelector("[data-cancel]").onclick = () => modal.close();
    const current = form.querySelector(".portReading");
    const retry = form.querySelector("[data-retry]"), useTarget = form.querySelector("[data-use-target]");
    let ready = !read, applicable = false;
    function sync() {
      if (f.LLDP) f.LLDP.disabled = !ready;
      if (f.LACP) f.LACP.disabled = !ready;
      if (f.Mode) f.Mode.disabled = !ready;
      if (f.Group) f.Group.disabled = f.Group.parentNode.hidden = !ready || !["active","passive","lacp"].includes(f.LACP.value);
      for (const field of [f.MigrateVLAN, f.EnableLACP]) {
        if (!field) continue;
        const hidden = f.Group.disabled || (field === f.EnableLACP && enabled !== false) ||
          (field === f.MigrateVLAN && ports.some(name => actual(name)?.LACP !== "off"));
        if (!hidden && field.disabled && field === f.MigrateVLAN && memberVLANs)
          field.checked = ports.every(name => ["access","trunk"].includes(memberVLANs[name]?.Mode)) &&
            ports.some(name => d.Driver === huaweiDriver || memberVLANs[name].Mode === "trunk" || memberVLANs[name].VLANs !== "1");
        field.disabled = field.parentNode.hidden = hidden;
        if (hidden) field.checked = false;
      }
      if (f.VLANs) {
        f.VLANs.disabled = f.VLANs.parentNode.hidden = !ready || !f.Mode.value;
        const trunk = f.Mode.value === "trunk";
        if(f.PVID) f.PVID.disabled = f.PVID.parentNode.hidden = !ready || !trunk;
        form.querySelector("[data-vlan-edit]").hidden = !ready || !trunk;
        f.Delta.disabled = !ready || !trunk;
        f.VLANs.parentNode.querySelector("span").textContent = trunk ? tr("允许的 VLAN","Allowed VLANs") : "VLAN ID";
        f.VLANs.placeholder = trunk ? "120,130-135" : "120";
      }
      if (remove) remove.disabled = !ready || !hasTarget;
      if (useTarget) useTarget.disabled = !ready;
      for (const b of form.querySelectorAll("[type=submit]")) b.disabled = !ready;
      if (preview) {
        preview.disabled = !ready || !applicable || (feature==="lldp" && !f.LLDP.value);
        form.querySelector("[data-reset-port]").disabled = !ready || !applicable;
      }
    }
    function populate(source) {
      const shared = mixed(source) ? null : source(ports[0]);
      for (const key of ["LLDP","LACP","Group","Mode","VLANs","PVID"]) {
        const field = f.namedItem(key);
        if (!field) continue;
        const v = shared?.[key] || (key==="PVID" && shared?.Mode==="trunk" && source===actual ? 1 : "");
        // Keep receive-only LLDP and non-editable aggregation modes in
        // the reading. They must never default to an editable target.
        field.value = v;
        if (field.selectedIndex === -1) field.value = "";
      }
      sync();
    }
    form.onchange = sync;
    const reset = form.querySelector("[data-reset-port]");
    if (reset) reset.onclick = () => {
      if (feature==="vlan") {
        f.Mode.value="access";
        f.VLANs.value="1";
        if (f.PVID) f.PVID.value="";
        f.Delta.value="";
      } else f.namedItem(label).value="off";
      sync();
    };
    if (f.Delta) {
      const adjust = add => {
        const alert = form.querySelector("[role=alert]");
        try {
          f.VLANs.value = changeVLANList(f.VLANs.value, f.Delta.value, add);
          f.Delta.value="";
          alert.textContent="";
        } catch(e) { alert.textContent=e.message; }
      };
      form.querySelector("[data-include]").onclick = () => adjust(true);
      form.querySelector("[data-exclude]").onclick = () => adjust(false);
    }
    if (useTarget) useTarget.onclick = () => populate(saved);
    const active = () => form.isConnected && modal.open && root.isConnected;
    async function readCurrent() {
      ready = applicable = false;
      sync();
      retry.hidden = true;
      current.classList.remove("failure");
      current.textContent = tr("正在读取端口配置…","Reading port settings…");
      try {
        if (simulator) {
          const metrics = await request("/api/v1/performance");
          if (!active()) return;
          const samples = (metrics?.[d.Name] || []).filter(p => p.Switch);
          observed = new Map(samples.map(p => [p.Port,p]));
          render();
        } else {
          const data = await request(base + "/" + feature + "/read", "POST", { DeviceRevision:d.Revision, Ports:ports });
          if (!active()) return;
          observe(feature,ports,data);
          enabled = data.Global;
          memberVLANs = data.MemberVLANs;
          if (feature === "lldp" && typeof data.Global !== "boolean")
            throw Error(tr("无法确认全局 LLDP 状态", "Unknown global LLDP state"));
          if (feature === "lldp" && data.Global === false) {
            current.textContent = write
              ? tr("全局 LLDP 未开启。选择「开启收发」并预览，可同时开启全局 LLDP。", "Global LLDP is off. Select Transmit and receive to preview enabling it switch-wide.")
              : tr("全局 LLDP 未开启。","Global LLDP is disabled.");
            ready = applicable = true;
            // Global disablement hides the configured per-port directions.
            // Keep the effective state in the table without proposing a target.
            populate(name => data.Ports?.[name]);
            return;
          }
        }
        const missing = ports.filter(name => !value(actual,name));
        if (missing.length && !simulator)
          throw Error(tr("未读到端口配置 · ", "Missing port settings · ") + missing.join(", "));
        current.textContent = (mixed(actual) ? tr("端口配置不一致，未自动填入 · ", "Settings differ, fields left blank · ")
          : tr("当前配置 · ","Current · ")) + describe(actual);
        if (globalLACP && typeof enabled === "boolean")
          current.textContent += " · " + (enabled ? tr("全局 LACP 已开启","Global LACP enabled") : tr("全局 LACP 已关闭","Global LACP disabled"));
        if (migrate && memberVLANs) {
          const tags = ports.map(name => portVLANText(memberVLANs[name]) || "—");
          current.textContent += " · " + (new Set(tags).size === 1 ? tags[0] :
            tr("成员 VLAN 不一致","Member VLANs differ") + " · " + ports.map((name,i)=>name+" "+tags[i]).join(" · "));
        }
        if ((feature === "vlan" && ports.some(name => actual(name)?.ReadOnly)) || (feature === "lacp" && ports.some(name=>["static","manual"].includes(actual(name)?.LACP) || actual(name)?.Aggregate==="Route-Aggregation"))) {
          current.textContent += tr("（包含只读端口）", " (includes read-only ports)");
          return;
        }
        if (missing.length) current.textContent += tr("（部分端口无仿真数据）", " (some lab readings unavailable)");
        ready = applicable = true;
        populate(actual);
      } catch (e) {
        if (!active()) return;
        if (!simulator) observe(feature,ports,null);
        current.textContent = tr("端口配置读取失败 · ", "Could not read port settings · ") + e.message;
        current.classList.add("failure");
        retry.hidden = false;
      }
    }
    if (read) {
      retry.onclick = readCurrent;
      readCurrent();
    } else {
      current.textContent = hardware ? tr("缺少扫描权限，仅编辑本地目标。", "Scan permission required for live reads. Editing local targets only.")
        : tr("当前驱动不支持回读，仅编辑本地目标。", "Live reads unavailable. Editing local targets only.");
      populate(saved);
    }
    if (!canEdit) return;
    async function save(clear, submit) {
      if (busy || !ready || (submit && !applicable)) return;
      busy = true;
      form.inert = true;
      try {
        const body = { Revision:policy.Revision, Ports:ports, Clear:clear };
        if (clear) body.Feature = feature;
        else if (feature === "lldp") body.Settings = { LLDP:f.LLDP.value };
        else if (feature === "lacp") body.Settings = { LACP:f.LACP.value, Group:f.Group.disabled ? 0 : Number(f.Group.value) };
        else {
          if (!f.Delta.disabled && f.Delta.value.trim()) throw Error(tr("请先将增删项加入或移出列表。","Apply the list edit first."));
          body.Settings = { Mode:f.Mode.value, VLANs:f.VLANs.value.trim() };
          if (f.PVID && !f.PVID.disabled && f.PVID.value) body.Settings.PVID = Number(f.PVID.value);
        }
        const options = {};
        for (const key of ["MigrateVLAN","EnableLACP"]) {
          const field = f.namedItem(key);
          if (field?.checked && !field.disabled) options[key] = true;
        }
        policy = await request(endpoint, "PUT", body);
        if (form.isConnected) modal.close();
        boxes.forEach((box,i) => box.checked = ports.includes(names[i]));
        busy = false;
        render();
        if (submit) await apply(feature, ports, options);
        else message(clear ? tr("所选配置的目标已清除，设备配置未变。", "Target cleared. Device unchanged.") : tr("目标已保存，尚未下发", "Target saved. Not applied."));
      } catch (err) {
        form.querySelector("[role=alert]").textContent = err.message;
      } finally {
        busy = false;
        form.inert = false;
      }
    }
    form.onsubmit = e => { e.preventDefault(); save(false, !!preview && e.submitter === preview); };
    remove.onclick = async () => {
      if (await actionDialog({
        title: tr("清除目标 · ","Clear target · ") + label,
        subject: deviceLabel(d.Name) + " · " + ports.join(", "),
        message: tr(`只清除 ${label} 目标，其他配置和设备保持不变。`, `Clear only the ${label} target. Other settings and hardware stay unchanged.`),
        action: tr("确认清除", "Clear target"),
      })) save(true,false);
    };
  }
  rows.forEach((row,i) => {
    boxes[i].onchange = selection;
    const more = row.querySelector("[data-port-more]"), menu = row.querySelector(".moreMenu");
    menu.ontoggle = () => {
      if (!menu.matches(":popover-open")) return;
      const box = more.getBoundingClientRect();
      menu.style.left = Math.max(4, Math.min(box.right, innerWidth - 4) - menu.offsetWidth) + "px";
      menu.style.top = Math.max(4, box.bottom + menu.offsetHeight + 8 > innerHeight
        ? box.top - menu.offsetHeight - 4 : box.bottom + 4) + "px";
    };
    row.querySelector("[data-port-shortcut]").onclick = () => edit(favorite,[names[i]]);
    menu.onclick = event => {
      const b = event.target.closest("button");
      if (!b) return;
      menu.hidePopover();
      more.focus({preventScroll:true});
      if (b.dataset.pinPort) {
        favorite = b.dataset.pinPort === favorite ? null : b.dataset.pinPort;
        if (favorite) localStorage.setItem(favoriteKey, favorite);
        else localStorage.removeItem(favoriteKey);
        renderFavorite();
      } else if (b.dataset.editPort) edit(b.dataset.editPort,[names[i]]);
    };
  });
  renderFavorite();
  for (const b of toolbar.querySelectorAll("[data-configure]")) b.onclick = () => edit(b.dataset.configure,selected());
  toolbar.querySelector("[data-page-pick]").onclick = () => {
    rows.forEach((row, i) => {
      if (!row.hidden) boxes[i].checked = true;
    });
    selection();
  };
  toolbar.querySelector("[data-clear-pick]").onclick = () => {
    boxes.forEach((box) => (box.checked = false));
    selection();
  };
  stage.onclick = async () => {
    const ports = selected();
    busy = true;
    selection();
    let failure;
    try {
      const c = await request("/api/v1/lab/ports/preview", "POST", {
        Action: "plan",
        Name: d.Name,
        SwitchID: d.ID,
        Revision: policy.Revision,
        Ports: ports,
      });
      popup(
        "preview",
        tr("交换机端口变更", "Switch port change") + " #" + c.ID,
        `<p>${c.State === "no-op" ? tr("回读与目标一致，无需变更", "Already matches the target") : tr("待审批，请到实时性能页审核并执行。", "Pending approval. Review and apply in Live performance.")}</p><div class="portDiff">${switchChangeText(c)}</div><a href="/switches?id=${d.ID}&tab=performance">${tr("查看仿真变更", "View lab changes")} →</a>`,
      );
    } catch (e) {
      failure = e.message;
    } finally {
      busy = false;
      selection();
      if (failure) message(failure, true);
    }
  };
  async function load() {
    try {
      const metrics =
        simulator
          ? request("/api/v1/performance").catch(() => null)
          : null;
      policy = await request(endpoint);
      const sample = simulator ? (await metrics)?.[d.Name] || [] : d.Snapshot.Interfaces.map(i => ({ Port:i.Name, Switch:i.Switch }));
      observed = new Map(
        sample.filter((p) => p.Switch).map((p) => [p.Port, p]),
      );
      render();
    } catch (e) {
      message(e.message, true);
    }
  }
  load();
}
