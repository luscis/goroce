async function mountMail(panel, request) {
  const api = "/api/v1/mail";
  const errors = {
    invalid_server: tr("请检查 SMTP 主机和端口。", "Check the SMTP host and port."),
    invalid_security: tr("请选择连接加密方式。", "Choose a connection security mode."),
    invalid_sender: tr("请填写 SMTP 主机和有效的发件地址。", "Enter an SMTP host and a valid sender address."),
    invalid_auth: tr("认证需要同时提供用户名、密码并启用 TLS。", "Authentication requires a username, password and TLS."),
    reenter_password: tr("服务器或账号已变更，请重填密码或清除已保存的密码。", "Server or account changed. Re-enter or clear the saved password."),
    invalid_url: tr("请填写有效的控制台网址。", "Enter a valid console URL."),
    invalid_address: tr("请检查每个收件地址。", "Check all recipient addresses."),
    duplicate_address: tr("收件地址重复。", "Duplicate recipient address."),
    too_many: tr("最多设置 100 个收件人。", "Up to 100 recipients are supported."),
    missing_events: tr("每个已启用的收件人至少需要订阅一项事件。", "Select at least one event per enabled recipient."),
    stale: tr("设置已变更，关闭后重新打开再编辑。", "Settings changed. Reopen to edit the latest version."),
    select_recipient: tr("请填写 SMTP 主机并选择收件人。", "Configure SMTP and choose a recipient."),
    smtp_connect: tr("无法连接 SMTP 服务器。", "Cannot connect to SMTP server."),
    smtp_greeting: tr("服务器未返回有效的 SMTP 响应。", "Invalid SMTP greeting."),
    smtp_tls: tr("TLS 连接失败，请检查证书、主机名和加密方式。", "TLS failed. Check certificate, hostname and security mode."),
    smtp_auth: tr("SMTP 认证失败，请检查账号和密码。", "SMTP authentication failed. Check credentials."),
    smtp_sender: tr("发件地址被拒绝。", "Sender rejected."),
    smtp_recipient: tr("收件地址被拒绝。", "Recipient rejected."),
    smtp_data: tr("邮件未被接受。", "Message not accepted."),
  };
  async function call(path, method, data) {
    const res = await request(api + path, {
      method, headers:{"Content-Type":"application/json"}, body: JSON.stringify(data),
    });
    if (!res.ok) throw Error(errors[(await res.text()).trim()] || tr("操作失败，请检查控制器状态。", "Operation failed. Check the controller."));
    return res.status === 204 ? null : res.json();
  }
  panel.textContent = tr("正在读取设置…", "Loading settings…");
  let config;
  try { config = await call("", "GET"); }
  catch (err) { panel.textContent = err.message; return; }
  if (!panel.isConnected) return;
  const field = (key,label,type="text",hint="") =>
    `<label>${label}<input name="${key}" type="${type}" value="${esc(config[key] ?? "")}" placeholder="${hint}" autocomplete="${type==="password" ? "new-password" : "off"}"></label>`;
  panel.innerHTML = `<form id="mailForm" novalidate>
    <div class="row mailTabs"><div class="buttons">
      <button type="button" aria-pressed="true" data-panel="sender">${tr("邮件发送","Sender")}</button>
      <button type="button" aria-pressed="false" data-panel="receivers">${tr("邮件接收","Recipients")} <span id="mailCount"></span></button>
    </div><label class="mailCheck"><input type="checkbox" name="Enabled" ${config.Enabled?"checked":""}>${tr("启用邮件通知","Enable notifications")}</label></div>
    <section id="sender">
      <div class="smtpFields">
        ${field("Host",tr("SMTP 服务器","SMTP host"),"text","smtp.example.com")}
        ${field("Port",tr("端口","Port"),"number")}
        <label>${tr("连接加密","Security")}<select name="Security"><option value="starttls">STARTTLS</option>
          <option value="tls">TLS</option><option value="none">${tr("无加密","None")}</option></select></label>
      </div>
      <div class="smtpLogin">${field("Username",tr("用户名","Username"))}
        ${field("Password",tr("密码","Password"),"password")}</div>
      <div class="row mailHint"><small>${tr("无需认证时账号和密码留空。认证仅支持加密连接。","Leave both blank for anonymous delivery. Authentication requires TLS.")}</small>
        <label class="mailCheck"><input type="checkbox" name="ClearPassword">${tr("清除已保存的密码","Clear saved password")}</label></div>
      <div class="smtpLogin">${field("From",tr("发件地址","From address"),"email","alerts@example.com")}
        ${field("PublicURL",tr("控制台网址（可选）","Console URL (optional)"),"url",location.origin)}</div>
      <small>${tr("在「邮件接收」添加收件人、订阅事件并发送测试邮件。","Add recipients, subscribe to events and test delivery under Recipients.")}</small>
    </section>
    <section id="receivers" hidden>
      <div class="row"><small>${tr("每个地址独立投递。测试会先保存全部设置，并仅向所选地址发信。","Each address gets a separate message. Testing saves all settings and sends only to the selected address.")}</small>
      <button type="button" id="addRecipient">${glyph("add")}${tr("添加收件人","Add recipient")}</button></div>
      <div id="recipientList"></div>
      <p id="mailEmpty">${tr("尚未设置收件人。","No recipients configured.")}</p>
    </section>
    <div class="row mailFooter"><div><span role="status"></span><span role="alert"></span></div>
      <button type="submit" class="primary">${glyph("save")}${tr("保存设置","Save settings")}</button></div></form>`;
  const form = panel.querySelector("form"), f = form.elements;
  const find = selector => panel.querySelector(selector);
  const list = find("#recipientList"), status = find("[role=status]"), problem = find("[role=alert]");
  const recipients = () => [...list.children];
  function count() {
    find("#mailCount").textContent = list.childElementCount;
    find("#mailEmpty").hidden = !!list.childElementCount;
    find("#addRecipient").disabled = list.childElementCount >= 100;
  }
  function add(rec = {Address:"", Enabled:true, Events:[]}) {
    const item = document.createElement("fieldset");
    item.className = "mailRecipient";
    item.innerHTML = `<div class="recipientHead">
      <input type="email" aria-label="${tr("收件地址","Recipient address")}" value="${esc(rec.Address)}" placeholder="ops@example.com">
      <label class="mailCheck"><input type="checkbox" data-enabled ${rec.Enabled?"checked":""}>${tr("接收","Receive")}</label>
      <button type="button" data-test>${glyph("mail")}${tr("保存并测试","Save and test")}</button>
      <button type="button" data-remove>${tr("移除","Remove")}</button></div>
      <div class="mailEvents">${config.Topics.map(t=>`<label><input type="checkbox" data-event value="${esc(t.ID)}"
        ${rec.Events?.includes(t.ID)?"checked":""}>${esc(english?t.EN:t.ZH)}</label>`).join("")}</div>`;
    item.querySelector("[data-remove]").onclick = () => { item.remove(); count(); dirty(); };
    item.querySelector("[data-test]").onclick = () => save(item);
    list.append(item);
    return item;
  }
  function passwordState() {
    f.Password.value = "";
    f.Password.placeholder = config.PasswordSet ? tr("已设置，留空保留","Set. Leave blank to keep") : "";
    f.ClearPassword.checked = f.Password.disabled = false;
    f.ClearPassword.parentElement.hidden = !config.PasswordSet;
  }
  f.Security.value = config.Security;
  const defaultPorts = {starttls:587, tls:465, none:25};
  f.Security.onchange = () => {
    const port = f.Port.valueAsNumber;
    if (!Number.isInteger(port) || port < 1 || port > 65535 || Object.values(defaultPorts).includes(port))
      f.Port.value = defaultPorts[f.Security.value];
  };
  f.ClearPassword.onchange = () => { f.Password.value = ""; f.Password.disabled = f.ClearPassword.checked; };
  passwordState();
  config.Recipients?.forEach(add);
  count();
  for (const tab of form.querySelectorAll("[data-panel]")) {
    tab.onclick = () => {
      for (const other of form.querySelectorAll("[data-panel]")) {
        other.setAttribute("aria-pressed",String(other===tab));
        find("#"+other.dataset.panel).hidden = other!==tab;
      }
    };
  }
  find("#addRecipient").onclick = () => { add().querySelector("input").focus(); count(); dirty(); };
  function dirty() { status.textContent = tr("未保存","Unsaved"); problem.textContent = ""; }
  form.oninput = dirty;
  async function save(test) {
    if (form.inert) return;
    const address = item => item.querySelector('[type="email"]').value.trim();
    const data = {Revision:config.Revision, Enabled:f.Enabled.checked,
      Host:f.Host.value.trim(), Port:Number(f.Port.value), Security:f.Security.value,
      Username:f.Username.value.trim(), Password:f.Password.value, ClearPassword:f.ClearPassword.checked,
      From:f.From.value.trim(), PublicURL:f.PublicURL.value.trim(),
      Recipients:recipients().map(item=>({
        Address:address(item), Enabled:item.querySelector("[data-enabled]").checked,
        Events:[...item.querySelectorAll("[data-event]:checked")].map(el=>el.value),
      })),
    };
    form.inert = true;
    problem.textContent = "";
    status.textContent = tr("正在保存…","Saving…");
    try {
      config = await call("", "PUT", data);
      passwordState();
      status.textContent = tr("设置已保存","Settings saved");
      if (test) {
        status.textContent = tr("已保存，正在发送测试邮件…","Saved. Sending test message…");
        await call("/test","POST",{Revision:config.Revision,Address:address(test)});
        status.textContent = tr("SMTP 服务器已接受测试邮件","Test message accepted by SMTP server");
      } else if (config.Enabled && !data.Recipients.some(r=>r.Enabled)) {
        status.textContent = tr("已保存，尚无启用的收件人","Saved. No active recipients.");
      }
    } catch (err) {
      status.textContent = "";
      problem.textContent = err.message;
    } finally { form.inert = false; }
  }
  form.onsubmit = event => { event.preventDefault(); save(); };
}
