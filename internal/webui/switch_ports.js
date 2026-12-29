function supportsPortApply(driver) {
  return ["nvidia-msn2010-cb2f", "cisco-93180yc-fx3", "maipu-nss5820-54xqfp", huaweiDriver].includes(switchModel(driver));
}

function switchPortText(v) {
  return [
    { on: tr("开启", "On"), off: tr("关闭", "Off"), rx: tr("仅接收", "Receive only"), tx: tr("仅发送", "Transmit only") }[v?.LLDP] || "",
    v?.Group
      ? `${v.LACP === "active" ? "Active" : "Passive"} · Po${v.Group}`
      : v?.LACP === "off"
        ? tr("关闭", "Off")
        : "",
    v?.Mode ? `${v.Mode === "trunk" ? "Trunk" : v.Mode === "hybrid" ? "Hybrid" : "Access"} · ${v.VLANs}` : "",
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
function mountSwitchPorts(root, d, request, popup, modal, lab) {
  const pages = root.querySelector("gr-pages"), rows = pages.rows;
  const names = d.Snapshot.Interfaces.map(i => i.Name);
  const allowed = permission => currentUser.Permissions.some(p => p === "admin" || p === permission);
  const canEdit = allowed("network");
  const hardware = supportsPortApply(d.Driver);
  const features = ["lldp", "lacp", "vlan"];
  const toolbar = document.createElement("div");
  toolbar.className = "row switchPorts";
  toolbar.innerHTML = `<div class="buttons">
    ${features.map(k => `<button data-configure="${k}" disabled>${glyph("tune")}${tr("配置 ", "Configure ")}${k.toUpperCase()}</button>`).join("")}
    <button data-page-pick>${tr("选择本页", "Select page")}</button>
    <button data-clear-pick>${tr("清空选择", "Clear selection")}</button>
    <button data-stage hidden>${glyph("preview")}${tr("生成仿真变更", "Preview lab change")}</button></div><small role="status"></small>`;
  pages.before(toolbar);
  const stage = toolbar.querySelector("[data-stage]"), status = toolbar.querySelector("[role=status]");
  const boxes = rows.map(row => row.querySelector("[data-pick-port]"));
  const base = `/api/v1/devices/${d.ID}/ports`, endpoint = base + "?name=" + encodeURIComponent(d.Name);
  let policy, observed = new Map(), busy = false;
  const selected = () => names.filter((_, i) => boxes[i].checked);
  const canRead = feature => hardware && feature !== "lacp" && allowed("scan");
  function message(text, bad = false) {
    status.textContent = text;
    status.classList.toggle("failure", bad);
  }
  function selection() {
    const ports = selected();
    for (const b of toolbar.querySelectorAll("[data-configure]"))
      b.disabled = busy || !policy || !ports.length || !(canEdit || canRead(b.dataset.configure));
    stage.hidden = !canEdit || !ports.length || !ports.every(p => observed.get(p)?.Plane === "A" && observed.get(p)?.Switch);
    stage.disabled = busy || !policy || !ports.every(p => policy.Ports[p]);
    const note = !canEdit ? tr("只读", "Read only")
      : hardware ? tr("LLDP、VLAN 可分别预览并下发。LACP 仅保存目标。", "Preview and apply LLDP or VLAN separately. LACP saves targets only.")
      : observed.size ? tr("上行为仿真回读，下行为已保存目标", "Lab reading above saved target")
      : tr("仅保存目标，不下发真机", "Targets only. No hardware writes.");
    message(tr(`已选 ${ports.length} 个端口`, `Selected ${ports.length} ports`) + " · " + note);
  }
  function render() {
    rows.forEach((row,i) => {
      const name = names[i], current = switchPortText(observed.get(name)?.Switch), target = switchPortText(policy.Ports[name]);
      row.querySelectorAll("[data-port-value]").forEach((cell,j) => {
        cell.textContent = current[j] || "—";
        if (!target[j]) return;
        const note = document.createElement("small");
        note.textContent = tr("目标 ", "Target ") + target[j];
        note.className = current[j] === target[j] ? "portMatch" : "portTarget";
        cell.append(note);
      });
      for (const b of row.querySelectorAll("[data-edit-port]"))
        b.disabled = busy || !(canEdit || canRead(b.dataset.editPort));
    });
    selection();
  }
  function observe(feature, ports, data) {
    for (const name of ports) {
      const state = { ...observed.get(name)?.Switch };
      if (feature === "lldp") delete state.LLDP;
      else { delete state.Mode; delete state.VLANs; }
      Object.assign(state, data?.Ports?.[name]);
      observed.set(name, { Switch: state });
    }
    render();
  }
  async function apply(feature, ports) {
    const url = base + "/" + feature + "/apply";
    const body = { DeviceRevision: d.Revision, Revision: policy.Revision, Ports: ports };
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
      const diff = ports.map(name => name + "   " + (switchPortText(plan.Ports[name])[index] || "—") + " → " + switchPortText(policy.Ports[name])[index]);
      review.output.textContent = [...diff, "", ...(plan.Commands || [])].join("\n");
      if (!plan.Commands?.length) {
        text = tr("回读与目标一致，无需下发。", "The switch already matches the saved target.");
        review.progress(text);
        return;
      }
      const warning = feature === "lldp"
        ? tr("仅开启所选端口的 LLDP 收发，保留全局设置。", "Enable LLDP on the selected ports only. Global settings stay unchanged.")
        : tr("VLAN 变更可能中断业务或管理连接。Trunk 允许列表将替换为目标列表。请确认目标 VLAN 已创建，端口已排空。", "VLAN changes may interrupt traffic or management access. The target replaces the trunk allowed list. Verify that the VLANs exist and the ports are drained.");
      if (!await review.confirm(warning + tr("仅修改运行配置，中断时可能部分生效。", " Running configuration may be partially updated if interrupted.")) || !root.isConnected) {
        text = tr("已取消，未下发。", "Cancelled without applying.");
        return;
      }
      review.progress(tr("正在下发并回读…", "Applying and verifying…"));
      observe(feature, ports, await request(url, "POST", { ...body, Confirm:true, Digest:plan.Digest }));
      text = tr("已回读确认所选端口配置。", "Verified the selected ports.") +
        (feature === "lldp" ? tr("邻居信息在下次扫描时更新。", " Neighbors refresh on the next scan.") : "");
      review.progress(text);
    } catch (err) {
      failed = true;
      observe(feature, ports, null);
      text = err.message;
      review.progress(text, true);
    } finally {
      busy = false;
      render();
      if (text) message(text, failed);
    }
  }
  function edit(feature, ports) {
    if (!policy || busy || !ports.length) return;
    const label = feature.toUpperCase(), index = features.indexOf(feature);
    const read = canRead(feature);
    const write = read && canEdit && allowed("apply");
    const common = (field, source) => {
      const values = new Set(ports.map(name => source(name)?.[field] || ""));
      return values.size === 1 ? [...values][0] : "";
    };
    const pick = `<option value="">${tr("请选择", "Select")}</option>`;
    const off = `<option value="off">${tr("关闭", "Off")}</option>`;
    const fields = {
      lldp: `<label>LLDP<select name="LLDP" required>${pick}<option value="on">${tr("开启收发", "Transmit and receive")}</option>${off}</select></label>`,
      lacp: `<div class="portPair"><label>LACP<select name="LACP" required>${pick}<option value="active">Active</option><option value="passive">Passive</option>${off}</select></label>
        <label hidden>${tr("聚合组编号", "Port-channel ID")}<input name="Group" type="number" min="1" max="4096" required></label></div>`,
      vlan: `<div class="portPair"><label>${tr("VLAN 模式", "VLAN mode")}<select name="Mode" required>${pick}<option value="access">Access</option><option value="trunk">Trunk</option></select></label>
        <label hidden><span></span><input name="VLANs" maxlength="512" required></label></div>`,
    };
    const hints = {
      lldp: write ? tr("只支持下发开启收发。关闭选项仅保存为目标。", "Only enabling LLDP can be applied. Off saves a target only.") : "",
      lacp: tr("同组至少需要两个端口，模式和 VLAN 须一致。", "Select at least two members with matching LACP mode and VLAN settings."),
      vlan: tr("Access 填写一个 VLAN，Trunk 填写允许列表，例如 120,130-135。", "Enter one access VLAN or an allowed trunk list such as 120,130-135."),
    };
    popup("tune", tr("端口配置 · ", "Port settings · ") + label,
      `<form id="portEditor" data-feature="${feature}">
        <div class="portNames"><strong>${esc(deviceLabel(d.Name))}</strong> · ${esc(ports.join(", "))}</div>
        ${read ? `<div class="portReading" role="status"></div>` : ""}
        ${canEdit ? fields[feature] : ""}
        <small>${canEdit ? hints[feature] + " " : ""}${write ? tr("下发前将预览命令并要求确认。", "Review and confirm commands before applying.") : tr("此处不下发真机。", "No hardware changes here.")}</small>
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
    let ready = false;
    function sync() {
      if (f.Group) f.Group.disabled = f.Group.parentNode.hidden = !["active","passive"].includes(f.LACP.value);
      if (f.VLANs) {
        f.VLANs.disabled = f.VLANs.parentNode.hidden = !f.Mode.value;
        const trunk = f.Mode.value === "trunk";
        f.VLANs.parentNode.querySelector("span").textContent = trunk ? tr("允许的 VLAN","Allowed VLANs") : "VLAN ID";
        f.VLANs.placeholder = trunk ? "120,130-135" : "120";
      }
      if (preview) preview.disabled = !ready || (feature === "lldp" && f.LLDP.value !== "on");
    }
    function populate(source) {
      for (const key of ["LLDP","LACP","Group","Mode","VLANs"]) {
        const field = f.namedItem(key);
        if (field && !field.value) field.value = common(key,source);
      }
      sync();
    }
    populate(name => policy.Ports[name]);
    let edited = false;
    form.oninput = () => { edited = true; };
    form.onchange = sync;
    if (read) {
      current.textContent = tr("正在读取端口配置…","Reading port settings…");
      request(base + "/" + feature + "/read", "POST", { DeviceRevision:d.Revision, Ports:ports }).then(data => {
        if (!form.isConnected || !modal.open) return;
        observe(feature,ports,data);
        const actual = name => observed.get(name)?.Switch;
        ready = (feature !== "lldp" || data.Global) && ports.every(name => switchPortText(actual(name))[index]);
        current.textContent = feature === "lldp" && !data.Global ? tr("全局 LLDP 未开启。","Global LLDP is disabled.") :
          tr("当前配置 · ","Current · ") + ports.map(name => name + " " + (switchPortText(actual(name))[index] || "—")).join(" · ");
        if (!edited && !ports.some(name => switchPortText(policy.Ports[name])[index])) populate(actual);
        sync();
      }).catch(e => { current.textContent = e.message; current.classList.add("failure"); });
    }
    if (!canEdit) return;
    remove.disabled = !ports.some(name => switchPortText(policy.Ports[name])[index]);
    async function save(clear, submit) {
      if (busy) return;
      busy = true;
      form.inert = true;
      try {
        const body = { Revision:policy.Revision, Ports:ports, Clear:clear };
        if (clear) body.Feature = feature;
        else if (feature === "lldp") body.Settings = { LLDP:f.LLDP.value };
        else if (feature === "lacp") body.Settings = { LACP:f.LACP.value, Group:f.Group.disabled ? 0 : Number(f.Group.value) };
        else body.Settings = { Mode:f.Mode.value, VLANs:f.VLANs.value.trim() };
        policy = await request(endpoint, "PUT", body);
        if (form.isConnected) modal.close();
        boxes.forEach((box,i) => box.checked = ports.includes(names[i]));
        busy = false;
        render();
        if (submit) await apply(feature, ports);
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
    for (const b of row.querySelectorAll("[data-edit-port]")) b.onclick = () => edit(b.dataset.editPort,[names[i]]);
  });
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
        lab && d.Driver === "fakenos"
          ? request("/api/v1/performance").catch(() => null)
          : null;
      policy = await request(endpoint);
      const sample = (await metrics)?.[d.Name] || [];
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
