// Plans are local expectations. Only the snapshot supplies observed NICs and LLDP.
function reviewNodePlan(device) {
  const plan = device.Plan || {};
  const nics = plan.Interfaces || [];
  const links = plan.Connections || [];
  const expected = new Map(nics.map((n) => [n.Name, n]));
  const targets = new Map(links.map((c) => [c.Local, c]));
  const snap = device.Snapshot?.BeforeJoin ? null : device.Snapshot;
  const observed = new Map((snap?.Interfaces || []).map((n) => [n.Name, n]));
  const peers = new Map();
  for (const edge of snap?.Neighbors || []) {
    if (!peers.has(edge.Local)) peers.set(edge.Local, []);
    const list = peers.get(edge.Local);
    if (!list.some((e) => e.Remote === edge.Remote && e.Port === edge.Port))
      list.push(edge);
  }
  const names = [...new Set([...expected.keys(), ...observed.keys(), ...peers.keys()])];
  const nicFields = ["MAC", "PCI", "RDMA"];
  const details = (nic) => nic ? {
    MAC: nic.MAC, PCI: nic.PCI || nic.RDMA?.PCI, RDMA: nic.RDMA?.Device,
  } : {};
  const hardware = (nic) => nicFields.map((k) => nic[k] ? esc(nic[k]) : "").filter(Boolean).join("<br>") || "—";
  const peer = (e) => e ? esc(e.Remote) + " · " + esc(e.Port) : "—";
  const conflicts = new Set();
  function compare(name) {
    const nic = expected.get(name), actual = observed.get(name);
    const goal = targets.get(name), reports = peers.get(name) || [];
    if (!snap) return tr("待采集", "Awaiting scan");
    if (!nic) return tr("未规划", "Unplanned");
    if (!actual) {
      conflicts.add(name);
      return tr("未发现网卡", "NIC not found");
    }
    const info = details(actual);
    const issues = [];
    const mismatch = nicFields.filter((k) => nic[k] && info[k] &&
      (k === "RDMA" ? nic[k] !== info[k] : nic[k].toLowerCase() !== info[k].toLowerCase()));
    if (mismatch.length) conflicts.add(name);
    if (mismatch.length) issues.push(mismatch.join(" / ") + tr(" 不符", " mismatch"));
    if (nicFields.some((k) => nic[k] && !info[k])) issues.push(tr("网卡信息不全", "Missing NIC data"));
    if (goal) {
      if (!snap.LLDP || snap.LLDP === "unavailable") issues.push(tr("LLDP 不可用", "LLDP unavailable"));
      else if (!reports.length) issues.push(tr("未发现邻居", "No neighbor"));
      else if (reports.length > 1 || goal.Remote !== reports[0].Remote || goal.Port !== reports[0].Port) {
        conflicts.add(name);
        issues.push(reports.length > 1 ? tr("多个邻居", "Multiple neighbors") : tr("接线不符", "Link mismatch"));
      }
    } else if (reports.length) issues.push(tr("接线未规划", "Link unplanned"));
    return issues.join(" · ") || (goal ? tr("一致", "Match") : tr("网卡一致", "NIC match"));
  }
  const results = new Map(names.map((name) => [name, compare(name)]));
  return { nics, links, snap, expected, targets, observed, peers, names, details, hardware, peer, results, conflicts };
}

