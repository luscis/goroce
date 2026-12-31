// Read-only host-route simulation. A new selection supersedes any pending reply.
function mountHostRoutes(output) {
  const box = document.createElement("div");
  box.id = "hostRoutes";
  box.hidden = true;
  output.before(box);
  let request;
  return async (src, dst, fault, device, pairs) => {
    request?.abort();
    box.hidden = true;
    if (!src?.ServiceIP || !dst?.ServiceIP || src.Name === dst.Name) return;
    request = new AbortController();
    const {signal} = request;
    const query = new URLSearchParams({from:src.Name, to:dst.Name});
    if (device) query.set("device",device);
    if (fault.plane) query.set("plane",fault.plane);
    if (fault.pod) query.set("pod",fault.pod);
    for (const key of ["card","port","neighbor"]) {
      if (!fault[key]) continue;
      const [name,value] = JSON.parse(fault[key]);
      query.set("host",name);
      query.set(key,value);
    }
    try {
      const response = await account.request("/api/v1/topology/hpn?"+query, {signal,cache:"no-store"});
      if (!response.ok) throw Error(await account.errorText(response));
      const {paths} = await response.json();
      if (signal.aborted || !box.isConnected) return;
      const groups = new Map();
      for (const path of paths) {
        if (!pairs.has(path.Rail+"/"+path.Plane)) continue;
        if (!groups.has(path.Rail)) groups.set(path.Rail, {});
        groups.get(path.Rail)[path.Plane] = path;
      }
      const rows = [];
      let reachable = 0;
      function origin(path) {
        if (!path) return "—";
        const missing = [];
        if (!path.SourceLearned) missing.push(path.Source.Leaf);
        if (!path.TargetLearned) missing.push(path.Target.Leaf);
        if (missing.length) return esc(missing.join(", "))+"<br>"+tr("清除邻居 · 撤销 /32","Neighbor removed · /32 withdrawn");
        if (!path.Reachable) return tr("本地邻居保留 · 无转发路径","Local neighbors retained · No path");
        const macs = [...new Set([path.SourceProxy,path.TargetProxy])];
        return tr("发布 /32 · ARP 代理","Advertise /32 · Proxy ARP")+"<br>"+macs.map(esc).join(" → ");
      }
      for (const [rail,{A,B}] of groups) {
        const first = A || B;
        const active = [A,B].filter(p => p?.Reachable);
        if (active.length) reachable++;
        const status = !active.length ? tr("无可用路径","No path") :
          active.length === 2 ? tr("双侧可达","Both available") :
          active[0].Plane + (A && B ? tr(" 接管"," takeover") : tr(" 可达"," available"));
        rows.push(["R"+esc(rail), esc(first.Source.Prefix)+" → "+esc(first.Target.Prefix),
          origin(A), origin(B), esc(status)]);
      }
      box.innerHTML = `<strong>${tr("同 IP 主机路由与邻居接管","Stable IP and neighbor takeover")} · ${reachable}/${rows.length}</strong>`+
        scrollTable([tr("轨道","Rail"),tr("业务地址","Service IPs"),"A · ToR","B · ToR",tr("转发","Forwarding")], rows)+
        `<small>${tr("模拟按端口学习邻居，由本侧 Leaf 代理 ARP。两侧业务 IP 一致，端口地址见下表。清除故障模拟重新学习，不下发配置。",
          "Simulated per-port neighbor learning and Leaf proxy ARP. Service IPs stay stable. Port addresses below. Clear the outage to relearn. No device changes.")}</small>`;
      box.hidden = rows.length === 0;
    } catch (error) {
      if (signal.aborted) return;
      box.textContent = tr("主机路由模拟失败","Host route simulation failed");
      box.hidden = false;
    }
  };
}
