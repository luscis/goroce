const credentials = (() => {
  const allowed = currentUser.Permissions.some((p) =>
    ["credentials", "admin"].includes(p),
  );
  const path = "/api/v1/credentials";
  const canExport = currentUser.Permissions.some(p => p === "admin" || p === "credential_export");
  const title = allowed ? tr("凭据管理", "Credentials") : tr("下载凭据", "Download credentials");
  const kinds = {
    controller: tr("控制器密钥", "Controller key"),
    password: tr("用户名和密码（SSH / Telnet）", "Username and password (SSH / Telnet)"),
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
  function editor(root, kind, old = {}, generate) {
    const keep = old.Kind === kind && old.ID;
    const name = root.querySelector("[name=Profile]")?.value ?? old.Name ?? "";
    const user = root.querySelector("[name=User]")?.value ?? old.User ?? "";
    root.innerHTML = `<label>${tr("凭据名称", "Credential name")}<input name="Profile" required maxlength="64" value="${esc(name)}" placeholder="${tr("例如 机房 A 采集账号", "e.g. Rack A collector")}"></label>
 <label>${kind === "password" ? tr("用户名", "Username") : tr("SSH 用户名", "SSH username")}<input name="User" required maxlength="64" autocomplete="off" value="${esc(user)}"></label>`;
    if (kind === "controller") {
      root.insertAdjacentHTML(
        "beforeend",
        `<small>${tr("请先在「设置 → 凭据管理」下载控制器公钥并导入节点。", "Install the controller public key from Settings → Credentials on the node first.")}</small>`,
      );
      return;
    }
    if (kind === "password") {
      root.insertAdjacentHTML(
        "beforeend",
        `<div class="credentialPassword">
          <label>${tr("密码", "Password")}<input type="password" name="Secret" autocomplete="new-password" spellcheck="false" autocapitalize="none" ${keep ? "" : "required"}></label>
          <button type="button" data-toggle-password>${glyph("preview")}<span></span></button>
        </div>${keep ? `<small>${tr("留空保留原凭据。", "Leave blank to keep the current secret.")}</small>` : ""}`,
      );
      const input = root.querySelector("[name=Secret]");
      const toggle = root.querySelector("[data-toggle-password]");
      function setVisible(visible) {
        input.type = visible ? "text" : "password";
        toggle.querySelector("span").textContent = visible ? tr("隐藏", "Hide") : tr("显示", "Show");
        toggle.setAttribute("aria-label", visible ? tr("隐藏密码", "Hide password") : tr("显示密码", "Show password"));
      }
      setVisible(false);
      toggle.onclick = () => setVisible(input.type === "password");
      return;
    }
    root.insertAdjacentHTML(
      "beforeend",
      `<label>${tr("私钥来源", "Private key source")}<select name="KeySource">
 ${keep ? `<option value="keep">${tr("保留原私钥", "Keep existing key")}</option>` : ""}
 <option value="generate">${tr("生成新密钥", "Generate key pair")} · Ed25519</option>
 <option value="upload">${tr("上传私钥文件", "Upload private key file")}</option>
 <option value="paste">${tr("粘贴私钥", "Paste private key")}</option>
 </select></label><div class="keySource"></div>`,
    );
    const source = root.querySelector("[name=KeySource]"),
      fields = root.querySelector(".keySource");
    source.onchange = () => {
      fields.innerHTML = {
        keep: "",
        generate: `<small>${tr("保存后请下载公钥或复制导入命令，授权目标账号后再测试连接。", "After saving, download the public key or copy the install command. Authorize the account before testing SSH.")}</small>${generate ? `<button type="button" data-generate>${tr("生成并保存凭据", "Generate and save credential")}</button>` : ""}`,
        upload: `<label>${tr("私钥文件", "Private key file")}<input type="file" name="KeyFile" required></label><small>${tr("请选择无口令的 OpenSSH 或 PEM 私钥，最大 64 KiB。", "Choose an unencrypted OpenSSH or PEM private key up to 64 KiB.")}</small>`,
        paste: `<label>${tr("SSH 私钥（无口令）", "SSH private key (unencrypted)")}<textarea rows="5" spellcheck="false" name="Secret" autocomplete="off" required></textarea></label>`,
      }[source.value];
      if (generate && source.value === "generate")
        fields.querySelector("button").onclick = generate;
    };
    source.onchange();
  }
  async function value(f) {
    const c = {
      Name: f.Profile.value.trim(),
      User: f.User.value.trim(),
      Kind: f.Kind.value,
      Secret: f.Secret?.value || "",
    };
    if (f.KeySource?.value === "generate") c.Generate = true;
    if (f.KeySource?.value === "upload") {
      const file = f.KeyFile.files[0];
      if (!file?.size || file.size > 64 * 1024)
        throw Error(
          tr(
            "请选择非空且不超过 64 KiB 的私钥文件。",
            "Choose a nonempty private key file up to 64 KiB.",
          ),
        );
      c.Secret = await file.text();
      if (
        !/^-----BEGIN (?:[A-Z0-9]+ )?PRIVATE KEY-----/.test(c.Secret.trim()) ||
        (c.Secret.match(/-----BEGIN /g) || []).length !== 1
      )
        throw Error(
          tr(
            "请选择单个 OpenSSH 或 PEM 私钥文件，不能上传公钥。",
            "Choose a single OpenSSH or PEM private key, not a public key.",
          ),
        );
    }
    return c;
  }
  function publicKey(root, { PublicKey, Fingerprint }, id) {
    const label = id ? `key-${id}` : "controller";
    const command = (options) => `umask 077
mkdir -p "$HOME/.ssh" && chmod 700 "$HOME/.ssh" &&
touch "$HOME/.ssh/authorized_keys" && chmod 600 "$HOME/.ssh/authorized_keys" &&
{ grep -Fq -- '${PublicKey}' "$HOME/.ssh/authorized_keys" || printf '\\n%s\\n' '${options} ${PublicKey} GoRoCE-${label}' >> "$HOME/.ssh/authorized_keys"; }`;
    root.innerHTML = `<small>${esc(Fingerprint)}</small>
 ${id ? `<label class="keyPTY"><input type="checkbox" data-pty>${tr("导入时允许 Console 分配终端（PTY）", "Allow Console PTY access on install")}</label>
 <small data-pty-note hidden>${tr("仅对新导入的公钥生效。已安装时请核对指纹，仅将该行的 restrict 改为 restrict,pty。", "Only applies to new keys. For an installed key, verify its fingerprint and change restrict to restrict,pty on that line only.")}</small>` : ""}
 <div class="actions"><a class="peerLink" download="goroce-${label}.pub" href="data:text/plain;charset=utf-8,${encodeURIComponent(PublicKey + "\n")}">${tr("下载公钥", "Download public key")}</a><button type="button" ${id ? "" : 'id="copyInstall"'}>${tr("复制导入命令", "Copy install command")}</button></div>
 <pre ${id ? "" : 'id="installCommand"'} hidden></pre>`;
    const btn = root.querySelector("button");
    const fallback = root.querySelector("pre");
    const pty = root.querySelector("[data-pty]");
    if (pty) pty.onchange = () => {
      root.querySelector("[data-pty-note]").hidden = !pty.checked;
      fallback.hidden = true;
      btn.textContent = tr("复制导入命令", "Copy install command");
    };
    btn.onclick = async () => {
      const install = command(pty?.checked ? "restrict,pty" : "restrict");
      try {
        await navigator.clipboard.writeText(install);
        fallback.hidden = true;
        btn.textContent = tr("已复制", "Copied");
      } catch {
        fallback.textContent = install;
        fallback.hidden = false;
        btn.textContent = tr("请手动复制", "Copy manually");
      }
    };
  }
  async function showKey(root, id) {
    try {
      publicKey(root, await api("GET", `/${id}/public-key`), id);
    } catch (e) {
      root.textContent = e.message;
    }
  }
  function keyDetails(id) {
    return `<details data-public="${id}"><summary>${tr("查看公钥", "View public key")}</summary><div class="publicKey"></div></details>`;
  }
  function bindDetails(root, active) {
    for (const details of root.querySelectorAll("details[data-public]")) {
      const id = Number(details.dataset.public);
      details.ontoggle = () => {
        if (details.open) showKey(details.querySelector(".publicKey"), id);
      };
      if (id === active) {
        details.open = true;
        details.scrollIntoView({ block: "nearest" });
      }
    }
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
      <small>${old.Uses ? tr("更新将影响以下数量的设备", "Devices affected by this change") + " · " + old.Uses : tr("密码和私钥加密保存，页面不会回显。", "Passwords and private keys are stored encrypted and are never shown on this page.")}</small>
      <div role="alert"></div><div class="actions"><button type="button">${tr("取消", "Cancel")}</button><button type="submit" class="add">${tr("保存凭据", "Save credential")}</button></div></form>`;
      const form = root.querySelector("form"),
        f = form.elements;
      f.Kind.value = old.Kind || "controller";
      f.Kind.onchange = () =>
        editor(root.querySelector(".credentialFields"), f.Kind.value, old);
      f.Kind.onchange();
      form.querySelector(".actions button[type=button]").onclick = () => run(list);
      form.onsubmit = (e) => {
        e.preventDefault();
        run(async () => {
          const c = await value(f);
          if (old.Kind === "key" && (c.Kind !== "key" || c.Generate || c.Secret)) {
            const confirmed = await actionDialog({
              title: tr("替换私钥", "Replace private key"),
              subject: old.Name,
              message: tr(
                "替换后将无法恢复原私钥，关联设备可能无法连接。",
                "Replacing the private key is irreversible and may interrupt device access.",
              ),
              action: tr("确认替换", "Replace"),
            });
            if (!confirmed) return;
          }
          const { ID } = await api(
            old.ID ? "PUT" : "POST",
            old.ID ? "/" + old.ID : "",
            c,
          );
          if (f.Secret) f.Secret.value = "";
          await list(c.Kind === "key" ? ID : undefined);
        });
      };
    }
    function exportForm(items) {
      root.innerHTML = `<form id="credentialExport" method="post" autocomplete="off">
        <strong>${tr("批量导出凭据 · CSV","Export credentials · CSV")}</strong>
        <small>${tr("密码和独立 SSH 私钥会写入 CSV。控制器密钥只导出账号信息。请用支持 AES-256 的工具解压 ZIP，妥善保管解压后的明文文件。","The CSV includes passwords and individual SSH private keys. Controller key profiles include only account information. Use an AES-256 compatible ZIP tool and protect the extracted plaintext file.")}</small>
        <fieldset><legend>${tr("选择凭据","Select credentials")}</legend>
          <div class="row"><label><input type="checkbox" name="All">${tr("全选","Select all")}</label><small role="status"></small></div>
          <div class="exportProfiles">${items.map(c => `<label><input type="checkbox" name="ID" value="${c.ID}"><span>${esc(c.Name)} <small>${esc(c.User)} · ${kinds[c.Kind]}</small></span></label>`).join("")}</div>
        </fieldset>
        <label>${tr("重新输入当前登录令牌","Re-enter your login token")}<input type="password" name="Token" required autocomplete="off" spellcheck="false"></label>
        <label>${tr("文件口令（至少 6 个字符，不能使用登录令牌）","Archive passphrase (at least 6 characters, different from your token)")}<input type="password" name="Passphrase" autocomplete="new-password" required minlength="6"></label>
        <label>${tr("确认文件口令","Confirm passphrase")}<input type="password" name="Confirm" autocomplete="new-password" required minlength="6"></label>
        <div role="alert"></div><div class="actions"><button type="button">${tr("取消","Cancel")}</button><button type="submit" class="add" disabled>${tr("验证并下载加密 ZIP","Verify and download encrypted ZIP")}</button></div>
      </form>`;
      const form = root.querySelector("form"), f = form.elements;
      const boxes = [...form.querySelectorAll('[name=ID]')];
      const selected = () => boxes.filter(b => b.checked).map(b => Number(b.value));
      function update() {
        const count = selected().length;
        f.All.checked = count === boxes.length;
        f.All.indeterminate = count > 0 && count < boxes.length;
        form.querySelector("[role=status]").textContent = tr("已选 ","Selected ") + count + " / " + boxes.length;
        form.querySelector("[type=submit]").disabled = !count;
      }
      form.onchange = e => {
        if (e.target === f.All) for (const b of boxes) b.checked = f.All.checked;
        update();
      };
      update();
      form.querySelector("[type=button]").onclick = () => {
        form.reset();
        if (allowed) run(list);
        else $("#preferences").close();
      };
      form.onsubmit = e => {
        e.preventDefault();
        run(async () => {
          form.querySelector("[role=alert]").textContent = "";
          if (f.Passphrase.value !== f.Confirm.value) {
            f.Token.value = "";
            throw Error(tr("两次文件口令不一致，请核对后重新验证。","Passphrases do not match. Check them and re-enter your token."));
          }
          const body = JSON.stringify({IDs:selected(), Token:f.Token.value.trim(), Passphrase:f.Passphrase.value});
          f.Token.value = f.Passphrase.value = f.Confirm.value = "";
          const response = await account.request(path + "/export", {
            method:"POST", headers:{"Content-Type":"application/json"}, body,
          });
          if (!response.ok) throw Error(await account.errorText(response));
          const file = await response.blob();
          if (!form.isConnected || !$("#preferences").open) return;
          const download = document.createElement("a");
          download.href = URL.createObjectURL(file);
          download.download = "goroce-credentials.zip";
          download.click();
          setTimeout(() => URL.revokeObjectURL(download.href), 30000);
          if (allowed) await list();
          else $("#preferences").close();
        });
      };
    }
    async function list(active) {
      if (!allowed) {
        const items = await api("GET", "/export");
        if (!root.isConnected) return;
        if (!items.length) root.textContent = tr("暂无凭据", "No credentials yet");
        else exportForm(items);
        return;
      }
      const { Items, Managed, PublicKey, Fingerprint } = await api();
      if (!root.isConnected) return;
      const columns = [tr("凭据名称", "Credential"), tr("用户名", "Username"),
        tr("认证方式", "Authentication"), tr("关联设备", "Devices"), tr("操作", "Actions")];
      const rows = Items.map((c, n) => `<tbody data-credential="${c.ID}">
        <tr><td>${esc(c.Name)} <small>#${c.ID}</small></td>
          <td>${esc(c.User)}</td><td>${kinds[c.Kind]}</td><td>${c.Uses}</td>
          <td><div class="actions">
            ${c.Kind === "key" ? `<button data-show-key="${c.ID}" aria-expanded="false" aria-controls="public-${c.ID}">${tr("公钥", "Public key")}</button>` : ""}
            <button data-change="${n}">${tr("编辑", "Edit")}</button>
            <button class="danger" data-remove="${n}" ${c.Uses ? "disabled" : ""}>${tr("删除", "Delete")}</button>
          </div></td></tr>
        ${c.Kind === "key" ? `<tr id="public-${c.ID}" data-public="${c.ID}" hidden><td colspan="5"><div class="publicKey"></div></td></tr>` : ""}
      </tbody>`).join("");
      const registered = tr("主动加入的节点 · 主机指纹", "Registered nodes · Host fingerprints");
      const headers = [tr("节点", "Node"), tr("登录地址", "SSH login"),
        tr("注册主机名", "Registered hostname"), tr("系统 / 架构", "OS / Arch"), tr("主机指纹", "Host fingerprint")];
      const nodes = Managed.map(n => `<tr>
        <td>${esc(deviceLabel(n.Name))}</td><td>${esc(n.User)}@${esc(n.Target)}</td>
        <td>${esc(n.Hostname || "—")}</td>
        <td>${esc([n.Distro, n.Version].filter(Boolean).join(" ") || "—")}<br><small>${esc(n.Arch || "")}</small></td>
        <td><code>${esc(n.Fingerprint || "—")}</code></td></tr>`).join("");
      root.innerHTML = `<div class="credentialList">
        <div class="row"><strong>SSH / Telnet · ${Items.length}</strong><div class="actions">
          ${canExport ? `<button id="exportCredentials" ${Items.length ? "" : "disabled"}>${tr("导出 CSV","Export CSV")}</button>` : ""}
          <button class="add" id="newCredential">${glyph("add")}${tr("新增凭据", "Add credential")}</button></div></div>
        <div role="alert"></div>
        <gr-pages grouped><div class="tableScroll"><table aria-label="${title}">
          <thead><tr>${columns.map(name => `<th scope="col">${name}</th>`).join("")}</tr></thead>
          ${rows || `<tbody><tr><td colspan="5" class="emptyCredentials">${tr("暂无凭据", "No credentials yet")}</td></tr></tbody>`}
        </table></div></gr-pages>
        <strong>${kinds.controller} · Ed25519</strong><div class="publicKey controllerKey"></div>
        <details><summary>${registered} · ${Managed.length}</summary>
          <gr-pages><div class="tableScroll"><table class="hostFingerprints" aria-label="${registered}">
            <thead><tr>${headers.map(h => `<th scope="col">${h}</th>`).join("")}</tr></thead>
            <tbody>${nodes || `<tr><td colspan="5" class="emptyCredentials">${tr("暂无主动加入的节点", "No registered nodes yet")}</td></tr>`}</tbody>
          </table></div></gr-pages>
        </details>
      </div>`;
      publicKey(root.querySelector(".controllerKey"), { PublicKey, Fingerprint });
      for (const button of root.querySelectorAll("[data-show-key]")) {
        const id = Number(button.dataset.showKey);
        const row = root.querySelector(`[data-public="${id}"]`);
        const toggle = () => {
          row.hidden = !row.hidden;
          button.setAttribute("aria-expanded", String(!row.hidden));
          if (!row.hidden) showKey(row.querySelector(".publicKey"), id);
        };
        button.onclick = toggle;
        if (id === active) {
          const pages = row.closest("gr-pages");
          pages.show(Math.floor(pages.rows.indexOf(row.closest("tbody")) / pageSize));
          toggle();
          row.scrollIntoView({ block: "nearest" });
        }
      }
      root.querySelector("#exportCredentials")?.addEventListener("click", () => exportForm(Items));
      root.querySelector("#newCredential").onclick = () => edit();
      for (const b of root.querySelectorAll("[data-change]"))
        b.onclick = () => edit(Items[b.dataset.change]);
      for (const b of root.querySelectorAll("[data-remove]"))
        b.onclick = async () => {
          const c = Items[b.dataset.remove];
          const confirmed = await actionDialog({
            title: tr("删除凭据", "Delete credential"),
            subject: c.Name,
            message: tr("凭据删除后无法恢复。", "This credential cannot be recovered after deletion."),
            action: tr("确认删除", "Delete"),
          });
          if (!confirmed) return;
          run(async () => {
            await api("DELETE", "/" + c.ID);
            await list();
          });
        };
    }
    run(list);
  }
  function bind(form, d, server, telnet = false) {
    const f = form.elements,
      root = form.querySelector(".authFields");
    const host = f.Target;
    const parsed = d.CredentialID && /^\[?(.+?)\]?:(\d+)$/.exec(d.Target);
    if (parsed) host.value = parsed[1];
    const simulated = !server && f.Driver.value === "fakenos";
    const localLabel = server ? tr("控制器现有 SSH 配置 / 环境变量", "Existing SSH configuration / environment")
      : simulated ? tr("已有仿真凭据（控制器）", "Configured simulator credentials")
        : tr("SSH 证书 / 密钥免密", "SSH certificate / public key");
    const local = `<option value="local">${localLabel}</option>`;
    const create = Object.entries(kinds).map(([kind, label]) =>
      `<option value="${kind}">${tr("新建凭据", "New credential")} · ${label}</option>`).join("");
    const saved = `<option value="saved">${tr("已有凭据", "Saved credential")}</option>`;
    root.innerHTML = `<label>${tr("认证方式", "Authentication")}<select name="Kind">${!telnet && (!server || (d.ID && !d.CredentialID)) ? local : ""}${allowed ? saved + (server ? create : "") : ""}</select></label>
      <div class="credentialFields"></div><small class="authHint"></small>`;
    const area = root.querySelector(".credentialFields");
    let items = [],
      selected = d.CredentialID;
    async function generate() {
      if (!f.Profile.reportValidity() || !f.User.reportValidity()) return;
      const failure = form.querySelector(".failure");
      failure.textContent = "";
      form.inert = true;
      try {
        const c = await value(f);
        const { ID } = await api("POST", "", c);
        items.push({ ID, Name: c.Name, User: c.User, Kind: c.Kind });
        selected = ID;
        f.Kind.value = "saved";
        update();
      } catch (e) {
        failure.textContent = e.message;
      } finally {
        form.inert = false;
      }
    }

    function fill() {
      const pick = area.querySelector("[name=CredentialID]");
      if (!pick) return;
      pick.innerHTML =
        '<option value="">' +
        tr("请选择凭据", "Choose a credential") +
        "</option>" +
        items
          .filter((c) => !telnet || c.Kind === "password")
          .map(
            (c) =>
              `<option value="${c.ID}" ${c.ID === selected ? "selected" : ""}>${esc(c.Name)} · ${esc(c.User)} · ${kinds[c.Kind]}</option>`,
          )
          .join("");
      pick.onchange = () => {
        selected = Number(pick.value);
        const info = area.querySelector(".savedKey");
        info.innerHTML = items.some(
          (c) => c.ID === selected && c.Kind === "key",
        )
          ? keyDetails(selected)
          : "";
        bindDetails(info, selected);
      };
      if (pick.value) pick.onchange();
    }
    function update() {
      const kind = f.Kind.value;
      const port = f.Port?.value || parsed?.[2] || (telnet ? 23 : 22);
      if (kind === "local") area.replaceChildren();
      if (kind === "local" && parsed && server) host.value = d.Target;
      if (kind !== "local" && parsed && host.value === d.Target)
        host.value = parsed[1];
      host.placeholder =
        kind === "local"
          ? simulated ? "host:port" : tr("SSH 别名或 user@host", "SSH alias or user@host")
          : "10.20.0.21";
      root.querySelector(".authHint").textContent = telnet
        ? tr("可选择与 SSH 共用的用户名和密码。Telnet 会明文传输，请仅在隔离管理网使用。", "You can reuse an SSH username and password. Telnet sends both in plaintext. Use an isolated management network.")
        : !server
          ? kind === "saved"
            ? tr("请选择已保存的 SSH 凭据。需要新增时请前往凭据管理。", "Choose a saved SSH credential. Add new ones in Credentials.")
            : simulated ? tr("使用控制器已配置的 FakeNOS 凭据。", "Use the controller's configured FakeNOS credentials.")
              : tr("使用控制器服务账户已配置的 SSH 证书或密钥。请先核对主机指纹。", "Use the controller service account’s SSH certificate or key. Verify the host key first.")
        : kind === "local"
          ? ""
          : tr(
              "首次连接时，管理员可点击「测试连接」核对并信任 SSH 主机密钥。新凭据会保存到「凭据管理」。",
              "On first use, an administrator can verify and trust the SSH host key via Test connection. New profiles are saved in Credentials.",
            );
      if (kind === "local" || !kind) return;
      if (kind === "saved")
        area.innerHTML = `<label>${tr("凭据", "Credential")}<select name="CredentialID" required></select></label><div class="savedKey"></div>`;
      else editor(area, kind, {}, generate);
      area.insertAdjacentHTML(
        "afterbegin",
        `<label>${telnet ? "Telnet" : "SSH"} ${tr("端口", "port")}<input type="number" name="Port" required min="1" max="65535" value="${esc(port)}"></label>`,
      );
      fill();
    }
    if (allowed && (d.CredentialID || telnet || (server && !d.ID)))
      f.Kind.value = "saved";
    f.Kind.onchange = update;
    update();
    if (allowed)
      api()
        .then((data) => {
          if (!area.isConnected) return;
          // Keep a credential generated while the initial list was loading.
          items = data.Items.concat(
            items.filter((c) => !data.Items.some((item) => item.ID === c.ID)),
          );
          if (server && !d.ID && !items.length && f.Kind.value === "saved") {
            f.Kind.value = "controller";
            update();
          } else fill();
        })
        .catch((e) => {
          if (area.isConnected) form.querySelector(".failure").textContent = e.message;
        });
    return async (Name) => {
      if (telnet && !allowed) throw Error(tr("需要凭据管理权限", "Credentials permission required"));
      const data = {
        Name,
        Driver: server ? "linux-ssh" : f.Driver.value,
        AccessMethod: telnet ? "telnet" : "ssh",
        Target: host.value.trim(),
      };
      if (f.Kind.value !== "local") {
        if (data.Target.includes(":") && !data.Target.startsWith("["))
          data.Target = "[" + data.Target + "]";
        data.Target += ":" + f.Port.value;
        if (f.Kind.value === "saved") {
          data.CredentialID = Number(f.CredentialID.value);
          if (!data.CredentialID) throw Error(tr("请选择已有凭据", "Select a saved credential"));
        } else {
          if (!server) throw Error(tr("请选择已有凭据", "Select a saved credential"));
          if (f.KeySource?.value === "generate")
            throw Error(
              tr(
                "请先点击「生成并保存凭据」，然后导入公钥。",
                "Generate and save the credential first, then install its public key.",
              ),
            );
          data.Credential = await value(f);
        }
      }
      return data;
    };
  }
  return { title, allowed, canExport, manage, bind };
})();
