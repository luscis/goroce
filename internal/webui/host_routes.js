// Quick actions use the same outage selector as the map and the route table.
function simulateOutage(outage, value) {
  outage.value = value;
  outage.dispatchEvent(new Event("change"));
}

function mountFabricDrill(tools, outage) {
  const bar = document.createElement("div");
  bar.id = "fabricDrill";
  bar.className = "actions";
  bar.hidden = true;
  bar.innerHTML = `<strong>${tr("Fabric 故障演练","Fabric outage drill")}</strong>
    <select aria-label="${tr("断开 Leaf 全部上联","Cut all Leaf uplinks")}"></select>
    <div class="buttons">
      <button type="button" data-egress="A">${tr("跨 Pod 断 A","Cut inter-Pod A")}</button>
      <button type="button" data-egress="B">${tr("跨 Pod 断 B","Cut inter-Pod B")}</button>
      <button type="button" data-egress="AB">${tr("跨 Pod 双侧中断","Cut both sides")}</button>
      <button type="button" data-egress="">${tr("恢复","Restore")}</button>
    </div><span role="status"></span>`;
  tools.append(bar);
  const picker = bar.querySelector("select"), status = bar.querySelector("[role=status]");
  const buttons = bar.querySelectorAll("button");
  picker.onchange = () => simulateOutage(outage,picker.value);
  for (const button of buttons) {
    const side = button.dataset.egress;
    button.onclick = () => simulateOutage(outage,side ? "egress:"+side : "");
  }
  return (src,dst,fault,pairs) => {
    bar.hidden = !src?.BGPASN || !dst?.BGPASN || !pairs;
    if (bar.hidden) return;
    picker.replaceChildren(new Option(tr("断开目标 Leaf 全部上联","Cut all target Leaf uplinks"),""));
    for (const pair of pairs.values()) for (const c of pair.dst) {
      picker.add(new Option("R"+c.Rail+" / "+c.Plane+" · "+c.Leaf,"uplinks:"+c.Leaf));
    }
    // Keep the failed Leaf fixed when comparing another destination.
    if (fault.leafUplinks) {
      picker.value = outage.value;
      if (!picker.value) picker.add(new Option(fault.leafUplinks,outage.value,false,true));
    }
    const active = fault.egress || fault.leafUplinks;
    for (const button of buttons) {
      const side = button.dataset.egress;
      if (side) button.setAttribute("aria-pressed",String(side === fault.egress));
      else button.disabled = !active;
    }
    status.textContent = active ? tr("正在核对路径…","Checking paths…") :
      tr("仅断开链路，保留两端接入会话","Link cuts keep access sessions up");
    if (!active) return;
    return groups => {
      if (!groups?.size) {
        status.textContent = tr("无法核对 Fabric 路径","Unable to check fabric paths");
        return;
      }
      const lost = [], blocked = [];
      let survivor;
      for (const [rail,paths] of groups) {
        const sides = Object.values(paths);
        if (sides.every(p => !p.Reachable)) blocked.push(rail);
        else if (sides.some(p => !p.Reachable)) {
          lost.push(rail);
          survivor = sides.find(p => p.Reachable).Plane;
        }
      }
      const affected = lost.length === groups.size ? tr("全部轨道","All rails") : lost.map(r=>"R"+r).join(", ");
      status.textContent = tr("接入会话保留 · ","Access sessions up · ") + (blocked.length ?
        tr(`当前范围 ${blocked.length}/${groups.size} 条轨道不可达`,`${blocked.length}/${groups.size} visible rails unreachable`) :
        lost.length ? tr(`${affected} 撤销失效侧 /32，${survivor} 接管`,`${affected} · /32 withdrawn on failed side, ${survivor} takes over`) :
        tr("所选端点路径未受影响","Selected endpoints unaffected"));
    };
  };
}

// Explain one affected prefix per side, without implying observed BGP events.
function fabricWithdrawals(groups, fault) {
  if (!fault.egress && !fault.leafUplinks) return "";
  const examples = new Map();
  for (const paths of groups.values()) for (const path of Object.values(paths)) {
    if (path.Reachable || !path.SourceLearned || !path.TargetLearned || examples.has(path.Plane)) continue;
    const {Source:a,Target:b} = path;
    const hops = [];
    if (fault.egress) {
      hops.push(tr("跨 Pod 出口中断","Inter-Pod cut"));
      if (switches.some(s => s.Role === "core" && s.Pod === podOf(a) && s.Plane === path.Plane)) hops.push("Core");
    } else if (fault.leafUplinks === a.Leaf) {
      hops.push(tr("源 Leaf 失去全部上联","Source Leaf lost all uplinks"));
    } else {
      hops.push(b.Leaf+tr(" 上联全断"," uplinks down"));
      if (podOf(a) !== podOf(b)) hops.push(podOf(b)+" Spine","Core");
    }
    if (fault.leafUplinks !== a.Leaf) hops.push(podOf(a)+" Spine");
    hops.push(a.Leaf,a.Host+tr(" 删除下一跳 "," removes next hop ")+a.Gateway);
    examples.set(path.Plane,path.VRF+" · "+b.Prefix+" · "+hops.join(" → "));
  }
  if (!examples.size) return "";
  return `<details id="fabricWithdrawals"><summary>${tr("预期撤路过程 · 每侧举一例","Expected withdrawals · one example per side")}</summary>
    ${[...examples.values()].map(line=>`<p>${esc(line)}</p>`).join("")}</details>`;
}

