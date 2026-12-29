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
    b.Primary ? tr("主口 ", "Primary ") + b.Primary : "",
    b.MIIMon ? b.MIIMon + " ms" : "",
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
        Primary:
          i.BondMode === "active-backup"
            ? members.find((n) => n.MemberState === "active")?.Name
            : "",
      });
    }
  const box = document.createElement("section");
  box.className = "bondBox";
  form.querySelector(".netRows").before(box);
  let goals = [],
    revision = 0;
  const canRun = canConfigureLinux(d);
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
          if (!config.LACP)
            issues.add(tr("对端聚合状态未知", "Unknown aggregation state"));
          if (config.LLDP !== "on")
            issues.add(tr("请确认对端 LLDP 已开启", "Verify LLDP is on"));
          if (b.Mode === "active-backup" && config.Group)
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
            const allowed =
              config.Mode === "trunk" &&
              config.VLANs.split(",").some((s) => {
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
        } else
          issues.add(
            tr(
              "缺少对端配置，请人工核对",
              "No peer configuration. Verify manually.",
            ),
          );
      } else issues.add(tr("接线未确认", "Unconfirmed wiring"));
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
    el.innerHTML =
      rows.join("") +
      `<div class="failure">${esc([...issues].join(" · "))}</div>`;
  }
  function commit(b, net) {
    goals = goals.filter((x) => x.Name !== b.Name);
    if (!b.Remove || observed.has(b.Name)) goals.push(b);
    onChange(net);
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
        primary = f.Primary.value || b?.Primary;
      f.Hash.closest(".bondPair").hidden = !lacp;
      f.Primary.parentNode.hidden = lacp;
      f.Primary.replaceChildren(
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
            "交换机两口保持独立，关闭 LACP，放通相同 VLAN。核对 MTU、无损策略和 MAC 迁移。",
            "Use standalone switch ports with LACP off and matching VLANs. Check MTU, lossless settings and MAC moves.",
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
      };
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
        : tr("此节点仅支持保存目标。", "Targets only for this node.");
    box.querySelector(".bondItems").before(hint);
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
