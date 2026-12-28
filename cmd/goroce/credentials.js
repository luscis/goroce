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
  function editor(root, kind, old = {}, generate) {
    const keep = old.Kind === kind && old.ID;
    const name = root.querySelector("[name=Profile]")?.value ?? old.Name ?? "";
    const user = root.querySelector("[name=User]")?.value ?? old.User ?? "";
    root.innerHTML = `<label>${tr("凭据名称", "Credential name")}<input name="Profile" required maxlength="64" value="${esc(name)}" placeholder="${tr("例如 机房 A 采集账号", "e.g. Rack A collector")}"></label>
 <label>${tr("SSH 用户名", "SSH username")}<input name="User" required maxlength="64" autocomplete="off" value="${esc(user)}"></label>`;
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
        `<label>${tr("密码", "Password")}<input type="password" name="Secret" autocomplete="new-password" ${keep ? "" : "required"}></label>${keep ? `<small>${tr("留空保留原凭据。", "Leave blank to keep the current secret.")}</small>` : ""}`,
      );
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
    const command = `umask 077
mkdir -p "$HOME/.ssh" && chmod 700 "$HOME/.ssh" &&
touch "$HOME/.ssh/authorized_keys" && chmod 600 "$HOME/.ssh/authorized_keys" &&
{ grep -Fq -- '${PublicKey}' "$HOME/.ssh/authorized_keys" || printf '\\n%s\\n' 'restrict ${PublicKey} GoRoCE-${label}' >> "$HOME/.ssh/authorized_keys"; }`;
    root.innerHTML = `<small>${esc(Fingerprint)}</small>
 <div class="actions"><a class="peerLink" download="goroce-${label}.pub" href="data:text/plain;charset=utf-8,${encodeURIComponent(PublicKey + "\n")}">${tr("下载公钥", "Download public key")}</a><button type="button" ${id ? "" : 'id="copyInstall"'}>${tr("复制导入命令", "Copy install command")}</button></div>
 <pre ${id ? "" : 'id="installCommand"'} hidden></pre>`;
    root.querySelector("button").onclick = async (e) => {
      const btn = e.currentTarget,
        fallback = root.querySelector("pre");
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
    async function list(active) {
      const { Items, Managed, PublicKey, Fingerprint } = await api();
      if (!root.isConnected) return;
      root.innerHTML = `<div class="keyList"><div class="keyItem">
      <strong>${kinds.controller} · Ed25519</strong><div class="publicKey"></div>
      <details><summary>${tr("主动加入的节点 · 主机指纹", "Registered nodes · Host fingerprints")} · ${Managed.length}</summary>
      ${Managed.map((n) => `<p>${esc(deviceLabel(n.Name))} · ${esc(n.User)}@${esc(n.Target)}<br><small>${n.Arch ? esc([tr("注册主机名 ", "Registered hostname ") + n.Hostname, n.Distro + " " + n.Version, n.Arch].join(" · ")) + "<br>" : ""}${esc(n.Fingerprint)}</small></p>`).join("")}</details></div>
      <div class="row"><strong>SSH · ${Items.length}</strong><button class="add" id="newCredential">${glyph("add")}${tr("新增凭据", "Add credential")}</button></div><div role="alert"></div>
      ${Items.map(
        (
          c,
          n,
        ) => `<div class="keyItem"><strong>#${c.ID} · ${esc(c.Name)}</strong><small>${esc(c.User)} · ${kinds[c.Kind]} · ${tr("关联设备", "Devices")} ${c.Uses}</small>
      ${c.Kind === "key" ? keyDetails(c.ID) : ""}
      <div class="actions"><button data-change="${n}">${tr("编辑", "Edit")}</button><button class="danger" data-remove="${n}" ${c.Uses ? "disabled" : ""}>${tr("删除", "Delete")}</button></div></div>`,
      ).join("")}</div>`;
      publicKey(root.querySelector(".publicKey"), { PublicKey, Fingerprint });
      bindDetails(root, active);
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
      const port = f.Port?.value || parsed?.[2] || 22;
      if (kind === "local") area.replaceChildren();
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
        area.innerHTML = `<label>${tr("凭据", "Credential")}<select name="CredentialID" required></select></label><div class="savedKey"></div>`;
      else editor(area, kind, {}, generate);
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
          // Keep a credential generated while the initial list was loading.
          items = data.Items.concat(
            items.filter((c) => !data.Items.some((item) => item.ID === c.ID)),
          );
          fill();
        })
        .catch((e) => (form.querySelector(".failure").textContent = e.message));
    return async (Name) => {
      const data = {
        Name,
        ...(server ? {Driver: "linux-ssh", AccessMethod: "ssh"} : {Driver: f.Driver.value}),
        Target: host.value.trim(),
      };
      if (f.Kind.value !== "local") {
        if (data.Target.includes(":") && !data.Target.startsWith("["))
          data.Target = "[" + data.Target + "]";
        data.Target += ":" + f.Port.value;
        if (f.Kind.value === "saved")
          data.CredentialID = Number(f.CredentialID.value);
        else {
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
  return { title, allowed, manage, bind };
})();
