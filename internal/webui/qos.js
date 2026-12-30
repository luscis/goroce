function qosDifferenceText(differences) {
  return differences.map(({Field, Observed, Target}) => {
    const label = Field === "Probability" ? tr("标记概率", "Probability") : Field;
    const unit = Field === "Probability" ? "%" : ["Kmin", "Kmax"].includes(Field) ? " KiB" : "";
    const value = v => v === "true" ? tr("开启", "On") : v === "false" ? tr("关闭", "Off") : v + unit;
    return label + tr(" 回读 ", " observed ") + value(Observed) + tr("，目标 ", ", target ") + value(Target);
  }).join(" · ");
}

function switchQoSAlert(device, details = false) {
  const ports = Object.entries(device.QoSAlerts || {});
  if (!ports.length) return "";
  const title = tr(`无损配置不一致 · ${ports.length} 个端口`, `Lossless settings mismatch · ${ports.length} ports`);
  if (!details) return `<small><a class="failure" href="/switches?id=${device.ID}&tab=qos">${title} ↗</a></small>`;
  return `<details class="qosAlert panel">
    <summary class="failure">${icon("alert")}${tr("扫描告警", "Scan alert")} · ${title}</summary>
    ${ports.map(([port, diff]) => `<div><strong>${esc(port)}</strong> · ${esc(qosDifferenceText(diff))}</div>`).join("")}
  </details>`;
}

function qosText(q, server, desired = false, { localProbability = false, separator = " · " } = {}) {
  if (!q)
    return desired ? tr("尚未保存", "Not saved") : tr("无回读", "No reading");
  const flag = (v) =>
    v == null
      ? tr("未知", "Unknown")
      : v
        ? tr("开启", "On")
        : tr("关闭", "Off");
  const ecn = server
    ? `NP ${flag(q.NP)} · RP ${flag(q.RP)}`
    : `ECN ${flag(q.Marking)}` +
      (q.Marking
        ? ` · ${q.MinKiB ?? 0}–${q.MaxKiB} KiB · ${q.Probability}%${localProbability ? tr("（仅本地）", " (local only)") : ""}`
        : "");
  return (
    ecn +
    separator + "PFC " +
    (desired && q.PFC == null ? tr("保持原配置", "Unchanged") : flag(q.PFC))
  );
}

