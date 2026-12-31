// Legacy devices share model-specific choices and keep their stored ID on save.
const huaweiDriver = "huawei-s5720s-28p-si-ac";
const e550Driver = "networkos-e550-24t16x";
const comwareDriver = "h3c-comware7";
function isComwareRouter(d) {
  return d.Driver === comwareDriver && d.Snapshot?.ProductModel === "MSR36-40";
}
function nonFabricDevice(d) {
  return isComwareRouter(d) || (d.Driver === comwareDriver && d.Snapshot?.ProductModel === "WX2510H");
}
function readOnlyPorts(d) {
  return d.Driver === e550Driver || nonFabricDevice(d);
}
function portFeatures(d) {
  return isComwareRouter(d) ? ["lldp"] : ["lldp","lacp","vlan"];
}
const switchDrivers = ["fakenos", "sonic-ssh", "cisco-93180yc-fx3", "nvidia-msn2010-cb2f", "maipu-nss5820-54xqfp", huaweiDriver, comwareDriver, e550Driver];
function switchModel(mode) {
  if (mode === "nxos-ssh") return "cisco-93180yc-fx3";
  if (mode === "onyx-ssh") return "nvidia-msn2010-cb2f";
  return mode;
}
function usesTelnet(d) {
  return d.AccessMethod ? d.AccessMethod === "telnet" : d.Driver === huaweiDriver;
}
function usesScanNeighbors(mode) {
  return ["cisco-93180yc-fx3", "nvidia-msn2010-cb2f", "maipu-nss5820-54xqfp", huaweiDriver, comwareDriver, e550Driver].includes(switchModel(mode));
}

function canConfigureLinux(d) {
  return d.Driver === "linux-ssh" && d.Snapshot && !d.Snapshot.BeforeJoin &&
    d.Snapshot.LLDP !== "simulated" && d.ConnectionStatus !== "pending" &&
    (d.AccessMethod === "join" || (d.AccessMethod === "ssh" && !!d.CredentialID));
}

function serviceStatus(name, unit, tool, readable) {
  const missing = unit?.LoadState === "not-found";
  const exited = unit?.ActiveState === "active" && unit.SubState === "exited";
  const state = exited ? tr("已执行 (active/exited)", "Completed (active/exited)") : {
    active: tr("运行中", "Running"), inactive: tr("未运行", "Inactive"),
    failed: tr("运行失败", "Failed"), activating: tr("启动中", "Starting"),
  }[unit?.ActiveState] || unit?.ActiveState || tr("运行状态未知", "Runtime unknown");
  const timer = unit?.Timer;
  const bootUnit = timer || unit;
  const fileState = bootUnit?.BootState || bootUnit?.UnitFileState || (bootUnit?.LoadState === "masked" ? "masked" : "");
  const boot = {
    enabled: tr("开机启用", "Enabled at boot"), disabled: tr("未开机启用", "Disabled at boot"),
    masked: tr("已屏蔽", "Masked"), "enabled-runtime": tr("临时启用", "Enabled temporarily"),
    static: tr("静态单元", "Static unit"),
    generated: tr("动态生成，开机状态待核对", "Generated unit, verify boot settings"),
  }[fileState] || fileState || tr("开机状态未知", "Boot status unknown");
  const idle = timer?.ActiveState === "active" && unit.ActiveState === "inactive";
  const service = !unit ? tr("未采集", "Not sampled")
    : missing ? tr("未找到服务", "Unit not found")
    : idle ? tr("等待触发", "Waiting for timer") : state;
  const result = unit?.LastResult;
  const lastRun = !result || missing ? "" : result === "success"
    ? tr(" · 上次执行成功", " · Last run succeeded")
    : tr(" · 上次执行失败", " · Last run failed") + " (" + result + ")";
  const timerState = !timer ? "" : timer.ActiveState === "active"
    ? tr(" · 定时器运行中", " · Timer active")
    : timer.ActiveState === "failed" ? tr(" · 定时器失败", " · Timer failed")
    : timer.ActiveState === "inactive" ? tr(" · 定时器未运行", " · Timer inactive")
    : tr(" · 定时器状态未知", " · Timer state unknown");
  const startup = unit && !missing ? lastRun + timerState + " · " + boot : "";
  const color = missing || unit?.ActiveState === "failed" || (result && result !== "success") ||
    (timer && ["inactive", "failed"].includes(timer.ActiveState)) ? "free"
    : idle || unit?.ActiveState === "active" ? "used" : unit?.ActiveState === "inactive" ? "free" : "";
  const access = readable == null ? "" : " · " + tool + (readable ? tr(" 可读取", " readable") : tr(" 不可用", " unavailable"));
  return `<div><strong>${esc(name)}</strong> <span class="diagState ${color}">${esc(service)}</span>${esc(startup)}${access}</div>`;
}

function losslessServiceStatus(snapshot) {
  const unit = snapshot?.NetworkServices?.Lossless;
  const name = tr("无损配置", "Lossless settings") + (unit?.Name ? " · " + unit.Name : "");
  const unreadable = unit && !unit.ActiveState && !unit.UnitFileState && !unit.LoadState;
  const status = unreadable
    ? `<div><strong>${esc(name)}</strong> ${tr("未能读取服务状态，请重新扫描", "Service status unavailable. Rescan the server.")}</div>`
    : serviceStatus(name, unit);
  return `<div class="losslessService">${status}</div>`;
}

function networkServiceSummary(snapshot) {
  const services = snapshot?.NetworkServices;
  const network = services?.Network;
  const manager = services?.NetworkManager;
  const showNetwork = manager?.ActiveState !== "active" && (
    network?.ActiveState === "active" ||
    (network?.LoadState === "loaded" && (
      (network.BootState || network.UnitFileState) === "enabled" ||
      !manager || ["masked", "not-found"].includes(manager.LoadState)
    ))
  );
  const readable = snapshot?.LLDP === "lldpcli" ? true : snapshot?.LLDP === "unavailable" ? false : null;
  return `<div class="networkServices">
    ${showNetwork ? serviceStatus("network.service", network) : serviceStatus("NetworkManager", manager, "nmcli", services?.NMCLI)}
    ${serviceStatus("LLDP · lldpd", services?.LLDPD, "lldpcli", readable)}
    ${losslessServiceStatus(snapshot)}
    ${services?.LLDPADActive ? `<div class="serviceWarning">${tr("lldpad 服务或套接字活跃，请核对 DCBX 管理方", "lldpad service or socket is active. Check DCBX ownership.")}</div>` : ""}
  </div>`;
}

