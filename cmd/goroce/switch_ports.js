function switchPortText(v) {
  return [
    { on: tr("开启", "On"), off: tr("关闭", "Off") }[v?.LLDP] || "",
    v?.Group
      ? `${v.LACP === "active" ? "Active" : "Passive"} · Po${v.Group}`
      : v?.LACP === "off"
        ? tr("关闭", "Off")
        : "",
    v?.Mode ? `${v.Mode === "trunk" ? "Trunk" : "Access"} · ${v.VLANs}` : "",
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
  const pages = root.querySelector("gr-pages");
  const rows = pages.rows,
    names = d.Snapshot.Interfaces.map((i) => i.Name);
  const canEdit = currentUser.Permissions.some(
    (p) => p === "admin" || p === "network",
  );
  const toolbar = document.createElement("div");
  toolbar.className = "row switchPorts";
  toolbar.innerHTML = `<div class="buttons"><button class="add" data-configure disabled>${glyph("tune")}${tr("配置端口", "Configure ports")}</button>
  <button data-page-pick>${tr("选择本页", "Select page")}</button><button data-clear-pick>${tr("清空选择", "Clear selection")}</button>
  <button data-stage hidden>${glyph("preview")}${tr("生成仿真变更", "Preview lab change")}</button></div><small role="status"></small>`;
  pages.before(toolbar);
  const btn = toolbar.querySelector("[data-configure]"),
    stage = toolbar.querySelector("[data-stage]"),
    status = toolbar.querySelector("[role=status]");
  const boxes = rows.map((r) => r.querySelector("[data-pick-port]"));
  const endpoint = `/api/v1/devices/${d.ID}/ports?name=${encodeURIComponent(d.Name)}`;
  let policy,
    observed = new Map(),
    busy = false;
  const selected = () => names.filter((_, i) => boxes[i].checked);
  function message(t, bad = false) {
    status.textContent = t;
    status.classList.toggle("failure", bad);
  }
  function selection() {
    const ports = selected();
    btn.disabled = busy || !policy || !ports.length || !canEdit;
    stage.hidden =
      !canEdit ||
      !ports.length ||
      !ports.every(
        (p) => observed.get(p)?.Plane === "A" && observed.get(p)?.Switch,
      );
    stage.disabled = busy || !policy || !ports.every((p) => policy.Ports[p]);
    const note = observed.size
      ? tr("上行为仿真回读，下行为已保存目标", "Lab reading above saved target")
      : tr("仅保存目标，不下发真机", "Targets only. No hardware writes.");
    message(
      canEdit
        ? tr(`已选 ${ports.length} 个端口`, `Selected ${ports.length} ports`) +
            " · " +
            note
        : tr(
            "只读 · 配置需要网络权限",
            "Read only · Network permission required",
          ),
    );
  }
  function render() {
    rows.forEach((row, i) => {
      const name = names[i],
        current = switchPortText(observed.get(name)?.Switch),
        target = switchPortText(policy.Ports[name]);
      row.querySelectorAll("[data-port-value]").forEach((cell, j) => {
        cell.textContent = current[j] || "—";
        if (target[j]) {
          const note = document.createElement("small");
          note.textContent = tr("目标 ", "Target ") + target[j];
          note.className =
            current[j] === target[j] ? "portMatch" : "portTarget";
          cell.append(note);
        }
      });
      row.querySelector("[data-edit-port]").disabled = !canEdit;
    });
    selection();
  }
  function edit(ports) {
    if (!policy || !canEdit || busy || !ports.length) return;
    const common = (field) => {
      const values = new Set(
        ports.map((name) => policy.Ports[name]?.[field] || ""),
      );
      return values.size === 1 ? [...values][0] : "";
    };
    const keep = `<option value="">${tr("保持不变", "Keep unchanged")}</option>`;
    const off = `<option value="off">${tr("关闭", "Off")}</option>`;
    popup(
      "tune",
      tr("配置交换机端口", "Configure switch ports"),
      `<form id="portEditor">
    <div class="portNames"><strong>${esc(deviceLabel(d.Name))}</strong> · ${esc(ports.join(", "))}</div>
    <label>LLDP<select name="LLDP">${keep}<option value="on">${tr("开启收发", "Transmit and receive")}</option>${off}</select></label>
    <div class="portPair"><label>LACP<select name="LACP">${keep}<option value="active">Active</option><option value="passive">Passive</option>${off}</select></label>
    <label hidden>${tr("聚合组编号", "Port-channel ID")}<input name="Group" type="number" min="1" max="4096" placeholder="1–4096" required></label></div>
    <div class="portPair"><label>${tr("VLAN 模式", "VLAN mode")}<select name="Mode">${keep}<option value="access">Access</option><option value="trunk">Trunk</option></select></label>
    <label hidden><span></span><input name="VLANs" maxlength="512" required></label></div>
    <small>${tr("启用 LACP 时同组至少选择两个端口，VLAN 配置须一致。保存仅更新目标，仿真变更需单独审批。", "LACP requires at least two ports with matching VLAN settings. Saving updates targets only. Lab changes require approval.")}</small>
    <div class="failure" role="alert"></div>
    <div class="actions"><button class="danger" type="button" data-remove>${tr("清除目标", "Clear targets")}</button><button type="button" data-cancel>${tr("取消", "Cancel")}</button><button class="add" type="submit">${tr("保存目标", "Save targets")}</button></div></form>`,
    );
    const form = modal.querySelector("#portEditor"),
      f = form.elements,
      remove = form.querySelector("[data-remove]");
    for (const key of ["LLDP", "LACP", "Group", "Mode", "VLANs"])
      f[key].value = common(key);
    function sync() {
      f.Group.disabled = f.Group.parentNode.hidden = ![
        "active",
        "passive",
      ].includes(f.LACP.value);
      f.VLANs.disabled = f.VLANs.parentNode.hidden = !f.Mode.value;
      const trunk = f.Mode.value === "trunk";
      f.VLANs.parentNode.querySelector("span").textContent = trunk
        ? tr("允许的 VLAN", "Allowed VLANs")
        : "VLAN ID";
      f.VLANs.placeholder = trunk ? "120,130-135" : "120";
    }
    sync();
    form.onchange = sync;
    remove.hidden = !ports.some((name) => policy.Ports[name]);
    form.querySelector("[data-cancel]").onclick = () => modal.close();
    async function save(clear) {
      if (busy) return;
      busy = true;
      const submit = form.querySelector('[type="submit"]');
      remove.disabled = submit.disabled = true;
      try {
        const data = { Revision: policy.Revision, Ports: ports, Clear: clear };
        if (!clear)
          data.Settings = {
            LLDP: f.LLDP.value,
            LACP: f.LACP.value,
            Group: f.Group.disabled ? 0 : Number(f.Group.value),
            Mode: f.Mode.value,
            VLANs: f.VLANs.disabled ? "" : f.VLANs.value.trim(),
          };
        policy = await request(endpoint, "PUT", data);
        if (form.isConnected) modal.close();
        boxes.forEach((box, i) => (box.checked = ports.includes(names[i])));
        busy = false;
        render();
        message(
          clear
            ? tr(
                "已清除所选目标，设备配置未变",
                "Targets cleared. Device unchanged.",
              )
            : tr("目标已保存，尚未下发", "Targets saved. Not applied."),
        );
      } catch (e) {
        form.querySelector("[role=alert]").textContent = e.message;
      } finally {
        busy = false;
        remove.disabled = submit.disabled = false;
      }
    }
    form.onsubmit = (e) => {
      e.preventDefault();
      save(false);
    };
    remove.onclick = async () => {
      const confirmed = await actionDialog({
        title: tr("清除端口目标", "Clear port targets"),
        subject: deviceLabel(d.Name) + " · " + ports.join(", "),
        message: tr(
          "将清除所选端口的所有目标配置。",
          "All target settings for these ports will be cleared.",
        ),
        action: tr("确认清除", "Clear targets"),
      });
      if (confirmed) save(true);
    };
  }
  rows.forEach((row, i) => {
    boxes[i].onchange = selection;
    row.querySelector("[data-edit-port]").onclick = () => edit([names[i]]);
  });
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
  btn.onclick = () => edit(selected());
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