function mountNodePlan(root, device, request, popup, modal, refresh) {
  const { nics, links, snap, expected, targets, observed, peers, names, details, hardware, peer, results, conflicts } = reviewNodePlan(device);
  const canEdit = currentUser.Permissions.some((p) => ["devices", "admin"].includes(p));
  const note = device.Snapshot?.BeforeJoin
    ? tr("当前仅有托管前的快照，请重新扫描。", "Only a pre-registration snapshot is available. Rescan to compare.")
    : snap ? tr("最近采集 ", "Last scan ") + new Date(snap.Time).toLocaleString(uiLocale)
      : tr("首次扫描后可核对实际网卡和邻居。", "The first scan supplies NICs and neighbors for comparison.");
  root.innerHTML = `<section class="panel detailCard nodePlan">
    <div class="row"><h2>${icon("hca")}${tr("网卡与接线规划", "NIC and cabling plan")}</h2>
    <div class="actions"><small>${nics.length} ${tr("个规划接口", "planned NICs")} · ${links.length} ${tr("条规划接线", "planned links")}</small>
    ${canEdit ? `<button id="newPlanPort">${glyph("add")}${tr("新增规划", "Add port")}</button>` : ""}</div></div>
    ${conflicts.size ? `<p class="conflictNote">${conflicts.size} ${tr("个接口存在冲突，请逐项核对。若现场接线有误，请修复接线后重新扫描。", "ports need review. If the physical cabling is wrong, correct it and rescan.")}</p>` : ""}
    <p>${tr("修订只更新规划，不改动节点配置或采集记录。", "Edits only update the plan. Node settings and scans remain unchanged.")} ${esc(note)}</p>
    ${names.length ? table([
      tr("本端网卡", "Local NIC"), tr("规划网卡", "Planned NIC"), tr("采集网卡", "Observed NIC"),
      tr("规划对端", "Planned peer"), tr("LLDP 对端", "LLDP peer"), tr("核对结果", "Comparison"),
      ...(canEdit ? [tr("操作", "Actions")] : []),
    ], names.map((name, i) => [
      esc(name), hardware(expected.get(name) || {}), hardware(details(observed.get(name))),
      peer(targets.get(name)), (peers.get(name) || []).map(peer).join("<br>") || "—",
      conflicts.has(name) ? `<span class="conflictNote">${esc(results.get(name))}</span>` : esc(results.get(name)),
      ...(canEdit ? [`<button data-plan-port="${i}">${conflicts.has(name) ? tr("处理冲突", "Review conflict") : expected.has(name) ? tr("修订", "Edit") : tr("纳入规划", "Plan port")}</button>`] : []),
    ])) : `<p>${tr("尚未录入网卡和接线。", "No NICs or links have been planned.")}</p>`}
    </section>`;
  if (!canEdit) return;
  root.querySelector("#newPlanPort").onclick = () => edit("");
  for (const btn of root.querySelectorAll("[data-plan-port]"))
    btn.onclick = () => edit(names[Number(btn.dataset.planPort)]);

  function edit(name) {
    const nic = expected.get(name);
    const current = { Name: name, ...nic, ...targets.get(name) };
    const actual = observed.get(name);
    const reports = peers.get(name) || [];
    const canCopy = device.Driver === "linux-managed" && actual && snap.LLDP !== "simulated";
    const fields = [
      ["Name", tr("本端网卡", "Local NIC"), "enp1s0f0"],
      ["RDMA", tr("RDMA 设备", "RDMA device"), "mlx5_0"],
      ["MAC", "MAC", "00:11:22:33:44:55"], ["PCI", "PCI", "0000:01:00.0"],
      ["Remote", tr("对端设备", "Peer device"), "leaf-a0"],
      ["Port", tr("对端端口", "Peer port"), "Eth1/1"],
    ];
    popup("edit", nic ? tr("修订网卡与接线", "Edit NIC and link") : tr("新增网卡与接线", "Add NIC and link"),
      `<form id="planPortForm"><section class="draftPort">
      ${canCopy ? `<button type="button" id="copyObserved">${tr("带入本端采集值和唯一 LLDP 邻居", "Use scanned values and a unique LLDP peer")}</button>
      <small>${tr("缺失的字段和未确认的对端保留原值，核对后保存。", "Missing fields and ambiguous neighbors keep their planned values. Review before saving.")}</small>` : ""}
      <div class="planFields">${fields.map(([key, label, hint]) =>
        `<label>${label}<input name="${key}" maxlength="255" ${key === "Name" ? "required" : ""} value="${esc(current[key] || "")}" placeholder="${hint}"></label>`).join("")}</div>
      <small>${tr("暂不规划接线时，对端设备与端口均留空。", "Leave both peer fields empty to omit the link.")}</small>
      <div class="actions">
      ${nic ? `<button type="button" class="danger" id="removePlanPort">${tr("移除规划", "Remove port")}</button>` : ""}
      <button class="add" type="submit">${glyph("save")}${nic ? tr("核对修改", "Review changes") : tr("保存规划", "Save plan")}</button></div></section>
      <section class="confirmPlan" hidden></section><div class="failure" role="alert"></div></form>`);
    const form = modal.querySelector("#planPortForm");
    const f = form.elements;
    if (canCopy) form.querySelector("#copyObserved").onclick = () => {
      const values = details(actual);
      if (snap.LLDP && snap.LLDP !== "unavailable" && reports.length === 1) {
        values.Remote = reports[0].Remote;
        values.Port = reports[0].Port;
      }
      f.Name.value = name;
      for (const [key, value] of Object.entries(values)) if (value) f[key].value = value;
    };
    const draft = form.querySelector(".draftPort");
    const review = form.querySelector(".confirmPlan");
    const failure = form.querySelector(".failure");
    if (nic) form.querySelector("#removePlanPort").onclick = () => prepare(true);
    form.onsubmit = (e) => { e.preventDefault(); if (review.hidden) prepare(false); };
    function prepare(remove) {
      failure.textContent = "";
      const values = Object.fromEntries(fields.map(([key]) => [key, f[key].value.trim()]));
      if (!remove && Boolean(values.Remote) !== Boolean(values.Port)) {
        failure.textContent = tr("请同时填写对端设备和端口。", "Enter both the peer and its port.");
        return;
      }
      if (nic && !remove && fields.every(([k]) => values[k] === (current[k] || ""))) {
        failure.textContent = tr("规划没有变化。若已修复现场接线，请关闭窗口并重新扫描。", "No plan changes. Rescan after correcting physical cabling.");
        return;
      }
      const Interfaces = nics.filter((n) => n.Name !== name);
      const Connections = links.filter((e) => e.Local !== name);
      if (!remove) {
        const { Name, RDMA, MAC, PCI, Remote, Port } = values;
        Interfaces.splice(nic ? nics.indexOf(nic) : Interfaces.length, 0, { Name, RDMA, MAC, PCI });
        if (Remote || Port) Connections.push({ Local: Name, Remote, Port });
      }
      const input = { Revision: device.Revision, Plan: { Interfaces, Connections } };
      if (!nic) return save(input);
      const next = remove ? {} : values;
      const scanned = { Name: actual?.Name, ...details(actual),
        Remote: reports.map((e) => e.Remote).join(" / "), Port: reports.map((e) => e.Port).join(" / ") };
      draft.hidden = true;
      review.hidden = false;
      review.innerHTML = `<strong>${esc(device.Name)} · ${esc(name)}</strong>
        <small>${esc(results.get(name))} · ${esc(note)}</small>
        ${table([tr("字段","Field"),tr("原规划","Original"),tr("最近采集","Observed"),tr("新规划","Proposed")],
          fields.map(([k, label]) => [label, esc(current[k] || "—"), esc(scanned[k] || "—"),
            current[k] !== next[k] && (current[k] || next[k]) ? `<strong>${esc(next[k] || "—")}</strong>` : esc(next[k] || "—")]))}
        <p>${remove ? tr("将移除此网卡及其接线规划。", "This removes the planned NIC and link.") : tr("确认后只修改此端口的规划。实际接线和采集记录保持不变。", "Confirm to update this port’s plan. Actual cabling and scan results remain unchanged.")}</p>
        <div class="actions"><button type="button" id="backToPlan">${tr("返回修改", "Back")}</button>
        <button type="button" class="add" id="confirmPlan">${remove ? tr("确认移除", "Confirm removal") : tr("确认修订规划", "Confirm revision")}</button></div>`;
      const back = review.querySelector("#backToPlan");
      back.onclick = () => {
        review.hidden = true;
        draft.hidden = false;
        failure.textContent = "";
      };
      back.focus();
      review.querySelector("#confirmPlan").onclick = () => save({ ...input, ConfirmPort: name });
    }
    async function save(input) {
      form.inert = true;
      try {
        await request("/api/v1/devices/" + device.ID + "/plan", "PUT", input);
        await refresh();
        if (form.isConnected) modal.close();
      } catch (e) {
        form.querySelector(".failure").textContent = e.message;
      } finally {
        form.inert = false;
      }
    }
  }
}