function mountCardDrill(tools, outage) {
  const bar = document.createElement("div");
  bar.id = "cardDrill";
  bar.className = "actions";
  bar.hidden = true;
  bar.innerHTML = `<strong>${tr("单卡双口演练","Dual-port HCA drill")}</strong>
    <select aria-label="${tr("演练网卡","HCA to simulate")}"></select>
    <div class="buttons">
      <button type="button" data-fault="A">${tr("A 口故障","Fail port A")}</button>
      <button type="button" data-fault="B">${tr("B 口故障","Fail port B")}</button>
      <button type="button" data-fault="card">${tr("整卡故障","Fail HCA")}</button>
      <button type="button" data-fault="clear">${tr("恢复","Restore")}</button>
    </div><span role="status"></span>`;
  tools.append(bar);
  const picker = bar.querySelector("select"), buttons = bar.querySelector(".buttons");
  const result = bar.querySelector("[role=status]");
  let lastLeaf;
  return (src, dst, fault = {}, pairs) => {
    bar.hidden = !src?.BGPASN || !dst?.BGPASN;
    if (bar.hidden) return;
    const cards = new Map();
    let affected;
    // Only offer a comparison when both sides are visible. A filtered-out
    // port is not a failed port.
    for (const end of ["dst","src"]) {
      for (const pair of pairs?.values() || []) for (const c of pair[end]) {
        const id = JSON.stringify([c.Name,c.Card]);
        const port = JSON.stringify([c.Name,c.Netdev]);
        if (!cards.has(id)) cards.set(id, {c, card:"card:"+id, clear:""});
        const item = cards.get(id);
        item[c.Plane] = "port:"+port;
        if (fault.card === id || fault.port === port || fault.neighbor === port) affected = id;
        if (!affected && fault.leafUplinks === c.Leaf && lastLeaf !== c.Leaf) affected = id;
      }
    }
    lastLeaf = fault.leafUplinks;
    const previous = picker.value;
    picker.replaceChildren();
    for (const [id,{c,A,B}] of cards) {
      if (!A || !B) continue;
      picker.add(new Option(c.Name+" · R"+c.Rail+" · "+c.Card, id, false, id === (affected || previous)));
    }
    picker.hidden = buttons.hidden = !picker.length;
    result.removeAttribute("data-side");
    if (!picker.length) {
      result.textContent = src.Name === dst.Name ?
        tr("单口故障时新流可走同卡另一口，整卡故障时两口同时失效。选择两台不同的服务器开始演练。",
          "New flows can use the other port. A card failure takes down both ports. Select two different servers to start.") :
        tr("选择全部平面，查看同卡 A/B 口切换。","Select all planes to compare both ports.");
      return;
    }
    const item = cards.get(picker.value), {c} = item;
    for (const button of buttons.children) {
      const key = button.dataset.fault;
      button.onclick = () => simulateOutage(outage,item[key]);
      if (key === "clear") button.disabled = !(fault.card || fault.port || fault.neighbor);
      else button.setAttribute("aria-pressed",String(outage.value === item[key]));
    }
    picker.onchange = () => {
      const action = buttons.querySelector('[aria-pressed="true"]')?.dataset.fault;
      simulateOutage(outage,action ? cards.get(picker.value)[action] : fault.neighbor ? "" : outage.value);
    };
    result.textContent = tr("正在核对业务路由…","Checking service routes…");
    return groups => {
      const paths = groups?.get(c.Rail);
      if (!paths?.A || !paths.B) {
        result.textContent = tr("无法核对双侧路由","Both routes could not be checked");
        return;
      }
      const active = [paths.A,paths.B].filter(p => p.Reachable);
      const prefix = c.ServiceIP+"/32";
      if (!active.length) {
        result.dataset.side = "down";
        result.textContent = prefix + (fault.card ?
          tr(" · A/B 两口同时失效，业务不可达，不能自动跨卡切换"," · Both ports failed. Unreachable, no automatic failover to another HCA.") :
          tr(" · 无可用同轨路径"," · No same-rail path"));
      } else if (active.length === 1) {
        const path = active[0], side = path.Plane;
        const port = (c.Name === src.Name ? path.Source : path.Target).Netdev;
        result.dataset.side = side;
        result.textContent = tr(`新流由 ${side} 口 ${port} 接管 · ${prefix} 不变 · 已有 RDMA QP 不保证自动迁移`,
          `New flows use ${side} (${port}) · ${prefix} unchanged · Existing RDMA QPs may need recovery`);
      } else {
        result.textContent = prefix + tr(" · 双侧可达，单口故障时新流可走同卡另一口",
          " · Both paths available. New flows can use the other port if one fails.");
      }
    };
  };
}

