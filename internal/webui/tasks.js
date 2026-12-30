function mountTasks({ open, request, actions, when, auditTarget }) {
  const title = tr("任务中心", "Tasks");
  const labels = {
    queued: tr("排队中", "Queued"), running: tr("下发中", "Applying"),
    checking: tr("对账中", "Checking"), succeeded: tr("对账通过", "Verified"),
    failed: tr("下发失败", "Apply failed"), check_failed: tr("对账失败", "Check failed"),
    interrupted: tr("已中断", "Interrupted"),
  };
  const button = document.createElement("button");
  button.id = "openTasks";
  button.innerHTML = glyph("history") + title + '<span hidden></span>';
  $("#reload").before(button);
  const badge = button.querySelector("span");
  const pending = new Set();
  let failures = 0;
  function count() {
    badge.hidden = !(pending.size || failures);
    badge.className = failures ? "failure" : "";
    badge.textContent = failures ? tr(failures + " 失败", failures + " failed") : pending.size;
  }
  async function read(suffix) {
    const r = await request("/api/v1/tasks" + suffix);
    if (!r.ok) throw Error(tr("读取任务失败", "Could not read tasks"));
    return r.json();
  }
  button.onclick = () => {
    failures = 0;
    count();
    open("history", title, `<div id="taskPanel">
      <div class="row"><small>${tr("下发后自动回读对账。关闭窗口不影响执行。", "Readback starts after apply. Closing this window leaves tasks running.")}</small>
        <button data-refresh>${glyph("reload")}${tr("刷新","Refresh")}</button></div>
      <div role="alert" class="failure"></div><div class="taskRows"></div>
      <div class="actions"><button data-prev disabled>${tr("上一页","Previous")}</button><small></small><button data-next disabled>${tr("下一页","Next")}</button></div></div>`);
    const panel = $("#taskPanel"), rows = panel.querySelector(".taskRows");
    const prev = panel.querySelector("[data-prev]"), next = panel.querySelector("[data-next]");
    const cursors = [0];
    let timer, generation = 0;
    async function refresh() {
      clearTimeout(timer);
      if (!panel.isConnected) return;
      const epoch = ++generation, before = cursors.at(-1);
      try {
        const page = await read(before ? "?before=" + before : "");
        if (!panel.isConnected || epoch !== generation) return;
        panel.querySelector("[role=alert]").textContent = "";
        rows.innerHTML = page.Items.map(t => {
          const color = t.Error ? "failure" : t.Finished ? "validKey" : "";
          return `<div class="taskRow">
            <div class="row"><strong>#${t.ID} · ${esc(actions[t.Action] || t.Action)}</strong>
            <b class="${color}">${esc(labels[t.State] || t.State)}</b></div>
            <div>${esc(auditTarget(t))}</div>
            ${t.Error ? `<div class="failure${t.Action === "config.installService" ? " serviceLog" : ""}">${esc(t.Error)}</div>` : ""}
            <small>${esc(t.Actor)} · ${esc(when(t.Created))}${t.Finished ? " → " + esc(when(t.Finished)) : ""}</small>
          </div>`;
        }).join("") || `<p>${tr("暂无配置任务", "No configuration tasks")}</p>`;
        prev.disabled = cursors.length === 1;
        next.disabled = !page.Before;
        next.onclick = () => { cursors.push(page.Before); refresh(); };
        panel.querySelector(".actions small").textContent = tr("第 " + cursors.length + " 页","Page " + cursors.length);
        timer = setTimeout(refresh, page.Items.some(t => !t.Finished) ? 1500 : 6000);
      } catch (e) {
        if (epoch === generation) panel.querySelector("[role=alert]").textContent = e.message;
      }
    }
    prev.onclick = () => { cursors.pop(); refresh(); };
    panel.querySelector("[data-refresh]").onclick = refresh;
    refresh();
  };
  // Track the submitted ID independently of the editor and the current page.
  // A missed poll is never a reason to repeat the write.
  return function track(task, notify, verified) {
    const id = task.ID, prefix = title + " #" + id + " · ";
    pending.add(id);
    count();
    notify(prefix + labels.queued);
    async function poll() {
      let t;
      try {
        t = await read("/" + id);
      } catch {
        pending.delete(id);
        count();
        notify(prefix + tr("状态未知，请在任务中心核对", "Status unavailable. Check Tasks."), true);
        return;
      }
      if (!t.Finished) {
        setTimeout(poll, 1500);
        notify(prefix + labels[t.State]);
        return;
      }
      pending.delete(id);
      if (t.Error) failures++;
      count();
      if (t.State === "succeeded") {
        try { await verified(t.Result); }
        catch { notify(prefix + tr("已通过对账，请刷新页面", "Verified. Refresh this page.")); return; }
      }
      notify(prefix + labels[t.State] + (t.Error ? " · " + t.Error : ""), !!t.Error);
    }
    setTimeout(poll, 500);
  };
}
