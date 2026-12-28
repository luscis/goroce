// Generate text only. The command view has no transport or write endpoint.
function mountQoSCommands(root, device, snapshot) {
  const driver = device?.Driver;
  const onyx = driver === "onyx-ssh", sonic = driver === "sonic-ssh";
  const hardware = onyx || sonic || driver === "nxos-ssh";
  const platform = onyx ? "NVIDIA Onyx" : sonic ? "SONiC" : "Cisco NX-OS";
  const panel = document.createElement("details");
  panel.className = "panel qosCommands";
  panel.innerHTML = `<summary>${icon("preview")}${tr("等价命令", "Equivalent commands")} · ${platform}${panelNote(tr("按端口生成只读预览，复制不会执行命令。", "Preview per-port commands. Copying does not execute them."))}</summary>
    <div class="row"><div class="buttons">
      <select aria-label="${tr("命令来源", "Command source")}" data-source>
        ${hardware ? `<option value="actual">${tr("设备回读", "Device readback")}</option>` : ""}
        <option value="target">${tr("当前表单", "Current form")}</option>
        <option value="check">${tr("核对命令", "Verification commands")}</option>
      </select>
      <select data-port aria-label="${tr("命令端口", "Command port")}"></select>
    </div><button type="button">${glyph("copy")}${tr("复制命令", "Copy commands")}</button></div>
    <small class="commandNote"></small><pre tabindex="0"></pre><small role="status"></small>`;
  root.querySelector(".qosObserved").before(panel);
  const source = panel.querySelector("[data-source]"), port = panel.querySelector("[data-port]");
  const copy = panel.querySelector("button"), out = panel.querySelector("pre");
  const status = panel.querySelector("[role=status]");
  function render() {
    panel.hidden = false;
    if (!panel.open) return;
    const data = snapshot();
    if (!port.options.length) {
      port.add(new Option(tr("全部端口", "All ports"), ""));
      for (const p of data.ports) port.add(new Option(p.name, p.name));
    }
    if (port.value) data.ports = data.ports.filter((p) => p.name === port.value);
    const { text, note } = switchCommandText(driver, source.value, data);
    panel.querySelector(".commandNote").textContent = note;
    out.textContent = text || tr("缺少可转换的参数，请核对接口回读或补全表单。", "No commands available. Check readback or complete the form.");
    copy.disabled = !text;
    status.textContent = "";
  }
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(out.textContent);
      status.textContent = tr("已复制", "Copied");
    } catch {
      window.getSelection().selectAllChildren(out);
      status.textContent = tr("已选中，请手动复制", "Selected. Copy manually.");
    }
  };
  panel.ontoggle = source.onchange = port.onchange = render;
  return {
    render,
    target() { source.value = "target"; },
    reset() { panel.hidden = true; source.selectedIndex = 0; out.textContent = ""; },
  };
}

