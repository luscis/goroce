const account = (() => {
  const dialog = $("#preferences"),
    menu = $("#settingsMenu"),
    trigger = $("#settings");
  const title = tr("Token 与权限", "Tokens & permissions");
  const auditTitle = tr("审计", "Audit");
  const about = tr("关于 GoRoCE", "About GoRoCE");
  const svg = (path) =>
    `<svg class="actionIcon" viewBox="0 0 24 24" aria-hidden="true"><path d="${path}"/></svg>`;
  const info = svg("M12 8h.01M12 12v5M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0");
  const globe = svg(
    "M2 12h20M12 2a10 10 0 1 0 0 20 10 10 0 1 0 0-20M12 2q-9 10 0 20 9-10 0-20",
  );
  const user = currentUser;
  const admin = user.Permissions.includes("admin");
  const role = admin
    ? tr("管理员", "Administrator")
    : tr("授权用户", "Delegated user");
  const settings = tr("设置", "Settings");
  $("#navUser small").textContent = role;
  trigger.title = [user.Name, role, settings].join(" · ");
  trigger.setAttribute("aria-label", settings);
  menu.innerHTML = `<button id="openLogin"></button><button id="language">${globe}${tr("语言", "Language")}<strong>${tr("English", "Simplified Chinese")}</strong></button>
 <button id="openAccess">${glyph("key")}${title}</button><button id="openCredentials">${glyph("key")}${credentials.title}</button><button id="openAudit">${glyph("history")}${auditTitle}</button><button id="about">${info}${about}</button>`;
  if (admin) {
    const notify = tr("邮件通知", "Email notifications");
    $("#openAudit").insertAdjacentHTML("beforebegin", `<button id="openMail">${glyph("mail")}${notify}</button>`);
    $("#openMail").onclick = () => {
      open("mail", notify, '<div id="mailPanel"></div>');
      mountMail($("#mailPanel"), request);
    };
  }
  $("#language").onclick = async () => {
    menu.hidePopover();
    const dirty = [...document.querySelectorAll(".network,.qos")].some(
      (f) => f.dataset.dirty === "1",
    );
    if (dirty) {
      const confirmed = await actionDialog({
        title: tr("切换语言", "Switch language"),
        message: tr("切换语言将丢弃未保存的修改。", "Switching languages will discard unsaved changes."),
        action: tr("丢弃并切换", "Discard and switch"),
      });
      if (!confirmed) return;
    }
    localStorage.setItem("goroce.language", english ? "zh" : "en");
    location.reload();
  };
  function open(symbol, title, html) {
    menu.hidePopover();
    dialog.innerHTML = `<div class="row prefTop"><h2 id="prefTitle">${icon(symbol)}${title}</h2><button id="dismiss" aria-label="${tr("关闭", "Close")}">${glyph("close")}</button></div><div id="prefBody">${html}</div>`;
    $("#dismiss").onclick = () => dialog.close();
    dialog.showModal();
  }
  let epoch = 0;
  let rotatingDefault = false;
  dialog.onclose = () => {
    epoch++;
    dialog.replaceChildren();
    if (rotatingDefault) leave();
  };
  $("#about").onclick = () => {
    const docsURL = "https://github.com/luscis/goroce/tree/main/docs";
    const entries = [
      [tr("当前实例", "Instance"), location.host],
      [tr("网络", "Fabric"), fabricTitle()],
      [
        tr("数据来源", "Source"),
        discovered
          ? tr("接线发现", "LLDP discovery")
          : tr("本地规划清单", "Local inventory"),
      ],
      [
        tr("设备规模", "Inventory"),
        tr(
          `${hosts.length} 台服务器 · ${switches.length} 台交换机`,
          `${hosts.length} servers · ${switches.length} switches`,
        ),
      ],
      [
        tr("轨道与平面", "Rails and planes"),
        tr(
          `${rails.length} 条轨道 · ${planes.length} 个平面`,
          `${rails.length} rails · ${planes.length} planes`,
        ),
      ],
      [tr("构建环境", "Build"), buildInfo],
      [tr("许可证", "License"), "Apache License 2.0"],
    ];
    open(
      "info",
      about,
      `<div class="aboutTitle"><img src="/logo.svg" alt="">GoRoCE</div>
      <p>${tr("GoRoCE 是面向数据中心的 RoCE 网络自动化监控平台。", "GoRoCE is a platform for automated monitoring of data center RoCE networks.")}</p>
      <dl>${entries.map(([k, v]) => `<dt>${k}</dt><dd>${esc(v)}</dd>`).join("")}</dl>
      <a class="aboutDocs" href="${docsURL}" target="_blank" rel="noopener noreferrer">
        ${svg("M12 6Q7 3 2 5v14q5-2 10 1 5-3 10-1V5q-5-2-10 1v14")}
        <span><strong>${tr("项目文档", "Documentation")}</strong><small>${docsURL}</small></span>
        ${svg("M5 19 19 5M6 5h13v13")}
      </a>`,
    );
  };
  const scopes = {
    devices: tr("设备录入、编辑和删除", "Manage inventory"),
    apply: tr(
      "下发网卡 ECN / PFC 或 Bond（另需对应配置权限）",
      "Apply ECN / PFC or bonds with the corresponding configuration permission",
    ),
    credentials: tr(
      "管理和使用 SSH 凭据、签发节点脚本",
      "Manage and use SSH credentials, issue node scripts",
    ),
    credential_export: tr("下载凭据（含密码和独立 SSH 私钥）", "Download credentials, including passwords and individual SSH private keys"),
    scan: tr("扫描设备", "Scan devices"),
    network: tr("保存网卡、交换机端口、VLAN 和地址", "Save NIC, switch port, VLAN and IP settings"),
    qos: tr(
      "保存无损参数与预览仿真变更",
      "Save lossless settings and preview lab changes",
    ),
    console: tr("Console · 通过控制器登录设备并执行任意命令", "Console · Sign in to devices and run arbitrary commands"),
    audit: tr("查看审计记录", "View audit records"),
  };
  const limitedScopes = {
    devices: tr("修改设备编号和删除设备", "Rename and delete devices"),
    network: tr("保存交换机端口配置", "Save switch port settings"),
    qos: tr("保存交换机无损参数", "Save switch QoS settings"),
    apply: tr("下发端口或无损配置（另需扫描和对应配置权限）", "Apply port or QoS settings with scan and configuration permissions"),
  };
  const serverScopes = {
    ...limitedScopes,
    network: tr("保存服务器网卡、Bond、VLAN 和地址", "Save server NICs, bonds, VLANs and addresses"),
    qos: tr("保存服务器无损参数", "Save server QoS settings"),
    apply: scopes.apply,
  };
  const scopeGrants = kind => kind === "server" ? serverScopes : limitedScopes;
  const endpoint = "/api/v1/tokens";
  const defaultName = tr("默认管理员令牌", "Default administrator token");
  const rotateDefaultPath = "/default/rotate";
  const when = (t) =>
    t ? new Date(t * 1000).toLocaleString(english ? "en" : "zh-CN") : "—";
  async function api(method = "GET", suffix = "", body) {
    const generation = epoch;
    const r = await request(endpoint + suffix, {
      method,
      cache: "no-store",
      redirect: "error",
      headers: {
        "Content-Type": "application/json",
      },
      body: body ? JSON.stringify(body) : undefined,
    });
    const payload = r.ok && r.status !== 204 ? await r.json() : null;
    if (epoch !== generation || !dialog.open) throw Error();
    if (!r.ok && suffix === rotateDefaultPath) {
      if (r.status === 403)
        throw Error(tr("请核对当前管理员令牌，连续失败 5 次后请等待 1 分钟。", "Check the current administrator token. After five failed attempts, wait one minute."));
      if (r.status === 401 || r.status === 409) dialog.close();
      else throw Error(tr("轮转失败，请检查控制器的令牌文件和写入权限。", "Rotation failed. Check the token file and write permissions on the controller."));
    }
    if (!r.ok)
      throw Error(
        r.status === 401
          ? tr("管理员令牌无效", "Invalid administrator token")
          : r.status === 403
            ? tr(
                "仅本机管理员可管理令牌",
                "Local administrator access required",
              )
            : r.status === 409
              ? tr(
                  "令牌已失效，请刷新列表",
                  "Token inactive. Refresh the list.",
                )
              : tr(
                  "操作失败，请检查输入和服务状态",
                  "Request failed. Check your input and server status.",
                ),
      );
    return payload;
  }
  async function run(action) {
    const body = $("#prefBody");
    if (!body || body.inert) return;
    const generation = epoch;
    body.inert = true;
    try {
      await action();
    } catch (e) {
      if (generation === epoch && dialog.open) {
        const note = body.querySelector("[role=alert]");
        if (note) note.textContent = e.message;
      }
    } finally {
      body.inert = false;
    }
  }
  const scopeLabel = tr("设备范围", "Device scope");
  const allDevices = tr("全部设备", "All devices");
  const kindLabel = kind => kind === "server" ? tr("服务器", "Servers") : tr("交换机或路由器", "Switches or routers");
  const scopeSummary = scope => scope
    ? [kindLabel(scope.Kind), ...(scope.PermissionLabels || []), ...(scope.IDs || []).map(id => "#" + id)].join(" · ")
    : allDevices;
  async function edit(key) {
    const generation = epoch;
    const response = await request("/api/v1/devices");
    if (!response.ok) throw Error(await errorText(response));
    const devices = await response.json();
    if (generation !== epoch || !dialog.open) return;
    const scope = key?.DeviceScope;
    const initialKind = scope ? scope.Kind || "switch" : "all";
    const search = tr("搜索环境、设备、地址或权限标签", "Search environment, device, address or permission label");
    const body = $("#prefBody");
    body.innerHTML = `<form id="keyEditor">${
      key
        ? `<h3>${icon("key")}${esc(key.Name)} · #${key.ID}</h3>`
        : `<label>${tr("名称", "Name")}<input name="Name" maxlength="64" required autocomplete="off"></label>
  <label>${tr("有效天数（1–365）", "Valid for (1–365 days)")}<input name="Days" type="number" min="1" max="365" value="30" required></label>`
    }
  <fieldset><legend>${icon("approve")}${tr("授权范围", "Permissions")}</legend>
  <label><input id="allPermissions" type="checkbox">${tr("全选", "Select all")}</label>
  ${Object.entries(scopes)
    .map(
      ([s, label]) =>
        `<label><input name="permission" type="checkbox" value="${s}" ${key?.Permissions.includes(s) ? "checked" : ""}><span>${label}</span></label>`,
    )
    .join("")}</fieldset>
  <small>${tr("仅授予勾选的权限。设备录入后自动扫描还需扫描权限。", "Only selected permissions are granted. Automatic scans also require scan access.")}</small>
  <label>${scopeLabel}<select name="scope">
    <option value="all">${allDevices}</option>
    <option value="switch" ${initialKind === "switch" ? "selected" : ""}>${tr("指定交换机或路由器", "Selected switches or routers")}</option>
    <option value="server" ${initialKind === "server" ? "selected" : ""}>${tr("指定服务器", "Selected servers")}</option>
  </select></label>
  <fieldset id="deviceScope" hidden>
    <legend>${tr("权限标签与设备", "Permission labels and devices")}</legend>
    <small>${tr("匹配任一标签或直接勾选即可授权。标签随设备更新。仅能管理已接入设备，不含全局凭据、审计和整网监控。", "Grant access by any matching label or by device. Label membership updates automatically. Global credentials, audit and fabric monitoring are excluded.")}</small>
    <div class="scopeLabels"></div>
    <input type="search" placeholder="${search}" aria-label="${search}">
    <div class="scopeDevices"></div>
    <small role="status"></small>
  </fieldset>
  <div role="alert"></div><div class="actions"><button class="add" type="submit">${key ? tr("保存权限", "Save permissions") : tr("生成令牌", "Generate token")}</button><button id="cancelKey" type="button">${tr("取消", "Cancel")}</button></div></form>`;
    $("#cancelKey").onclick = () => run(list);
    const form = $("#keyEditor"), all = $("#allPermissions");
    const permissions = [...form.querySelectorAll("[name=permission]")];
    function syncAll() {
      const enabled = permissions.filter(input => !input.disabled);
      const count = enabled.filter(input => input.checked).length;
      all.checked = count === enabled.length;
      all.indeterminate = count > 0 && count < enabled.length;
    }
    form.querySelector("fieldset").onchange = e => {
      if (e.target === all) {
        for (const input of permissions) if (!input.disabled) input.checked = all.checked;
      }
      syncAll();
    };
    const picker = $("#deviceScope");
    const selectedScope = data => ({
      Kind: data.get("scope"),
      IDs: data.getAll("device").map(Number),
      PermissionLabels: data.getAll("label"),
    });
    let inventory = [], choices = [];
    const drafts = new Map();
    if (scope) drafts.set(initialKind, scope);
    let activeKind;
    function showChoices(kind) {
      if (kind === activeKind) return;
      if (activeKind) drafts.set(activeKind, selectedScope(new FormData(form)));
      activeKind = kind;
      const saved = drafts.get(kind);
      inventory = devices.filter(d => kind === "server" ? d.Driver === "linux-ssh" : switchDrivers.includes(switchModel(d.Driver)));
      const labels = [...new Set([...inventory.flatMap(d => d.PermissionLabels || []), ...(saved?.PermissionLabels || [])])].sort();
      picker.querySelector(".scopeLabels").innerHTML = labels.map(label =>
        `<label><input type="checkbox" name="label" value="${esc(label)}" ${saved?.PermissionLabels?.includes(label) ? "checked" : ""}>${esc(label)}</label>`
      ).join("") || `<small>${tr("可在对应的设备列表中添加权限标签。", "Add permission labels in the corresponding device list.")}</small>`;
      picker.querySelector(".scopeDevices").innerHTML = inventory.map(d =>
        `<label><input type="checkbox" name="device" value="${d.ID}" ${saved?.IDs?.includes(d.ID) ? "checked" : ""}>
        <span>${esc(deviceLabel(d.Name))} · #${d.ID}<small>${esc([d.Environment, d.Target, ...(d.PermissionLabels || [])].filter(Boolean).join(" · "))}</small></span></label>`
      ).join("");
      choices = [...picker.querySelectorAll("[name=device]")];
      filter.value = "";
    }
    const filter = picker.querySelector("[type=search]");
    function updateScope() {
      const selected = selectedScope(new FormData(form));
      const query = filter.value.trim().toLowerCase();
      let count = 0;
      choices.forEach((input, index) => {
        const row = input.parentElement;
        row.hidden = !row.textContent.toLowerCase().includes(query);
        const matched = inventory[index].PermissionLabels?.some(label => selected.PermissionLabels.includes(label));
        row.classList.toggle("matched", !!matched);
        if (input.checked || matched) count++;
      });
      picker.querySelector("[role=status]").textContent = tr(`当前授权 ${count} 台设备`, `${count} devices currently covered`);
    }
    picker.onchange = filter.oninput = updateScope;
    function changeScope() {
      const kind = form.elements.scope.value;
      const limited = kind !== "all";
      if (limited) showChoices(kind);
      picker.hidden = !limited;
      for (const input of permissions) {
        input.nextElementSibling.textContent = (limited && scopeGrants(kind)[input.value]) || scopes[input.value];
        input.disabled = limited && ["credentials", "credential_export", "audit"].includes(input.value);
        if (input.disabled) input.checked = false;
      }
      syncAll();
      if (limited) updateScope();
    }
    form.elements.scope.onchange = changeScope;
    changeScope();
    form.onsubmit = (e) => {
      e.preventDefault();
      const data = new FormData(e.target),
        Permissions = data.getAll("permission");
      run(async () => {
        if (!Permissions.length)
          throw Error(tr("至少选择一项权限", "Select at least one permission"));
        const DeviceScope = data.get("scope") !== "all" ? selectedScope(data) : { All: true };
        if (!DeviceScope.All && !DeviceScope.IDs.length && !DeviceScope.PermissionLabels.length)
          throw Error(tr("请选择权限标签或设备", "Select a permission label or device"));
        if (key) {
          await api("PATCH", "/" + key.ID, { Permissions, DeviceScope });
          await list();
          return;
        }
        const result = await api("POST", "", {
          Name: data.get("Name").trim(),
          Days: Number(data.get("Days")),
          Permissions, DeviceScope,
        });
        showSecret(result);
      });
    };
  }
  function confirmDefaultRotation(key) {
    const days = Math.round((key.Expires - key.Created) / 86400);
    $("#prefBody").innerHTML = `<form id="rotateDefault">
      <h3>${icon("key")}${tr("轮转默认管理员令牌", "Rotate default administrator token")}</h3>
      <p>${tr(`旧令牌和所有使用它的会话将立即失效，包括当前会话。新令牌有效期为 ${days} 天，管理员权限保持不变。`,
        `The old token and all its sessions, including this one, will stop working immediately. The new token keeps administrator access for ${days} days.`)}</p>
      <label>${tr("当前管理员令牌", "Current administrator token")}<input type="password" name="Token" autocomplete="off" required spellcheck="false"></label>
      <div role="alert"></div><div class="actions"><button type="submit" class="danger">${tr("确认轮转", "Rotate")}</button>
      <button type="button" id="cancelKey">${tr("取消", "Cancel")}</button></div></form>`;
    $("#cancelKey").onclick = () => run(list);
    const form = $("#rotateDefault");
    form.elements.Token.focus();
    form.onsubmit = (e) => {
      e.preventDefault();
      run(async () => {
        const Token = form.elements.Token.value.trim().replace(/^Bearer\s+/i, "");
        form.reset();
        // Polling may see the invalidated session before the rotation
        // response arrives. Keep the one-time secret visible until dismissal.
        rotatingDefault = true;
        try {
          showSecret(await api("POST", rotateDefaultPath, { Token }));
        } catch (err) {
          rotatingDefault = false;
          if (!dialog.open) leave();
          throw err;
        }
      });
    };
  }
  function showSecret(result) {
    const body = $("#prefBody");
    body.innerHTML = `<h3>${icon("key")}${esc(result.Name)}</h3><p>${tr("令牌只显示这一次，请立即复制并妥善保存。", "This token is shown once. Copy and store it securely.")}</p><input readonly id="issuedToken" aria-label="Token" autocomplete="off"><div role="alert"></div><div class="actions"><button class="add" id="copyKey">${tr("复制令牌", "Copy token")}</button><button id="doneKey">${tr("完成", "Done")}</button></div>`;
    $("#issuedToken").value = result.Token;
    if (result.Default) {
      body.querySelector("h3").textContent = defaultName;
      body.querySelector("p").textContent = tr(
        "新令牌已写入控制器，页面仅显示一次。请复制并更新客户端，关闭后用新令牌重新登录。",
        "The controller saved the new token. Copy it now, update your clients and sign in again after closing this window.",
      );
      $("#doneKey").textContent = tr("重新登录", "Sign in again");
    }
    $("#copyKey").onclick = async (e) => {
      const btn = e.currentTarget,
        field = $("#issuedToken");
      try {
        await navigator.clipboard.writeText(field.value);
        btn.textContent = tr("已复制", "Copied");
      } catch {
        field.select();
        btn.textContent = tr("请手动复制", "Copy manually");
      }
    };
    $("#doneKey").onclick = () => {
      $("#issuedToken").value = "";
      if (result.Default) return dialog.close();
      run(showAllKeys);
    };
  }
  const keyStates = {
    active: tr("有效", "Active"),
    expired: tr("已过期", "Expired"),
    revoked: tr("已撤销", "Revoked"),
  };
  const grants = {
    console: "Console",
    admin: tr("管理员（固定）", "Administrator (fixed)"),
    devices: tr("设备管理", "Inventory"), scan: tr("扫描设备", "Scan"),
    credential_export: tr("下载凭据", "Download credentials"),
    credentials: tr("SSH 凭据", "SSH credentials"), network: tr("网络配置", "Network"),
    qos: tr("无损参数", "QoS"), apply: tr("下发配置", "Apply"), audit: tr("审计", "Audit"),
  };
  let keyView;
  function showAllKeys() {
    keyView = { query: "", state: "", page: 0 };
    return list();
  }
  async function list() {
    const keys = await api();
    const columns = [tr("令牌名称", "Token"), tr("状态", "Status"), tr("授权范围", "Permissions"),
      tr("创建时间", "Created"), tr("到期时间", "Expires"), tr("最近使用", "Last used"), tr("操作", "Actions")];
    const searchLabel = tr("搜索名称、编号或权限", "Search name, ID or permission");
    $("#prefBody").innerHTML = `<div class="keyList">
      <div class="row"><strong id="keyCount" role="status"></strong><div class="actions">
        <button id="refreshKeys">${glyph("reload")}${tr("刷新", "Refresh")}</button>
        <button class="add" id="newKey">${glyph("add")}${tr("新建令牌", "New token")}</button>
      </div></div>
      <div class="keyFilters">
        <input type="search" id="keySearch" placeholder="${searchLabel}" aria-label="${searchLabel}" autocomplete="off">
        <select id="keyState" aria-label="${tr("令牌状态", "Token status")}">
          <option value="">${tr("全部状态", "All statuses")}</option>
          ${Object.entries(keyStates).map(([value, label]) => `<option value="${value}">${label}</option>`).join("")}
        </select>
      </div>
      <div role="alert"></div><div id="keyRows"></div><small id="keyEmpty"></small>
      <small>${tr("只读浏览也需登录。设备管理令牌不能执行或审批仿真变更。", "Read-only access also requires sign-in. Device tokens cannot apply or approve lab changes.")}</small>
    </div>`;
    const search = $("#keySearch"), state = $("#keyState"), rows = $("#keyRows");
    search.value = keyView.query;
    state.value = keyView.state;
    const timestamp = t => t
      ? `${new Date(t * 1000).toLocaleDateString(uiLocale)}<br><small>${new Date(t * 1000).toLocaleTimeString(uiLocale, { hour12: false })}</small>`
      : "—";
    function draw() {
      const now = Date.now() / 1000;
      const terms = search.value.trim().toLowerCase().split(/\s+/).filter(Boolean);
      const matches = [];
      for (const k of keys) {
        const status = k.Revoked ? "revoked" : k.Expires > now ? "active" : "expired";
        if (state.value && state.value !== status) continue;
        const fields = [k.Name, scopeSummary(k.DeviceScope), k.Default ? defaultName + " default" : "#" + k.ID, ...k.Permissions.flatMap(p => [p, grants[p], scopes[p]])].join(" ").toLowerCase();
        if (!terms.every(term => fields.includes(term))) continue;
        matches.push([
          k.Default ? `<strong>${defaultName}</strong>` : `${esc(k.Name)} <small>#${k.ID}</small>`,
          `<span class="keyStatus ${status}">${keyStates[status]}</span>`,
          k.Permissions.map(p => `<span title="${esc(scopes[p] || p)}">${esc(grants[p] || p)}</span>`).join(" · ") + `<small>${scopeLabel} · ${esc(scopeSummary(k.DeviceScope))}</small>`,
          timestamp(k.Created), timestamp(k.Expires), timestamp(k.LastUsed),
          k.Default ? `<button data-default-rotate>${tr("轮转", "Rotate")}</button>` :
          status === "active" ? `<div class="actions">
            <button data-grant="${k.ID}">${tr("编辑权限", "Edit permissions")}</button>
            <button data-rotate="${k.ID}">${tr("轮转", "Rotate")}</button>
            <button class="danger" data-revoke="${k.ID}">${tr("撤销", "Revoke")}</button></div>` : "—",
        ]);
      }
      $("#keyCount").textContent = `Token · ${matches.length} / ${keys.length}`;
      const empty = $("#keyEmpty");
      empty.hidden = matches.length > 0;
      empty.textContent = keys.length ? tr("没有匹配的令牌", "No matching tokens") : tr("还没有签发令牌。", "No tokens issued yet.");
      liveTable(rows, columns, matches, true);
    }
    draw();
    const pages = rows.querySelector("gr-pages");
    pages.querySelector("table").setAttribute("aria-label", title);
    pages.addEventListener("pagechange", () => { keyView.page = pages.page; });
    pages.show(keyView.page);
    search.oninput = state.onchange = () => {
      keyView.query = search.value;
      keyView.state = state.value;
      draw();
    };
    $("#newKey").onclick = () => run(() => edit());
    $("#refreshKeys").onclick = () => run(list);
    rows.onclick = async (event) => {
      if (event.target.closest("[data-default-rotate]")) return confirmDefaultRotation(keys.find(k => k.Default));
      const btn = event.target.closest("[data-grant],[data-rotate],[data-revoke]");
      if (!btn) return;
      const key = keys.find(k => k.ID === Number(btn.dataset.grant || btn.dataset.rotate || btn.dataset.revoke));
      if (btn.dataset.grant) return run(() => edit(key));
      if (btn.dataset.rotate) {
        const days = Math.round((key.Expires - key.Created) / 86400);
        const confirmed = await actionDialog({
          title: tr("轮转令牌", "Rotate token"),
          subject: key.Name + " · #" + key.ID,
          message: tr(
            `旧令牌及其会话立即失效。权限保持不变，新令牌从现在起有效 ${days} 天。请同步更新使用此令牌的客户端。`,
            `The old token and its sessions will stop working immediately. The new token keeps its permissions and is valid for ${days} days from now. Update clients that use it.`,
          ),
          action: tr("确认轮转", "Rotate"),
        });
        if (confirmed) run(async () => showSecret(await api("POST", "/" + key.ID + "/rotate")));
        return;
      }
      const confirmed = await actionDialog({
        title: tr("撤销令牌", "Revoke token"),
        subject: key.Name + " · #" + key.ID,
        message: tr("撤销后此令牌立即失效。", "This token will stop working immediately."),
        action: tr("确认撤销", "Revoke"),
      });
      if (!confirmed) return;
      run(async () => {
        await api("DELETE", "/" + key.ID);
        await list();
      });
    };
  }
  $("#openCredentials").hidden = !credentials.allowed && !credentials.canExport;
  $("#openCredentials").onclick = () => credentials.manage(open);
  $("#openAccess").hidden = !admin;
  $("#openAccess").onclick = () => {
    open("key", title, '<div role="alert"></div>');
    run(showAllKeys);
  };
  const permissions = user.Permissions.map((p) => (user.DeviceScope && scopeGrants(user.DeviceScope.Kind)[p]) || scopes[p] || p).join(" · ") + (user.DeviceScope ? " · " + scopeLabel + " · " + scopeSummary(user.DeviceScope) : "");
  $("#openLogin").innerHTML =
    svg("M10 4H4v16h6M9 12h12m-5-5 5 5-5 5") +
    tr("退出登录", "Sign out") +
    `<strong id="sessionName">${esc(user.Name)}</strong>`;
  $("#openLogin").title =
    user.Name + " · " + permissions + " · " + when(user.Expires);
  let leaving = false;
  function leave() {
    if (leaving || (rotatingDefault && dialog.open)) return;
    leaving = true;
    document.documentElement.style.visibility = "hidden";
    location.replace(
      "/login?next=" + encodeURIComponent(location.pathname + location.search),
    );
  }
  // Translate controller validation messages only. Driver output and inventory
  // values may contain user-supplied text and should be preserved.
  const validationErrors = {
    "服务器或扫描结果已更新，请刷新后重新核对": "The device or scan changed. Refresh and review again.",
    "请逐个核对并确认要修订的网卡和接线": "Review and confirm each planned NIC and link separately.",
    "规划网卡名称无效或重复，或 RDMA 设备名无效": "Invalid or duplicate NIC name, or invalid RDMA device.",
    "请完整填写本端网卡、对端设备和端口，每个物理端口只能规划一条接线": "Specify both endpoints. A physical port can have only one planned link.",
    "预检失败，请核对 PF、Bond 成员关系、DSCP 映射、优先级 3 的 NP/RP、mlx5 工具及权限":
      "Preflight failed. Check PFs, bond membership, DSCP mappings, priority 3 NP/RP, mlx5 tools and permissions.",
    "下发失败，已回滚并核验原配置":
      "Apply failed. Previous settings restored and verified.",
    "无法确认下发结果，请重扫并核对网卡配置":
      "Result unknown. Rescan and verify the NIC settings.",
    "请保存优先级 3 的最新网卡策略":
      "Save the latest priority 3 settings first.",
    "设备正在变更，请稍后重试": "Device changes in progress. Retry later.",
    "请选择 SSH 凭据": "Select SSH credentials.",
    "请先使用有下载凭据权限的令牌登录": "Sign in with a token permitted to download credentials.",
    "登录令牌验证失败，连续失败 5 次后请等待 1 分钟": "Token verification failed. After five failed attempts, wait one minute.",
    "文件口令至少需要 6 个字符，且不能使用登录令牌": "Use at least 6 characters and a passphrase different from your login token.",
    "请至少选择一条凭据": "Select at least one credential.",
    "凭据编号无效或重复": "Invalid or duplicate credential ID.",
    "无法导出所选凭据，请刷新列表并检查控制器密钥": "Could not export all selected credentials. Refresh the list and check the controller key.",
    "无法生成加密备份": "Could not create the encrypted backup.",
    "凭据不可用，请检查凭据和控制器密钥":
      "Check the credential and the controller key.",
    "主机密钥确认已失效，请重新测试连接或扫描": "Confirmation expired. Test the connection or scan again.",
    "主机密钥记录已变化，请核对 known_hosts": "Host key record changed. Check known_hosts.",
    "无法更新 known_hosts，请检查文件内容和读写权限": "Cannot update known_hosts. Check the file contents and permissions.",
    "SSH 主机密钥未受信任，请核对 known_hosts":
      "Check the SSH host key in known_hosts.",
    "请提供有效的密码或无口令 SSH 私钥":
      "Enter a valid password or unencrypted SSH private key.",
    "无效的 SSH 用户名": "Invalid SSH username.",
    凭据名称已存在或无法保存: "Duplicate credential name or storage error.",
    "请选择 SSH 私钥凭据": "Choose an SSH private key credential.",
    "Bond 只能使用同一张双口网卡的两个物理口": "A bond must use both physical ports of one dual-port NIC.",
    "链路检测间隔为 1–60000 ms": "Link monitoring interval must be 1–60000 ms.",
    "生成 SSH 私钥时不能指定其他认证方式或密钥内容":
      "Generate an SSH key without specifying another method or key material.",
    凭据正被设备使用或已删除: "Credential in use or already deleted.",
    "请填写有效的管理地址和 SSH 端口":
      "Enter a valid management address and SSH port.",
    "连接或采集失败，请检查地址、SSH 认证和只读命令权限":
      "Check the address, SSH authentication and read permissions.",
    名称或管理地址已录入: "Name or management address already in use.",
    节点名称或管理地址无效或重复: "Invalid or duplicate node name or address.",
    设备名称或接入目标冲突: "Device name or target already in use.",
    超出令牌的设备授权范围: "Outside the device scope of this token",
    "请检查设备类型、设备编号和权限标签": "Check the device type, IDs and permission labels",
    请选择有效且不重复的同类设备: "Select distinct devices of the same type",
    请选择设备并填写有效的权限标签: "Select devices and enter valid permission labels",
    令牌没有此操作的权限:
      "This token does not have permission for this action.",
    无法验证令牌: "Could not verify the token.",
    "无效设备 ID": "Invalid device ID.",
    "请选择本机网卡或 Bond 主接口": "Choose a local NIC or a bond interface.",
    "VLAN ID 须为 1–4094，未打标签请留空":
      "Enter a VLAN ID from 1 to 4094 or leave it blank for untagged traffic.",
    "MTU 须在 68–65535 之间": "MTU must be between 68 and 65535.",
    "请填写单播 IPv4 或 IPv6 地址和前缀长度，例如 10.20.0.1/24":
      "Enter a unicast IPv4 or IPv6 address with a prefix length, such as 10.20.0.1/24.",
    "IPv6 接口的 MTU 至少为 1280": "IPv6 requires an MTU of at least 1280.",
    无效网络配置: "Invalid network configuration.",
    网络配置数据库操作失败:
      "Could not access the network configuration database.",
    "未找到服务器网卡，请核对设备与扫描结果":
      "No server NICs found. Check the device and scan results.",
    "网络配置已更新，请重新读取":
      "Network settings have changed. Reload before saving.",
    "设备不存在或未发现可配置接口，请刷新后重试":
      "Device or configurable interfaces not found. Refresh and try again.",
    缺少有效的无损参数: "Provide valid lossless settings.",
    配置数据库不可用: "The configuration database is unavailable.",
    "设备或接口不存在，请刷新后重试":
      "Device or interface not found. Refresh and try again.",
    无法读取无损参数: "Could not load lossless settings.",
    "RDMA 数据优先级固定为 3，请重新保存目标":
      "RDMA data priority is fixed at 3. Save the target again.",
    "无损参数已更新，请重新读取":
      "Lossless settings have changed. Reload before saving.",
    请选择启用端口: "Select the ports to enable.",
    "请指定 0–7 的 PFC 优先级和至少一个 PFC 端口":
      "Choose a PFC priority from 0 to 7 and at least one port.",
    端口不存在或重复: "Port not found or selected more than once.",
    "服务器全部 RoCE 物理口（PF）共用无损参数，不支持单卡例外":
      "All RoCE PFs on this server must share lossless settings.",
    保存无损参数失败: "Could not save lossless settings.",
    请先保存本设备的无损参数: "Save lossless settings for this device first.",
    请核对设备类型和接口: "Check the device type and interface.",
    "请先恢复 DSCP 26 → 队列 3":
      "Restore the mapping from DSCP 26 to queue 3 first.",
    "仿真端口未提供完整的无损参数基线，无法生成变更":
      "Cannot preview changes without a complete baseline from the simulated port.",
    无损参数须与整机已保存的目标一致:
      "Lossless settings must match the saved device target.",
    "无损参数已更新，请重新生成变更":
      "Lossless settings have changed. Generate a new preview.",
    变更与整机无损参数不一致:
      "This change does not match the device lossless settings.",
    "网卡需指定 ECN NP 和 RP，不能使用交换机阈值":
      "Set ECN NP and RP for a NIC. Switch thresholds are not supported.",
    "交换机需指定 ECN 标记开关，不能设置网卡 NP 或 RP":
      "Set ECN marking for a switch. NIC NP and RP settings are not supported.",
    "关闭 ECN 标记时请移除阈值和概率":
      "Remove thresholds and probability when marking is off.",
    "需满足 0 ≤ Kmin < Kmax ≤ 1073741824 KiB，标记概率为 1–100%":
      "Use 0 ≤ Kmin < Kmax ≤ 1073741824 KiB and a marking probability of 1–100%.",
  };
  async function errorText(response) {
    const message = (await response.text()).trim();
    if (!message) return tr("请求失败，服务器未返回错误详情", "Request failed without error details") + " (HTTP " + response.status + ")";
    if (!english) return message;
    if (Object.hasOwn(validationErrors, message))
      return validationErrors[message];
    return message
      .replace(
        /^交换机拒绝执行「([^」]+)」，请核对登录账号的角色和命令授权。已停止下发，请重新回读/m,
        'The switch denied "$1". Check the switch account role and command authorization. Execution stopped. Read the settings again.',
      )
      .replace(/^已停止于「([^」]+)」，请核对设备型号和命令语法，重新回读配置/m,
        'Stopped at "$1". Check the model and syntax, then read the settings again.')
      .replace(/^已停止于「([^」]+)」，设备响应或提示符与预期不符，请重新回读$/,
        'Stopped at "$1". Unexpected device response or prompt. Read the settings again.')
      .replace(/^无法发送「([^」]+)」，请检查连接并重新回读$/,
        'Could not send "$1". Check the connection and read the settings again.')
      .replace(/^已停止于「([^」]+)」，未收到完整的设备响应，请检查连接并重新回读$/,
        'Stopped at "$1". Incomplete device response. Check the connection and read the settings again.')
      .replace(
        / 的 VLAN 重复，请合并到同一条配置$/,
        " has duplicate VLAN entries. Merge them into a single row.",
      )
      .replace(/ 为网络地址或广播地址$/, " is a network or broadcast address.")
      .replace(/ 在本机重复$/, " is already in use on this host.")
      .replace(
        / 已在其他服务器的网络目标中使用$/,
        " is already assigned to another server.",
      )
      .replace(
        /^仿真仅支持 RDMA 与 PFC 优先级 (\d+)，当前目标只可保存$/,
        "Simulation requires RDMA and PFC priority $1. You can only save this target.",
      );
  }
  async function request(url, options) {
    const response = await fetch(url, {
      cache: "no-store",
      redirect: "error",
      ...options,
    });
    if (response.status === 401) {
      leave();
      throw Error(tr("会话已失效", "Session expired"));
    }
    return response;
  }
  $("#openLogin").onclick = () => {
    open(
      "key",
      tr("退出登录", "Sign out"),
      `<p>${esc(user.Name)} · ${esc(permissions)}</p><small>${tr("令牌到期", "Token expires")} ${when(user.TokenExpires)}</small><small>${tr("登录到期", "Session expires")} ${when(user.Expires)}</small><div role="alert"></div><div class="actions"><button id="signOut" class="danger">${glyph("key")}${tr("退出登录", "Sign out")}</button></div>`,
    );
    $("#signOut").onclick = () =>
      run(async () => {
        const r = await request("/api/v1/session", { method: "DELETE" });
        if (!r.ok)
          throw Error(tr("退出失败，请重试。", "Sign out failed. Try again."));
        leave();
      });
  };
  // Recheck an idle tab after revocation, a controller restart or logout elsewhere.
  async function check() {
    try {
      const r = await request("/api/v1/session");
      if (!r.ok) return;
      const now = await r.json();
      if (
        now.Name !== user.Name ||
        JSON.stringify(now.DeviceScope) !== JSON.stringify(user.DeviceScope) ||
        now.Expires !== user.Expires ||
        String(now.Permissions) !== String(user.Permissions)
      )
        location.reload();
    } catch {
      /* A temporary network outage is not a logout. */
    }
  }
  window.addEventListener("pageshow", (e) => {
    if (e.persisted) location.reload();
  });
  document.addEventListener("visibilitychange", () => {
    if (!document.hidden) check();
  });
  setInterval(() => {
    if (!document.hidden) check();
  }, 30000);
  setTimeout(check, Math.max(0, user.Expires * 1000 - Date.now() + 500));
  const actions = {
    "session.login": tr("登录", "Sign in"),
    "session.logout": tr("退出登录", "Sign out"),
    "session.verify": tr("验证设备令牌", "Verify device token"),
    "device.add": tr("录入设备", "Add device"),
    "device.permissions": tr("修改权限标签", "Edit permission labels"),
    "device.environment": tr("修改环境标签", "Edit environment label"),
    "device.plan": tr("修订网卡与接线规划", "Update NIC and cabling plan"),
    "device.edit": tr("编辑设备", "Edit device"),
    "device.delete": tr("删除设备", "Delete device"),
    "device.revoke": tr("撤销节点脚本", "Revoke node script"),
    "device.test": tr("测试连接", "Test connection"),
    "credential.list": tr("查看凭据列表", "List credentials"),
    "credential.export_list": tr("查看可下载凭据", "List downloadable credentials"),
    "credential.export": tr("加密导出凭据", "Export encrypted credentials"),
    "credential.trust": tr("信任 SSH 主机密钥", "Trust SSH host key"),
    "credential.public": tr("查看 SSH 公钥", "View SSH public key"),
    "credential.create": tr("新建凭据", "Create credential"),
    "credential.update": tr("更新凭据", "Update credential"),
    "credential.delete": tr("删除凭据", "Delete credential"),
    "device.qosCheck": tr("回读交换机无损配置", "Check switch QoS"),
    "console.session": tr("终端会话", "Console session"),
    "console.open": tr("终端会话", "Console session"),
    "console.command": tr("CLI 命令", "CLI command"),
    "console.close": tr("断开终端", "Close console"),
    "device.scan": tr("扫描设备", "Scan device"),
    "device.invite": tr("签发节点脚本", "Issue node scripts"),
    "device.join": tr("节点注册", "Register node"),
    "config.mail": tr("保存邮件通知", "Save email notifications"),
    "config.mailTest": tr("发送测试邮件", "Send test email"),
    "config.ports": tr("配置交换机端口", "Configure switch ports"),
    "device.lacpRead": tr("读取端口 LACP", "Read port LACP"),
    "device.lldpRead": tr("读取端口 LLDP", "Read port LLDP"),
    "config.lldpPreview": tr("预览端口 LLDP", "Preview port LLDP"),
    "config.lldpApply": tr("下发端口 LLDP", "Apply port LLDP"),
    "config.lacpPreview": tr("预览端口 LACP", "Preview port LACP"),
    "config.lacpApply": tr("下发端口 LACP", "Apply port LACP"),
    "device.vlanRead": tr("读取端口 VLAN", "Read port VLAN"),
    "config.vlanPreview": tr("预览端口 VLAN", "Preview port VLAN"),
    "config.vlanApply": tr("下发端口 VLAN", "Apply port VLAN"),
    "config.bond": tr("保存 Bond 配置","Save bond settings"),
    "config.bondApply": tr("下发 Bond","Apply bond"),
    "config.bondRollback": tr("回滚 Bond","Roll back bond"),
    "config.network": tr("保存网络配置", "Save network"),
    "config.switchPreview": tr("预览交换机端口变更", "Preview switch port changes"),
    "config.switchApply": tr("下发交换机端口配置", "Apply switch port settings"),
    "config.previewService": tr("预览无损服务安装", "Preview lossless service installation"),
    "config.installService": tr("安装无损服务", "Install lossless service"),
    "config.apply": tr("下发网卡 ECN / PFC", "Apply NIC ECN / PFC"),
    "config.qos": tr(
      "保存无损参数与预览仿真变更",
      "Save lossless settings and preview lab changes",
    ),
    "token.issue": tr("签发令牌", "Issue token"),
    "token.list": tr("查看令牌", "List tokens"),
    "token.edit": tr("编辑权限", "Edit permissions"),
    "token.rotate": tr("轮转令牌", "Rotate token"),
    "token.revoke": tr("撤销令牌", "Revoke token"),
    "lab.control": tr("仿真操作", "Lab action"),
    "lab.plan": tr("生成变更", "Propose change"),
    "lab.inject": tr("模拟故障", "Simulate fault"),
    "lab.approve": tr("审批变更", "Approve change"),
    "lab.apply": tr("执行变更", "Apply change"),
    "lab.rollback": tr("回滚变更", "Roll back"),
    "lab.reconcile": tr("核对变更", "Reconcile change"),
    "audit.read": tr("查看审计记录", "View audit records"),
  };
  // Only device-related operations have a device at the start of their
  // target. Lab operations can also have a leading change ID.
  function auditTarget(op) {
    const target = op.Target || "";
    if (!target) return "—";
    if (/^#\d+$/.test(target)) return target;
    if (op.Action.startsWith("lab."))
      return target.replace(/^(#\d+ · )?(.+?) \/ /, (_, id, name) => (id || "") + deviceLabel(name) + " · ");
    if (/^(device|config)\./.test(op.Action))
      return target.replace(/^.+?(?= #\d+| · | \/ |$)/, deviceLabel);
    return target;
  }
  function auditFields(op) {
    const ok = op.Status >= 200 && op.Status < 300;
    const pending = op.Action === "console.session" ? tr("已连接", "Connected") : tr("已提交", "Submitted");
    const actor = {
      admin: tr("本机管理员", "Administrator"),
      anonymous: tr("未认证", "Unauthenticated"),
      invitation: tr("注册邀请", "Invitation"),
      operator: tr("操作人", "Operator"),
      reviewer: tr("审批人", "Reviewer"),
    }[op.Actor] || op.Actor;
    return {
      actor: esc(actor),
      source: esc(op.Source || tr("未记录", "Not recorded")),
      channel: ({ web: "Web", cli: "CLI", api: "API", node: tr("节点注册", "Node") })[op.Channel] || "",
      action: esc(actions[op.Action] || op.Action),
      target: esc(auditTarget(op)),
      time: esc(when(op.At)),
      result: `<span class="${ok ? "validKey" : "failure"}">${op.Status === 202 ? pending : ok ? tr("成功", "Success") : tr("失败", "Failure")} · ${op.Status}</span>`,
    };
  }

  function showAuditDetail(op, row) {
    const detail = $("#auditDetail");
    const { time, actor, source, channel, action, target, result } = auditFields(op);
    const fields = [
      [tr("时间", "Time"), time],
      ["UTC", esc(new Date(op.At * 1000).toISOString())],
      [tr("操作人", "Actor"), actor],
      [tr("来源 IP", "Source IP"), source],
      [tr("访问方式", "Channel"), channel || tr("未记录", "Not recorded")],
      [tr("操作", "Action"), action],
      [tr("操作标识", "Action code"), `<code>${esc(op.Action)}</code>`],
      [tr("对象", "Target"), `<span data-audit-target>${target}</span>`],
      [tr("结果 / HTTP", "Result / HTTP"), `<span data-audit-result>${result}</span>`],
    ];
    detail.innerHTML = `<div class="row prefTop"><h2 id="auditDetailTitle">${icon("history")}${tr("审计详情", "Audit details")} #${op.ID}</h2><button type="button" aria-label="${tr("关闭", "Close")}">${glyph("close")}</button></div>
      <dl>${fields.map(([key, value]) => `<dt>${key}</dt><dd>${value}</dd>`).join("")}</dl>`;
    if (op.Action === "console.session" || op.Action === "console.open") {
      const section = document.createElement("section");
      section.className = "cliAudit";
      section.innerHTML = `<strong>${tr("操作命令", "Commands")} · ${op.CommandCount || 0}</strong><pre></pre><button type="button" hidden>${tr("显示更多", "Show more")}</button>`;
      detail.append(section);
      const history = section.querySelector("pre"), more = section.querySelector("button");
      let after = 0, loaded = 0, timer;
      const closed = new AbortController();
      detail.addEventListener("close", () => {
        clearTimeout(timer);
        closed.abort();
      }, {once:true});
      async function loadCommands() {
        if (!section.isConnected || closed.signal.aborted) return;
        more.hidden = true;
        try {
          const response = await request(`/api/v1/operations?console=${op.ID}&after=${after}`, {signal:closed.signal});
          if (!response.ok) throw Error();
          const {Items, After, Status, Target, CommandCount} = await response.json();
          if (!section.isConnected || closed.signal.aborted) return;
          if (!loaded) history.textContent = Items.length ? "" : tr("暂无操作命令", "No commands");
          for (const item of Items) {
            const stamp = new Date(item.At * 1000).toLocaleTimeString(uiLocale, {hour12:false});
            history.append(stamp + "  " + item.Line + "\n");
            after = item.ID;
          }
          loaded += Items.length;
          op.CommandCount = After ? Math.max(CommandCount || op.CommandCount || 0, loaded + 1) : loaded;
          if (Status) {
            op.Status = Status;
            op.Target = Target;
          }
          const current = auditFields(op);
          const count = tr("操作命令", "Commands") + " · " + op.CommandCount;
          section.querySelector("strong").textContent = count;
          detail.querySelector("[data-audit-target]").innerHTML = current.target;
          detail.querySelector("[data-audit-result]").innerHTML = current.result;
          row.querySelector("[data-audit-target]").innerHTML = current.target + (op.CommandCount ? `<br><small>${count}</small>` : "");
          row.querySelector("[data-audit-result]").innerHTML = current.result;
          more.textContent = tr("显示更多", "Show more");
          more.hidden = !After;
          // After is zero at the current end. Keep the last ID for live updates.
          if (!After && Status === 202) timer = setTimeout(loadCommands, 3000);
        } catch {
          if (closed.signal.aborted) return;
          more.textContent = tr("读取失败，重试", "Load failed. Retry");
          more.hidden = false;
        }
      }
      more.onclick = loadCommands;
      // The list may predate the first submitted command.
      history.textContent = tr("正在读取…","Loading…");
      loadCommands();
    }
    detail.querySelector("button").onclick = () => detail.close();
    detail.showModal();
  }

  function showAudit() {
    open(
      "history",
      auditTitle,
      `<div id="auditPanel">
    <form id="auditFilters"><input type="search" name="q" maxlength="80" placeholder="${tr("令牌、设备、编号或来源 IP", "Token, device, ID or source IP")}" aria-label="${tr("搜索", "Search")}">
    <select name="period" aria-label="${tr("时间范围", "Time range")}">
    <option value="">${tr("全部时间", "All time")}</option>
    <option value="1">${tr("最近 1 小时", "Last hour")}</option>
    <option value="24">${tr("最近 24 小时", "Last 24 hours")}</option>
    <option value="168">${tr("最近 7 天", "Last 7 days")}</option>
    <option value="720">${tr("最近 30 天", "Last 30 days")}</option></select>
    <select name="group" aria-label="${tr("操作分类", "Category")}"><option value="">${tr("全部操作", "All actions")}</option>
    <option value="session">${tr("认证", "Authentication")}</option><option value="token">${tr("令牌管理", "Token management")}</option>
    <option value="console">${tr("设备终端 / CLI", "Console / CLI")}</option><option value="credential">${tr("凭据管理", "Credentials")}</option><option value="device">${tr("设备管理", "Devices")}</option><option value="config">${tr("参数配置", "Configuration")}</option><option value="lab">${tr("仿真变更", "Lab changes")}</option><option value="audit">${tr("审计访问", "Audit access")}</option></select>
    <select name="result" aria-label="${tr("结果", "Result")}"><option value="">${tr("全部结果", "All results")}</option><option value="ok">${tr("成功", "Success")}</option><option value="failed">${tr("失败", "Failure")}</option></select>
    <button class="add" type="submit">${glyph("reload")}${tr("查询", "Search")}</button></form>
    <div role="alert"></div><div id="auditRows"></div>
    <dialog id="auditDetail" aria-labelledby="auditDetailTitle"></dialog>
    <div class="actions"><button id="newer" disabled>${tr("上一页", "Previous")}</button><small id="auditPage"></small><button id="older" disabled>${tr("下一页", "Next")}</button></div></div>`,
    );
    const filters = $("#auditFilters");
    let cursors = [0],
      query = "";
    function loadPage(stack, conditions) {
      run(async () => {
        const params = new URLSearchParams(conditions);
        params.set("limit", pageSize);
        if (stack.at(-1)) params.set("before", stack.at(-1));
        const generation = epoch;
        const r = await request("/api/v1/operations?" + params, {
          cache: "no-store",
          redirect: "error",
        });
        if (!r.ok) {
          if (generation === epoch) $("#auditRows").replaceChildren();
          throw Error(
            r.status === 403
              ? tr("此令牌没有审计权限", "Audit permission required")
              : tr(
                  "无法读取审计记录，请检查登录状态",
                  "Cannot read audit records. Check your session.",
                ),
          );
        }
        const { Items, Before } = await r.json();
        if (generation !== epoch || !dialog.open) return;
        query = conditions;
        cursors = stack;
        $("#auditPanel [role=alert]").textContent = "";
        const columns = english
          ? ["Time", "Actor", "Source", "Action", "Target", "Result"]
          : ["时间", "操作人", "来源", "操作", "对象", "结果"];
        $("#auditRows").innerHTML = Items.length
          ? `<table><thead><tr>${columns.map((c) => "<th>" + c + "</th>").join("")}</tr></thead><tbody>${Items.map(
              (op) => {
                const { time, actor, source, channel, action, target, result } = auditFields(op);
                return rowHTML([
                  time,
                  actor,
                  channel ? `${source}<br><small>${channel}</small>` : source,
                  `<button type="button" class="auditAction" aria-haspopup="dialog" aria-label="${tr("查看详情", "View details")} #${op.ID} · ${action}">${action}${glyph("next")}</button>`,
                  `<span data-audit-target>${target}${op.CommandCount ? `<br><small>${tr("操作命令", "Commands")} · ${op.CommandCount}</small>` : ""}</span>`,
                  `<span data-audit-result>${result}</span>`,
                ]);
              },
            ).join("")}</tbody></table>`
          : `<p>${tr("暂无匹配的审计记录", "No matching audit records")}</p>`;
        $("#auditRows").onclick = (event) => {
          const row = event.target.closest("tbody tr");
          if (row && (event.target.closest("button") || !window.getSelection()?.toString()))
            showAuditDetail(Items[row.sectionRowIndex], row);
        };
        $("#auditPage").textContent = tr(
          "第 " + stack.length + " 页",
          "Page " + stack.length,
        );
        $("#newer").disabled = stack.length === 1;
        $("#older").disabled = !Before;
        $("#older").onclick = () => loadPage([...cursors, Before], query);
        $("#newer").onclick = () => loadPage(cursors.slice(0, -1), query);
      });
    }
    filters.onsubmit = (e) => {
      e.preventDefault();
      const params = new URLSearchParams(new FormData(filters));
      const hours = Number(params.get("period"));
      params.delete("period");
      // Keep the same lower bound when paging through a search.
      if (hours)
        params.set("since", Math.floor(Date.now() / 1000) - hours * 3600);
      loadPage([0], params.toString());
    };
    loadPage([0], "");
  }
  $("#openAudit").hidden = !!user.DeviceScope;
  $("#openAudit").onclick = showAudit;
  return {
    trackTask: mountTasks({ open, request, actions, when, auditTarget }),
    errorText,
    request,
    check,
    get leaving() {
      return leaving;
    },
  };
})();