// One profile per device. Switch RDMA/ECN and PFC scopes are independent.
function mountQoS(
  root,
  { id, name, server, interfaces, device, request, writable = false },
) {
  const service = server && id && device?.Snapshot
    ? `<div class="networkServices">${losslessServiceStatus(device.Snapshot)}</div>` : "";
  if (server) interfaces = interfaces.filter(i => !i.VirtualFunction);
  if (!interfaces.length) {
    root.textContent = server
      ? tr(
          "未发现 RDMA 物理口，暂无可配置的无损参数。",
          "No RDMA physical functions (PFs) found. No lossless settings are available.",
        )
      : tr(
          "未发现端口，请先扫描交换机。",
          "No ports found. Scan the switch first.",
        );
    root.insertAdjacentHTML("afterbegin", service);
    return;
  }
  const model = switchModel(device?.Driver);
  const onyx = model === "nvidia-msn2010-cb2f";
  const nxos = model === "cisco-93180yc-fx3";
  const maipu = model === "maipu-nss5820-54xqfp";
  const switchRead = !server && !!id && (onyx || nxos || maipu);
  const showReadback = (server && id) || switchRead;
  const canApplySwitch = switchRead && onyx && device.CredentialID &&
    (currentUser.Permissions.includes("admin") ||
      ["scan", "qos", "apply"].every(p => currentUser.Permissions.includes(p)));
  const canApply =
    writable &&
    currentUser.Permissions.some(
      (p) =>
        p === "admin" ||
        (p === "apply" && currentUser.Permissions.includes("qos")),
    );
  const prefix = interfaces[0].Name.match(
    /^(?:Eth(?:ernet)?\d+\/|Ethernet)/,
  )?.[0];
  const skip =
    prefix && interfaces.every((i) => i.Name.startsWith(prefix))
      ? prefix.length
      : 0;
  const onOff = `<option value="on">${tr("开启", "On")}</option><option value="off">${tr("关闭", "Off")}</option>`;
  const priorities = Array.from(
    { length: 8 },
    (_, i) => `<option value="${i}" ${i === 3 ? "selected" : ""}>${i}</option>`,
  ).join("");
  const portGrid = (key, label) =>
    `<div class="maskGrid">${interfaces.map((i) => `<label title="${esc([i.Name, i.peer].filter(Boolean).join(" · "))}"><input type="checkbox" name="${key}" value="${esc(i.Name)}" aria-label="${esc(i.Name)} ${label}"><span>${esc(i.Name.slice(skip))}</span></label>`).join("")}</div>`;
  root.innerHTML = `<form class="qos">
 <div class="row"><h2>${icon("tune")}${server ? tr("节点无损参数", "Server lossless settings") : tr("交换机无损参数", "Switch lossless settings")}${panelNote(rocePrioritySpec)}</h2><small>RoCEv2</small></div>
 ${service}
 <div class="qosRead"><div><small>${tr("适用范围", "Scope")}</small><div class="coverage"></div></div>${showReadback ? `<div><small>${switchRead ? tr("交换机回读 · 优先级 3", "Switch readback · priority 3") : tr("节点回读 · UP 3 · NP / RP / PFC", "Node readback · UP 3 · NP / RP / PFC")}</small><div class="nodeCurrent"></div><small class="nodeSource"></small></div>` : ""}<div><small>${tr("已保存的无损参数", "Saved lossless settings")}</small><div class="saved"></div>${showReadback ? `<button type="button" class="useSaved" hidden>${tr("载入已保存目标", "Load saved target")}</button>` : ""}</div></div>
 ${server ? '<div class="panel ecnWarning failure" role="alert" hidden></div>' : ""}
 <fieldset${server ? "" : ' class="portMask"'}><legend>${icon("overview")}${tr("RDMA 流量分类 / ECN", "RDMA traffic classification / ECN")}</legend>
 <div class="qosFields single"><label>${tr("RDMA 优先级（UP）", "RDMA user priority (UP)")}<input name="RDMAPriority" readonly value="3"></label>
 <small><span class="priorityHint">${tr("RDMA 数据 · DSCP 26 → UP 3 → 队列 3", "RDMA data · DSCP 26 → UP 3 → queue 3")}${server ? tr(" · RoCE ToS 106（ECN 位 2）", " · RoCE ToS 106 (ECN bits 2)") : ""}</span><br>
 ${server ? tr("NP 和 RP 均按 RDMA 数据优先级启用（enable/3）。", "NP and RP both use the RDMA data priority (enable/3).")
   : onyx ? tr("按端口的实际 TC 映射回读 ECN，信任模式和 TC 见下表。", "ECN readback follows each port’s TC mapping. See trust and TC below.")
   : nxos ? tr("回读 CoS 3 的 PFC 和 QoS 组 3 的出口策略。", "Reading PFC for CoS 3 and the egress policy for QoS group 3.")
   : maipu ? tr("PFC 表未列出的端口显示未知。", "PFC is unknown for ports missing from the table.")
   : tr("请核对交换机的实际队列映射。", "Verify the switch queue mapping.")}</small></div>
 ${
   server
     ? `<div class="qosFields">
 <label>${tr("NP · 接收端通知", "NP · Receiver notification")}<select name="NP" required><option value="" disabled></option>${onOff}</select></label>
 <label>${tr("RP · 发送端响应", "RP · Sender reaction")}<select name="RP" required><option value="" disabled></option>${onOff}</select></label>
 <small>${tr("接收端 NP 收到带 CE 标记的数据后发回 CNP。发送端 RP 收到 CNP 后降低对应流的速率。", "The receiver’s NP sends a CNP for CE-marked data. The sender’s RP slows that flow when the CNP arrives.")}</small></div>`
     : `<div class="qosFields thresholds"><label>${tr("队列标记", "Queue marking")}<select name="Marking" required>${switchRead ? '<option value="" disabled selected></option>' : ""}${onOff}</select></label>
 <label>${tr("Kmin · 起始阈值 (KiB)", "Kmin · Start threshold (KiB)")}<input name="MinKiB" type="number" min="0" max="1073741823" required></label>
 <label>${tr("Kmax · 结束阈值 (KiB)", "Kmax · End threshold (KiB)")}<input name="MaxKiB" type="number" min="1" max="1073741824" required></label>
 <label><span>${tr("标记概率 (%)", "Marking probability (%)")}${onyx ? ` <span class="localProbability">${tr("仅本地", "Local only")}</span>` : ""}</span><input name="Probability" type="number" min="1" max="100" required></label>
 <details class="ecnHelp">
   <summary>${icon("info")}${tr("参数说明", "Parameter details")}</summary>
   <small class="kmaxLimit" hidden></small>
   ${onyx ? `<small class="probabilityNote">${tr("Onyx 不支持下发标记概率。保存目标时仍需填写，概率仅保存在本地。", "Onyx cannot apply marking probability. It is required for the saved target and stored locally only.")}</small>` : ""}
   <small>${onyx ? tr("Onyx 可回读相同的起止阈值。保存目标时需设置 Kmin < Kmax。", "Onyx can report equal thresholds. Saving a target requires Kmin < Kmax.") : tr("起始阈值须低于结束阈值。请按设备队列和缓冲能力填写。", "Kmin must be below Kmax. Use thresholds appropriate for the device queues and buffers.")}</small>
 </details></div>`
 }
 ${server ? "" : `<h3>${icon("ports")}${tr("RDMA / ECN 端口", "RDMA / ECN ports")}</h3>
 <div class="row"><div class="buttons"><button type="button" data-pick="all">${tr("全选", "Select all")}</button><button type="button" data-pick="linked">${tr("仅已连接", "Connected only")}</button><button type="button" data-pick="none">${tr("全不选", "Clear selection")}</button></div><small class="picked"></small></div>
 ${portGrid("enabled", tr("启用 RDMA / ECN", "Enable RDMA / ECN"))}
 <small>${tr("选中端口共用 RDMA 优先级和 ECN 参数。未选端口关闭 ECN 标记，不改变 PFC。", "Selected ports share RDMA priority and ECN settings. Unselected ports disable ECN marking and retain their PFC settings.")}</small>`}
 </fieldset>
 ${server ? `<fieldset><legend>${icon("reverse")}${tr("CNP 拥塞通知回程", "CNP feedback path")}</legend>
 <div class="qosFields single">
 <label>${tr("CNP 优先级（UP）", "CNP priority (UP)")}<input name="CNPPriority" readonly value="6"></label>
 <small>${tr("CNP 回包 · DSCP 48 → UP 6", "CNP feedback · DSCP 48 → UP 6")}<br>
 ${tr("UP 6 用于转发反馈报文。下发时保留 NP 和 RP 的 enable/6 原值。", "UP 6 carries feedback packets. Applying settings preserves enable/6 for both NP and RP.")}</small></div>
 </fieldset>` : ""}
 <fieldset><legend>${icon("tune")}${tr("优先级流量控制（PFC）· 可选", "Priority flow control (PFC) · Optional")}</legend>
 <div class="qosFields${server ? " single" : ""}"><label><span class="pfcTarget"></span><select name="PFC"><option value="">${tr("保持原配置", "Keep current settings")}</option>${onOff}</select></label>
 ${server ? "" : `<label class="pfcPriority">${tr("PFC 优先级", "PFC priority")}<select name="PFCPriority">${priorities}</select></label>`}
 <small>${tr("拥塞时允许对端暂停该优先级的流量。请核对链路两端的优先级映射和缓冲配置。", "Allows a peer to pause this traffic priority during congestion. Check priority mappings and buffers at both ends.")}</small></div>
 ${
   server
     ? ""
     : `<div class="pfcMask" hidden>
 <div class="row"><div class="buttons"><button type="button" data-pfc-pick="all">${tr("全选", "Select all")}</button><button type="button" data-pfc-pick="rdma">${tr("复制当前 RDMA 选择", "Copy RDMA selection")}</button><button type="button" data-pfc-pick="none">${tr("全不选", "Clear selection")}</button></div><small class="pfcPicked"></small></div>
 ${portGrid("pfcEnabled", tr("管理 PFC", "Manage PFC"))}
 <small>${tr("仅对勾选的端口执行 PFC 动作。其余端口保持原配置。回读与仿真仅支持优先级 3。", "Only selected ports change their PFC settings. Readback and simulation support priority 3 only.")}</small></div>`
 }</fieldset>
 <div class="row"><div class="actions"><button class="add" type="submit">${glyph("save")}${tr("保存无损参数", "Save lossless settings")}</button>
 ${canApply ? `<button type="button" class="applyNIC" disabled>${glyph("tune")}${tr("下发网卡配置", "Apply NIC settings")}</button>` : ""}
 ${canApplySwitch ? `<button type="button" class="applySwitch" disabled>${glyph("tune")}${tr("预览并下发交换机端口配置", "Preview and apply switch port settings")}</button>` : ""}
 <button type="button" class="preview" hidden>${glyph("preview")}${tr("生成仿真变更", "Preview simulated changes")}</button>
 <button type="button" class="refresh">${glyph("reload")}${tr("重新读取", "Reload")}</button></div>
 <small role="status"></small></div>
 ${server ? `<small>${tr("无损配置下发到 RoCE 物理口（PF），包括 Bond 的成员口。无需配置 VLAN，现有 VLAN 和 IP 地址保持不变。", "Lossless settings apply to RoCE physical functions (PFs), including bond members. VLANs are optional. Existing VLANs and IP addresses stay unchanged.")}</small>` : ""}
 <small class="scope"></small></form>
 <details class="panel qosObserved" ${server || switchRead ? "open" : ""}><summary>${icon("reconcile")}${tr("接口回读与目标核对", "Observed and saved settings")} · ${interfaces.length}${tr(" 个接口", " interfaces")}${panelNote(tr("逐口对比设备回读值与已保存的无损参数。", "Compare observed and desired lossless settings on each port."))}</summary><div></div></details>`;
  const form = root.querySelector("form"),
    fields = form.elements;
  const apply = form.querySelector(".applyNIC");
  const applySwitch = form.querySelector(".applySwitch");
  const submit = form.querySelector('[type="submit"]'),
    preview = form.querySelector(".preview");
  const show = (selector, text) => {
    form.querySelector(selector).textContent = text;
  };
  const status = (text) => show("[role=status]", text);
  const isLab = !!id && !!document.querySelector("#live");
  const endpoint =
    "/api/v1/qos?" +
    new URLSearchParams({ ...(id ? { id } : { plan: plan.Name }), name });
  const checks = [...form.querySelectorAll("[name=enabled]")];
  const linked = (i) =>
    i.State ? capacity.state(i.State) === "used" : !!i.peer;
  const pfcChecks = [...form.querySelectorAll("[name=pfcEnabled]")];
  const mask = (items = checks) =>
    items
      .filter((c) => c.checked)
      .map((c) => c.value)
      .sort();
  const observed = root.querySelector(".qosObserved>div");
  const useSaved = form.querySelector(".useSaved");
  const canRead = (switchRead || (server && id &&
    device?.Driver === "linux-ssh")) &&
    currentUser.Permissions.some((p) => p === "admin" || p === "scan");
  let deviceRead;
  function reading(i) {
    if (deviceRead) return deviceRead.Ports[i.Name];
    return switchRead ? i.QoS : samples.get(i.Name)?.QoS || i.QoS;
  }
  function roceDetails(i) {
    return deviceRead ? deviceRead.RoCE?.[i.Name] : i.RoCEQoS;
  }
  function mappedUP(details, dscp) {
    return details?.Trust === "dscp" ? details.DSCPToPriority?.[dscp] : undefined;
  }
  function roceReading(i) {
    const d = roceDetails(i);
    if (!d) return "—";
    const marking = dscp => dscp == null ? "—" : `DSCP ${dscp} → UP ${mappedUP(d, dscp) ?? "—"}`;
    const tos = d.CMAToS;
    return [
      d.Trust ? tr("信任 ", "Trust ") + d.Trust.toUpperCase() : "",
      "RDMA " + (tos == null ? "—" : marking(tos >> 2) + " · ToS " + tos),
      "CNP " + marking(d.CNPDSCP),
    ].filter(Boolean).map(esc).join("<br>");
  }
  function switchDetails(i) {
    if (nxos) return deviceRead ? deviceRead.NXOS?.[i.Name] : i.NXQoS;
    return deviceRead ? deviceRead.Onyx?.[i.Name] : i.OnyxQoS;
  }
  function showKmaxLimit(fresh) {
    const hint = form.querySelector(".kmaxLimit");
    hint.hidden = false;
    if (onyx) {
      for (const i of interfaces) {
        const d = fresh ? fresh.Onyx?.[i.Name] : i.OnyxQoS;
        if (Number.isSafeInteger(d?.KmaxLimitKiB) && d.KmaxLimitKiB > 0) {
          hint.textContent = "Kmax · " + tr("交换机支持上限 ", "Switch limit ") +
            `${d.KmaxLimitKiB} KiB · ${i.Name} TC ${d.TrafficClass}`;
          return;
        }
      }
    }
    const { ProductModel: model, ProductVersion: version, MMUBytes } = device.Snapshot || {};
    // Cisco NX-OS 10.3–10.7 QoS guides, Configure Queuing and Scheduling.
    // The documented byte range and the SAI buffer bound are references,
    // never a probed or enforced per-queue hardware maximum.
    if (nxos && /^10\.[4567]\(/.test(version) && /\bC?9332D-H2R\b/i.test(model)) {
      hint.textContent = "Kmax · " + tr("机型文档上限 256 MB", "Model limit (guide) 256 MB");
      return;
    }
    let reference = "";
    if (nxos && /^10\.[34567]\(/.test(version) && /\bC?93180YC-FX3\b/i.test(model))
      reference = tr(" · NX-OS 文档范围按字节折算上限 51200 KiB", " · NX-OS guide byte range up to 51200 KiB");
    if (device.Driver === "sonic-ssh" && Number.isSafeInteger(MMUBytes) && MMUBytes >= 1024)
      reference = tr(" · 整机 MMU 容量 ", " · Total MMU capacity ") + Math.floor(MMUBytes / 1024) + " KiB";
    hint.textContent = "Kmax · " + tr("交换机支持上限未知", "Switch limit unknown") + reference +
      (onyx && canRead && fresh?.Cached ? tr("，点击「重新读取」查询", ". Reload to query.") : "");
  }
  function switchText(i) {
    const q = reading(i), d = switchDetails(i);
    if (!q && !d) return tr("无回读", "No reading");
    const flag = (v) => v == null ? tr("未知", "Unknown") : v ? tr("开启", "On") : tr("关闭", "Off");
    const thresholds = q?.Marking && d?.Minimum && d?.Maximum
      ? " " + d.Minimum + " – " + d.Maximum : "";
    const pfc = d?.PFCAdmin ? " (" + d.PFCAdmin + " / " + d.PFCOper + ")" : "";
    return [d?.Policy, d?.Trust, d?.TrafficClass != null ? "TC " + d.TrafficClass : "",
      "ECN " + flag(q?.Marking) + thresholds + (q?.Probability != null ? " · " + q.Probability + "%" : ""), "PFC " + flag(q?.PFC) + pfc].filter(Boolean).join(" · ");
  }
  function fillSwitch(q, pfc) {
    fields.Marking.value = q?.Marking == null ? (switchRead ? "" : "on") : q.Marking ? "on" : "off";
    fields.MinKiB.value = q?.Marking && q.MaxKiB != null ? (q.MinKiB ?? 0) : "";
    fields.MaxKiB.value = q?.MaxKiB ?? "";
    fields.Probability.value = q?.Probability ?? "";
    fields.PFC.value = pfc == null ? "" : pfc ? "on" : "off";
  }
  function switchSettings() {
    const reads = interfaces.map(reading);
    const active = reads.filter((q) => q?.Marking);
    const pfc = reads.filter((q) => q?.PFC);
    const summary = (label, key, n) => {
      const missing = reads.filter((q) => q?.[key] == null).length;
      return label + " " + n + " / " + reads.length +
        (missing ? tr("，未知 ", ", unknown ") + missing : "");
    };
    show(".nodeCurrent", summary("ECN", "Marking", active.length) + " · " + summary("PFC", "PFC", pfc.length));
    const source = deviceRead?.Cached ? tr("交换机缓存", "Cached switch settings")
      : deviceRead ? tr("交换机实时回读", "Live switch read")
      : canRead ? tr("回读失败，显示上次扫描", "Read failed. Showing last scan") : tr("上次扫描", "Last scan");
    show(".nodeSource", source + " · " + new Date(deviceRead?.Time || device.Snapshot.Time).toLocaleString(uiLocale));
    fields.PFCPriority.value = "3";
    checks.forEach((c, i) => c.checked = !!reads[i]?.Marking);
    pfcChecks.forEach((c, i) => c.checked = !!reads[i]?.PFC);
    const same = active.every((q) => q.MinKiB === active[0].MinKiB && q.MaxKiB === active[0].MaxKiB && q.Probability === active[0].Probability);
    let current = null;
    if (active.length) current = same ? active[0] : { Marking: true };
    else if (reads.every((q) => q?.Marking === false)) current = { Marking: false };
    fields.Marking.options[0].textContent = tr("未知，请选择", "Unknown · choose");
    fields.Probability.placeholder = onyx ? tr("仅用于本地目标", "Local target only") : tr("未回读", "Unknown");
    fields.MinKiB.placeholder = fields.MaxKiB.placeholder = !same ? tr("各端口不一致", "Mixed") : "";
    fillSwitch(current, pfc.length ? true : null);
    useSaved.hidden = !saved;
  }
  function nodeSettings() {
    const values = {}, labels = {};
    const warning = form.querySelector(".ecnWarning");
    const missing = interfaces.flatMap(i => {
      const roles = roceDetails(i)?.MissingECN;
      return roles?.length ? [i.Name + " (" + roles.join("/") + ")"] : [];
    });
    warning.hidden = !missing.length;
    warning.textContent = missing.length ? missing.join(", ") + tr(
      " 缺少优先级 3 的 ECN 控制接口（enable/3）。无法下发整组配置，包括 PFC。请检查节点驱动后重新读取。",
      " lacks priority 3 ECN controls (enable/3). This blocks the entire update, including PFC. Check the node driver and reload."
    ) : "";
    for (const key of ["NP", "RP", "PFC"]) {
      const ports = interfaces.map((i) => reading(i)?.[key]);
      const known = new Set(ports.filter((v) => v != null));
      if (known.size === 1 && ports.every((v) => v != null)) values[key] = ports[0];
      labels[key] = known.size > 1 ? tr("各卡不一致", "Mixed")
        : values[key] == null ? tr("未知", "Unknown")
        : values[key] ? tr("开启", "On") : tr("关闭", "Off");
    }
    show(".nodeCurrent", Object.entries(labels).map(([k, v]) => k + " " + v).join(" · "));
    const source = deviceRead?.Cached ? tr("节点缓存", "Cached node settings")
      : deviceRead ? tr("节点实时回读", "Live node read")
      : canRead ? tr("回读失败，显示上次扫描", "Read failed. Showing last scan")
      : tr("上次扫描", "Last scan");
    const when = new Date(deviceRead?.Time || device.Snapshot.Time).toLocaleString(uiLocale);
    show(".nodeSource", source + " · " + when +
      (apply && deviceRead?.Cached ? tr(" · 下发前请重新读取", " · Reload before applying") : ""));
    for (const key of ["NP", "RP"])
      fields[key].options[0].textContent = labels[key] + tr("，请选择", " · choose");
    // PFC changes require an explicit choice, even when every NIC agrees.
    fields.PFC.options[0].textContent = tr("保持原配置", "Keep current settings") +
      " · " + tr("当前", "Current: ") + labels.PFC;
    return values;
  }
  function fillNode(q) {
    for (const key of ["NP", "RP", "PFC"])
      fields[key].value = q?.[key] == null ? "" : q[key] ? "on" : "off";
  }
  let revision = 0,
    seq = 0,
    savedPriority = 3,
    savedPfcPriority = 3,
    pfcPorts = [],
    saved,
    enabled = [],
    samples = new Map(),
    changes = [];
  const commands = server ? null : mountQoSCommands(root, device, request, () => ({
    priority: Number(fields.RDMAPriority.value),
    pfcPriority: Number(fields.PFCPriority.value),
    ports: interfaces.map((i, n) => ({
      name: i.Name, detail: switchDetails(i), actual: reading(i),
      target: {
        Marking: fields.Marking.value ? checks[n].checked && fields.Marking.value === "on" : null,
        MinKiB: fields.MinKiB.valueAsNumber, MaxKiB: fields.MaxKiB.valueAsNumber,
        Probability: fields.Probability.valueAsNumber,
        PFC: fields.PFC.value && pfcChecks[n].checked ? fields.PFC.value === "on" : null,
      },
    })),
  }));
  function effective(port) {
    if (server || !saved) return saved;
    const goal = enabled.includes(port) ? { ...saved } : { Marking: false };
    if (pfcPorts.includes(port)) goal.PFC = saved.PFC;
    else delete goal.PFC;
    return goal;
  }
  function syncPFC(policy) {
    if (server) return;
    savedPfcPriority = policy.PFCPriority ?? 3;
    pfcPorts = (policy.PFCPorts || []).sort();
    fields.PFCPriority.value = String(savedPfcPriority);
    pfcChecks.forEach((c) => (c.checked = pfcPorts.includes(c.value)));
  }
  function render() {
    changes = [];
    show(
      ".saved",
      (saved
        ? `${tr("RDMA 优先级", "RDMA priority")} ${savedPriority}\n`
        : "") +
        qosText(saved, server, true, { localProbability: onyx, separator: "\n" }) +
        (!server && saved?.PFC != null
          ? `${tr("（优先级", " (priority")} ${savedPfcPriority} · ${pfcPorts.length}${tr(" 个端口）", " ports)")}`
          : ""),
    );
    observed.innerHTML = table(
      [
        tr("接口", "Interface"),
        tr("对端", "Peer"),
        tr("ECN / PFC 回读", "Observed ECN / PFC"),
        ...(server && id ? [tr("PF 优先级与 DSCP 回读", "PF priority and DSCP readback")] : []),
        tr("已保存目标", "Saved target"),
        tr("ECN / PFC 核对", "ECN / PFC comparison"),
      ],
      interfaces.map((i) => {
        const sample = samples.get(i.Name);
        const actual = reading(i), goal = effective(i.Name);
        const keys = Object.keys(goal || {}).filter(k => !onyx || k !== "Probability");
        if (goal?.Marking && !goal.MinKiB) keys.push("MinKiB");
        const read = (k) => {
          const priority = !server && k === "PFC" ? savedPfcPriority : savedPriority;
          if (priority !== 3) return null;
          if (k === "MinKiB" && actual?.Marking && actual.MaxKiB != null)
            return actual.MinKiB ?? 0;
          return actual?.[k];
        };
        const diff = keys.some(
          (k) => read(k) != null && read(k) !== (goal[k] ?? 0),
        );
        const label = !goal
          ? tr("未保存", "Not saved")
          : diff
            ? tr("有差异", "Mismatch")
            : keys.some((k) => read(k) == null)
              ? tr("未知", "Unknown")
              : tr("一致", "Match");
        if (
          !switchRead && sample?.Plane === "A" &&
          sample.Queue === 3 &&
          sample.QoS?.PFC != null &&
          diff
        )
          changes.push({ Name: name, Port: i.Name, QoS: goal });
        return [
          esc(i.Name),
          esc(i.peer || "—"),
          esc(switchRead ? switchText(i) : qosText(actual, server)),
          ...(server && id ? [roceReading(i)] : []),
          !goal
            ? "—"
            : server
              ? tr("节点统一", "All interfaces")
              : `RDMA ${enabled.includes(i.Name) ? tr("启用", "Enabled") : tr("未启用", "Disabled")} · PFC ${goal.PFC == null ? tr("保持", "Unchanged") : goal.PFC ? tr("开启", "On") : tr("关闭", "Off")}`,
          `<span class="${diff ? "failure" : ""}">${label}</span>`,
        ];
      }),
    );
    preview.hidden = !changes.length;
    preview.innerHTML =
      glyph("preview") +
      tr("生成仿真变更 · ", "Preview simulated changes · ") +
      changes.length;
    show(
      ".scope",
      canApplySwitch ? tr(
        "载入已保存目标或保存修改后，可预览并下发优先级 3 的端口差异。Onyx 不下发标记概率。下发仅修改运行配置。",
        "Load the saved target or save your changes to preview and apply port differences for priority 3. Onyx omits probability. Changes affect the running configuration only.",
      ) : maipu ? tr(
        "迈普仅读取明确的 CoS 3 PFC 状态。全局 ECN 关闭时所有端口均显示关闭，其余情况显示未知。保存只更新本地目标。",
        "MyPower reports explicit CoS 3 PFC states. ECN is off when globally disabled and unknown otherwise. Saving updates local targets only.",
      ) : switchRead ? tr(
        "交换机回读优先级 3。PFC 显示运行状态，括号内为管理模式和运行状态。保存只更新本地目标。",
        "Switch readback covers priority 3. PFC shows the operational state with admin mode and operational state in parentheses. Saving updates the local target only.",
      ) : writable
        ? tr(
            "启用无损时自动配置 PF 的 DSCP 信任和两条映射。PFC 单独设置。",
            "Enabling lossless operation sets DSCP trust and both PF mappings. PFC is configured separately.",
          )
        : !id
          ? tr(
              "规划无损参数仅保存到本地，不下发设备。",
              "Planned settings are saved locally and are not applied to devices.",
            )
          : changes.length
            ? tr(
                "仅为有差异且支持回读的 A 平面仿真端口生成变更，逐口审批、排空后执行。",
                "Changes are available for simulated plane A ports with readback and detected differences. Approve each port and drain the plane before applying.",
              )
            : tr(
                "保存无损参数不会直接下发设备。只有支持配置回读的 A 平面仿真端口可生成变更。",
                "Saving settings leaves devices unchanged. Only simulated plane A ports with readback support change previews.",
              ),
    );
  }
  function update() {
    const priority = Number(fields.RDMAPriority.value);
    show(
      ".pfcTarget",
      server
        ? tr("优先级 " + priority + " 的 PFC", "PFC for priority " + priority)
        : tr("PFC 动作", "PFC action"),
    );
    if (!server) {
      const manage = !!fields.PFC.value;
      fields.PFCPriority.disabled = !manage;
      form.querySelector(".pfcMask").hidden = !manage;
      const n = mask(pfcChecks).length;
      show(
        ".pfcPicked",
        `${tr("PFC 已选", "PFC ports selected")} ${n} / ${interfaces.length}`,
      );
      fields.PFC.setCustomValidity(
        manage && !n
          ? tr("请至少选择一个 PFC 端口", "Select at least one PFC port")
          : "",
      );
      const off = fields.Marking.value === "off";
      for (const key of ["MinKiB", "MaxKiB", "Probability"])
        fields[key].disabled = off;
      fields.MaxKiB.setCustomValidity(
        !off &&
          fields.MaxKiB.value &&
          fields.MinKiB.valueAsNumber >= fields.MaxKiB.valueAsNumber
          ? tr("Kmax 必须大于 Kmin", "Kmax must exceed Kmin")
          : "",
      );
    }
    if (server)
      show(
        ".coverage",
        `${tr("本节点全部 RoCE 物理口（PF）", "All RoCE PFs on this node")} · ${interfaces.length}${tr(" 个接口", " interfaces")}`,
      );
    else {
      const n = mask().length;
      show(
        ".coverage",
        `RDMA / ECN · ${tr("已选", "Selected")} ${n} / ${interfaces.length}${tr(" 个端口", " ports")}`,
      );
      show(".picked", `${tr("已选", "Selected")} ${n} / ${interfaces.length}`);
    }
    commands?.render();
    if (apply)
      apply.disabled =
        !saved || priority !== 3 || !!form.dataset.dirty || !revision ||
        !deviceRead || deviceRead.Cached || !form.querySelector(".ecnWarning").hidden ||
        savedPriority !== priority || JSON.stringify(value()) !== JSON.stringify(saved);
    preview.disabled =
      !saved ||
      priority !== savedPriority ||
      priority !== 3 ||
      (!server &&
        fields.PFC.value &&
        (Number(fields.PFCPriority.value) !== 3 ||
          savedPfcPriority !== 3 ||
          JSON.stringify(mask(pfcChecks)) !== JSON.stringify(pfcPorts))) ||
      JSON.stringify(value()) !== JSON.stringify(saved) ||
      (!server && JSON.stringify(mask()) !== JSON.stringify(enabled));
    if (applySwitch) applySwitch.disabled = preview.disabled || !revision || !!form.dataset.dirty;
  }
  function value() {
    const q = server
      ? { NP: fields.NP.value === "on", RP: fields.RP.value === "on" }
      : { Marking: fields.Marking.value === "on" };
    if (q.Marking) {
      if (fields.MinKiB.valueAsNumber !== 0)
        q.MinKiB = fields.MinKiB.valueAsNumber;
      q.MaxKiB = fields.MaxKiB.valueAsNumber;
      q.Probability = fields.Probability.valueAsNumber;
    }
    if (fields.PFC.value) q.PFC = fields.PFC.value === "on";
    return q;
  }
  async function load(refresh = false) {
    commands?.reset();
    if (!server) form.querySelector(".kmaxLimit").hidden = true;
    const run = ++seq;
    form.inert = true;
    submit.disabled = true;
    if (apply) apply.disabled = true;
    if (applySwitch) applySwitch.disabled = true;
    if (useSaved) {
      useSaved.hidden = true;
      show(".nodeCurrent", switchRead ? tr("正在读取交换机配置…", "Reading switch settings…") : tr("正在读取节点配置…", "Reading node settings…"));
      show(".nodeSource", "");
    }
    preview.hidden = true;
    observed.innerHTML = "";
    show(".saved", "—");
    show(".scope", "");
    status(tr("读取中…", "Loading…"));
    try {
      const [policy, live, fresh] = await Promise.all([
        request(endpoint),
        isLab && !switchRead ? request("/api/v1/performance").catch(() => null) : null,
        canRead ? request(`/api/v1/devices/${id}/qos${refresh ? "?refresh=1" : ""}`).catch(() => null) : null,
      ]);
      if (run !== seq) return;
      if (fresh && (fresh.Revision !== device.Revision ||
          Object.keys(fresh.Ports).length !== interfaces.length ||
          interfaces.some((i) => !Object.hasOwn(fresh.Ports, i.Name))))
        throw Error(tr("设备或接口已变更，请刷新并重新扫描。", "Device or ports changed. Refresh and rescan."));
      deviceRead = !maipu && switchRead && fresh && !Object.values(fresh.Ports).some(Boolean) ? null : fresh;
      if (!server && id && device?.Driver !== "fakenos") showKmaxLimit(fresh);
      samples = new Map((live?.[name] || []).map((p) => [p.Port, p]));
      if (server && !fresh && samples.size) {
        const ports = Object.fromEntries(interfaces.map((i) => [i.Name, samples.get(i.Name)?.QoS]));
        if (Object.values(ports).some(Boolean))
          deviceRead = { Ports: ports, Time: live[name][0].Time };
      }
      saved = policy.QoS;
      syncPFC(policy);
      delete form.dataset.dirty;
      savedPriority = policy.RDMAPriority ?? 3;
      revision = policy.Revision;
      enabled = (policy.EnabledPorts || []).sort();
      checks.forEach(
        (el, i) =>
          (el.checked = revision
            ? enabled.includes(el.value)
            : linked(interfaces[i])),
      );
      render();
      if (switchRead) {
        switchSettings();
      } else if (useSaved) {
        const current = nodeSettings();
        if (saved && (savedPriority !== 3 || !deviceRead)) fillNode(saved);
        else fillNode({ NP: current.NP, RP: current.RP });
        useSaved.hidden = !saved;
      } else if (server) {
        fillNode(saved || { NP: true, RP: true });
      } else {
        const reads = interfaces.map(reading);
        const same = reads.every((v) => JSON.stringify(v) === JSON.stringify(reads[0]));
        const q = saved || (same ? reads[0] : null);
        fillSwitch(q, saved?.PFC);
      }

      submit.disabled = false;
      update();
      status(
        policy.Conflict
          ? tr(
              "旧端口目标不一致，请确认整机参数后保存",
              "Existing port targets differ. Review the device settings before saving.",
            )
          : savedPriority !== 3
            ? tr("旧目标的 RDMA 优先级不是 3，请重新保存。", "Save again to replace the legacy RDMA priority with 3.")
          : revision
            ? tr("版本 ", "Revision ") + revision
            : tr("尚未保存", "Not saved"),
      );
    } catch (e) {
      if (run === seq) {
        if (useSaved) show(".nodeCurrent", e.message);
        status(e.message);
      }
    } finally {
      if (run === seq) form.inert = false;
    }
  }
  if (useSaved) useSaved.onclick = () => {
    if (switchRead) {
      fields.PFCPriority.value = String(savedPfcPriority);
      checks.forEach((c) => c.checked = enabled.includes(c.value));
      pfcChecks.forEach((c) => c.checked = pfcPorts.includes(c.value));
      fillSwitch(saved, saved.PFC);
    } else fillNode(saved);
    delete form.dataset.dirty;
    commands?.target();
    update();
    status(tr("已载入保存的目标", "Saved target loaded"));
  };
  form.oninput = () => {
    form.dataset.dirty = "1";
    commands?.target();
    update();
    status(tr("有未保存的修改", "Unsaved changes"));
  };
  for (const button of form.querySelectorAll("[data-pick]")) {
    button.onclick = () => {
      const pick = button.dataset.pick;
      checks.forEach(
        (el, i) =>
          (el.checked =
            pick === "all" || (pick === "linked" && linked(interfaces[i]))),
      );
      form.oninput();
    };
  }
  for (const btn of form.querySelectorAll("[data-pfc-pick]")) {
    btn.onclick = () => {
      const pick = btn.dataset.pfcPick;
      pfcChecks.forEach(
        (el, i) =>
          (el.checked =
            pick === "all" || (pick === "rdma" && checks[i].checked)),
      );
      form.oninput();
    };
  }
  form.querySelector(".refresh").onclick = () => load(true);
  form.onsubmit = async (e) => {
    e.preventDefault();
    const run = seq;
    submit.disabled = true;
    try {
      const result = await request(endpoint, "PUT", {
        Revision: revision,
        RDMAPriority: Number(fields.RDMAPriority.value),
        QoS: value(),
        ...(server
          ? {}
          : {
              EnabledPorts: mask(),
              ...(fields.PFC.value
                ? {
                    PFCPriority: Number(fields.PFCPriority.value),
                    PFCPorts: mask(pfcChecks),
                  }
                : {}),
            }),
      });
      if (run !== seq) return;
      revision = result.Revision;
      saved = result.QoS;
      if (useSaved) useSaved.hidden = !saved;
      savedPriority = result.RDMAPriority;
      enabled = result.EnabledPorts || [];
      syncPFC(result);
      delete form.dataset.dirty;
      render();
      update();
      status(
        tr("已保存 · 版本 ", "Saved · Revision ") +
          revision +
          tr(" · 未下发", " · Not applied"),
      );
    } catch (err) {
      if (run === seq) status(err.message);
    } finally {
      if (run === seq) submit.disabled = false;
    }
  };
  if (applySwitch) applySwitch.onclick = async () => {
    if (applySwitch.disabled) return;
    const url = `/api/v1/devices/${id}/qos/apply`;
    const target = { DeviceRevision: device.Revision, Revision: revision };
    const loading = tr("正在回读并生成端口差异…", "Reading port settings and preparing changes…");
    const review = createSwitchCommandDialog(
      tr("交换机端口配置下发", "Apply switch port settings"),
      deviceLabel(name) + " · v" + revision,
    );
    form.inert = true;
    status(loading);
    function report(message, failed = false) {
      status(message);
      review.progress(message, failed);
    }
    let submitted = false;
    try {
      const plan = await request(url, "POST", target);
      if (!form.isConnected) return;
      if (!plan.Commands?.length) {
        report(tr("可下发项已一致，Onyx 不下发标记概率。", "Applicable settings match. Onyx omits probability."));
        return;
      }
      review.output.textContent = plan.Commands.join("\n");
      const confirmed = await review.confirm(tr(
        "请确认相关业务已排空。PFC 模式影响端口所有优先级。仅修改运行配置，中断时部分变更可能已生效。Onyx 不下发标记概率。",
        "Drain the affected ports first. PFC mode affects every priority on a port. Changes to running configuration may partially apply on failure. Onyx omits probability.",
      ));
      if (!confirmed || !form.isConnected) {
        status(tr("已取消，未下发", "Cancelled without applying"));
        return;
      }
      submitted = true;
      report(tr("正在下发并回读交换机端口…", "Applying and verifying switch ports…"));
      const task = await request(url, "POST", { ...target, Digest: plan.Digest, Confirm: true });
      if (task.State === "queued") {
        account.trackTask(task, (msg, bad) => {
          status(msg);
          if (bad) review.failure(msg);
          else review.progress(msg);
        }, async result => {
          if (!form.isConnected) return;
          device.Revision = Math.max(device.Revision, result.DeviceRevision);
          if (form.dataset.dirty !== "1") await load(true);
        });
        return;
      }
      await load(true);
      report(tr("已回读核验端口变更，标记概率未下发。", "Port changes verified. Probability was omitted."));
    } catch (err) {
      if (form.isConnected) review.failure(err.message);
      if (submitted) await load(true);
      status(err.message);
    } finally {
      form.inert = false;
    }
  };
  if (apply)
    apply.onclick = async () => {
      if (apply.disabled) return;
      const confirmed = await actionDialog({
        title: tr("下发无损配置", "Apply QoS settings"),
        subject: deviceLabel(name) + " · v" + revision,
        message: [
          qosText(saved, true, true),
          "ECN NP/RP · UP 3",
          saved.NP || saved.RP || saved.PFC
            ? tr("启用 DSCP 信任", "Enable DSCP trust") + " · RDMA DSCP 26 → UP 3 · CNP DSCP 48 → UP 6" : "",
          saved.NP || saved.RP ? "RoCE ToS 106 · CNP DSCP 48" : "",
          interfaces.map((i) => i.Name).join(", "),
        ].filter(Boolean).join("\n"),
        warning: tr(
          "请确认以上物理接口的业务已排空。",
          "Confirm traffic has been drained from the listed NICs.",
        ),
        action: tr("确认下发", "Apply"),
      });
      if (!confirmed || apply.disabled) return;
      form.inert = true;
      status(
        tr(
          "正在核对物理口（PF）、下发并回读…",
          "Checking PFs, applying and verifying…",
        ),
      );
      try {
        const result = await request(
          endpoint.replace("/qos?", "/qos/apply?"),
          "POST",
          { Revision: revision, Confirm: true },
        );
        if (result.State === "queued") {
          account.trackTask(result, status, async () => {
            if (!form.isConnected) return;
            const latest = (await request("/api/v1/devices")).find(d => d.ID === id);
            if (latest) { device.Revision = latest.Revision; device.Snapshot = latest.Snapshot; }
            if (form.dataset.dirty !== "1") await load();
          });
          return;
        }
        if (result.Refreshed) {
          const devices = await request("/api/v1/devices");
          const latest = devices.find((d) => d.ID === id);
          if (latest) {
            device.Revision = latest.Revision;
            device.Snapshot = latest.Snapshot;
          }
        }
        await load();
        status(
          tr("已回读核验 · 修改项 ", "Verified · Changes ") +
            result.Changed +
            (result.Refreshed ? "" : tr(" · 请重扫", " · Rescan needed")),
        );
      } catch (err) {
        status(err.message);
      } finally {
        form.inert = false;
      }
    };
  preview.onclick = async () => {
    if (changes.length && saved && !preview.disabled) {
      const target = new URL(location.href);
      target.searchParams.set("tab", "performance");
      await navigate(target);
      if (location.href !== target.href) return;
      window.dispatchEvent(
        new CustomEvent("qos-plan", {
          detail: { Name: name, changes },
        }),
      );
    }
  };
  load();
}
