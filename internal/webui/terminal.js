import { Terminal } from "/xterm/xterm.mjs";
import { FitAddon } from "/xterm/addon-fit.mjs";

const styles = document.createElement("link");
styles.rel = "stylesheet";
styles.href = "/xterm/xterm.css";
document.head.append(styles);

export function openTerminal(d, navigation) {
  const dialog = document.createElement("dialog");
  dialog.className = "deviceTerminal";
  dialog.setAttribute("aria-labelledby", "terminalTitle");
  const isSwitch = d.Driver !== "linux-ssh";
  const joined = !isSwitch && d.AccessMethod === "join" && d.ConnectionStatus !== "pending";
  const primary = usesTelnet(d) ? "telnet" : "ssh";
  dialog.innerHTML = `<div class="row">
    <h2 id="terminalTitle">${glyph("terminal")}Console · ${esc(deviceLabel(d.Name))}</h2>
    <div class="buttons"><button type="button" data-expand aria-label="${tr("全屏","Full screen")}">${glyph("full")}</button>
    <button type="button" data-close aria-label="${tr("关闭","Close")}">${glyph("close")}</button></div></div>
    <form autocomplete="off">
      <label>${tr("协议","Protocol")}<select name="protocol"><option value="ssh">SSH</option>${isSwitch ? '<option value="telnet">Telnet</option>' : ""}</select></label>
      <label data-ssh>${tr("登录方式","Sign in with")}<select name="auth">
        ${joined ? `<option value="controller">${tr("控制器 SSH 密钥","Controller SSH key")}</option>` :
          d.CredentialID ? `<option value="stored">${tr("设备凭据","Device credential")}</option>` : ""}
        <option value="manual">${tr("临时账号和密码","One-time username and password")}</option></select></label>
      <label data-manual>${tr("用户名","Username")}<input name="user" maxlength="64" autocomplete="off" spellcheck="false"></label>
      <label data-manual>${tr("密码","Password")}<input name="password" type="password" autocomplete="new-password"></label>
      <button type="submit" class="add">${tr("连接","Connect")}</button>
      <label data-warning class="failure"><input type="checkbox" name="plaintext">${tr("我了解 Telnet 在管理网明文传输，将在终端内登录。","Telnet uses plaintext on the management network. I will log in at the prompt.")}</label>
    </form>
    <div class="terminalMeta"><code></code><span role="status"></span><button type="button" data-disconnect hidden>${tr("断开","Disconnect")}</button></div>
    <div class="terminalScreen"></div>
    <footer>${glyph("history")}${tr("经控制器中转 · CLI 命令将写入审计，请勿在命令中包含密码或令牌。","Via controller · CLI commands are audited. Keep passwords and tokens out of command lines.")}</footer>`;
  document.body.append(dialog);
  const find = s => dialog.querySelector(s);
  const form = find("form");
  const { protocol, auth, user, password, plaintext } = form.elements;
  const connect = find("[type=submit]"), disconnect = find("[data-disconnect]");
  const screen = find(".terminalScreen"), status = find("[role=status]");
  const initial = tr("未连接", "Disconnected");
  const term = new Terminal({
    cursorBlink: true, disableStdin: true, fontSize: 14, scrollback: 3000,
    fontFamily: 'Menlo, Consolas, "Liberation Mono", monospace',
    theme: { background: "#0b1017", foreground: "#dce6f3", cursor: "#77baff" },
  });
  const fit = new FitAddon();
  term.loadAddon(fit);
  let socket, ready = false;
  const size = () => ({ Cols: term.cols, Rows: term.rows });
  function configure() {
    const telnet = protocol.value === "telnet";
    const manual = !telnet && auth.value === "manual";
    find("[data-warning]").hidden = !telnet;
    plaintext.checked = false;
    plaintext.required = telnet;
    find("[data-ssh]").hidden = telnet;
    for (const label of form.querySelectorAll("[data-manual]")) label.hidden = !manual;
    user.required = password.required = manual;
    password.value = "";
    const address = primary === protocol.value ? d.Target : d.Target.replace(/:\d+$/, "") + (telnet ? ":23" : ":22");
    find("code").textContent = protocol.value.toUpperCase() + " · " + address;
    status.textContent = initial;
  }
  protocol.value = primary;
  protocol.onchange = auth.onchange = configure;
  configure();
  dialog.showModal();
  term.open(screen);
  const resize = new ResizeObserver(() => fit.fit());
  resize.observe(screen);
  styles.addEventListener("load", () => fit.fit(), { once: true, signal: navigation });
  term.onResize(() => {
    if (ready && socket.readyState === WebSocket.OPEN) socket.send(JSON.stringify(size()));
  });
  const encoder = new TextEncoder();
  term.onData(data => {
    if (!ready || socket.readyState !== WebSocket.OPEN) return;
    const bytes = encoder.encode(data);
    for (let offset = 0; offset < bytes.length; offset += 16384)
      socket.send(bytes.subarray(offset, offset + 16384));
  });
  form.onsubmit = event => {
    event.preventDefault();
    if (socket) return;
    term.reset();
    term.clear();
    form.hidden = true;
    disconnect.hidden = false;
    status.textContent = tr("正在连接…", "Connecting…");
    const url = new URL("/console/devices/" + d.ID, location.origin);
    url.protocol = location.protocol === "https:" ? "wss:" : "ws:";
    socket = new WebSocket(url);
    socket.binaryType = "arraybuffer";
    socket.onopen = () => {
      fit.fit();
      const request = { ...size(), Protocol: protocol.value, ConfirmPlaintext: plaintext.checked };
      if (protocol.value === "ssh" && auth.value === "controller") {
        request.UseControllerKey = true;
      } else if (password.required) {
        request.User = user.value;
        request.Password = password.value;
      }
      socket.send(JSON.stringify(request));
      password.value = "";
    };
    socket.onmessage = event => {
      if (typeof event.data !== "string") return term.write(new Uint8Array(event.data));
      const { Session } = JSON.parse(event.data);
      ready = true;
      term.options.disableStdin = false;
      status.textContent = tr("已连接", "Connected") + " · CLI-" + Session;
      socket.send(JSON.stringify(size()));
      term.focus();
    };
    socket.onclose = event => {
      const errors = {
        "host-key": joined ? tr("请核对节点注册时绑定的主机公钥。","Verify the host key recorded at Join.") :
          tr("主机密钥未通过校验，请先核对 known_hosts。", "Verify the SSH host key in known_hosts."),
        pty: auth.value === "controller" ?
          tr("控制器密钥认证成功，但节点拒绝分配终端（PTY）。请管理员核对注册账号的公钥限制和 PermitTTY，或改用临时账号。","Controller key accepted, but the node denied PTY access. Check the registered account’s key restrictions and PermitTTY or use a one-time login.") :
          tr("SSH 认证成功，但无法分配交互终端（PTY）。请换用有终端权限的账号，或请管理员核对公钥限制和 PermitTTY。","SSH authenticated but PTY allocation failed. Use a terminal-enabled account or check key restrictions and PermitTTY."),
        shell: tr("SSH 认证成功，但设备未能启动交互式 Shell。","SSH authenticated but the device could not start a shell."),
        timeout: tr("控制器连接设备超时，请检查管理网和设备响应。","The controller timed out while connecting to the device."),
        connect: tr("连接失败，请检查端口、账号和终端权限。", "Check port, credentials and PTY access."),
        unavailable: tr("设备或协议不可用。", "Device or protocol unavailable."),
      };
      status.textContent = errors[event.reason] || (ready ? initial : tr("连接未建立，请检查登录状态和权限。","Check your session and permissions."));
      socket = null;
      ready = false;
      term.options.disableStdin = true;
      form.hidden = false;
      disconnect.hidden = true;
      connect.textContent = tr("重新连接","Reconnect");
      plaintext.checked = false;
      password.value = "";
    };
  };
  disconnect.onclick = () => socket?.close();
  find("[data-close]").onclick = () => dialog.close();
  find("[data-expand]").onclick = event => {
    const expanded = dialog.classList.toggle("expanded");
    event.currentTarget.innerHTML = glyph(expanded ? "exit" : "full");
    event.currentTarget.setAttribute("aria-label", expanded ? tr("退出全屏","Exit full screen") : tr("全屏","Full screen"));
    if (ready) term.focus();
  };
  // Escape belongs to the shell while connected (e.g. vi).
  dialog.oncancel = e => { if (socket) e.preventDefault(); };
  const close = () => dialog.close();
  navigation.addEventListener("abort", close, { once: true });
  window.addEventListener("pagehide", close, { once: true });
  dialog.onclose = () => {
    navigation.removeEventListener("abort", close);
    window.removeEventListener("pagehide", close);
    resize.disconnect();
    if (socket) {
      socket.onopen = socket.onclose = socket.onmessage = null;
      socket.close();
    }
    term.dispose();
    dialog.remove();
  };
}