function mountDevices(initial, signal, groups) {
  const modal = $("#popup"),
    body = $("#body"),
    copy = $("#copy"),
    assets = $("#assets");
  if (!$("#close svg"))
    $("#close").insertAdjacentHTML("afterbegin", glyph("close"));
  const api = "/api/v1/devices";
  let devices = [];
  const choices =
    path === "/servers"
      ? ["linux-ssh"]
      : switchDrivers;
  function popup(symbol, title, html) {
    if (signal.aborted) return;
    const json = symbol === "json";
    $("#caption").innerHTML = icon(symbol) + esc(title);
    body.innerHTML = html;
    copy.hidden = !json;
    copy.innerHTML = glyph("copy") + tr("复制 JSON", "Copy JSON");
    copy.style.display = json ? "" : "none";
    if (!modal.open) modal.showModal();
  }
  $("#close").onclick = () => modal.close();
  copy.onclick = async () => {
    try {
      await navigator.clipboard.writeText(body.textContent);
      copy.innerHTML = glyph("copy") + tr("已复制", "Copied");
    } catch {
      copy.innerHTML = glyph("copy") + tr("请手动复制", "Copy manually");
    }
  };
  function showJSON(title, obj) {
    popup(
      "json",
      title,
      "<pre>" + esc(JSON.stringify(obj, null, 2)) + "</pre>",
    );
  }
  signal.addEventListener(
    "abort",
    () => {
      if (modal.open) modal.close();
      body.replaceChildren();
    },
    { once: true },
  );
  if (path === "/performance") return;
  async function request(url, method = "GET", data, reviewHost = false) {
    signal.throwIfAborted();
    const r = await account.request(url, {
      method,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(data),
    });
    signal.throwIfAborted();
    const review = reviewHost && r.headers.get("X-GoRoCE-Host-Key");
    if (!r.ok && review) {
      const { Target, Algorithm, Fingerprint, Changed, Challenge } = JSON.parse(review);
      const subject = Target + " · " + Algorithm;
      if (Changed)
        throw Error(tr("SSH 主机密钥已变化，已阻止连接。请通过设备控制台核对并由管理员处理 known_hosts。", "SSH host key changed. Connection blocked. Verify through the device console and have an administrator review known_hosts.") + " " + subject + " · " + Fingerprint);
      if (Challenge && currentUser.Permissions.includes("admin")) {
        const confirmed = await actionDialog({
          title: tr("核对 SSH 主机密钥", "Verify SSH host key"),
          subject, message: Fingerprint,
          warning: tr("请通过设备控制台或可信的运维记录核对指纹。一致后再确认，控制器将保存此主机密钥并重试。", "Compare this fingerprint with the device console or a trusted record. Confirm only if it matches. The controller will save this host key and retry."),
          action: tr("信任并重试", "Trust and retry"),
        });
        if (!confirmed) throw Error(tr("已取消，未添加主机密钥", "Cancelled. No host key added."));
        await request("/api/v1/credentials/trust-host", "POST", { Target, Fingerprint, Challenge });
        return request(url, method, data);
      }
    }
    // Keep model mismatches as failed HTTP tests, including after host trust.
    if (url === api + "/test" && r.status === 502 && r.headers.get("content-type")?.includes("application/json")) {
      const test = await r.clone().json().catch(() => null);
      if (test?.DriverMatch && test.Error) return test;
    }
    if (!r.ok) throw new Error(await account.errorText(r));
    return r.status === 204 ? null : r.json();
  }
  function error(e) {
    popup(
      "alert",
      tr("操作未完成", "Operation failed"),
      '<p class="failure">' + esc(e.message) + "</p>",
    );
  }
  const isServer = path === "/servers";
  const scoped = !!currentUser.DeviceScope;
  const canManage = !scoped || currentUser.Permissions.includes("devices");
  const canScan = !scoped || currentUser.Permissions.includes("scan");
  const permissionTitle = tr("权限标签", "Permission labels");
  const examples = isServer ? "NODE-001 / NODE-15-3" : "LEAF-A0 / SPINE-B0 / CORE-15-3";
  const nodeSuffix = /^\d+(-\d+)*$/;
  const switchSuffix = /^([a-z]\d+|\d+(-\d+)*)$/i;
  const prefixes = isServer ? ["node"] : ["leaf", "spine", "core"];
  const unbracket = (name) => name.replace(/^\[([^\]]+)\]$/, "$1");
  function bindDeviceLabel(form, d) {
    const field = form.elements.Name;
    const prefix = form.querySelector(".labelPrefix");
    const hint = form.querySelector("#labelHint");
    const suffix = isServer ? nodeSuffix : switchSuffix;
    let selected = prefixes[0];
    let original = "";
    field.value = d.PendingHostname ? "" : d.Name || "";

    function updateLabel() {
      let value = field.value.trim();
      const full = /^([a-z]+)-(.+)$/i.exec(unbracket(value));
      if (full && prefixes.includes(full[1].toLowerCase()) && suffix.test(full[2])) {
        original = full[0];
        selected = full[1].toLowerCase();
        if (!isServer) prefix.value = selected;
        field.value = value = full[2];
      }
      // An existing hostname can be outside the manual label convention.
      const keep = d.LabelWarning && value === d.Name;
      prefix.hidden = !!keep;
      // Abbreviated labels follow the lower-case discovery keys. Keep the
      // exact spelling of full labels, including on an unrelated edit.
      const key = selected + "-" + value.toLowerCase();
      const name = !value || keep ? value : key === original.toLowerCase() ? original : key;
      const valid = !value || keep || (suffix.test(value) && name.length <= 100);
      field.setCustomValidity(valid ? "" : tr("编号不符合规范，示例 ", "Use a label such as ") + examples);
      hint.textContent = valid && name
        ? deviceLabel(name)
        : tr("编号示例 ", "Examples ") + examples;
      return name;
    }
    field.oninput = updateLabel;
    if (!isServer) prefix.onchange = () => {
      selected = prefix.value;
      updateLabel();
    };
    updateLabel();
    return updateLabel;
  }
  const labelNote = (d) => {
    if (d.PendingHostname) return d.Hostname
      ? tr("主机名重复或不可用，请填写编号", "Hostname unavailable or in use. Set a device label.")
      : tr("等待采集主机名", "Awaiting hostname");
    return d.LabelWarning ? tr("编号不符合规范，示例 ", "Label does not follow the convention. Examples ") + examples : "";
  };
  const waiting = (d) => d.ConnectionStatus === "pending";
  const canUseTerminal = d => !waiting(d) && (d.CredentialID || d.AccessMethod === "join" || d.Driver === "fakenos") &&
    currentUser.Permissions.some(p => p === "admin" || p === "console");
  const joinedNode = (d) => d.AccessMethod === "join" && !waiting(d);
  const accessLabel = tr("接入方式", "Connection method");
  const methodName = (mode) => ({
    join: tr("主动加入", "Join"),
    ssh: tr("SSH 直连", "Direct SSH"),
  }[mode] || switchModel(mode));
  const deviceMethod = (d) => methodName(isServer ? d.AccessMethod || d.Driver : d.Driver);
  const canJoin = (d) => isServer && credentials.allowed &&
    (d.AccessMethod === "join" || (d.AccessMethod === "ssh" && !!d.CredentialID));
  const joinLabel = (nodes) => nodes.every(joinedNode)
    ? tr("下载升级脚本", "Download upgrade script")
    : nodes.some(joinedNode) ? tr("下载 Join / 升级脚本", "Download Join / upgrade scripts")
    : tr("下载 Join 脚本", "Download Join script");
  const joinButton = (d) => canJoin(d)
    ? `<button data-join="${d.ID}">${glyph("key")}${joinLabel([d])}</button>`
    : "";
  function planLink(d) {
    if (!d.Plan?.Interfaces?.length) return "";
    const count = reviewNodePlan(d).conflicts.size;
    const label = count
      ? tr("待确认冲突", "Conflicts") + " · " + count
      : tr("规划", "Plan") + " · " + d.Plan.Interfaces.length + tr(" 口", " NICs") +
        " / " + (d.Plan.Connections?.length || 0) + tr(" 条接线", " links");
    return `<small><a class="${count ? "conflictNote" : ""}" href="${path}?id=${d.ID}&tab=planning">${label}</a></small>`;
  }
  function statusLabel(d) {
    if (waiting(d)) return tr("已录入 · 待加入", "Enrolled · Awaiting join");
    if (d.ConnectionStatus === "offline") return tr("离线 · 最近扫描失败", "Offline · Last scan failed");
    if (d.Snapshot?.LLDP === "simulated") return tr("Linux · 仿真示例", "Linux · Simulated");
    if (!isServer) return usesTelnet(d) ? "Telnet" : "SSH";
    if (!d.AccessMethod) return methodName(d.Driver);
    return methodName(d.AccessMethod) + " · " + (d.ConnectionStatus === "connected"
      ? tr("已连接", "Connected")
      : joinedNode(d) ? tr("待回连", "Awaiting SSH") : tr("待扫描", "Pending scan"));
  }
  function scripts(selection = []) {
    popup(
      "key",
      selection.length ? joinLabel(selection) : tr("批量签发节点脚本", "Issue node scripts"),
      `<form>
    <small class="joinAddr"></small>
    <label>${selection.length ? tr("已选服务器", "Selected servers") : tr("每行填写设备编号和管理地址，可省略 NODE- 前缀。仅填地址时使用主机名", "One label and address per line. NODE- is optional. Enter just the address to use the hostname.")}
    <textarea name="nodes" ${selection.length ? "readonly" : ""} rows="${Math.min(6,selection.length || 6)}" required spellcheck="false" placeholder="node-001 10.20.0.21&#10;node-002 10.20.0.22:2222"></textarea></label>
    <small>${tr("每台节点一个 .py 文件，多台打包为 ZIP。脚本包含控制器公钥及一次性凭据，1 小时内有效。重新签发会使旧脚本失效。请通过可信渠道分发。", "One .py per node, zipped for multiple nodes. Each contains the controller public key and a one-hour, single-use token. Reissuing invalidates earlier scripts. Distribute securely.")}</small>
    ${selection.some((d) => d.CredentialID) ? `<small>${tr("注册成功后，节点将使用控制器密钥。原 SSH 凭据会解除关联，共享凭据仍会保留。", "Registration switches the node to the controller key. The shared SSH credential stays available for other devices.")}</small>` : ""}
    <small>${tr("用采集账号执行 python3 ./设备编号.py。新增控制器公钥默认允许有 Console 权限的用户以该账号交互登录。仅用于采集时加 --no-pty。已有公钥的限制保持不变。", "Run python3 ./NODE.py as the collection user. New controller keys allow Console users to sign in interactively as this account. Add --no-pty for collection only. Existing key options stay unchanged.")}</small>
    <small>${tr("升级时请用原采集账号执行。脚本核对 SSH 主机密钥指纹后更新 ~/.local/bin/goroce，保留原有 SSH 授权和设备规划。", "Run upgrades as the original collection user. The script verifies the registered SSH host key fingerprint and updates ~/.local/bin/goroce, preserving SSH access and device plans.")}</small>
    <small>${tr("节点缺少 roce-checker.service 和 goroce.service 时，Join 会安装并启用 goroce.service，用于开机恢复已下发并验证的无损配置。安装需要管理员权限。", "If neither roce-checker.service nor goroce.service exists, Join installs and enables goroce.service to restore verified lossless settings at boot. Installation requires administrator privileges.")}</small>
    <small>${tr("可加 --install-lldpd 安装并启用 lldpd，需要管理员权限。脚本用过后可执行 ~/.local/bin/goroce join --install-lldpd。", "Add --install-lldpd to install and enable lldpd with administrator privileges. After using the script, run ~/.local/bin/goroce join --install-lldpd locally.")}</small>
    <p role="status"></p><p class="failure"></p><button class="add" type="submit">${tr("生成并下载", "Generate and download")}</button><div class="pending"></div></form>`,
    );
    const form = body.querySelector("form");
    if (selection.length)
      form.elements.nodes.value = selection.map(d => d.Name + " " + d.Target).join("\n");
    async function pending() {
      try {
        const { Address, Items, Architectures } = await request("/api/v1/join-scripts");
        form.querySelector(".joinAddr").textContent =
          Address +
          " · " +
          (Address.startsWith("127.") || Address.startsWith("[::1]")
            ? tr(
                "仅本机可达，远端请配置 -join-addr",
                "Loopback only. Set -join-addr for remote nodes.",
              )
            : tr("注册入口", "Registration endpoint"));
        form.querySelector(".joinAddr").textContent += " · " + (Architectures.length
          ? "Linux " + Architectures.join(" / ")
          : tr("控制器缺少节点程序，请配置 -node-bin-dir", "No node binary. Set -node-bin-dir."));
        const box = form.querySelector(".pending");
        box.innerHTML =
          `<div class="row"><strong>${tr("待执行脚本", "Pending scripts")} · ${Items.length}</strong><button type="button" id="refreshPending">${tr("刷新", "Refresh")}</button></div>` +
          Items.map(
            (n) =>
              `<div class="row"><span>${esc(deviceLabel(n.Name))} · ${esc(n.Target)}<small>${tr("到期 ", "Expires ")}${new Date(n.Expires * 1000).toLocaleString(uiLocale)}</small></span><button type="button" class="danger" data-cancel-script="${esc(n.Name)}">${tr("撤销", "Revoke")}</button></div>`,
          ).join("");
        box.querySelector("#refreshPending").onclick = async () => {
          await pending();
          await load();
        };
        for (const b of box.querySelectorAll("[data-cancel-script]"))
          b.onclick = async () => {
            const confirmed = await actionDialog({
              title: tr("撤销节点脚本", "Revoke node script"),
              subject: deviceLabel(b.dataset.cancelScript),
              message: tr("此脚本将无法再用于注册节点。", "This script will no longer register the node."),
              action: tr("确认撤销", "Revoke"),
            });
            if (!confirmed || signal.aborted) return;
            try {
              await request(
                "/api/v1/join-scripts/" +
                  encodeURIComponent(b.dataset.cancelScript),
                "DELETE",
              );
              await pending();
            } catch (err) {
              form.querySelector(".failure").textContent = err.message;
            }
          };
      } catch (err) {
        form.querySelector(".failure").textContent = err.message;
      }
    }
    pending();
    form.onsubmit = async (e) => {
      e.preventDefault();
      const batch = selection.length
        ? selection.map(({ ID, Name, Target }) => ({ ID, Name, Target }))
        : form.elements.nodes.value
        .trim()
        .split(/\n+/)
        .map((line) => {
          const [Name, ...rest] = line.trim().split(/\s+/);
          if (!rest.length) return { Name: "", Target: Name };
          const label = unbracket(Name);
          return { Name: nodeSuffix.test(label) ? "node-" + label : label, Target: rest.join(" ") };
        });
      const btn = form.querySelector("button");
      btn.disabled = true;
      form.querySelector(".failure").textContent = "";
      try {
        const r = await account.request("/api/v1/join-scripts", {
          method: "POST",
          headers: { "Content-Type": "application/json" },
          body: JSON.stringify(batch),
        });
        if (!r.ok) throw Error(await account.errorText(r));
        const a = document.createElement("a");
        a.href = URL.createObjectURL(await r.blob());
        a.download =
          batch.length === 1 ? (batch[0].Name || "join") + ".py" : "goroce-nodes.zip";
        a.click();
        await pending();
        setTimeout(() => URL.revokeObjectURL(a.href), 30000);
        const addr = r.headers.get("X-GoRoCE-Join");
        form.querySelector("[role=status]").textContent =
          addr +
          " · " +
          (addr?.startsWith("127.") || addr?.startsWith("[::1]")
            ? tr(
                "仅本机可达。远程节点需配置 -join-addr 后重新签发。",
                "Loopback only. Set -join-addr and reissue for remote nodes.",
              )
            : tr(
                "请确认节点可以访问此注册地址。",
                "Verify access to this registration endpoint from the nodes.",
              ));
      } catch (err) {
        form.querySelector(".failure").textContent = err.message;
      } finally {
        btn.disabled = false;
      }
    };
  }
  function switchTestHTML(result) {
    const status = {
      matched: tr("驱动匹配", "Driver matched"),
      mismatch: tr("驱动不匹配", "Driver mismatch"),
      generic: tr("通用驱动", "Generic driver"),
      unknown: tr("无法确认驱动匹配", "Driver match unknown"),
    };
    const state = result.DriverMatch || "unknown";
    const title = !result.Error ? tr("连接成功", "Connected")
      : result.ExpectedModel ? tr("型号验证未通过", "Model check failed")
      : tr("采集未完成", "Collection incomplete");
    const missing = tr("未获取", "Unavailable");
    const details = [
      [tr("设备型号", "Model"), result.ProductModel || missing],
      [tr("系统版本", "Version"), result.ProductVersion || missing],
      ...(result.Hostname ? [[tr("主机名", "Hostname"), result.Hostname]] : []),
      ...(!result.Error ? [[tr("接口数", "Interfaces"), result.Interfaces]] : []),
    ];
    const note = result.ExpectedModel
      ? tr("当前驱动支持 ", "Supported by the selected driver · ") + result.ExpectedModel
      : result.Error ? tr("请检查采集命令权限后重试。", "Check read permissions and retry.") : "";
    return `<div class="row"><h3>${icon(result.Error ? "alert" : "ok")}${title}</h3>
      <span class="driverMatch" data-match="${esc(state)}">${status[state] || status.unknown}</span></div>
      <dl>${details.map(([k,v]) => `<div><dt>${k}</dt><dd>${esc(String(v))}</dd></div>`).join("")}</dl>
      ${note ? `<small>${esc(note)}</small>` : ""}`;
  }

  function edit(device) {
    const d = device || {};
    const joined = joinedNode(d);
    const modes = !isServer ? choices : device ? [d.AccessMethod] :
      credentials.allowed ? ["join", "ssh"] : ["join"];
    const optionName = (mode) => {
      if (!device && mode === "join") return tr("主动加入（推荐）", "Join (recommended)");
      mode = switchModel(mode);
      if (mode === "cisco-93180yc-fx3") return "Cisco Nexus 93180YC-FX3 · NX-OS";
      if (mode === "nvidia-msn2010-cb2f") return "NVIDIA MSN2010-CB2F · Onyx";
      if (mode === "maipu-nss5820-54xqfp") return "Maipu NSS5820-54XQFP(V1) · MyPower";
      if (mode === e550Driver) return "NetworkOS E550 24T16X";
      if (mode === comwareDriver) return "H3C Comware 7";
      if (mode === huaweiDriver) return "Huawei S5720S-28P-SI-AC · VRP";
      return methodName(mode);
    };
    const label = device ? d.Environment : groups.find(g => g.ID === params.get("environment"))?.Label;
    popup(
      device ? "edit" : "add",
      device
        ? tr("编辑接入设备", "Edit device")
        : isServer
          ? tr("新增服务器", "Add server")
          : tr("新增交换机", "Add switch"),
      `<form${isServer ? "" : ' class="switchSetup"'}>
  ${isServer ? "" : `<section class="switchSetupCard"><h3>${icon("ports")}${tr("设备信息", "Device information")}</h3>`}
  <div class="deviceLabelField">
    <label for="deviceNumber">${tr("设备编号", "Device label")}</label>
    <div class="labelParts">
      ${isServer ? '<span class="labelPrefix">NODE-</span>' :
        `<select class="labelPrefix" aria-label="${tr("编号前缀", "Label prefix")}">${prefixes.map((p) => `<option value="${p}">${p.toUpperCase()}-</option>`).join("")}</select>`}
      <input id="deviceNumber" name="Name" aria-describedby="labelHint" spellcheck="false" placeholder="${tr("留空使用主机名", "Leave blank to use hostname")}">
    </div>
    <small id="labelHint"></small>
  </div>
  ${environmentField(label, groups)}
  ${d.Hostname ? `<small class="setupHostname">${tr("主机名", "Hostname")} · ${esc(d.Hostname)}</small>` : ""}
  <label class="setupDriver">${isServer ? accessLabel : tr("驱动", "Driver")}<select name="${isServer ? "AccessMethod" : "Driver"}" aria-describedby="hint" ${device && isServer ? "disabled" : ""}>${modes
    .map((m) => `<option value="${m}" ${m === (isServer ? d.AccessMethod : switchModel(d.Driver)) ? "selected" : ""}>${optionName(m)}</option>`)
    .join("")}</select></label>
  ${isServer ? "" : `<p id="hint"></p></section>
  <section class="switchSetupCard"><h3>${icon("key")}${tr("连接与认证", "Connection and authentication")}</h3>
  <label>${tr("管理协议", "Management protocol")}<select name="AccessMethod">
    <option value="ssh">SSH</option>
    <option value="telnet" ${usesTelnet(d) ? "selected" : ""} ${credentials.allowed ? "" : "disabled"}>Telnet${credentials.allowed ? "" : tr("（需要凭据管理权限）", " (requires Credentials permission)")}</option>
  </select></label>`}
  <label>${tr("接入目标", "Management target")}<input required name="Target" ${joined ? "readonly" : ""} value="${esc(d.Target || "")}" placeholder="${tr("SSH 别名或 user@host，FakeNOS 使用 host:port", "SSH alias or user@host, host:port for FakeNOS")}"></label>
  ${joined ? "" : '<div class="authFields"></div>'}
  ${isServer ? '<p id="hint"></p>' : '</section>'}
  <div role="status" class="connectionResult" aria-live="polite"></div>
  <p class="failure" role="alert"></p><div class="actions"><button type="button" id="cancel">${glyph("close")}${tr("取消", "Cancel")}</button>${joined ? "" : `<button type="button" id="testConnection">${tr("测试连接", "Test connection")}</button>`}<button class="add" type="submit">${glyph("save")}${tr("保存并扫描", "Save and scan")}</button></div></form>`,
    );
    const form = body.querySelector("form");
    const deviceName = bindDeviceLabel(form, d);
    const selection = isServer ? form.elements.AccessMethod : form.elements.Driver;
    const preparing = () => !joined && selection.value === "join";
    let direct, telnet, simulated;
    const data = () => {
      const Name = deviceName();
      if (!joined && !preparing()) return direct(Name);
      return { Name, Driver: "linux-ssh", AccessMethod: "join", Target: form.elements.Target.value.trim() };
    };
    modal.addEventListener(
      "close",
      () => {
        form.reset();
        form.remove();
      },
      { once: true },
    );
    if (scoped) {
      const label = form.querySelector(".deviceLabelField");
      form.replaceChildren(label);
      form.insertAdjacentHTML("beforeend", `<small>${esc(d.Target)}</small><p role="alert" class="failure"></p>
        <div class="actions"><button type="button">${tr("取消", "Cancel")}</button><button type="submit" class="add">${tr("保存编号", "Save label")}</button></div>`);
      form.querySelector("button").onclick = () => modal.close();
      form.onsubmit = async event => {
        event.preventDefault();
        form.inert = true;
        try {
          await request(api + "/" + d.ID, "PUT", { Name: deviceName(), Target: d.Target, Driver: d.Driver });
          modal.close();
          await load();
        } catch (err) {
          if (modal.open) form.querySelector("[role=alert]").textContent = err.message;
          else error(err);
        } finally {
          form.inert = false;
        }
      };
      return;
    }
    if (d.CredentialID && !credentials.allowed) {
      form.innerHTML = `<p class="failure">${tr("编辑此设备需要凭据管理权限。", "Editing this device requires credentials permission.")}</p>`;
      return;
    }
    if (!joined) {
      const out = form.querySelector("[role=status]");
      form.oninput = (event) => {
        if (isServer || !event.target.matches("[name=Name],[name=Environment],.labelPrefix")) out.replaceChildren();
        form.querySelector(".failure").textContent = "";
      };
      $("#testConnection").onclick = async () => {
        if (!form.reportValidity()) return;
        form.inert = true;
        form.querySelector(".failure").textContent = "";
        out.textContent = tr(
          "正在验证连接及采集权限…",
          "Checking access and collection permissions…",
        );
        try {
          const result = await request(api + "/test", "POST", await data(), true);
          if (isServer) {
            out.textContent = tr("连接成功 · 接口数 ", "Connected · Interfaces ") + result.Interfaces;
          } else {
            out.innerHTML = switchTestHTML(result);
            out.scrollIntoView({block:"nearest"});
          }
        } catch (e) {
          out.textContent = "";
          form.querySelector(".failure").textContent = e.message;
        } finally {
          form.inert = false;
        }
      };
    }
    const hint = () => {
      if (!joined) {
        const fields = form.querySelector(".authFields");
        const nextTelnet = form.elements.AccessMethod.value === "telnet";
        fields.hidden = preparing();
        $("#testConnection").hidden = preparing();
        form.querySelector("[type=submit]").innerHTML = glyph("save") +
          (preparing() ? tr("保存", "Save") : tr("保存并扫描", "Save and scan"));
        if (preparing()) {
          fields.replaceChildren();
          direct = null;
          form.elements.Target.placeholder = "10.20.0.21:22";
        } else if (!direct || telnet !== nextTelnet || simulated !== (selection.value === "fakenos")) {
          telnet = nextTelnet;
          simulated = selection.value === "fakenos";
          // Discard entered secrets and reset the port across protocol changes.
          direct = credentials.bind(form, direct ? {} : d, isServer, telnet);
        }
      }
      const h3c = selection.value === comwareDriver;
      $("#hint").textContent = h3c ? tr(
        "自动识别 S6520-24S-SI、S7503E-M、S5560X-54C-EI、MSR36-40 和 WX2510H。采集物理口、速率、计数器、MAC 和 LLDP 邻居。路由器和无线控制器仅支持读取。",
        "Detects S6520-24S-SI, S7503E-M, S5560X-54C-EI, MSR36-40 and WX2510H. Read physical ports, speeds, counters, MAC addresses and LLDP neighbors. Routers and wireless controllers are read-only.",
      ) : {
        join: tr(
          "适合批量部署和长期管理。保存后下载 Join 脚本，在节点执行，注册成功后自动扫描。",
          "For batch deployment and ongoing management. Save, download the Join script and run it on the node. Scanning starts after registration.",
        ),
        registered: tr(
          "管理地址和 SSH 主机公钥已绑定。更换节点请先下线旧设备。",
          "The management address and SSH host key are pinned. Retire this node before replacing it.",
        ),
        ssh: tr(
          "适合已有服务器。使用 SSH 凭据和 Python 3 采集，无需安装 GoRoCE。可先测试连接，再保存并扫描。",
          "For existing servers with SSH access and Python 3. No GoRoCE installation required. Test the connection before saving and scanning.",
        ),
        [huaweiDriver]: tr(
          "华为 S5720S-28P-SI-AC · VRP · 采集 28 个千兆物理端口的状态、速率、累计计数和 LLDP 邻居。",
          "Huawei S5720S-28P-SI-AC · VRP · Read status, speeds, counters and LLDP neighbors for 28 GE ports.",
        ),
        "maipu-nss5820-54xqfp": tr(
          "迈普 NSS5820-54XQFP(V1) · 采集物理端口、速率、累计计数和 LLDP。可核对 CoS 3 的 PFC 和全局 ECN。登录后需直接进入 # 提示符。",
          "Maipu NSS5820-54XQFP(V1) · Read physical ports, link speeds, counters and LLDP. Verify CoS 3 PFC and global ECN. Login must open at a # prompt.",
        ),
        "cisco-93180yc-fx3": tr(
          "Cisco Nexus 93180YC-FX3 · 采集端口、计数器、LLDP、PFC 和队列策略。需要 NX-OS JSON 输出和查看 QoS 配置的权限。",
          "Cisco Nexus 93180YC-FX3 · Read ports, counters, LLDP, PFC and queuing policies. Requires NX-OS JSON output and access to QoS settings.",
        ),
        "nvidia-msn2010-cb2f": tr(
          "NVIDIA MSN2010-CB2F · Onyx · 采集端口状态、速率、累计计数、优先级 3 的 ECN / PFC 配置和 LLDP 邻居。账号需能执行 enable 和 show inventory。",
          "NVIDIA MSN2010-CB2F · Onyx · Read port status, speed, counters, priority 3 ECN/PFC settings and LLDP neighbors. Requires enable and show inventory.",
        ),
        [e550Driver]: tr(
          "NetworkOS E550 24T16X · 只读采集 40 个物理口、速率、MAC、计数器、LLDP、VLAN 和聚合状态。",
          "NetworkOS E550 24T16X · Read-only access to 40 ports, speed, MAC addresses, counters, LLDP, VLANs and aggregation.",
        ),
        "sonic-ssh": tr(
          "读取 SONiC 接口计数，暂不提供接线发现。",
          "Read SONiC interface counters. LLDP discovery is unavailable.",
        ),
        fakenos: tr(
          "FakeNOS cisco_nxos 模拟器。请确认实例已启用所选协议。",
          "FakeNOS cisco_nxos simulator. Enable the selected protocol on the simulator.",
        ),
      }[joined ? "registered" : switchModel(selection.value)];
      if (!joined && !h3c && supportsPortApply(selection.value)) {
        $("#hint").textContent += tr(" 支持开启端口 LLDP 和设置 VLAN，下发需配置权限。", " Enabling port LLDP and setting VLANs require configuration access.");
      }
    };
    selection.onchange = hint;
    if (!isServer) form.elements.AccessMethod.onchange = hint;
    hint();
    $("#cancel").onclick = () => modal.close();
    form.onsubmit = async (e) => {
      e.preventDefault();
      const button = form.querySelector("button[type=submit]");
      button.disabled = true;
      try {
        const input = await data();
        const label = form.elements.Environment.value.trim();
        if (label !== (d.Environment || "")) input.Environment = label;
        const saved = await request(
          api + (d.ID ? "/" + d.ID : ""),
          d.ID ? "PUT" : "POST",
          input,
        );
        modal.close();
        await load();
        if (input.AccessMethod !== "join" || joined) await scan(saved.ID);
      } catch (err) {
        if (modal.open)
          form.querySelector(".failure").textContent = err.message;
        else error(err);
      } finally {
        button.disabled = false;
      }
    };
  }
  let neighborIndex = new Map();
  function peerLink(name, port, kind = "device", peer = neighborIndex.get(name)) {
    const label = kind === "endpoint" ? endpointHTML(peer?.Name || name, port)
      : kind === "port" ? portHTML(port)
      : kind === "count" ? String(peer.Snapshot.Neighbors.length) : deviceHTML(peer?.Name || name);
    if (!peer)
      return `<span title="${tr("无法唯一确认邻居", "Neighbor could not be uniquely identified")}">${label}</span>`;
    return `<a class="peerLink" href="${interfaceHref(peer, port)}" title="${esc(endpointLabel(name, port))}">${label}</a>`;
  }
  // Search the complete snapshot, but only mount the current page of rows.
  function discoveryList(panel, label, placeholder, columns, buildRows) {
    panel.addEventListener("toggle", () => {
      if (!panel.open || panel.querySelector("gr-pages")) return;
      panel.insertAdjacentHTML(
        "beforeend",
        `<div class="inventorySearch"><input type="search" autocomplete="off" aria-label="${label}" placeholder="${placeholder}"><small role="status"></small></div>` +
          table(columns, []),
      );
      const search = panel.querySelector("input"),
        status = panel.querySelector("[role=status]");
      const rows = buildRows().map(({ fields, cells, state }) => ({
        text: fields.join(" ").toLowerCase(),
        state: state?.toLowerCase(),
        cells,
      }));
      function filter() {
        const terms = deviceSearchText(search.value).toLowerCase().split(/\s+/).filter(Boolean);
        const hits = rows.filter((r) =>
          terms.every((term) =>
            // The English status "Matched" is also a substring of "Unmatched".
            r.state && term === "matched"
              ? r.state === term
              : r.text.includes(term) || r.state?.includes(term),
          ),
        );
        status.textContent = hits.length
          ? `${hits.length} / ${rows.length}`
          : tr("没有匹配的记录", "No matching records") + ` · 0 / ${rows.length}`;
        liveTable(panel, columns, hits.map((r) => r.cells), true);
      }
      search.oninput = filter;
      filter();
    });
  }

  function showReview() {
    const env = params.get("environment");
    const issues = env ? plan.Issues.filter(issue =>
      neighborIndex.get(issue.split(" ", 1)[0])?.EnvironmentID === env
    ) : plan.Issues;
    if (!issues.length) return;
    const panel = document.createElement("details");
    panel.className = "panel discoveryIssues";
    const reasons = {
      "未扫描": tr("未扫描", "Not scanned"),
      "缺少可确认的 LLDP 接线": tr("缺少可确认的接线发现记录", "No verified LLDP link"),
      "缺少物理卡标识": tr("缺少物理卡标识", "Missing physical card ID"),
      "跨平面，需核对聚合域及轨道": tr("跨平面，需核对聚合域及轨道", "Spans planes. Check the aggregation domain and rail."),
      "尚未确认交换机互联": tr("尚未确认交换机互联", "No verified switch link"),
    };
    const reasonKey = issue => Object.keys(reasons).find(k => issue.endsWith(" " + k));
    let note = tr("核对尚未扫描的设备和缺少邻居证据的接线。", "Review unscanned devices and unverified links.");
    if (path === "/") {
      const counts = new Map();
      for (const issue of issues) {
        const reason = reasons[reasonKey(issue)] || tr("其他", "Other");
        counts.set(reason, (counts.get(reason) || 0) + 1);
      }
      note = [...counts].sort((a,b) => b[1] - a[1]).map(([reason,n]) => reason + " × " + n).join("　·　");
    }
    panel.innerHTML = `<summary>${icon("alert")}${tr("待确认", "Needs review")} · ${issues.length}${panelNote(note)}</summary>`;
    $(path === "/" ? "#stats" : "#content").before(panel);
    discoveryList(
      panel,
      tr("搜索待确认项", "Search items for review"),
      tr("搜索设备、地址、接口、物理卡或原因", "Search device, address, port, card or reason"),
      english
        ? ["Device", "Management address", "Port / card", "Reason"]
        : ["设备", "管理地址", "接口 / 物理卡", "待确认原因"],
      () => issues.map((issue) => {
        const key = reasonKey(issue);
        const reason = key ? reasons[key] : issue;
        const subject = key ? issue.slice(0, -key.length - 1) : "";
        const split = subject.lastIndexOf(" / ");
        const name = split < 0 ? subject : subject.slice(0, split);
        const item = split < 0 ? "" : subject.slice(split + 3);
        const device = neighborIndex.get(name);
        const port = item && device?.Snapshot?.Interfaces?.some((i) => i.Name === item);
        return {
          fields: [issue, device?.Target, reason],
          cells: [
            device ? peerLink(name, port ? item : null) : esc(deviceLabel(name) || "—"),
            esc(device?.Target || "—"),
            port ? peerLink(name, item, "port") : esc(item || "—"),
            esc(reason),
          ],
        };
      }),
    );
  }

  const neighborLabel = tr("邻接", "Neighbor");
  function lldpButton(d, name) {
    return `<button type="button" class="lldpDetails" data-lldp="${d.ID}" data-iface="${esc(name)}"
      aria-label="${esc(name)} · ${tr("查看邻接信息", "View neighbor")}" aria-haspopup="dialog">${glyph("lldp")}${neighborLabel}</button>`;
  }

  // Resolve each physical interface separately, including standby bond members.
  // A newer diagnostic sample may no longer agree with the last inventory scan.
  const lldpSources = new Map();
  function portNeighbors(d, s = d.Snapshot) {
    const reports = new Map();
    for (const n of s?.Neighbors || []) {
      if (!reports.has(n.Local)) reports.set(n.Local, []);
      const scanned = s === d.Snapshot || d.Snapshot?.Neighbors?.some(old =>
        old.Local === n.Local && old.Remote === n.Remote && old.Port === n.Port);
      const link = scanned && d.LLDPPeers?.[n.Local];
      const peer = link?.Name && !link.Conflict ? neighborIndex.get(link.Name) : null;
      reports.get(n.Local).push({ n, peer, link });
    }
    const empty = s?.LLDP === "disabled" ? tr("LLDP 已关闭", "LLDP disabled") : s?.LLDP && s.LLDP !== "unavailable"
      ? tr("未发现邻居", "No neighbor") : tr("接线发现不可用", "LLDP unavailable");
    lldpSources.set(String(d.ID), { d, s, reports, empty });
    return name => {
      const summary = reports.get(name)?.map(({n, peer}) =>
        peerLink(n.Remote, n.Port, "endpoint", peer || null)).join("<br>") || empty;
      return summary + lldpButton(d, name);
    };
  }
  function showLLDP({d, s, reports, empty}, name) {
    const list = reports.get(name) || [];
    // A standby NIC may be silent. Keep the reporting direction explicit.
    if (!list.length) {
      for (const peer of devices) {
        for (const n of peer.Snapshot?.Neighbors || []) {
          const link = peer.LLDPPeers?.[n.Local];
          if (n.Port === name && link?.Name === d.Name && !link.Conflict && !link.Reciprocal)
            list.push({n, peer, link, reverse: true});
        }
      }
    }
    const methods = {
      hostname: tr("主机名一致", "Exact hostname"),
      short: tr("唯一短主机名", "Unique short hostname"),
      interface: tr("同名服务器中网卡名唯一", "Unique NIC name among servers with the same hostname"),
      reverse: tr("同名同网卡，反向 LLDP 唯一", "Same hostname and NIC, unique reverse LLDP report"),
      label: tr("设备名称匹配（无主机名）", "Inventory name (no hostname)"),
      missing: tr("未上报系统名称", "No system name"),
      unknown: tr("未找到对应设备", "No matching device"),
      ambiguous: tr("名称不唯一", "Ambiguous name"),
      conflict: tr("端口记录冲突", "Conflicting port reports"),
    };
    const row = (k, v) => `<dt>${k}</dt><dd>${esc(v || "—")}</dd>`;
    const portInfo = (device, snapshot, port) => {
      const nic = snapshot?.Interfaces?.find(i => i.Name === port);
      return row(tr("主机名", "Hostname"), device.Hostname) +
        row(tr("管理地址", "Management address"), device.Target) +
        row(tr("接口 MAC", "Interface MAC"), nic?.MAC || tr("未采集", "Not collected")) +
        row(tr("链路状态", "Link state"), [nic?.State, nic?.Speed].filter(Boolean).join(" · ")) +
        (nic?.Bond ? row("Bond", [nic.Bond, nic.MemberState].filter(Boolean).join(" · ")) : "") +
        row(tr("采集来源", "Source"), snapshot?.LLDP) +
        row(tr("采集时间", "Collected"), snapshot?.Time ? new Date(snapshot.Time).toLocaleString(uiLocale) : "—") +
        (device.Sync?.Failed ? row(tr("扫描状态", "Scan status"), tr("最近扫描失败", "Last scan failed")) : "");
    };
    const report = (direction, n, link) => `<div class="lldpReport"><b>${direction}</b>
      ${n ? `<span>${tr("系统名称", "System name")} <code>${esc(n.Remote || "—")}</code></span>
        <span>${tr("端口 ID", "Port ID")} <code>${esc(n.Port || "—")}</code></span>
        <span>${esc(methods[link?.Match] || tr("待扫描核对", "Awaiting scan"))}</span>`
        : `<span>${tr("无对应记录", "No matching report")}</span>`}</div>`;
    function evidence({n, peer, link, reverse}) {
      const port = reverse ? n.Local : n.Port;
      const status = reverse ? tr("仅对端上报", "Reported by peer only")
        : link?.Match === "conflict" || (link?.Conflict && (link.Name || list.length > 1)) ? tr("邻接冲突", "Conflicting reports")
        : link?.Reciprocal ? tr("双向确认", "Verified")
        : peer ? tr("单向上报", "One-way") : tr("未匹配", "Unmatched");
      const back = reverse ? n : peer?.Snapshot?.Neighbors?.find(other =>
        other.Local === port && other.Port === name && peer.LLDPPeers?.[port]?.Name === d.Name);
      return `<div class="lldpProof"><div class="row"><strong>${tr("关联依据", "Matching evidence")}</strong>
        <b class="${link?.Reciprocal ? "verified" : ""}">${status}</b></div>
        ${report(tr("本端上报", "Local report"), reverse ? null : n, link)}
        ${report(tr("对端上报", "Peer report"), back, peer?.LLDPPeers?.[port])}</div>`;
    }
    const dialog = document.createElement("dialog");
    dialog.className = "lldpDialog";
    dialog.setAttribute("aria-labelledby", "lldpTitle");
    dialog.innerHTML = `<div class="row"><h2 id="lldpTitle">${icon("lldp")}${neighborLabel}</h2>
      <button type="button">${glyph("close")}${tr("关闭", "Close")}</button></div>
      <div class="lldpEnds"><section><strong>${tr("本端", "Local")} · ${endpointHTML(d.Name, name)}</strong>
      <dl>${portInfo(d, s, name)}</dl></section>
      <div>${list.map(({n, peer, reverse}) => {
        const port = reverse ? n.Local : n.Port;
        return `<section><strong>${tr("对端", "Remote")} · ${peerLink(reverse ? peer.Name : n.Remote, port, "endpoint", peer || null)}</strong>
          ${peer ? `<dl>${portInfo(peer, peer.Snapshot, port)}</dl>` : ""}</section>`;
      }).join("") || `<section>${empty}</section>`}</div></div>
      ${list.map(evidence).join("")}
      <p class="lldpRule">${tr("按 LLDP 系统名称匹配主机名。无主机名时使用设备名称。同名服务器按网卡名区分，网卡也同名时核对反向 LLDP。两端上报的设备和端口互相对应才算双向确认。接口 MAC 不参与匹配。",
        "The LLDP system name matches a hostname, or the inventory name if no hostname is available. For duplicate server hostnames, check the NIC name, then the reverse LLDP report if needed. Verification requires both devices and ports to agree in reverse. Interface MAC addresses are not used.")}</p>`;
    document.body.append(dialog);
    dialog.querySelector("button").onclick = () => dialog.close();
    dialog.onclick = e => { if (e.target.closest("a")) dialog.close(); };
    dialog.onclose = () => dialog.remove();
    dialog.showModal();
  }
  document.addEventListener("click", e => {
    const button = e.target.closest("[data-lldp]");
    if (!button) return;
    const source = lldpSources.get(button.dataset.lldp);
    if (source) showLLDP(source, button.dataset.iface);
  }, {signal});
  signal.addEventListener("abort", () => $(".lldpDialog")?.close(), {once:true});

  function interfaceTable(d, configure = false) {
    const s = d.Snapshot;
    const peers = portNeighbors(d);
    const networks = new Map();
    for (const n of s.Networks || []) {
      if (!n.VLAN && !n.Addresses?.length) continue;
      if (!networks.has(n.Interface)) networks.set(n.Interface, []);
      const vlan = n.VLAN ? "VLAN " + esc(n.VLAN) : tr("未打标签", "Untagged");
      const ips = n.Addresses?.map(esc).join("<br>") || "—";
      const identity = vlanIdentity(n);
      networks.get(n.Interface).push(`<div><small>${vlan}${identity ? " · " + esc(identity) : ""}</small>${ips}</div>`);
    }
    function networkCell(i) {
      const rows = networks.get(i.Bond || i.Name);
      if (!rows) return "—";
      return (i.Bond ? `<b>${esc(i.Bond)}</b>` : "") + rows.join("");
    }
    const features = configure ? portFeatures(d) : [];
    const hasSpeed = !isServer && s.Interfaces.some(i => i.Speed);
    const render = (ports) => table(
      [
        ...(configure ? [tr("选择", "Select")] : []),
        tr("接口", "Interface"),
        tr("状态", "Status"),
        ...(hasSpeed ? [tr("速率", "Speed")] : []),
        ...(isServer ? [tr("VLAN / IP 地址", "VLAN / IP addresses")] : []),
        tr("接线发现 · 对端设备 / 端口", "LLDP neighbor / port"),
        ...(configure ? [...features.map(k => k.toUpperCase()), "MAC", tr("操作", "Actions")] : ["MAC"]),
        ...(isServer
          ? [
              "PCI",
              "HCA",
              tr("RDMA 端口", "RDMA port"),
              tr("Bond / 模式", "Bond / mode"),
              tr("成员状态", "Member state"),
            ]
          : []),
      ],
      ports.map((i, index) => [
        ...(configure
          ? [`<input type="checkbox" data-pick-port aria-label="${tr("选择", "Select")} ${esc(i.Name)}">`]
          : []),
        portHTML(i.Name) + (i.Description ? `<small class="interfaceDescription">${esc(i.Description)}</small>` : ""),
        esc(i.State || tr("未知", "Unknown")),
        ...(hasSpeed ? [esc(i.Speed || "—")] : []),
        ...(isServer ? [networkCell(i)] : []),
        peers(i.Name),
        ...(configure ? Array(features.length).fill('<div data-port-value>—</div>') : []),
        esc(i.MAC || "—"),
        ...(configure ? [portActionsHTML(i.Name, index, features)] : []),
        ...(isServer
          ? [
              esc(i.PCI || "—"),
              esc(i.RDMA?.Model || "—"),
              i.RDMA
                ? esc(
                    [i.RDMA.Device, i.RDMA.Port].filter(Boolean).join("/") ||
                      "—",
                  )
                : "—",
              i.Bond
                ? esc([i.Bond, i.BondMode].filter(Boolean).join(" / "))
                : "—",
              esc(
                {
                  active: tr("活动", "Active"),
                  backup: tr("备用", "Standby"),
                  inactive: tr("未聚合", "Detached"),
                  down: tr("断开", "Down"),
                }[i.MemberState] ||
                  i.MemberState ||
                  "—",
              ),
            ]
          : []),
      ]),
    );
    const ports = s.Interfaces || [];
    if (!isServer) return render(ports);
    const neighbors = new Set((s.Neighbors || []).map(n => n.Local));
    const visible = [], unused = [];
    for (const nic of ports) {
      const idle = nic.State === "down" && !nic.Bond && !networks.has(nic.Name) && !neighbors.has(nic.Name);
      (idle ? unused : visible).push(nic);
    }
    if (!unused.length) return render(ports);
    return (visible.length ? render(visible) : "") +
      `<details class="unusedNICs"><summary>${tr("未连接且未配置的网卡", "Disconnected, unconfigured NICs")} · ${unused.length}</summary>${render(unused)}</details>`;
  }
  function mountInterfaceSearch(root) {
    const bar = document.createElement("div");
    bar.className = "inventorySearch";
    bar.innerHTML = `<input id="interfaceSearch" type="search" autocomplete="off"
      aria-label="${tr("搜索网络接口", "Search interfaces")}"
      placeholder="${tr("搜索接口、MAC、IP、VLAN 或 LLDP 对端", "Search interface, MAC, IP, VLAN or LLDP peer")}"><small role="status"></small>`;
    const tables = [...root.querySelectorAll("gr-pages")];
    (tables[0].closest(".unusedNICs") || tables[0]).before(bar);
    const input = bar.querySelector("input");
    const summary = bar.querySelector("small");
    const macPattern = /\b(?:[\da-f]{2}[:-]){5}[\da-f]{2}\b|\b(?:[\da-f]{4}[.-]){2}[\da-f]{4}\b/gi;
    const compactMAC = mac => mac.replace(/[:.\-]/g, "");
    const indexes = new Map();
    function indexRow(row) {
      const name = row.querySelector(".portName").textContent.toLowerCase();
      const text = [...row.cells].filter(c => !c.querySelector(".portActions"))
        .map(c => c.textContent).join(" ");
      const fields = deviceSearchText(text).toLowerCase();
      const addresses = (fields.match(macPattern) || []).map(compactMAC);
      return { name, fields: [fields, ...addresses].join(" ") };
    }
    let priorOpen;
    function filter() {
      const query = input.value.trim().replace(macPattern, compactMAC);
      let count = 0;
      for (const pages of tables) {
        if (!indexes.has(pages)) indexes.set(pages, pages.rows.map(indexRow));
        const index = indexes.get(pages);
        pages.filter(query, index);
        pages.dispatchEvent(new Event("interfacefilter"));
        count += pages.total;
        const group = pages.closest(".unusedNICs");
        (group || pages).hidden = !pages.total;
        if (group) {
          if (query && priorOpen == null) priorOpen = group.open;
          group.open = query ? !!pages.total : priorOpen ?? group.open;
          if (!query) priorOpen = undefined;
        }
      }
      summary.textContent = !query ? "" : count
        ? tr(`匹配 ${count} 个接口`, `${count} matching interfaces`)
        : tr("没有匹配的接口", "No matching interfaces");
    }
    input.oninput = filter;
    root.addEventListener("portvalues", () => {
      indexes.clear();
      if (input.value.trim()) filter();
    });
  }
  function highlightInterface(port) {
    if (!port) return;
    const tables = [...assets.querySelectorAll(".detailCard gr-pages")];
    if (!tables.length) return;
    const pages = tables.find(t => t.rows.some(row => row.querySelector(".portName")?.textContent === port));
    if (!pages) {
      const note = document.createElement("p");
      note.className = "failure";
      note.textContent =
        port +
        " · " +
        tr("当前快照未发现此接口", "Interface not found in the latest scan");
      tables[0].before(note);
      return;
    }
    const folded = pages.closest(".unusedNICs");
    if (folded) folded.open = true;
    const index = pages.rows.findIndex(row => row.querySelector(".portName")?.textContent === port);
    pages.show(Math.floor(index / pageSize));
    const row = pages.rows[index];
    row.setAttribute("aria-current", "true");
    requestAnimationFrame(() => {
      if (row.isConnected) row.scrollIntoView({ block: "nearest" });
    });
  }
  function specs(s) {
    // Legacy lab endpoints simulate RDMA and LLDP only. Keep the example
    // profile separate from collected snapshots and raw JSON.
    if (s?.LLDP === "simulated" && !s.Hardware)
      return {
        CPUs: 32,
        CPUModel: tr("仿真示例 · 逻辑处理器", "Simulated logical processors"),
        CPUBusy: 25,
        MemTotal: 128 * 2 ** 30,
        MemAvailable: 80 * 2 ** 30,
        Disks: [{ Mount: "/", Total: 512 * 2 ** 30, Free: 352 * 2 ** 30 }],
      };
    return s?.Hardware;
  }
  function draw(d) {
    const s = d.Snapshot;
    return capacity.diagram(
      capacity.observed(s, isServer),
      isServer,
      specs(s),
      { name: d.Name, simulated: s?.LLDP === "simulated", peer: portNeighbors(d) },
    );
  }
  function details(d) {
    const s = d.Snapshot;
    if (!s) return;
    popup(
      "view",
      deviceLabel(d.Name) + tr(" · 接口发现", " · Interface discovery"),
      draw(d) +
        card(
          "view",
          tr("网络接口", "Interfaces"),
          interfaceTable(d),
          esc(new Date(s.Time).toLocaleString(uiLocale)),
        ) +
        '<button id="raw">' +
        glyph("json") +
        tr("快照 JSON", "Snapshot JSON") +
        "</button>",
    );
    capacity.bindPorts(body, name => lldpButton(d, name));
    $("#raw").onclick = () => showJSON(deviceLabel(d.Name), s);
  }
  async function scan(id) {
    const btn = assets.querySelector('[data-scan="' + id + '"]');
    if (btn) {
      btn.disabled = true;
      btn.innerHTML = glyph("scan") + tr("扫描中…", "Scanning…");
    }
    try {
      await request(api + "/" + id + "/scan", "POST", undefined, true);
      await load();
      const d = devices.find((o) => o.ID === id);
      if (!id && d && !modal.open) details(d);
    } catch (e) {
      error(e);
    } finally {
      if (btn) {
        btn.disabled = false;
        btn.innerHTML = glyph("scan") + tr("扫描", "Scan");
      }
    }
  }
  let params = new URLSearchParams(location.search);
  const id = Number(params.get("id"));
  function detailNav(tabs, tab, url, actions = "") {
    const symbols = {
      overview: "overview",
      planning: "link",
      ports: "view",
      network: "view",
      performance: "chart",
      qos: "tune",
    };
    return `<div class="detailNav"><div class="tabs" role="navigation" aria-label="${tr("设备详情", "Device details")}">${Object.entries(
      tabs,
    )
      .map(
        ([key, label]) =>
          `<a class="${tab === key ? "on" : ""}" ${tab === key ? 'aria-current="page"' : ""} href="${url(key)}">${glyph(symbols[key])}${label}</a>`,
      )
      .join("")}</div>${actions}</div>`;
  }
  const cardNotes = {
    view: isServer
      ? tr(
          "按物理口核对 HCA、Bond 成员与对端接线。",
          "Check each physical port, its HCA, bond membership and LLDP neighbor.",
        )
      : tr(
          "核对端口接线，单独或批量配置 LLDP、LACP 和 VLAN。",
          "Check peers and configure LLDP, LACP and VLANs on selected ports.",
        ),
    info: tr(
      "查看管理目标、采集驱动和最近一次成功扫描。",
      "Review the management target, driver and last successful scan.",
    ),
  };
  const card = (symbol, title, html, note = "", description = cardNotes[symbol]) =>
    `<div class="panel detailCard"><div class="row"><h2>${icon(symbol)}${title}${panelNote(description)}</h2><small>${note}</small></div>${html}</div>`;
  const performanceTab = tr("实时性能", "Live performance");
  const networkTab = tr("网络接口", "Interfaces");
  let subscription;
  signal.addEventListener("abort", () => subscription?.abort(), { once: true });
  let installingService = false;
  function bindServiceInstall(d) {
    const row = assets.querySelector(".losslessService");
    const unit = d.Snapshot?.NetworkServices?.Lossless;
    const permissions = currentUser.Permissions;
    if (!row || !canConfigureLinux(d) || unit?.Name !== "goroce.service" || unit.LoadState !== "not-found" ||
        !(permissions.includes("admin") || ["devices", "scan", "qos", "apply"].every(p => permissions.includes(p)))) return;
    row.insertAdjacentHTML("beforeend", `<button type="button" data-install-service>${tr("安装服务", "Install service")}</button>
      <small role="status"></small>`);
    const button = row.querySelector("button");
    const status = (message, failed = false) => {
      const current = assets.querySelector(".losslessService");
      const label = current?.querySelector("small");
      if (label) {
        label.classList.toggle("failure", failed);
        label.textContent = message;
      }
      if (failed && current?.querySelector("button")) current.querySelector("button").disabled = false;
    };
    button.disabled = installingService;
    button.onclick = async () => {
      if (button.disabled) return;
      if (assets.querySelector("form[data-dirty]")) {
        status(tr("请先保存或撤销页面上的修改。", "Save or discard your edits first."), true);
        return;
      }
      button.disabled = true;
      const endpoint = api + "/" + d.ID + "/lossless-service";
      const target = { DeviceRevision: d.Revision };
      try {
        status(tr("正在检查节点和已保存的配置…", "Checking the node and saved settings…"));
        const plan = await request(endpoint, "POST", target);
        if (!button.isConnected) return;
        status("");
        const q = plan.QoS;
        const accepted = await actionDialog({
          title: tr("安装 GoRoCE 服务", "Install GoRoCE service"),
          subject: deviceLabel(d.Name) + " · " + d.Target + " · Linux " + plan.Arch,
          message: [
            tr("程序", "Program") + "  /usr/local/libexec/goroce",
            tr("服务", "Service") + "  /etc/systemd/system/goroce.service",
            tr("配置", "Settings") + "  /etc/goroce/lossless.json",
            "",
            ...(q ? [
              tr("已保存目标", "Saved target") + " v" + plan.Revision + " · " + qosText(q, true, true),
              "PF · " + plan.Ports.join(", "),
              q.NP || q.RP || q.PFC ? "DSCP 26 → UP 3 · DSCP 48 → UP 6" : "",
              q.NP || q.RP ? "RoCE ToS 106 · CNP DSCP 48" : "",
            ] : [tr("将写入空配置，不修改网卡。后续可在「无损参数」中下发配置。",
                    "Installs an empty configuration without changing NICs. You can apply a policy later in Lossless settings.")]),
          ].join("\n").trim(),
          warning: q
            ? tr("仅安装会启用开机服务，不修改网卡。选择「安装并下发」将立即应用以上配置，请先排空相关端口的业务。",
                 "Install only enables the service at boot and leaves NICs unchanged. Install and apply changes the listed NICs immediately. Drain traffic first.")
            : tr("将通过 SSH 安装并启用开机服务，需要节点管理员权限。",
                 "Installs over SSH and enables the service at boot. Node administrator access is required."),
          secondary: q ? tr("仅安装", "Install only") : "",
          action: q ? tr("安装并下发", "Install and apply") : tr("确认安装", "Install"),
        });
        if (!accepted || !button.isConnected) return;
        const installOnly = !q || accepted === "secondary";
        const task = await request(endpoint, "POST", {
          ...target, Confirm: true, Digest: plan.Digest, ...(installOnly ? {InstallOnly:true} : {}),
        });
        installingService = true;
        account.trackTask(task, (message, failed) => {
          if (failed) installingService = false;
          status(message, failed);
        }, async () => {
          installingService = false;
          if (signal.aborted) return;
          if (!assets.querySelector("form[data-dirty]")) await load();
          else {
            const latest = (await request(api)).find(item => item.ID === d.ID);
            const current = assets.querySelector(".losslessService");
            if (latest && current) {
              d.Snapshot.NetworkServices = latest.Snapshot.NetworkServices;
              current.outerHTML = losslessServiceStatus(latest.Snapshot);
            }
          }
        });
      } catch (err) {
        status(err.message, true);
      } finally {
        button.disabled = installingService;
      }
    };
  }
  function devicePage(d) {
    const live = $("#live");
    if (live) {
      assets.after(live);
      live.hidden = true;
      live.replaceChildren();
    }
    $("#content").hidden = true;
    const s = d.Snapshot,
      ports = s?.Interfaces || [];

    const tabs = {
      overview: tr("概览", "Overview"),
      ...(isServer ? { network: networkTab, planning: tr("规划核对", "Plan review") } : { ports: networkTab }),
      ...(([huaweiDriver, comwareDriver, e550Driver].includes(d.Driver)) ? {} : { qos: tr("无损参数", "Lossless settings") }),
      performance: performanceTab,
    };
    const requested = ["ports", "lldp"].includes(params.get("tab"))
      ? isServer
        ? "network"
        : "ports"
      : params.get("tab");
    const tab = requested === "diag" ? "performance"
      : Object.hasOwn(tabs, requested) ? requested : "overview";
    const interfaceRates = tab === "performance" &&
      (!live || (!hosts.some(h => h.Name === d.Name) && !byName.has(d.Name)));
    const url = (key) => path + "?id=" + d.ID + "&tab=" + key;
    const protocol = isServer ? "" : usesTelnet(d) ? "Telnet" : "SSH";
    $("h1").innerHTML =
      `<a href="${path}">← ${active.title}</a> ${icon(path === "/servers" ? 2 : 1)} ${esc(deviceLabel(d.Name))}`;
    $("#pageDesc").textContent =
      (labelNote(d) ? labelNote(d) + " · " : "") +
      (d.Hostname ? tr("主机名 ", "Hostname ") + d.Hostname + " · " : "") +
      deviceMethod(d) +
      " · " +
      (protocol ? protocol + " · " : "") +
      d.Target +
      " · " +
      (interfaceRates
        ? tr("查看接口收发速率、丢弃和拥塞计数。", "Inspect interface rates, drops and congestion counters.")
        : tab === "performance"
        ? tr(
            "查看当前设备的端口采样、接线和告警。",
            "Port telemetry, cabling and alerts for this device.",
          )
        : tab === "planning"
          ? tr("核对规划网卡、物理接线和实际 LLDP 邻居。", "Compare planned NICs and cabling with the latest scan.")
        : tab === "network"
          ? tr(
              "核对物理接口和 Bond 成员，配置 VLAN、地址及 MTU。",
              "Review physical interfaces and Bond members, configure VLANs, addresses and MTU.",
            )
          : tr(
              "查看设备信息、接口和接线发现。",
              "Review device details, interfaces and LLDP neighbors.",
            ));
    document.title = deviceLabel(d.Name) + " · GoRoCE";
    $(".top small").textContent = tr("记录 ID　", "Record ID ") + d.ID;
    const rdma = ports.filter((i) => i.RDMA);
    const up = ports.filter((i) => capacity.state(i.State) === "used").length;
    const metrics = [
      ...(isServer
        ? [
            ["ports", tr("接口总数", "Interfaces"), ports.length],
            ["link", tr("链路 UP", "Links up"), up],
            ["hca", tr("RDMA 端口", "RDMA ports"), rdma.length],
          ]
        : []),
      ["lldp", tr("接线发现", "LLDP neighbors"), s?.Neighbors?.length ?? "—"],
    ];
    const grid = `<div class="metrics">${metrics.map(([symbol, k, v]) => `<article><small>${icon(symbol)}${k}</small><b>${s ? v : "—"}</b></article>`).join("")}</div>`;
    let html = "";
    if (tab === "overview")
      html =
        (isServer ? grid + networkServiceSummary(s) : "") +
        draw(d) +
        card(
          "info",
          tr("设备信息", "Device information"),
          `<dl>${[
            [tr("设备编号", "Device label"), d.PendingHostname ? "—" : deviceLabel(d.Name)],
            [tr("主机名", "Hostname"), d.Hostname || "—"],
            [tr("接入目标", "Management target"), d.Target],
            ...(!isServer
              ? [
                  [tr("管理方式", "Management protocol"), protocol],
                  [
                    tr("接线发现", "LLDP neighbors"),
                    s?.Neighbors?.length ?? "—",
                  ],
                ]
              : []),
            ...[...new Set(ports.map((i) => i.Bond).filter(Boolean))].map(
              (b) => [
                b,
                ports
                  .filter((i) => i.Bond === b)
                  .map((i) => i.Name + " · " + bondLabel(i))
                  .join(" / "),
              ],
            ),
            [isServer ? accessLabel : tr("驱动", "Driver"), deviceMethod(d)],
            ...(s?.ProductVersion ? [[tr("系统版本", "OS version"), ({ "cisco-93180yc-fx3": "NX-OS ", "nvidia-msn2010-cb2f": "Onyx ", "maipu-nss5820-54xqfp": "MyPower ", [huaweiDriver]: "VRP ", [comwareDriver]: "Comware ", [e550Driver]: "NetworkOS " }[switchModel(d.Driver)] || "") + s.ProductVersion]] : []),
            ...(s?.ProductModel ? [[tr("产品型号", "Product model"), s.ProductModel]] : []),
            ...(isServer ? [[tr("驱动", "Driver"), d.Driver], [tr("连接状态", "Connection status"), statusLabel(d)]] : []),
            ...(s?.BeforeJoin ? [[tr("快照", "Snapshot"), tr("托管前采集，请检查 SSH 并重新扫描", "Captured before join. Check SSH and rescan.")]] : []),
            [
              tr("数据来源", "Data source"),
              d.Driver === "fakenos"
                ? tr("FakeNOS 模拟器", "FakeNOS simulator")
                : s?.LLDP === "simulated"
                  ? tr("Linux 仿真", "Linux simulation")
                  : tr("设备采集", "Device scan"),
            ],
            [
              tr("最近采集", "Last scan"),
              s
                ? new Date(s.Time).toLocaleString(uiLocale)
                : tr("尚未采集", "Not yet scanned"),
            ],
            ...(d.Sync?.Failed ? [[tr("最近采集失败", "Last scan failed"), new Date(d.Sync.Attempted).toLocaleString(uiLocale)]] : []),
            [tr("接线发现", "LLDP"), s?.LLDP || tr("不可用", "Unavailable")],
          ]
            .map(([k, v]) => `<dt>${esc(k)}</dt><dd>${esc(v)}</dd>`)
            .join("")}</dl>`,
        );
    const interfacesTab = tab === "ports" || tab === "network";
    if (!s && !["overview", "planning", "performance"].includes(tab))
      html = tr(
        "<p>扫描设备后查看详情</p>",
        "<p>Scan the device to view details.</p>",
      );
    else if (interfacesTab) html = interfaceTable(d, !isServer);
    if (interfacesTab)
      html = card(
        "view",
        tabs[tab],
        html,
        tr(ports.length + " 个接口", "Interfaces: " + ports.length),
        readOnlyPorts(d) ? tr("查看物理端口和 LLDP 邻接。此设备只读。", "Review physical ports and LLDP neighbors. This device is read-only.") : undefined,
      );
    const counters = '<p id="diagStatus" role="status"></p><div class="diagGrid"></div>';
    const sampleNote = tr(
      `每 ${diagnosticPeriod(d) / 1000} 秒采样，按实际间隔计算速率。展开计数器查看累计值、增量和最近 5 分钟的趋势。`,
      `Sampled every ${diagnosticPeriod(d) / 1000} s. Rates use elapsed time. Expand counters for totals, deltas and 5-minute trends.`,
    ) + (usesScanNeighbors(d.Driver)
      ? tr("邻居来自最近一次扫描。", " Neighbors come from the latest scan.") : "");
    if (interfaceRates)
      html = card("chart", performanceTab, counters, '<span id="diagTime"></span>', sampleNote);
    assets.innerHTML =
      detailNav(
        tabs,
        tab,
        url,
        `<div class="buttons">${canUseTerminal(d) ? `<button data-terminal="${d.ID}">${glyph("terminal")}Console</button>` : ""}${joinButton(d)}${waiting(d) || !canScan ? "" : `<button data-scan="${d.ID}">${glyph("scan")}${tr("重新扫描", "Rescan")}</button>`}<button ${canManage ? "" : "hidden"} data-edit="${d.ID}">${glyph("edit")}${tr("编辑", "Edit")}</button><button ${canManage ? "" : "hidden"} class="danger" data-delete="${d.ID}">${glyph("delete")}${tr("删除", "Delete")}</button></div>`,
      ) +
      switchQoSAlert(d, true) +
      `<div class="detailpage ${tab === "qos" ? "panel qosCard" : ""}">${html}</div>`;
    capacity.bindPorts(assets, name => lldpButton(d, name));
    if (tab === "planning")
      mountNodePlan(assets.querySelector(".detailpage"), d, devices, request, popup, modal, load);
    if (interfacesTab && ports.length) mountInterfaceSearch(assets.querySelector(".detailCard"));
    if (tab === "ports" && !isServer && ports.length)
      mountSwitchPorts(assets.querySelector(".detailCard"), d, request, popup, modal, !!live);
    if (interfacesTab) highlightInterface(params.get("port"));
    if (tab === "performance") {
      subscription = new AbortController();
      const pageSignal = subscription.signal;
      const neighbors = sample => portNeighbors(d, sample);
      if (interfaceRates) {
        mountDiagnostics(assets, d, neighbors, pageSignal);
      } else {
        assets.querySelector(".detailpage").append(live);
        live.hidden = false;
        mountLive(devices, pageSignal);
        // Simulated port telemetry and the device's own counters are separate sources.
        const section = document.createElement("details");
        section.id = "interfaceCounters";
        section.innerHTML = `<summary>${icon("diag")}${tr("接口计数器", "Interface counters")}${panelNote(sampleNote)}</summary>
          <small id="diagTime"></small><div></div>`;
        live.querySelector("#history").before(section);
        const body = section.lastElementChild;
        let polling;
        section.addEventListener("toggle", () => {
          polling?.abort();
          body.innerHTML = section.open ? counters : "";
          if (!section.open) return;
          polling = new AbortController();
          mountDiagnostics(section, d, neighbors, AbortSignal.any([pageSignal, polling.signal]));
        }, { signal: pageSignal });
        section.open = requested === "diag";
      }
    }
    if (tab === "network" && s) {
      const peers = new Map(
        (s.Neighbors || []).map((n) => [n.Local, endpointLabel(d.LLDPPeers?.[n.Local]?.Name || n.Remote, n.Port)]),
      );
      mountNetwork(assets.querySelector(".detailpage"), {
        id: d.ID,
        name: d.Name,
        request,
        interfaces: ports.map((n) => ({ ...n, peer: peers.get(n.Name) })),
        observed: s.Networks,
        device: d, devices, popup, modal, lab: !!live,
      });
    }
    if (tab === "qos" && s) {
      const peers = new Map(
        (s.Neighbors || []).map((n) => [n.Local, endpointLabel(d.LLDPPeers?.[n.Local]?.Name || n.Remote, n.Port)]),
      );
      mountQoS(assets.querySelector(".detailpage"), {
        id: d.ID,
        name: d.Name,
        server: isServer,
        device: d,
        writable: canConfigureLinux(d),
        request,
        interfaces: (isServer ? rdma : ports).map((i) => ({
          ...i,
          peer: peers.get(i.Name),
        })),
      });
    }
    if (isServer) bindServiceInstall(d);
    const hcaGrid = tab === "overview" && isServer && assets.querySelector(".hcaGrid");
    if (hcaGrid) {
      subscription = new AbortController();
      mountHCATraffic(hcaGrid, d, subscription.signal);
    }
  }
  function editPermissionLabels(picked) {
    const labels = d => (d.PermissionLabels || []).join(", ");
    const mixed = picked.some(d => labels(d) !== labels(picked[0]));
    const choices = [...new Set(devices.flatMap(d => d.PermissionLabels || []))].sort();
    popup("key", permissionTitle, `<form id="permissionEditor">
      <strong>${tr(`已选 ${picked.length} 台设备`, `${picked.length} devices selected`)}</strong>
      <small>${esc(picked.slice(0, 4).map(d => deviceLabel(d.Name)).join(" · "))}${picked.length > 4 ? " …" : ""}</small>
      <p>${tr("保存将替换所选设备的权限标签，关联令牌的授权范围会随之改变。环境标签保持不变。", "Replace permission labels on the selected devices. Linked tokens will follow the new labels. Environment labels stay unchanged.")}</p>
      <label>${permissionTitle}<input name="labels" list="permissionChoices" autocomplete="off" required
        value="${esc(mixed ? "" : labels(picked[0]))}" placeholder="${mixed ? tr("多个不同的值", "Multiple values") : tr("例如 运维一组, 核心网", "e.g. Operations, Core")}"></label>
      <datalist id="permissionChoices">${choices.map(v => `<option value="${esc(v)}"></option>`).join("")}</datalist>
      <small>${tr("用逗号分隔，每个标签最多 48 个字符。", "Separate labels with commas. Up to 48 characters per label.")}</small>
      <label class="clearLabels"><input type="checkbox" name="clear"><span>${tr("清除所选设备的权限标签", "Clear permission labels on selected devices")}</span></label>
      <p role="alert" class="failure"></p>
      <div class="actions"><button type="button">${tr("取消", "Cancel")}</button><button type="submit" class="add">${tr("保存", "Save")}</button></div>
    </form>`);
    const form = $("#permissionEditor");
    const { labels: field, clear } = form.elements;
    clear.onchange = () => { field.disabled = clear.checked; };
    form.querySelector("button").onclick = () => modal.close();
    form.onsubmit = async event => {
      event.preventDefault();
      form.inert = true;
      try {
        const PermissionLabels = clear.checked ? [] : field.value.split(/[,，]/).map(s => s.trim());
        if (new Set(PermissionLabels).size !== PermissionLabels.length || PermissionLabels.some(s => !s || [...s].length > 48))
          throw Error(tr("标签不能重复、留空或超过 48 个字符。", "Use unique labels of 1–48 characters."));
        await request(api + "/permission-labels", "PUT", { Devices: picked.map(d => d.ID), PermissionLabels });
        modal.close();
        await load();
      } catch (err) {
        if (modal.open) form.querySelector("[role=alert]").textContent = err.message;
        else error(err);
      } finally {
        form.inert = false;
      }
    };
  }
  function bindSelection(list) {
    const checks = [...assets.querySelectorAll("[data-select]")],
      all = $("#all");
    if (!all) return;
    const selected = () =>
      checks.filter((el) => el.checked).map((el) => Number(el.dataset.select));
    const current = () => checks.filter((el) => !el.closest("tr").hidden);
    function update() {
      const ids = new Set(selected());
      const picked = list.filter((d) => ids.has(d.ID));
      const n = picked.length;
      const page = current(),
        onPage = page.filter((el) => el.checked).length;
      all.checked = page.length > 0 && onPage === page.length;
      all.indeterminate = onPage > 0 && onPage < page.length;
      $("#selection").textContent =
        tr("已选 ", "Selected ") + n + " / " + list.length;
      const tag = $("#tagDevices");
      if (tag) {
        tag.disabled = !n;
        tag.onclick = () => editDeviceEnvironments({
          Members: picked.map(d=>d.Name), Devices: picked.map(d=>d.ID),
          Label: picked.every(d=>d.Environment===picked[0]?.Environment) ? picked[0]?.Environment || "" : "",
        }, signal, groups);
      }
      const permissionButton = $("#tagPermissions");
      if (permissionButton) {
        permissionButton.disabled = !n;
        permissionButton.onclick = () => editPermissionLabels(picked);
      }
      $("#batch").disabled = !canScan || !n || picked.some(waiting);
      const issue = $("#scripts");
      if (issue) {
        issue.disabled = !picked.every(canJoin);
        issue.innerHTML = glyph("key") + (n ? joinLabel(picked) : tr("签发节点脚本", "Issue scripts"));
        issue.onclick = () => scripts(picked);
      }
    }
    all.closest("gr-pages").addEventListener("pagechange", update);
    all.onchange = () => {
      current().forEach((el) => (el.checked = all.checked));
      update();
    };
    checks.forEach((el) => (el.onchange = update));
    $("#batch").onclick = async () => {
      const ids = selected(),
        fail = [];
      assets.inert = true;
      try {
        for (const [i, key] of ids.entries()) {
          $("#selection").textContent =
            `${tr("扫描中", "Scanning")} ${i + 1} / ${ids.length}`;
          try {
            await request(api + "/" + key + "/scan", "POST");
          } catch (e) {
            if (account.leaving) throw e;
            fail.push(deviceLabel(list.find((d) => d.ID === key).Name) + " · " + e.message);
          }
        }
        await load();
        popup(
          "batch",
          tr("批量扫描完成", "Batch scan complete"),
          `<p>${tr("成功", "Succeeded")} ${ids.length - fail.length} · ${tr("失败", "Failed")} ${fail.length}</p>` +
            fail.map((e) => `<p class="failure">${esc(e)}</p>`).join(""),
        );
      } catch (e) {
        error(e);
      } finally {
        assets.inert = false;
      }
    };
    update();
    return update;
  }
  const favoriteKey = "goroce.favorite." + path;
  function actionsFor(d) {
    const favorite = localStorage.getItem(favoriteKey);
    const actions = {
      scan: tr("扫描", "Scan"),
      view: tr("接口", "Interface"),
      diag: performanceTab,
      ...(canUseTerminal(d) ? { terminal: "Console" } : {}),
      edit: tr("编辑", "Edit"),
    };
    if (!canManage) delete actions.edit;
    if (!canScan) delete actions.scan;
    if (waiting(d)) {
      delete actions.scan;
      delete actions.view;
      delete actions.diag;
    }
    const action = (key) =>
      `<button data-${key}="${d.ID}" ${key === "view" && !d.Snapshot ? "disabled" : ""}>${glyph(key)}${actions[key]}</button>`;
    return `<div class="buttons">${waiting(d) ? joinButton(d) : Object.hasOwn(actions, favorite) ? action(favorite) : ""}<button popovertarget="more-${d.ID}" data-more="${d.ID}" aria-label="${esc(deviceLabel(d.Name))} ${tr("更多操作", "More actions")}" title="${tr("更多操作", "More actions")}">${glyph("more")}</button></div><div popover id="more-${d.ID}" class="moreMenu">${waiting(d) ? "" : joinButton(d)}${Object.keys(
      actions,
    )
      .map(
        (key) =>
          `<div class="actionItem">${action(key)}<button data-fav="${key}" aria-pressed="${key === favorite}" title="${key === favorite ? tr("取消收藏", "Unpin ") : tr("收藏到列表", "Pin ")}${actions[key]}">${glyph("star")}</button></div>`,
      )
      .join(
        "",
      )}<button ${canManage ? "" : "hidden"} class="danger" data-delete="${d.ID}">${glyph("delete")}${tr("删除", "Delete")}</button></div>`;
  }
  async function load() {
    const {Devices: fresh, Environments: labels} = await request("/api/v1/navigation");
    if (signal.aborted) return;
    // A full navigation here would abort the scan that follows enrollment.
    if (fresh.length !== devices.length || fresh.some((d,i) => d.EnvironmentID !== devices[i]?.EnvironmentID || d.Name !== devices[i]?.Name)) {
      groups = labels;
      const selected = groups.find(g => g.ID === params.get("environment"));
      if (!selected && params.has("environment")) {
        params.delete("environment");
        const url = new URL(location.href);
        url.searchParams.delete("environment");
        history.replaceState(history.state, "", url);
      }
      mountEnvironment(groups, selected, signal);
    }
    devices = fresh;
    render();
  }
  function render() {
    subscription?.abort();
    if ($("#live") && path !== "/topology") $("#live").hidden = true;
    lldpSources.clear();
    neighborIndex = new Map(devices.map((d) => [d.Name, d]));
    const env = params.get("environment");
    const visible = env ? devices.filter(d => d.EnvironmentID === env) : devices;
    if (path === "/") {
      const enrolledSwitches = visible.filter(d => !d.Driver.startsWith("linux"));
      const servers = visible.length - enrolledSwitches.length;
      // Navigation already scoped the plan to this environment. Enrollment
      // can start with either device type, so choose each source separately.
      const plannedSwitches = !discovered && !enrolledSwitches.length && switches.length > 0;
      const plannedServers = !discovered && !servers && hosts.length > 0;
      const scope = env ? "?environment=" + encodeURIComponent(env) : "";
      const pending = visible.filter(d => d.Sync?.Failed || waiting(d) || !d.Snapshot || d.Snapshot.BeforeJoin);
      const total = visible.length, ready = total - pending.length;
      const status = total
        ? tr(`已采集 ${ready} / ${total} 台`, `${ready} of ${total} devices scanned`)
        : plannedSwitches || plannedServers
          ? tr("按当前环境的规划清单统计，尚未接入实机。", "Counts from this environment’s plan. No devices enrolled.")
          : tr("暂无接入设备，请先添加服务器或交换机。", "No enrolled devices. Add a server or switch to begin.");
      assets.innerHTML = `<div class="panel strip inventoryOverview">
        <div class="row"><h2>${icon("scan")}${tr("设备接入", "Device enrollment")}${panelNote(status)}</h2>
          <a href="/servers${scope}">${icon(2)}${plannedServers ? tr("规划服务器", "Planned servers") : tr("服务器", "Servers")} <b>${plannedServers ? hosts.length : servers}</b></a>
          <a href="/switches${scope}">${icon(1)}${plannedSwitches ? tr("规划交换机", "Planned switches") : tr("交换机", "Switches")} <b>${plannedSwitches ? switches.length : enrolledSwitches.length}</b></a>
        </div>
        ${total ? `<div class="capacityBar" aria-hidden="true"><i style="width:${100*ready/total}%"></i></div>` : ""}
        <div class="accessCapacity"></div>
        ${pending.length ? `<details><summary>${icon("alert")}${tr("待处理设备", "Devices needing attention")} · ${pending.length}</summary>
          <div>${pending.map(d => `<a href="${d.Driver.startsWith("linux") ? "/servers" : "/switches"}?id=${d.ID}">
            ${deviceHTML(d.Name)}${d.Sync?.Failed ? tr("采集失败", "Scan failed") : waiting(d) ? tr("待加入", "Awaiting join") : d.Snapshot?.BeforeJoin ? tr("待回连", "Awaiting SSH") : tr("未扫描", "Not scanned")} ↗</a>`).join("")}</div>
        </details>` : ""}
      </div><div class="panel switchPortOverview"></div>`;
      mountSwitchPortOverview(assets.querySelector(".switchPortOverview"), enrolledSwitches, plannedSwitches);
      mountAccessCapacity(assets.querySelector(".accessCapacity"), visible, plannedSwitches, plannedServers);
      return;
    }
    if (path === "/topology") {
      const scanned = visible.filter((d) => d.Snapshot);
      const servers = scanned.filter((d) => d.Driver.startsWith("linux"));
      const steps = discovered
        ? `<div class="row panel strip"><h2>${icon("lldp")}${tr("接线发现", "Cable discovery")}${panelNote(tr("改线后先扫描两端，再重新计算。", "Rescan both ends before recalculating."))}</h2><a href="/servers">${icon(2)} ① ${tr("服务器扫描", "Servers scanned")} <b>${servers.length}</b></a><a href="/switches">${icon(1)} ② ${tr("交换机扫描", "Switches scanned")} <b>${scanned.length - servers.length}</b></a><small>③ ${tr("物理链路", "Physical links")} ${access.length + uplinks.length}</small><small>④ ${physicalPlaneCount()} ${tr("个平面", "planes")} · ${rails.length} ${tr("条轨道", "rails")}</small><button id="recompute" title="${tr("根据最新扫描快照重新计算", "Recompute from current scans")}">${glyph("reload")}${tr("重新计算", "Recompute")}</button></div>`
        : "";
      assets.innerHTML = steps;
      const known = fabricEdges();
      const reports = visible.flatMap((d) =>
        (d.Snapshot?.Neighbors || []).map((n) => {
          const link = d.LLDPPeers?.[n.Local];
          const peer = neighborIndex.get(link?.Name) || null;
          const included = !!peer && known.has(JSON.stringify([d.Name, n.Local, peer.Name, n.Port]));
          return { d, n, peer, included, matched: !!link?.Reciprocal, conflict: !!link?.Conflict };
        }),
      );
      const matchedCount = reports.filter((r) => r.matched).length;
      const raw = document.createElement("details");
      raw.className = "panel";
      raw.id = "neighborReports";
      const note = tr(
        `按上报方向计数。按主机名和两端接口双向核对，${matchedCount} 条已匹配。Fabric 接线指已纳入规划或平面推导的链路，其他接线单独绘制，黄色表示仅一端上报且无冲突。`,
        `Counted by direction. ${matchedCount} reports match by hostname and both ports in reverse. Other links are drawn separately. Yellow indicates a one-way report without conflicts.`,
      );
      raw.innerHTML = `<summary>${icon("lldp")}${tr("接线发现 · 原始邻居记录", "Raw LLDP reports")} · ${reports.length}${panelNote(note)}</summary>`;
      discoveryList(
        raw,
        tr("搜索原始邻居记录", "Search raw LLDP reports"),
        tr("搜索设备、接口、邻居或匹配状态", "Search device, port, neighbor or status"),
        english
          ? ["Device", "Local port", "Neighbor", "Remote port", "LLDP check", "Fabric links", "Last scan"]
          : ["设备", "本端接口", "邻居", "远端接口", "LLDP 核对", "Fabric 接线", "最近扫描"],
        () => reports
          .sort((a, b) => Number(a.matched) - Number(b.matched))
          .map(({ d, n, peer, included, matched, conflict }) => {
            const state = matched ? tr("已匹配", "Matched")
              : peer && !conflict ? tr("单向上报", "One-way") : tr("未匹配", "Unmatched");
            const membership = included ? tr("已纳入", "Included") : tr("未纳入", "Outside");
            const time = new Date(d.Snapshot.Time).toLocaleString(uiLocale);
            return {
              fields: [d.Name, d.Hostname, d.Target, n.Local, n.Remote, peer?.Name, peer?.Hostname, peer?.Target, n.Port, membership, time],
              state,
              cells: [
                peerLink(d.Name, n.Local),
                peerLink(d.Name, n.Local, "port"),
                peerLink(n.Remote, n.Port, "device", peer) +
                  (peer && peer.Name.toLowerCase() !== n.Remote.toLowerCase() ? `<br><small>${esc(n.Remote)}</small>` : ""),
                peerLink(n.Remote, n.Port, "port", peer),
                state,
                membership,
                esc(time),
              ],
            };
          }),
      );
      $("#content").append(raw);
      if (discovered)
        $("#recompute").onclick = () =>
          navigate(new URL(location.href), "refresh");
      return;
    }
    const list = visible.filter((d) => choices.includes(switchModel(d.Driver)));
    if (params.has("plan") && !discovered) {
      const name = params.get("plan");
      const device = isServer
        ? hosts.find((h) => h.Name === name)
        : byName.get(name);
      if (device) {
        $("#content").hidden = true;
        $("h1").innerHTML =
          `<a href="${path}">← ${active.title}</a> ${icon(isServer ? 2 : 1)} ${esc(deviceLabel(name))}`;
        $("#pageDesc").textContent = tr(
          "规划详情 · 使用情况按接线清单计算，未采集实时负载",
          "Planned device · Usage is based on planned cabling. No live utilization data.",
        );
        const spec = device.Spec || plan.ServerDefaults;
        const count = isServer
          ? capacity.plannedHost(device, spec)
          : capacity.plannedSwitch(device, connections.get(name));
        const url = path + "?plan=" + encodeURIComponent(name);
        const supportsQoS = ![huaweiDriver, comwareDriver, e550Driver].includes(device.Naming);
        const qos = supportsQoS && params.get("tab") === "qos";
        const network =
          isServer && ["network", "ports"].includes(params.get("tab"));
        const performance = params.get("tab") === "performance";
        assets.innerHTML =
          detailNav(
            {
              overview: tr("概览", "Overview"),
              ...(isServer ? { network: networkTab } : {}),
              ...(supportsQoS ? { qos: tr("无损参数", "Lossless settings") } : {}),
              performance: performanceTab,
            },
            performance
              ? "performance"
              : network
                ? "network"
                : qos
                  ? "qos"
                  : "overview",
            (key) => (key === "overview" ? url : url + "&tab=" + key),
            `<a class="routeLink" href="/topology?device=${encodeURIComponent(name)}">${glyph("topology")}${tr("查看拓扑", "View topology")}</a>`,
          ) +
          (network || performance
            ? '<div class="detailpage"></div>'
            : qos
              ? '<div class="detailpage panel qosCard"></div>'
              : '<div class="detailpage">' +
                capacity.diagram(
                  count,
                  isServer,
                  capacity.plannedHardware(spec),
                  { planned: true, name },
                ) +
                "</div>");
        if (performance) {
          const entry = list.find((item) => item.Name === name);
          const content = entry
            ? `<a href="${path}?id=${entry.ID}&tab=performance">${icon("chart")}${tr("查看同名接入设备的实时性能", "View telemetry for the enrolled device with this name")}</a>`
            : tr(
                "规划设备尚未接入，暂无实时采样。",
                "No enrolled device with this name.",
              );
          assets.querySelector(".detailpage").innerHTML = card(
            "chart",
            performanceTab,
            content,
          );
          return;
        }
        if (network)
          mountNetwork(assets.querySelector(".detailpage"), {
            name,
            request,
            interfaces: device.Connections.map((c) => ({
              Name: netdev(c),
              Bond: c.Bond,
              BondMode: c.BondMode,
              Card: c.Card,
              peer:
                "R" +
                c.Rail +
                " · " +
                endpointLabel(c.Leaf, switchPort(c.Leaf, c.LeafPort)),
            })),
          });
        else if (qos)
          mountQoS(assets.querySelector(".detailpage"), {
            name,
            server: isServer,
            request,
            interfaces: isServer
              ? count.items.flatMap((c) =>
                  c.ports.map((i) => ({ Name: i.name, peer: i.peer })),
                )
              : count.items.map((i) => ({
                  Name: i.name,
                  peer: i.ports[0].peer,
                })),
          });
        else capacity.bindPorts(assets);
        return;
      }
    }
    if (id) {
      const d = list.find((item) => item.ID === id);
      if (d) devicePage(d);
      else
        assets.innerHTML = `<a href="${path}">${tr("设备不存在，返回列表", "Device not found. Return to the list")}</a>`;
      return;
    }
    const priorSearch = $("#deviceSearch")?.value ?? params.get("q") ?? "";
    const priorPage = assets.querySelector("gr-pages")?.page ?? 0;
    const monitorTraffic = typeof mountDeviceTraffic === "function";
    assets.innerHTML =
      `<div class="panel"><div class="row"><h2>${icon(path === "/servers" ? 2 : 1)} ${tr("接入设备", "Enrolled devices")} · ${list.length}${panelNote(isServer ? tr("勾选待加入的服务器可批量下载 Join 脚本，也可使用 SSH 凭据直接接入。", "Select servers to download Join scripts, or connect directly.") : tr("管理交换机接入，核对端口使用量与最近扫描时间。", "Manage switches and review port usage and the latest scan."))}</h2><div class="actions"><small id="selection"></small><div class="buttons">${!scoped && currentUser.Permissions.some(p => ["devices","admin"].includes(p)) ? `<button id="tagDevices" disabled>${tr("环境标签","Environment label")}</button>` : ""}${currentUser.Permissions.includes("admin") ? `<button id="tagPermissions" disabled>${permissionTitle}</button>` : ""}<button id="batch" disabled>${glyph("batch")}${tr("批量扫描", "Batch scan")}</button>${isServer && credentials.allowed ? `<button id="scripts">${glyph("key")}${tr("签发节点脚本", "Issue scripts")}</button>` : ""}<button id="add" class="add">${glyph("add")}${isServer ? tr("新增服务器", "Add server") : tr("新增交换机", "Add switch")}</button></div></div></div>
      <div class="inventorySearch"><input id="deviceSearch" type="search" autocomplete="off" aria-label="${isServer ? tr("搜索服务器", "Search servers") : tr("搜索交换机", "Search switches")}" placeholder="${isServer ? tr("搜索环境、设备编号、主机名、VLAN 或 IP", "Search device label, hostname, VLAN or IP") : tr("搜索环境、名称、管理地址、接口或对端", "Search name, address, interface or peer")}"><small id="searchSummary" role="status"></small></div>` +
      (list.length
        ? table(
            [
              `<input type="checkbox" id="all" aria-label="${tr("全选本页设备", "Select all devices on this page")}" title="${tr("全选本页设备", "Select all devices on this page")}">`,
              tr("设备编号 / 接入目标", "Device label / target"),
              ...(monitorTraffic ? [deviceTrafficHeading(isServer)] : []),
              tr("主机名", "Hostname"),
              ...(isServer ? [] : [tr("驱动", "Driver")]),
              ...capacity.titles(isServer),
              ...(isServer ? [tr("接口", "Interface")] : []),
              tr("接线发现", "LLDP neighbors"),
              tr("上次采集", "Last scan"),
              tr("操作", "Actions"),
            ],
            list.map((d) => [
              `<input type="checkbox" data-select="${d.ID}" aria-label="${tr("选择", "Select")} ${esc(deviceLabel(d.Name))}">`,
              `<a href="${path}?id=${d.ID}">${d.PendingHostname ? tr("待定", "Pending") : deviceHTML(d.Name)}</a><small>${esc(d.Target)}</small>${d.PermissionLabels?.length ? `<small class="devicePermissions">${permissionTitle} · ${esc(d.PermissionLabels.join(" · "))}</small>` : ""}${labelNote(d) ? `<small class="conflictNote">${esc(labelNote(d))}</small>` : ""}${statusLabel(d) ? `<small title="${esc(deviceMethod(d))}">${esc(statusLabel(d))}</small>` : ""}${planLink(d)}`,
              ...(monitorTraffic ? [deviceTrafficCell(d.Name)] : []),
              esc(d.Hostname || "—"),
              ...(isServer ? [] : [esc(switchModel(d.Driver))]),
              ...capacity.cells(
                capacity.observed(d.Snapshot, isServer),
                isServer,
                specs(d.Snapshot),
              ),
              ...(isServer ? [d.Snapshot?.Interfaces?.length ?? "—"] : []),
              d.Snapshot?.Neighbors?.length
                ? peerLink(d.Name, null, "count")
                : (d.Snapshot?.Neighbors?.length ?? "—"),
              (d.Snapshot
                ? `${esc(new Date(d.Snapshot.Time).toLocaleDateString(uiLocale))}<small>${esc(new Date(d.Snapshot.Time).toLocaleTimeString(uiLocale, { hour12: false }))}</small>`
                : waiting(d) ? tr("待加入", "Awaiting join") : tr("待扫描", "Pending scan")) +
                (d.Sync?.Failed ? `<small class="failure">${tr("采集失败", "Scan failed")} · ${esc(new Date(d.Sync.Attempted).toLocaleString(uiLocale))}</small>` : "") + switchQoSAlert(d),
              actionsFor(d),
            ]),
          )
        : tr(
            "<p>完成注册或连接 SSH 后自动扫描。</p>",
            "<p>Scanning starts after registration or SSH connection.</p>",
          )) +
      "</div>";
    if (!list.length && $(".planned")) $(".planned").open = true;
    const search = $("#deviceSearch");
    const enrolled = assets.querySelector("gr-pages"),
      planned = $(".planned gr-pages");
    const index = list.map((d) => ({
      name: d.Name.toLowerCase(),
      fields: [
        d.Name,
        d.Hostname,
        d.Environment,
        ...(d.PermissionLabels || []),
        d.Driver,
        deviceMethod(d),
        statusLabel(d),
        d.Target,
        ...(d.Plan?.Interfaces || []).flatMap((n) => [n.Name, n.MAC, n.PCI, n.RDMA]),
        ...(d.Plan?.Connections || []).flatMap((c) => [c.Local, c.Remote, c.Port]),
        ...(d.Snapshot?.Interfaces || []).flatMap((i) => [
          i.Name,
          i.MAC,
          i.PCI,
          i.Bond,
          i.RDMA?.Device,
          i.RDMA?.Model,
        ]),
        ...(d.Snapshot?.Neighbors || []).flatMap((n) => [
          n.Local,
          n.Remote,
          n.Port,
        ]),
        ...(d.Snapshot?.Networks || []).flatMap((n) => [n.Interface, n.VLANDevice, n.Alias, n.VLAN ? "VLAN " + n.VLAN : "", ...(n.Addresses || [])]),
      ]
        .join(" ")
        .toLowerCase(),
    }));
    const planIndex = planned?.rows.map((row) => ({
      name: deviceSearchText(row.cells[0].textContent).toLowerCase(),
      fields: Array.from(row.cells, (c) => c.textContent)
        .join(" ")
        .toLowerCase(),
    }));
    const updateSelection = bindSelection(list);
    const filter = () => {
      const q = search.value.trim();
      enrolled?.filter(q, index);
      planned?.filter(q, planIndex);
      const n = enrolled?.filtered.length || 0,
        m = planned?.filtered.length || 0;
      if (enrolled) {
        const keep = new Set(enrolled.filtered);
        for (const c of assets.querySelectorAll("[data-select]:checked")) {
          if (!keep.has(c.closest("tr"))) c.checked = false;
        }
        updateSelection();
      }
      $("#searchSummary").textContent = !q
        ? ""
        : n + m === 0
          ? tr("没有匹配的设备", "No matching devices")
          : tr(
              "接入设备 " +
                n +
                " · " +
                (discovered ? "发现接线 " : "规划清单 ") +
                m,
              "Enrolled " +
                n +
                " · " +
                (discovered ? "Discovered " : "Planned ") +
                m,
            );
      if (planned) {
        $("#plannedCount").textContent = q ? m + " / " + planIndex.length : "";
        if (q && !n && m) $(".planned").open = true;
      }
    };
    search.value = priorSearch;
    search.oninput = () => {
      filter();
      const url = new URL(location.href);
      if (search.value.trim()) url.searchParams.set("q", search.value.trim());
      else url.searchParams.delete("q");
      history.replaceState(history.state, "", url);
    };
    if (priorSearch) filter();
    enrolled?.show(priorPage);
    if (monitorTraffic && (enrolled || (labMode && planned))) {
      subscription = new AbortController();
      mountDeviceTraffic(enrolled, labMode && planned, search, subscription.signal);
    }
    $("#add").hidden = scoped;
    $("#add").onclick = () => edit();
    if ($("#scripts") && !list.length) $("#scripts").onclick = () => scripts();
    if (isServer && !currentUser.Permissions.some(p => ["devices", "admin"].includes(p)))
      $("#add").disabled = true;
  }
  assets.onclick = async (e) => {
    const b = (e.target.closest("button") || e.target).dataset;
    if (b.more) {
      const menu = $("#more-" + b.more),
        box = e.target.closest("button").getBoundingClientRect();
      menu.style.left = Math.max(0, box.right - 145) + "px";
      menu.style.top =
        Math.max(
          0,
          box.bottom + 260 > innerHeight ? box.top - 254 : box.bottom + 4,
        ) + "px";
      return;
    }
    e.target.closest(".moreMenu")?.hidePopover();
    if (b.fav) {
      if (localStorage.getItem(favoriteKey) === b.fav)
        localStorage.removeItem(favoriteKey);
      else localStorage.setItem(favoriteKey, b.fav);
      for (const el of assets.querySelectorAll("[data-more]")) {
        const item = devices.find((d) => String(d.ID) === el.dataset.more);
        el.closest("td").innerHTML = actionsFor(item);
      }
      return;
    }
    if (b.terminal) {
      const d = devices.find(item => item.ID === Number(b.terminal));
      if (!d || !canUseTerminal(d)) return;
      try {
        const { openTerminal } = await import("/terminal.js");
        if (!signal.aborted) openTerminal(d, signal);
      } catch {
        popup("alert", "Console", tr("无法加载终端，请刷新重试。", "Unable to load the terminal. Reload and try again."));
      }
      return;
    }
    if (b.diag) {
      navigate(new URL(path + "?id=" + b.diag + "&tab=performance", location.href));
      return;
    }
    const d = devices.find(
      (item) => item.ID === Number(b.join || b.scan || b.view || b.edit || b.delete),
    );
    if (!d) return;
    if (b.join && canJoin(d)) scripts([d]);
    if (b.scan) await scan(d.ID);
    if (b.edit) edit(d);
    if (b.view) details(d);
    if (b.delete) {
      const confirmed = await actionDialog({
        title: tr("从接入清单删除设备", "Remove device from inventory"),
        subject: deviceLabel(d.Name),
        message: isServer
          ? tr(
              "将删除采集快照、端口规划、网络和无损目标，并解除凭据关联。保留审计记录和共享凭据，节点现有网络配置不变。",
              "Snapshots, port plans, network and QoS targets, and the credential binding will be removed. Audit records, shared credentials and current node settings will remain.",
            )
          : tr(
              "将删除采集快照和端口目标，并解除凭据关联。保留审计记录和共享凭据，交换机现有配置不变。",
              "Snapshots, port targets and the credential binding will be removed. Audit records, shared credentials and current switch settings will remain.",
            ),
        warning: isServer && tr(
          "请先排空业务，并在节点上撤销此控制器的 SSH 授权。",
          "Drain workloads and revoke this controller’s SSH access on the node before deleting.",
        ),
        action: tr("确认删除", "Delete"),
      });
      if (!confirmed || signal.aborted) return;
      try {
        await request(api + "/" + d.ID, "DELETE");
        if (id) {
          navigate(new URL(path, location.href));
          return;
        }
        await load();
      } catch (err) {
        error(err);
      }
    }
  };
  devices = initial;
  render();
  if (discovered && plan.Issues?.length) showReview();
  return () => {
    params = new URLSearchParams(location.search);
    render();
  };
}
