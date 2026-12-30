function bondSummary(state) {
  const b = state.Bond;
  if (b.Remove) return b.Name + " · " + tr("无聚合", "No bond");
  return [
    b.Name,
    b.Mode === "802.3ad"
      ? "LACP"
      : b.Mode === "active-backup"
        ? tr("主备", "Active-backup")
        : b.Mode,
    (b.Members || []).join(" + "),
    b.Hash,
    b.Rate,
    b.Primary ? tr("主口 ", "Primary ") + b.Primary :
      b.Mode === "active-backup" ? tr("自动选择主口", "Automatic primary") : "",
    b.MIIMon ? b.MIIMon + " ms" : "",
    b.UpDelay ? "updelay " + b.UpDelay + " ms" : "",
    b.DownDelay ? "downdelay " + b.DownDelay + " ms" : "",
    ...(state.Links || []).map((l) =>
      [
        l.VLAN ? "VLAN " + l.VLAN : tr("无标签", "Untagged"),
        l.VLAN ? l.VLANDevice || l.Interface + "." + l.VLAN : "",
        l.MTU ? "MTU " + l.MTU : "",
        l.Up == null ? "" : l.Up ? "UP" : "DOWN",
        ...(l.Addresses || []),
      ]
        .filter(Boolean)
        .join(" · "),
    ),
  ]
    .filter(Boolean)
    .join(" · ");
}
function ifcfgDifferences({Bond: boot, Ports, Links}, snapshot) {
  const actual = snapshot.Bonds?.find(b => b.Name === boot.Name);
  const diff = new Set();
  if (!actual) return [tr("未发现运行中的 Bond", "No live bond")];
  if (actual.Members.length !== boot.Members.length || boot.Members.some(m => !actual.Members.includes(m)))
    diff.add(tr("成员口", "Members"));
  for (const key of ["Mode", "Primary", "MIIMon", "UpDelay", "DownDelay", "Hash", "Rate"])
    if ((boot[key] || "") !== (actual[key] || "")) diff.add(key);
  for (const port of Ports) {
    const nic = snapshot.Interfaces.find(n => n.Name === port.Interface);
    if (!nic || nic.Bond !== boot.Name) diff.add(port.Interface);
    if (port.MTU && port.MTU !== nic?.MTU) diff.add(port.Interface + " MTU");
  }
  const live = (snapshot.Networks || []).filter(row => row.Interface === boot.Name);
  if (live.length !== Links.length) diff.add("VLAN");
  for (const row of Links) {
    const name = row.VLANDevice || row.Interface;
    const active = live.find(n => n.VLAN === row.VLAN && n.VLANDevice === row.VLANDevice);
    if (!active) { diff.add(name); continue; }
    if (row.MTU && row.MTU !== active.MTU) diff.add(name + " MTU");
    if (row.Up !== active.Up) diff.add(name + " UP");
    const ips = (active.Addresses || []).filter(ip => !/^(fe[89ab][0-9a-f]:|169\.254\.)/i.test(ip));
    if (ips.length !== row.Addresses.length || row.Addresses.some(ip => !ips.includes(ip))) diff.add(name + " IP");
  }
  return [...diff];
}