function switchCommandText(driver, source, { priority, pfcPriority, ports }) {
  const onyx = driver === "onyx-ssh", sonic = driver === "sonic-ssh";
  const actual = source === "actual";
  const notes = new Set(), lines = [], profiles = new Map();
  if (actual) priority = pfcPriority = 3;
  const note = (zh, en) => notes.add(tr(zh, en));
  const result = () => ({ text: lines.join("\n"), note: [...notes].join(" ") });
  const valid = (n, max) => Number.isInteger(n) && n >= 0 && n <= max;
  const only = ports.length === 1;
  if (source === "check") {
    note("仅查询配置，不修改设备。", "Read-only verification.");
    if (sonic) {
      for (const table of ["PORT_QOS_MAP", "QUEUE", "WRED_PROFILE"])
        lines.push("sonic-cfggen -d --var-json " + table);
    } else if (onyx) {
      lines.push("show dcb priority-flow-control", "show qos");
      for (const { name } of ports)
        if (/^Eth\d+\/\d+(?:\/\d+)?$/.test(name))
          lines.push("show interfaces ethernet " + name.slice(3) + " congestion-control");
    } else {
      lines.push("show interface priority-flow-control", "show running-config ipqos");
      if (only && /^Eth\d+\/\d+(?:\/\d+)?$/.test(ports[0].name))
        lines.push("show queuing interface ethernet " + ports[0].name.slice(3));
    }
    return result();
  }
  note("仅供核对，不会下发。请先确认现有队列、缓冲和优先级映射。", "Preview only. Verify queues, buffers and priority mappings first.");
  if (!valid(priority, 7) || !valid(pfcPriority, 7)) return result();
  if (sonic) {
    note("仅预览 CONFIG_DB 片段。合并前请保留其他 PFC 优先级和 WRED 参数。", "CONFIG_DB fragment only. Preserve other PFC priorities and WRED settings when merging.");
  } else if (onyx) {
    note("Onyx 命令不含标记概率。关闭拥塞控制也会影响 RED。", "Onyx omits marking probability. Disabling congestion control also affects RED.");
  } else {
    note("使用 NX-OS 八队列示例。请合并到现有策略，并在 network-qos 对应类核对 pause pfc-cos " + pfcPriority + "。", "NX-OS eight-queue example. Merge with existing policies and verify pause pfc-cos " + pfcPriority + " in the matching network-qos class.");
  }
  const config = { PORT_QOS_MAP: {}, QUEUE: {}, WRED_PROFILE: {} };
  let globalPFC = false, systemPolicy;
  for (const { name, detail: d, ...entry } of ports) {
    const q = entry[source];
    if (!q && !d) continue;
    const enabled = q?.Marking;
    const min = q?.MinKiB ?? (actual && q?.MaxKiB != null ? 0 : null);
    const max = q?.MaxKiB, prob = q?.Probability;
    const curve = valid(min, 1073741823) && valid(max, 1073741824) && min <= max;
    const probability = valid(prob, 100) && prob > 0;
    if (sonic) {
      if (!/^Ethernet\d+$/.test(name)) continue;
      if (q?.PFC != null) config.PORT_QOS_MAP[name] = { pfc_enable: q.PFC ? String(pfcPriority) : "" };
      if (enabled === false || (enabled && curve && probability)) {
        const profile = "GOROCE_" + name + "_" + priority;
        config.QUEUE[name + "|" + priority] = { wred_profile: profile };
        config.WRED_PROFILE[profile] = enabled ? {
          ecn: "ecn_green", green_min_threshold: String(min * 1024),
          green_max_threshold: String(max * 1024), green_drop_probability: String(prob),
        } : { ecn: "ecn_none" };
      }
      continue;
    }
    // Never copy untrusted CLI names or descriptions into command text.
    const id = /^Eth(?:ernet)?(\d+\/\d+(?:\/\d+)?)$/.exec(name)?.[1]
      || (!driver && /^P\d+$/.test(name) ? "1/" + name.slice(1) : null);
    if (!id) continue;
    const commands = [];
    if (onyx) {
      const tc = priority === 3 ? d?.TrafficClass : null;
      if (enabled != null && !valid(tc, 7)) {
        note("未确认 TC 映射的端口省略 ECN 命令。", "ECN omitted for ports without a verified TC mapping.");
      } else if (enabled != null) {
        const base = "traffic-class " + tc + " congestion-control";
        const mode = actual && ["red", "both"].includes(d?.Mode) ? d.Mode : enabled ? "ecn" : "none";
        if (mode === "none") commands.push("no " + base);
        else if (actual && /^\d+%$/.test(d?.Minimum) && /^\d+%$/.test(d?.Maximum))
          commands.push(base + " " + mode + " minimum-relative " + parseInt(d.Minimum, 10) + " maximum-relative " + parseInt(d.Maximum, 10));
        else if (curve) commands.push(base + " " + mode + " minimum-absolute " + min + " maximum-absolute " + max);
        else note("未读到完整的 ECN 阈值，相关命令已省略。", "ECN commands omitted for incomplete thresholds.");
      }
    } else if (enabled != null && (enabled || !actual)) {
      const policy = actual && d?.Policy && /^[a-zA-Z0-9_.-]{1,40}$/.test(d.Policy) ? d.Policy : "GOROCE-Q" + priority + (enabled ? "-ECN" : "-OFF");
      const cls = actual && /^c-out-(?:8q-)?q3$/.test(d?.Class) ? d.Class : "c-out-8q-q" + (priority || "default");
      const weight = actual ? d?.Weight : 0;
      if (!actual && enabled) note("示例按 UP 同号队列生成，WRED 权重取 0。", "Examples assume the queue matches UP and use WRED weight 0.");
      if (!enabled || (curve && probability && valid(weight, 15))) {
        const command = enabled ? "random-detect minimum-threshold " + min + " kbytes maximum-threshold " + max + " kbytes drop-probability " + prob + " weight " + weight + " ecn" : "no random-detect";
        profiles.set(policy, ["policy-map type queuing " + policy, "  class type queuing " + cls, "    " + command, "  exit", "exit"]);
        if (actual && d?.System) {
          systemPolicy = policy;
          note("该队列策略绑定在系统级，适用于继承它的全部端口。", "The system policy applies to every port inheriting it.");
        } else commands.push("service-policy type queuing output " + policy);
      } else note("缺少阈值、概率或权重，相关 ECN 命令已省略。", "ECN commands omitted where thresholds, probability or weight are unavailable.");
    }
    const mode = actual ? d?.PFCAdmin?.toLowerCase() : q?.PFC == null ? null : q.PFC ? "on" : "off";
    if (["on", "off", "auto"].includes(mode)) {
      commands.push((onyx ? "dcb " : "") + "priority-flow-control mode " + mode);
      globalPFC ||= !!q?.PFC;
      note("端口 PFC 模式影响该端口全部 PFC 优先级。", "Port PFC mode affects all PFC priorities on that port.");
    }
    if (commands.length) lines.push("interface ethernet " + id, ...commands.map((s) => "  " + s), "exit");
  }
  if (sonic) {
    if (Object.values(config).some((table) => Object.keys(table).length))
      lines.push("sonic-cfggen -a '" + JSON.stringify(config, null, 2) + "' --print-data");
  } else if (lines.length || systemPolicy) {
    if (systemPolicy) lines.unshift("system qos", "  service-policy type queuing output " + systemPolicy, "exit");
    if (onyx && globalPFC) lines.unshift("dcb priority-flow-control enable", "dcb priority-flow-control priority " + pfcPriority + " enable");
    lines.unshift("configure terminal", ...[...profiles.values()].flat());
    lines.push("end");
  }
  return result();
}