// Show actual service prefixes and gateway next hops in both directions.
// The cabling table below separately lists the physical access addresses.
function routeChanges(groups, fault) {
  const rows = [];
  for (const [rail,paths] of groups) {
    const sides = Object.values(paths);
    const removed = sides.filter(p => !p.Reachable);
    if (!removed.length) continue;
    const keep = sides.find(p => p.Reachable);
    for (const [local,remote] of [["Source","Target"],["Target","Source"]]) {
      const old = removed.map(p => p.Plane+" · "+p[local].Gateway+" · "+p[local].Netdev);
      const next = keep ? keep.Plane+" · "+keep[local+"NextHop"]+" · "+keep[local].Netdev :
        sides.length === 2 ? tr("不可达","Unreachable") : tr("筛选范围内无路径","No path in scope");
      rows.push(["R"+esc(rail),esc(removed[0][local].Host),esc(removed[0][remote].Prefix),
        old.map(esc).join("<br>"),esc(next)]);
    }
  }
  if (!rows.length) return "";
  return `<div id="vlanFailover"><strong>${tr("路由表变更 · 模拟收敛后","Route changes after simulated convergence")}</strong>`+
    scrollTable([tr("轨道","Rail"),tr("本机","Node"),tr("目的业务地址","Destination prefix"),
      tr("撤销的下一跳 / 出接口","Withdrawn next hop / interface"),tr("当前下一跳 / 出接口","Current next hop / interface")], rows)+
    (fault.card ? `<small>${tr("整卡故障，业务 /32 不可达，其他轨道不会自动接管。","The HCA is down. Its service /32 is unreachable. Other rails do not take over.")}</small>` : "")+"</div>";
}

// Keep the query across outage changes. Search all cable rows, including
// pages beyond the first, without changing the simulated reachability.
function mountRouteSearch(box, output) {
  const bar = document.createElement("div");
  bar.className = "actions routeSearch";
  bar.hidden = true;
  bar.innerHTML = `<input type="search" id="hostRouteSearch" aria-label="${tr("搜索路由和接线","Search routes and cables")}"
    placeholder="${tr("搜索轨道、IP、设备、端口或状态","Rail, IP, device, interface or state")}">
    <small role="status"></small>`;
  box.append(bar);
  const input = bar.querySelector("input"), count = bar.querySelector("small");
  return (groups, table) => {
    bar.hidden = !groups;
    if (!groups) {
      input.value = "";
      return;
    }
    const peers = new Map();
    for (const [rail,paths] of groups) {
      const fields = [];
      for (const path of Object.values(paths)) {
        fields.push(path.VRF);
        for (const end of [path.Source,path.Target])
          fields.push(end.Host,end.Leaf,end.Netdev,end.Gateway,networkOf(end)?.Addresses[end.Host]);
      }
      peers.set("R"+rail,fields.join(" "));
    }
    const pages = output.querySelector("gr-pages");
    const tables = [
      [tr("业务路由","Routes"),table.querySelector(":scope > .tableScroll"),true],
      [tr("变更","Changes"),table.querySelector("#vlanFailover")],
      [tr("接线","Cables"),pages],
    ].filter(([,root]) => root).map(([label,root,withPeers]) => {
      const rows = root === pages ? pages.rows : [...root.querySelectorAll("tbody tr")];
      const index = rows.map(row => {
        const cells = [...row.cells].map(cell => cell.textContent);
        if (withPeers) cells.push(peers.get(cells[0]));
        return cells.join(" ").toLowerCase();
      });
      return {label,root,rows,index};
    });
    input.oninput = () => {
      const terms = deviceSearchText(input.value).trim().toLowerCase().split(/\s+/).filter(Boolean);
      const counts = [];
      for (const {label,root,rows,index} of tables) {
        const hits = rows.filter((_,i) => terms.every(t => index[i].includes(t)));
        if (root === pages) {
          pages.filtered = hits;
          pages.show(0);
        } else {
          for (const row of rows) row.hidden = !hits.includes(row);
        }
        root.hidden = !hits.length;
        counts.push(label+" "+hits.length+"/"+rows.length);
      }
      count.textContent = !terms.length ? tr("空格分隔多个关键词","Separate keywords with spaces") :
        tables.every(t => t.root.hidden) ? tr("没有匹配的记录","No matches") : counts.join(" · ");
    };
    input.oninput();
  };
}

