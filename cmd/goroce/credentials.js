const credentials = (() => {
  const allowed = currentUser.Permissions.some((p) =>
    ["credentials", "admin"].includes(p),
  );
  const path = "/api/v1/credentials";
  const title = tr("凭据管理", "Credentials");
  const kinds = {
    controller: tr("控制器密钥", "Controller key"),
    password: tr("用户名和密码", "Username and password"),
    key: tr("SSH 私钥", "SSH private key"),
  };
  const options = Object.entries(kinds)
    .map(([v, t]) => `<option value="${v}">${t}</option>`)
    .join("");
  async function api(method = "GET", suffix = "", body) {
    const r = await account.request(path + suffix, {
      method,
      headers: { "Content-Type": "application/json" },
      body: JSON.stringify(body),
    });
    if (!r.ok) throw Error(await account.errorText(r));
    if (r.status !== 204) return r.json();
  }
  function editor(root, kind, old = {}) {
    const keep = old.Kind === kind && old.ID;
    root.innerHTML = `<label>${tr("凭据名称", "Credential name")}<input name="Profile" required maxlength="64" value="${esc(old.Name || "")}" placeholder="${tr("例如 机房 A 采集账号", "e.g. Rack A collector")}"></label>
      <label>${tr("SSH 用户名", "SSH username")}<input name="User" required maxlength="64" autocomplete="off" value="${esc(old.User || "")}"></label>
      ${
        kind === "controller"
          ? `<small>${tr("请先在「设置 → 凭据管理」下载控制器公钥并导入节点。", "Install the controller public key from Settings → Credentials on the node first.")}</small>`
          : `<label>${kind === "key" ? tr("SSH 私钥（无口令）", "SSH private key (unencrypted)") : tr("密码", "Password")}${kind === "key" ? `<textarea rows="5" spellcheck="false" name="Secret" autocomplete="off" ${keep ? "" : "required"}></textarea>` : `<input type="password" name="Secret" autocomplete="new-password" ${keep ? "" : "required"}>`}</label>${keep ? `<small>${tr("留空保留原凭据。", "Leave blank to keep the current secret.")}</small>` : ""}`
      }`;
  }
  function value(f) {
    return {
      Name: f.Profile.value.trim(),
      User: f.User.value.trim(),
      Kind: f.Kind.value,
      Secret: f.Secret?.value || "",
    };
  }
  function manage(open) {
    open("key", title, '<div id="credentialPanel"><p role="alert"></p></div>');
    const root = $("#credentialPanel");
    const run = async (fn) => {
      if (root.inert) return;
      root.inert = true;
      try {
        await fn();
      } catch (err) {
        root.querySelector("[role=alert]").textContent = err.message;
      } finally {
        root.inert = false;
      }
    };
    function edit(old = {}) {
      root.innerHTML = `<form id="credentialForm">
      <label>${tr("认证方式", "Authentication")}<select name="Kind">${options}</select></label>
      <div class="credentialFields"></div>
      <small>${old.Uses ? tr("更新将影响以下数量的设备", "Devices affected by this change") + " · " + old.Uses : tr("密码和私钥加密保存，保存后无法查看。", "Passwords and private keys are encrypted and cannot be viewed after saving.")}</small>
      <div role="alert"></div><div class="actions"><button type="button">${tr("取消", "Cancel")}</button><button type="submit" class="add">${tr("保存凭据", "Save credential")}</button></div></form>`;
      const form = root.querySelector("form"),
        f = form.elements;
      f.Kind.value = old.Kind || "controller";
      f.Kind.onchange = () =>
        editor(root.querySelector(".credentialFields"), f.Kind.value, old);
      f.Kind.onchange();
      form.querySelector("button").onclick = () => run(list);
      form.onsubmit = (e) => {
        e.preventDefault();
        run(async () => {
          await api(
            old.ID ? "PUT" : "POST",
            old.ID ? "/" + old.ID : "",
            value(f),
          );
          if (f.Secret) f.Secret.value = "";
          await list();
        });
      };
    }
    async function list() {
      const { Items, Managed, PublicKey, Fingerprint } = await api();
      if (!root.isConnected) return;
      const command = `umask 077
mkdir -p "$HOME/.ssh" && chmod 700 "$HOME/.ssh" &&
touch "$HOME/.ssh/authorized_keys" && chmod 600 "$HOME/.ssh/authorized_keys" &&
{ grep -Fq -- '${PublicKey}' "$HOME/.ssh/authorized_keys" || printf '\\n%s\\n' 'restrict ${PublicKey} GoRoCE-controller' >> "$HOME/.ssh/authorized_keys"; }`;
      root.innerHTML = `<div class="keyList"><div class="keyItem">
      <strong>${kinds.controller} · Ed25519</strong><small>${esc(Fingerprint)}</small>
      <div class="actions"><a class="peerLink" download="goroce-controller.pub" href="data:text/plain;charset=utf-8,${encodeURIComponent(PublicKey + "\n")}">${tr("下载公钥", "Download public key")}</a><button id="copyInstall">${tr("复制导入命令", "Copy install command")}</button></div>
      <pre id="installCommand" hidden></pre>
      <details><summary>${tr("主动加入的节点 · 主机指纹", "Registered nodes · Host fingerprints")} · ${Managed.length}</summary>
      ${Managed.map((n) => `<p>${esc(n.Name)} · ${esc(n.User)}@${esc(n.Target)}<br><small>${n.Arch ? esc([n.Hostname, n.Distro + " " + n.Version, n.Arch].join(" · ")) + "<br>" : ""}${esc(n.Fingerprint)}</small></p>`).join("")}</details></div>
      <div class="row"><strong>SSH · ${Items.length}</strong><button class="add" id="newCredential">${glyph("add")}${tr("新增凭据", "Add credential")}</button></div><div role="alert"></div>
      ${Items.map(
        (
          c,
          n,
        ) => `<div class="keyItem"><strong>#${c.ID} · ${esc(c.Name)}</strong><small>${esc(c.User)} · ${kinds[c.Kind]} · ${tr("关联设备", "Devices")} ${c.Uses}</small>
      <div class="actions"><button data-change="${n}">${tr("编辑", "Edit")}</button><button class="danger" data-remove="${n}" ${c.Uses ? "disabled" : ""}>${tr("删除", "Delete")}</button></div></div>`,
      ).join("")}</div>`;
      root.querySelector("#copyInstall").onclick = async (e) => {
        const btn = e.currentTarget;
        const fallback = root.querySelector("#installCommand");
        try {
          await navigator.clipboard.writeText(command);
          fallback.hidden = true;
          btn.textContent = tr("已复制", "Copied");
        } catch {
          fallback.textContent = command;
          fallback.hidden = false;
          btn.textContent = tr("请手动复制", "Copy manually");
        }
      };
      root.querySelector("#newCredential").onclick = () => edit();
      for (const b of root.querySelectorAll("[data-change]"))
        b.onclick = () => edit(Items[b.dataset.change]);
      for (const b of root.querySelectorAll("[data-remove]"))
        b.onclick = () => {
          const c = Items[b.dataset.remove];
          if (confirm(tr("确认删除凭据 ", "Delete credential ") + c.Name + "?"))
            run(async () => {
              await api("DELETE", "/" + c.ID);
              await list();
            });
        };
    }
    run(list);
  }
  function bind(form, d, server) {
    const f = form.elements,
      root = form.querySelector(".authFields");
    const host = f.Target;
    const parsed = d.CredentialID && /^\[?(.+?)\]?:(\d+)$/.exec(d.Target);
    if (parsed) host.value = parsed[1];
    const local = `<option value="local">${tr("控制器现有 SSH 配置 / 环境变量", "Existing SSH configuration / environment")}</option>`;
    root.innerHTML = `<label>${tr("认证方式", "Authentication")}<select name="Kind">${!server || (d.ID && !d.CredentialID) ? local : ""}${allowed ? `<option value="saved">${tr("已有凭据", "Saved credential")}</option>${options}` : ""}</select></label>
      <div class="credentialFields"></div><small class="authHint"></small>`;
    const area = root.querySelector(".credentialFields");
    let items = [];
    function fill() {
      const pick = f.CredentialID;
      if (!pick) return;
      pick.innerHTML =
        '<option value="">' +
        tr("请选择凭据", "Choose a credential") +
        "</option>" +
        items
          .map(
            (c) =>
              `<option value="${c.ID}" ${c.ID === d.CredentialID ? "selected" : ""}>${esc(c.Name)} · ${esc(c.User)} · ${kinds[c.Kind]}</option>`,
          )
          .join("");
    }
    function update() {
      const kind = f.Kind.value;
      const port = f.Port?.value || parsed?.[2] || 22;
      area.replaceChildren();
      if (kind === "local" && parsed) host.value = d.Target;
      if (kind !== "local" && parsed && host.value === d.Target)
        host.value = parsed[1];
      host.placeholder =
        kind === "local"
          ? tr(
              "SSH 别名或 user@host，FakeNOS 使用 host:port",
              "SSH alias or user@host, host:port for FakeNOS",
            )
          : "10.20.0.21";
      root.querySelector(".authHint").textContent =
        kind === "local"
          ? ""
          : tr(
              "请先核验设备主机密钥并加入控制器 known_hosts。新凭据会保存到「凭据管理」。",
              "Verify the device host key in known_hosts first. New profiles are saved in Credentials.",
            );
      if (kind === "local") return;
      if (kind === "saved")
        area.innerHTML = `<label>${tr("凭据", "Credential")}<select name="CredentialID" required></select></label>`;
      else editor(area, kind);
      area.insertAdjacentHTML(
        "afterbegin",
        `<label>SSH ${tr("端口", "port")}<input type="number" name="Port" required min="1" max="65535" value="${esc(port)}"></label>`,
      );
      fill();
    }
    if (d.CredentialID) f.Kind.value = "saved";
    else if (server && !d.ID) f.Kind.value = "controller";
    f.Kind.onchange = update;
    update();
    if (allowed)
      api()
        .then((data) => {
          items = data.Items;
          fill();
        })
        .catch((e) => (form.querySelector(".failure").textContent = e.message));
    return () => {
      const data = {
        Name: f.Name.value.trim(),
        Driver: f.Driver.value,
        Target: host.value.trim(),
      };
      if (f.Kind.value !== "local") {
        if (data.Target.includes(":") && !data.Target.startsWith("["))
          data.Target = "[" + data.Target + "]";
        data.Target += ":" + f.Port.value;
        if (f.Kind.value === "saved")
          data.CredentialID = Number(f.CredentialID.value);
        else data.Credential = value(f);
      }
      return data;
    };
  }
  return { title, allowed, manage, bind };
})();