function mountBonds(form, ctx, links, onChange) {
  const { device: d, devices, interfaces, request, popup, modal, lab } = ctx;
  const allowed = currentUser.Permissions.some(
    (p) => p === "admin" || p === "network",
  );
  const apply =
    currentUser.Permissions.some((p) => p === "admin" || p === "apply") &&
    allowed;
  const snap = d.Snapshot;
  const observed = new Map((snap.Bonds || []).map((b) => [b.Name, b]));
  for (const i of interfaces)
    if (i.Bond && !observed.has(i.Bond)) {
      const members = interfaces.filter((n) => n.Bond === i.Bond);
      observed.set(i.Bond, {
        Name: i.Bond,
        Mode: i.BondMode,
        Members: members.map((n) => n.Name),
      });
    }
  const box = document.createElement("section");
  box.className = "bondBox";
  form.querySelector(".netRows").before(box);
  let goals = [],
    revision = 0;
  const nm = snap.NetworkServices?.NetworkManager;
  const nmUnavailable = !snap.NetworkServices?.NMCLI &&
    (["inactive", "failed"].includes(nm?.ActiveState) || ["masked", "not-found"].includes(nm?.LoadState));
  const canRun = canConfigureLinux(d) && !nmUnavailable;
  const byPort = new Map();
  for (const node of devices.filter((s) =>
    switchDrivers.includes(switchModel(s.Driver)),
  )) {
    for (const n of node.Snapshot?.Neighbors || [])
      if (n.Remote === d.Name || (n.Remote === d.Hostname && devices.filter(x => x.Hostname === n.Remote || x.Name === n.Remote).length === 1)) byPort.set(n.Port, { node, port: n.Local });
  }
  for (const n of snap.Neighbors || []) {
    const matches = devices.filter(
      (s) => (s.Name === n.Remote || s.Hostname === n.Remote) && switchDrivers.includes(switchModel(s.Driver)),
    );
    const node = matches.length === 1 && matches[0];
    if (node) byPort.set(n.Local, { node, port: n.Port });
  }
  function all() {
    const m = new Map(observed);
    for (const b of goals) m.set(b.Name, b);
    return m;
  }
  const settings = new Map();
  const perf =
    lab && snap.BondLab
      ? request("/api/v1/performance").catch(() => ({}))
      : Promise.resolve({});
  function peerLabel(name) {
    const dest = byPort.get(name);
    if (!dest) return tr("LLDP 对端未知", "Unknown peer");
    return endpointLabel(dest.node.Name, dest.port);
  }
  async function compare(el, b, net) {
    // Active-backup uses independent ports. Only flag known conflicts.
    const standby = b.Mode === "active-backup";
    const group = new Set(),
      issues = new Set(),
      rows = [];
    const live = await perf;
    for (const name of b.Members) {
      const peer = byPort.get(name);
      let info = "",
        src = "";
      if (peer) {
        const { node, port } = peer;
        if (!settings.has(node.ID))
          settings.set(
            node.ID,
            request(
              `/api/v1/devices/${node.ID}/ports?name=${encodeURIComponent(node.Name)}`,
            ).catch(() => null),
          );
        const plan = (await settings.get(node.ID))?.Ports?.[port];
        const actual = live?.[node.Name]?.find((p) => p.Port === port)?.Switch;
        const config = actual || plan;
        if (config) {
          src = actual ? tr("回读", "Observed") : tr("目标", "Target");
          info = switchPortText(config).filter(Boolean).join(" · ");
          if (!standby && !config.LACP)
            issues.add(tr("对端聚合状态未知", "Unknown aggregation state"));
          if (!standby && config.LLDP !== "on")
            issues.add(tr("请确认对端 LLDP 已开启", "Verify LLDP is on"));
          if (standby && config.Group)
            issues.add(
              tr(
                "主备端口须退出聚合组并关闭 LACP",
                "Remove the port from LACP for active-backup",
              ),
            );
          if (b.Mode === "802.3ad") {
            if (config.LACP === "off")
              issues.add(tr("对端未启用 LACP", "LACP is off on the peer"));
            if (config.Group) group.add(node.Name + "/" + config.Group);
          }
          for (const l of net.filter((l) => l.Interface === b.Name && l.VLAN)) {
            if (standby && !config.Mode) continue;
            const allowed =
              config.Mode === "trunk" &&
              (config.VLANs || "").split(",").some((s) => {
                const [a, z = a] = s.split("-").map(Number);
                return a <= l.VLAN && l.VLAN <= z;
              });
            if (!allowed)
              issues.add(
                tr("请核对 Trunk VLAN ", "Check trunk VLAN ") + l.VLAN,
              );
          }
          if (
            actual &&
            plan &&
            Object.keys(plan).some((k) => plan[k] && actual[k] !== plan[k])
          )
            issues.add(
              tr(
                "交换机目标与回读不一致",
                "Switch target differs from observed state",
              ),
            );
        } else if (!standby)
          issues.add(
            tr(
              "缺少对端配置，请人工核对",
              "No peer configuration. Verify manually.",
            ),
          );
      } else if (!standby) issues.add(tr("接线未确认", "Unconfirmed wiring"));
      const label = esc(peerLabel(name));
      rows.push(
        `<div>${esc(name)} → ${peer ? `<a href="/switches?id=${peer.node.ID}&tab=ports&port=${encodeURIComponent(peer.port)}">${label}</a>` : label} <small>${esc(src)} ${esc(info)}</small></div>`,
      );
    }
    if (group.size > 1)
      issues.add(
        tr(
          "聚合组不一致，跨交换机须核对 MLAG",
          "Different groups. Verify MLAG across switches.",
        ),
      );
    el.innerHTML = rows.join("") +
      (issues.size ? `<div class="failure">${esc([...issues].join(" · "))}</div>` : "");
  }
  function commit(b, net) {
    goals = goals.filter((x) => x.Name !== b.Name);
    if (!b.Remove || observed.has(b.Name)) goals.push(b);
    onChange(net);
  }
  function showStartup(entry) {
    const { Bond: b, Links, Ports } = entry;
    const diff = ifcfgDifferences(entry, snap);
    const active = interfaces.find(n => n.Bond === b.Name && n.MemberState === "active");
    const card = document.createElement("article");
    card.className = "bondItem ifcfgBond";
    const rows = [...Ports, ...Links].map(row => [
      "ifcfg-" + (row.VLANDevice || row.Interface), row.VLAN ? "VLAN " + row.VLAN : "",
      row.MTU ? "MTU " + row.MTU : "", ...row.Addresses, "ONBOOT=" + (row.Up ? "yes" : "no"),
    ].filter(Boolean).join(" · "));
    card.innerHTML = `<div class="row"><strong>${esc(b.Name)} · ${tr("ifcfg 启动配置", "ifcfg boot settings")}</strong>
      <button type="button" data-import-ifcfg>${tr("导入为目标", "Import as target")}</button></div>
      <small>${esc(bondSummary({Bond:b}))}</small>
      <small>${active && b.Mode === "active-backup" ? tr("当前活动口 ", "Active port ") + esc(active.Name) + " · " : ""}${diff.length
        ? tr("运行配置有差异或缺少回读", "Differences or missing observations") + " · " + esc(diff.join(", "))
        : tr("与运行配置匹配", "Matches live settings")}</small>
      <details><summary>${tr("查看成员、MTU 和地址", "Members, MTU and addresses")}</summary>${rows.map(esc).join("<br>")}</details>`;
    const button = card.querySelector("button");
    const pair = availablePairs(b).some(p => p.Members.every(name => b.Members.includes(name)));
    const incompatible = Ports.some(p => !p.Up || p.Addresses.length || (p.MTU && p.MTU !== Links[0].MTU));
    button.disabled = !allowed || !pair || !b.MIIMon || incompatible;
    if (allowed && button.disabled) {
      const note = document.createElement("small");
      note.textContent = tr("导入需同卡双口、有效 miimon、成员开机启用、无独立地址且 MTU 与父接口一致。",
        "Import requires a dual-port NIC, miimon and enabled members with no standalone addresses and matching MTUs.");
      card.append(note);
    }
    button.onclick = async () => {
      const keep = links().filter(row => row.Interface !== b.Name);
      if (keep.some(row => b.Members.includes(row.Interface))) {
        form.querySelector("[role=status]").textContent = tr("请先核对并移除成员口的独立目标。", "Review and remove standalone member targets first.");
        return;
      }
      if (!await actionDialog({
        title: tr("导入 ifcfg 启动配置", "Import ifcfg boot settings"),
        subject: deviceLabel(d.Name) + " · " + b.Name,
        message: bondSummary(entry),
        warning: tr("仅替换此 Bond 和所属 VLAN 的编辑内容。保存后更新控制器目标，不修改节点文件。",
          "Replace draft settings for this bond and its VLANs. Saving updates controller targets only. Node files stay unchanged."),
        action: tr("导入", "Import"),
      })) return;
      commit(b, [...keep, ...Links]);
    };
    box.append(card);
  }
  function availablePairs(b) {
    const taken = new Set(
      [...all().values()]
        .filter((x) => !x.Remove && x.Name !== b?.Name)
        .flatMap((x) => x.Members),
    );
    for (const nic of interfaces)
      if (nic.Bond && nic.Bond !== b?.Name) taken.add(nic.Name);
    return (d.BondPairs || []).filter(({ Members }) =>
      Members.every((name) => !taken.has(name)),
    );
  }
  function edit(b) {
    const pairs = availablePairs(b);
    const options = pairs.map(({ Card, Members }, j) => {
      const checked = b
        ? Members.every((name) => b.Members.includes(name))
        : pairs.length === 1;
      return `<label><input type="radio" name="Pair" value="${j}" required ${checked ? "checked" : ""}>
        <span>${esc(Card)}<small>${Members.map((name) => esc(name) + " → " + esc(peerLabel(name))).join("<br>")}</small></span></label>`;
    });
    let n = 0;
    while (
      all().has("bond" + n) ||
      interfaces.some((i) => i.Name === "bond" + n)
    )
      n++;
    popup(
      "link",
      b ? tr("编辑 Bond", "Edit bond") : tr("创建 Bond", "Create bond"),
      `<form id="bondEditor">
  <div class="bondPair"><label>${tr("名称", "Name")}<input name="BondName" maxlength="15" required value="${esc(b?.Name || "bond" + n)}" ${b ? "readonly" : ""}></label>
  <label>${tr("聚合模式", "Mode")}<select name="Mode"><option value="802.3ad">802.3ad · LACP</option><option value="active-backup">${tr("主备", "Active-backup")} · active-backup</option></select></label></div>
  <small>${tr("选择一张双口网卡，两个物理口将一起加入 Bond。", "Select a dual-port NIC to bond both of its physical ports.")}</small>
  <div class="bondMembers">${options.join("")}</div>
  <div class="bondPair"><label>${tr("哈希策略", "Hash policy")}<select name="Hash">${["layer3+4", "layer2+3", "layer2", "encap2+3", "encap3+4"].map((k) => `<option>${k}</option>`).join("")}</select></label><label>${tr("LACP 速率", "LACP rate")}<select name="Rate"><option value="fast">Fast · 1 s</option><option value="slow">Slow · 30 s</option></select></label></div>
  <div class="bondPair"><label>${tr("主端口", "Primary port")}<select name="Primary"></select></label><label>${tr("链路检测间隔 (ms)", "Link monitoring (ms)")}<input type="number" min="1" max="60000" required name="MIIMon" value="${Number(b?.MIIMon) || 100}"></label></div>
  <div class="bondPair"><label>${tr("链路恢复延迟 (ms)", "Up delay (ms)")}<input type="number" min="0" max="60000" name="UpDelay" value="${Number(b?.UpDelay) || 0}"></label>
  <label>${tr("链路断开延迟 (ms)", "Down delay (ms)")}<input type="number" min="0" max="60000" name="DownDelay" value="${Number(b?.DownDelay) || 0}"></label></div>
  <small class="bondNote"></small><div role="alert" class="failure"></div>
  <div class="actions"><button type="button" data-cancel>${tr("取消", "Cancel")}</button><button class="add" type="submit">${tr("确认并配置网络", "Continue to network settings")}</button></div></form>`,
    );
    const editor = modal.querySelector("#bondEditor"),
      f = editor.elements;
    for (const k of ["Mode", "Hash", "Rate"])
      if (b?.[k] && [...f[k].options].some((o) => o.value === b[k]))
        f[k].value = b[k];
    const selected = () => pairs[editor.querySelector("[name=Pair]:checked")?.value]?.Members || [];
    function sync() {
      const lacp = f.Mode.value === "802.3ad",
        primary = f.Primary.options.length ? f.Primary.value : b?.Primary;
      f.Hash.closest(".bondPair").hidden = !lacp;
      f.Primary.parentNode.hidden = lacp;
      f.Primary.replaceChildren(
        new Option(tr("自动选择", "Automatic"), "", false, !primary),
        ...selected().map(
          (name) => new Option(name, name, false, name === primary),
        ),
      );
      editor.querySelector(".bondNote").textContent = lacp
        ? tr(
            "交换机两口需启用 LACP，加入同一聚合组并放通相同 VLAN。",
            "Enable LACP on both switch ports in the same group with matching VLANs.",
          )
        : tr(
            "主备模式无需配置对端聚合。交换机两口保持独立，放通相同 VLAN，支持 MAC 迁移。",
            "Active-backup needs no peer aggregation. Use independent switch ports with matching VLANs and allow MAC moves.",
          );
    }
    sync();
    editor.onchange = sync;
    editor.querySelector("[data-cancel]").onclick = () => modal.close();
    editor.onsubmit = (e) => {
      e.preventDefault();
      const members = selected(),
        name = f.BondName.value.trim(),
        net = links();
      const error = (msg) =>
        (editor.querySelector("[role=alert]").textContent = msg);
      if (
        !/^[a-zA-Z][a-zA-Z0-9_-]{0,14}$/.test(name) ||
        (!b && all().has(name)) ||
        interfaces.some((i) => i.Name === name)
      )
        return error(tr("名称无效或已占用", "Invalid or duplicate name"));
      if (members.length !== 2)
        return error(
          tr("请选择一张双口网卡", "Select one dual-port NIC"),
        );
      if (net.some((l) => members.includes(l.Interface)))
        return error(
          tr(
            "请先移除成员口的网络目标，再将地址配置到 Bond",
            "Remove member address targets first, then configure them on the bond.",
          ),
        );
      const goal = {
        Name: name,
        Members: members,
        Mode: f.Mode.value,
        MIIMon: Number(f.MIIMon.value),
        UpDelay: Number(f.UpDelay.value),
        DownDelay: Number(f.DownDelay.value),
      };
      if (goal.UpDelay % goal.MIIMon || goal.DownDelay % goal.MIIMon)
        return error(tr("链路延迟须为检测间隔的整数倍。", "Delays must be multiples of the monitoring interval."));
      if (goal.Mode === "802.3ad") {
        goal.Hash = f.Hash.value;
        goal.Rate = f.Rate.value;
      } else goal.Primary = f.Primary.value;
      if (
        !goals.some((v) => v.Name === name) &&
        !net.some((l) => l.Interface === name)
      )
        net.push(
          ...(snap.Networks || []).filter(
            (l) => l.Interface === name && (l.VLAN || l.Addresses?.length),
          ),
        );
      modal.close();
      commit(goal, net);
      form
        .querySelector(`[data-nic="${name}"]`)
        ?.scrollIntoView({ block: "nearest" });
    };
  }
  function render() {
    box.innerHTML = `<div class="row"><b>Bond · ${tr("链路聚合", "Link aggregation")}</b><button type="button" data-create-bond ${allowed ? "" : "disabled"}>${glyph("add")}${tr("创建 Bond", "Create bond")}</button></div><div class="bondItems"></div>`;
    const create = box.querySelector("[data-create-bond]");
    const available = availablePairs().length;
    create.disabled = !allowed || !available;
    create.onclick = () => edit(null);
    const rule = document.createElement("small");
    rule.className = "bondRule";
    rule.textContent = !d.BondPairs?.length
      ? tr("未发现双口网卡。仅支持同一张双口网卡的两个物理口聚合。", "No dual-port NIC found. Both ports must belong to one dual-port NIC.")
      : !available
        ? tr("没有空闲的双口网卡。可编辑或解除已有聚合。", "No free dual-port NIC. Edit or remove an existing bond.")
        : tr("仅支持同一张双口网卡的两个物理口聚合。", "Use both ports of a single dual-port NIC.");
    box.querySelector(".bondItems").before(rule);
    const hint = document.createElement("small");
    hint.textContent = canRun
      ? tr(
          "下发需 root 与 NetworkManager，仅可修改本控制器创建的 Bond。",
          "Applying requires root and NetworkManager. Only bonds created by this controller can be changed.",
        )
      : snap.BondLab && lab
        ? tr(
            "仿真变更需独立审批，仅支持 A 平面。",
            "Lab changes require separate approval on plane A.",
          )
        : nmUnavailable
          ? tr("可保存 Bond 目标。NetworkManager 不可用，无法下发或回滚。若服务状态已变更，请重新扫描。",
               "You can save bond targets. Apply and rollback require NetworkManager. Rescan after service changes.")
          : tr("此节点仅支持保存目标。", "Targets only for this node.");
    box.querySelector(".bondItems").before(hint);
    for (const entry of snap.NetworkServices?.Ifcfg || []) showStartup(entry);
    for (const b of all().values()) {
      const goal = goals.find((v) => v.Name === b.Name);
      const actual = observed.get(b.Name);
      const item = document.createElement("article");
      item.className = "bondItem";
      const label = b.Remove
        ? tr("解除聚合目标", "Removal target")
        : goal
          ? tr("目标", "Target")
          : tr("扫描结果", "Observed");
      const shown = b.Remove ? actual : b;
      item.innerHTML = `<div class="row"><strong>${esc(b.Name)} · ${label}</strong><div class="buttons"></div></div><div class="bondLinks"></div><small class="bondStatus" role="note"></small>`;
      const button = (label, key, handler, enabled = allowed) => {
        const el = document.createElement("button");
        el.type = "button";
        el.textContent = label;
        el.dataset[key] = "";
        el.disabled = !enabled;
        el.onclick = handler;
        item.querySelector(".buttons").append(el);
      };
      if (!b.Remove) {
        button(tr("编辑", "Edit"), "editBond", () => edit(b), allowed && availablePairs(b).length > 0);
        button(tr("解除聚合", "Remove bond"), "removeBond", async () => {
          const confirmed = await actionDialog({
            title: tr("解除聚合", "Remove bond"),
            subject: deviceLabel(d.Name) + " · " + b.Name,
            message: tr(
              "将删除此 Bond 及其 VLAN、地址目标。保存后仍需单独下发。",
              "This removes the bond and its VLAN and address targets. Apply separately after saving.",
            ),
            action: tr("确认解除", "Remove bond"),
          });
          if (!confirmed) return;
          commit(
            { Name: b.Name, Remove: true },
            links().filter((l) => l.Interface !== b.Name),
          );
        });
      }
      if (goal)
        button(tr("清除目标", "Clear target"), "resetBond", async () => {
          const confirmed = await actionDialog({
            title: tr("清除聚合目标", "Clear bond target"),
            subject: deviceLabel(d.Name) + " · " + b.Name,
            message: tr(
              "将清除此 Bond 的目标并恢复按扫描结果分组。",
              "This clears the bond target and restores grouping based on the scan.",
            ),
            action: tr("确认清除", "Clear target"),
          });
          if (!confirmed) return;
          goals = goals.filter((g) => g.Name !== b.Name);
          onChange(links().filter((l) => l.Interface !== b.Name));
        });
      const note = item.querySelector(".bondStatus");
      const run = async (action) => {
        if (form.dataset.dirty)
          return (note.textContent = tr(
            "请先保存网络目标",
            "Save targets first",
          ));
        const preview = action === "preview";
        if (!preview) {
          const applying = action === "apply";
          const confirmed = await actionDialog({
            title: applying
              ? tr("下发聚合配置", "Apply bond settings")
              : tr("回滚聚合配置", "Roll back bond settings"),
            subject: deviceLabel(d.Name),
            message: applying
              ? bondSummary({
                  Bond: b,
                  Links: links().filter((l) => l.Interface === b.Name),
                })
              : tr("回滚 ", "Roll back ") + b.Name,
            warning: tr(
              "此操作会修改节点网络。请确认业务已排空且有独立管理通道。",
              "This changes node networking. Confirm traffic is drained and management is independent.",
            ),
            action: applying ? tr("确认下发", "Apply") : tr("确认回滚", "Roll back"),
          });
          if (!confirmed) return;
        }
        form.inert = true;
        try {
          const url = preview
            ? "/api/v1/lab/bond/preview"
            : `/api/v1/network/bond?id=${d.ID}&name=${encodeURIComponent(d.Name)}`;
          const payload = preview
            ? {
                Action: "plan",
                Revision: revision,
                Name: d.Name,
                Bond: b.Name,
                NodeID: d.ID,
                Port: (b.Members || actual?.Members || [])[0],
              }
            : {
                Action: action,
                Revision: revision,
                Bond: b.Name,
                Confirm: true,
              };
          const r = await request(url, "POST", payload);
          if (!preview && r.State === "queued") {
            account.trackTask(r, (msg, bad) => {
              note.textContent = msg;
              note.classList.toggle("failure", !!bad);
            }, () => {});
            return;
          }
          if (preview)
            popup(
              "preview",
              tr("Bond 仿真变更", "Bond lab change") + " #" + r.ID,
              `<p>${r.State === "no-op" ? tr("配置一致，无需变更", "Already matches") : tr("待独立审批，执行后请重新扫描节点。", "Pending review. Rescan after applying.")}</p><div class="portDiff">${esc(bondSummary(r.BondBefore))}<br>→ ${esc(bondSummary(r.BondAfter))}</div><a href="/servers?id=${d.ID}&tab=performance">${tr("查看仿真变更", "View lab changes")} →</a>`,
            );
          else
            note.textContent = !r.Refreshed
              ? tr(
                  "已核验，本次扫描未完成，请重新扫描。",
                  "Verified. Rescan to refresh inventory.",
                )
              : tr("配置已核验，请刷新页面", "Verified. Refresh the page.");
        } catch (e) {
          note.textContent = e.message;
        } finally {
          form.inert = false;
        }
      };
      if (goal && snap.BondLab && lab)
        button(tr("生成仿真变更", "Preview lab change"), "planBond", () =>
          run("preview"),
        );
      if (goal && canRun && apply) {
        button(tr("下发 Bond", "Apply bond"), "applyBond", () => run("apply"));
        button(tr("回滚", "Roll back"), "undoBond", () => run("rollback"));
      }
      if (shown) {
        const caption = document.createElement("small");
        caption.textContent = bondSummary({ Bond: shown });
        item.querySelector(".bondLinks").before(caption);
        compare(item.querySelector(".bondLinks"), shown, links());
      }
      box.querySelector(".bondItems").append(item);
    }
  }
  return {
    load(policy) {
      revision = policy.Revision;
      goals = (policy.Bonds || []).slice();
    },
    goals: () => goals,
    members: () =>
      new Map(
        [...all().values()]
          .filter((b) => !b.Remove)
          .flatMap((b) => b.Members.map((n) => [n, b])),
      ),
    render,
    allowed,
  };
}