// Read-only host-route simulation. A new selection supersedes any pending reply.
function mountHostRoutes(output, tools, outage) {
  const drill = tools && outage && mountCardDrill(tools, outage);
  const fabricDrill = tools && outage && mountFabricDrill(tools, outage);
  const box = document.createElement("div");
  box.id = "hostRoutes";
  box.hidden = true;
  output.before(box);
  const heading = output.closest("#railNetworks").querySelector("#hostRouteTitle");
  const search = mountRouteSearch(box,output);
  const content = document.createElement("div");
  box.append(content);
  let request;
  return async (src, dst, fault, device, pairs) => {
    request?.abort();
    box.hidden = true;
    heading.hidden = true;
    heading.textContent = "";
    const showDrill = drill?.(src, dst, fault, pairs);
    const showFabric = fabricDrill?.(src, dst, fault, pairs);
    if (!src?.ServiceIP || !dst?.ServiceIP || src.Name === dst.Name) {
      search(null);
      return;
    }
    request = new AbortController();
    const {signal} = request;
    const query = new URLSearchParams({from:src.Name, to:dst.Name});
    if (device) query.set("device",device);
    if (fault.plane) query.set("plane",fault.plane);
    if (fault.pod) query.set("pod",fault.pod);
    if (fault.leafUplinks) query.set("leafUplinks",fault.leafUplinks);
    if (fault.egress) query.set("egress",fault.egress);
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
      const hostBGP = !!src.BGPASN;
      const groups = new Map();
      for (const path of paths) {
        if (!pairs.has(path.Rail+"/"+path.Plane)) continue;
        if (!groups.has(path.Rail)) groups.set(path.Rail, {});
        groups.get(path.Rail)[path.Plane] = path;
      }
      showDrill?.(groups);
      showFabric?.(groups);
      const rows = [];
      let reachable = 0;
      function origin(path) {
        if (!path) return "—";
        const missing = [];
        if (!path.SourceLearned) missing.push(path.Source.Leaf);
        if (!path.TargetLearned) missing.push(path.Target.Leaf);
        if (hostBGP) {
          if (missing.length) return esc(missing.join(", "))+"<br>"+tr("会话中断 · 撤销 /32","Session down · /32 withdrawn");
          if (!path.Reachable) return tr("接入会话保留 · 无转发路径","Access sessions retained · No path");
          return tr("源端下一跳 ","Source next hop ")+esc(path.SourceNextHop)+" · "+esc(path.Source.Netdev)+"<br>"+
            tr("回程下一跳 ","Return next hop ")+esc(path.TargetNextHop)+" · "+esc(path.Target.Netdev);
        }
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
      const title = hostBGP ? tr("Per-Node BGP · 业务路由与撤路","Per-Node BGP · Routes and withdrawals") :
        tr("同 IP 主机路由与邻居接管","Stable IP and neighbor takeover");
      const caption = title+" · "+reachable+"/"+rows.length;
      heading.hidden = !hostBGP || !rows.length;
      heading.textContent = hostBGP ? caption : "";
      content.innerHTML = (hostBGP ? "" : `<strong>${caption}</strong>`)+
        (hostBGP ? fabricWithdrawals(groups,fault) : "")+
        scrollTable([tr("轨道","Rail"),tr("业务地址","Service IPs"),"A · ToR","B · ToR",tr("转发","Forwarding")], rows)+
        `<small>${hostBGP ? tr("同卡两口发布同一业务 /32。BFD 检测到接入故障后，eBGP 撤销失效侧路径。收敛后新流可走另一口，整卡故障时两口同时失效。模拟不验证收敛时间或已有 RDMA QP 的恢复。",
          "Both ports advertise one /32. BFD triggers eBGP withdrawal on the failed side. New flows can use the surviving port after convergence. A card failure takes down both ports. Timing and existing RDMA QP recovery are unverified.") :
          tr("模拟按端口学习邻居，由本侧 Leaf 代理 ARP。两侧业务 IP 一致，端口地址见下表。清除故障模拟重新学习，不下发配置。",
          "Simulated per-port neighbor learning and Leaf proxy ARP. Service IPs stay stable. Port addresses below. Clear the outage to relearn. No device changes.")}</small>`+
        (hostBGP ? routeChanges(groups,fault) : "");
      heading.title = hostBGP ? caption+"\n"+content.querySelector(":scope > small").textContent : "";
      search(hostBGP ? groups : null,content);
      box.hidden = rows.length === 0;
    } catch (error) {
      if (signal.aborted) return;
      showDrill?.();
      showFabric?.();
      heading.hidden = true;
      search(null);
      content.textContent = tr("主机路由模拟失败","Host route simulation failed");
      box.hidden = false;
    }
  };
}
