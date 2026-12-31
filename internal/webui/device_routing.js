// The GoRoCE generator exports switch ASNs and upper-tier /31s in bgp.csv only.
// Recover them for existing inventories using the same bank and port indices
// as examples/ai-topologies.py. Never apply this convention to LLDP devices.
function goRoCEPods(name) {
  if (!name || discovered) return;
  const pod = byName.get(name)?.Pod || podOf(access.find(c => c.Name === name) || {});
  if (!dualPlanePod(pod)) return;
  const match = /^pod-(g[123]-|ha-)?0[12]$/.exec(pod);
  if (!match) return;
  if (match[1] ? plan.Name !== "hca-examples" :
      !["GoRoCE1 Core2Core","GoRoCE2 Core2Spine","GoRoCE3 Per-Node BGP"].includes(planDisplayName())) return;
  return [pod.slice(0,-1)+"1", pod.slice(0,-1)+"2"];
}

function goRoCEFabric(pods, inScope, outage) {
  const devices = new Map();
  const nets = new Map((plan.RailNetworks || []).filter(n => pods.includes(n.Pod)).map(n => [n.Leaf,n]));
  const rails = [...new Set([...nets.values()].map(n => n.Rail))].sort((a,b) => a-b);
  const order = new Intl.Collator("en", {numeric:true});
  const banks = pods.flatMap(pod => ["A","B"].map(side =>
    switches.filter(s => s.Pod === pod && s.Plane === side).sort((a,b) => order.compare(a.Name,b.Name))));
  const count = role => banks[0].filter(s => s.Role === role).length;
  const leaves = count("leaf"), spines = count("spine"), cores = count("core");
  const centralized = banks[0].some(s => s.RemotePod === pods[1]);
  if (!leaves || !spines || !cores || !rails.length || rails.some((r,i) => r !== String(i))) return;
  for (const [bank,group] of banks.entries()) {
    for (const role of ["leaf","spine","core"]) {
      const tier = group.filter(s => s.Role === role);
      const remoteCore = centralized && role === "core" && bank >= 2;
      if (tier.length !== (remoteCore ? 0 : count(role))) return;
      for (const [index,sw] of tier.entries()) {
        if (role === "leaf" && !nets.get(sw.Name)?.LeafIPs) return;
        const pod = Math.floor(bank/2), side = bank%2;
        const asn = role === "core" ? 65000+pod : role === "spine" ? 65011+10*pod+side :
          leaves <= 64 ? 65101+64*bank+index : 4200000000+bank*leaves+index;
        devices.set(sw.Name, {sw, bank, index, asn, links:[]});
      }
    }
  }
  const bindings = access.filter(c => devices.has(c.Leaf) && c.ServiceIP && inScope(c.Name) && inScope(c.Leaf));
  const simulation = outage?.label && bindings.some(c => c.BGPASN) ? outage : null;

  // Each physical Core link has a distinct tagged subinterface per rail.
  const pool = pods[0] === "pod-g1-01" ? 167 : pods[0] === "pod-g3-01" ? 169 : 161;
  const ip = (pool, offset) => `10.${pool}.${Math.floor(offset/256)}.${offset%256}`;
  for (const u of uplinks) {
    let a = devices.get(u.Leaf), b = devices.get(u.Spine);
    if (!a || !b || !inScope(u.Leaf) || !inScope(u.Spine)) continue;
    let x = u.LeafPort, y = u.SpinePort;
    if (a.sw.Role === "core" && a.bank > b.bank) {
      [a,b] = [b,a];
      [x,y] = [y,x];
    }
    const net = nets.get(a.sw.Name);
    const down = simulation && (!simulation.available(u.Leaf) || !simulation.available(u.Spine) ||
      simulation.cut(u.Leaf,u.Spine));
    const paired = a.sw.Role === "core";
    const index = paired ? ((a.bank%2)*cores+a.index)*spines+x-spines-1 :
      (a.bank*spines+a.index)*cores+b.index;
    for (const rail of net ? [net.Rail] : rails) {
      const offset = 2*(index*rails.length+Number(rail));
      const src = net ? net.LeafIPs[b.sw.Name] : ip(paired ? 165 : pool, offset);
      const dst = net ? net.SpineIPs[b.sw.Name] : ip(paired ? 165 : pool, offset+1);
      if (!src || !dst) return;
      const tag = net ? "" : 3000+Number(rail);
      a.links.push({rail, tag, port:x, remote:y, ip:src, next:dst, peer:b, down});
      b.links.push({rail, tag, port:y, remote:x, ip:dst, next:src, peer:a, down});
    }
  }

  // A Node originates only its own card address. Each access session
  // terminates on the Leaf SVI, not on a point-to-point /31.
  const nodes = new Map();
  for (const c of bindings) {
    if (!c.BGPASN) continue;
    const leaf = devices.get(c.Leaf), net = nets.get(c.Leaf);
    if (!nodes.has(c.Name)) nodes.set(c.Name,{name:c.Name, asn:c.BGPASN, links:[]});
    const node = nodes.get(c.Name);
    const access = {rail:c.Rail, plane:c.Plane, tag:net.VLAN, bfd:c.BFD, prefix:c.ServiceIP+"/32",
      mask:net.Subnet.split("/")[1], down:simulation && !simulation.accessUp(c)};
    const ip = net.Addresses[c.Name];
    node.links.push({...access, port:netdev(c), remote:c.LeafPort, ip, next:net.Gateway, peer:leaf});
    leaf.links.push({...access, port:c.LeafPort, remote:netdev(c), ip:net.Gateway, next:ip, peer:node});
  }
  return {devices, nodes, bindings, simulation};
}

function deviceRoutingPlan(name, fabric) {
  if (!fabric) return;
  const {devices,nodes,bindings,simulation} = fabric;
  const local = devices.get(name);
  const node = nodes.get(name);
  const ports = bindings.filter(c => c.Name === name);
  if (!local && !ports.length) return;

  // Walk one VRF from the switch or the Node’s first-hop Leaf. Leaf and
  // Node never carry transit traffic. AS loop checks prevent a return via another
  // Spine in the same Pod. Merge equal paths before visiting the next tier
  // so parallel wires contribute next hops, not duplicate prefixes.
  function paths(start, rail, after) {
    const reached = new Map([[start, {path:[], hops:new Set()}]]);
    for (const [device, route] of reached) {
      if (device !== start && device.sw.Role === "leaf") continue;
      for (const link of device.links) {
        if (after && link.down) continue;
        const peer = link.peer;
        if (!peer.sw || link.rail !== rail || peer.asn === start.asn || route.path.includes(peer.asn)) continue;
        if (!reached.has(peer)) reached.set(peer, {path:[...route.path,peer.asn], hops:new Set()});
        const entry = reached.get(peer);
        if (entry.path.length !== route.path.length+1) continue;
        if (device === start) entry.hops.add(link);
        else for (const hop of route.hops) entry.hops.add(hop);
      }
    }
    return reached;
  }

  const sessions = local ? local.links.sort((a,b) => a.rail-b.rail || a.port-b.port) : node?.links || [];
  const routes = [], withdrawn = [];
  const sources = local ? [...new Set(sessions.map(s => s.rail))].map(rail => ({rail,start:local})) :
    ports.map(port => ({rail:port.Rail, start:devices.get(port.Leaf), port}));
  for (const {rail,start,port} of sources) {
    const baseline = paths(start,rail,false);
    const reached = simulation ? paths(start,rail,true) : baseline;
    const connected = !simulation || (port ? simulation.accessUp(port) : simulation.available(name));
    for (const target of bindings) {
      if (target.Rail !== rail || target.Plane !== start.sw.Plane) continue;
      const leaf = devices.get(target.Leaf);
      if (!baseline.has(leaf)) continue;
      // A lost peer does not remove the local HCA's own service identity.
      const localAddress = node && target.Name === name;
      const usable = localAddress ? simulation?.fault.card !== JSON.stringify([name,target.Card]) :
        connected && (!simulation || simulation.accessUp(target)) && reached.has(leaf);
      const route = (usable ? reached : baseline).get(leaf);
      // Include both ends of the host eBGP path, but never the local ASN.
      const path = target.BGPASN && target.Name !== name ?
        [...(node ? [start.asn] : []), ...route.path, target.BGPASN] : route.path;
      (usable ? routes : withdrawn).push({target, port, path, hops:route.hops});
    }
  }
  return {local, node, ports, sessions, routes, withdrawn, simulation};
}

function openDeviceRouting(canvas, name, pods, inScope, railID, side, peerName = "") {
  const data = deviceRoutingPlan(name,goRoCEFabric(pods,inScope,plannedOutage($("#vlanOutage"),inScope)));
  const dialog = document.createElement("dialog");
  dialog.id = "deviceRouting";
  dialog.setAttribute("aria-labelledby","routingTitle");
  dialog.innerHTML = `<div class="row"><h2 id="routingTitle">${icon("topology")}${deviceHTML(name)}
    ${tr("网络规划","Network plan")}</h2>
    <button data-close>${tr("关闭","Close")}</button></div><section></section>`;
  dialog.querySelector("[data-close]").onclick = () => dialog.close();
  dialog.onclose = () => dialog.remove();
  dialog.onkeydown = e => { if (e.key === "Escape") e.stopPropagation(); };
  canvas.append(dialog);
  const body = dialog.querySelector("section");
  if (!data) {
    body.textContent = tr("当前清单缺少完整的 GoRoCE 规划。","Incomplete GoRoCE inventory.");
    dialog.showModal();
    return;
  }
  const {local, node, ports, sessions, routes, withdrawn, simulation} = data;
  const sw = local?.sw;
  const role = sw ? topologyRoles[sw.Role].name : "Node";
  const vrf = c => c.Plane+"-R"+c.Rail;
  const localVRF = s => (s.plane || sw.Plane)+"-R"+s.rail;
  const vrfs = [...new Set(sw ? sessions.map(localVRF) : ports.map(vrf))];
  const asn = local?.asn || node?.asn;
  const title = [role, podName(sw?.Pod || podOf(ports[0])), asn ? "AS "+asn : ""].filter(Boolean).join(" · ");
  const subnet = (addr,net) => addr+"/"+net.Subnet.split("/")[1];
  const addr = tr("本端地址","Local address"), peer = tr("对端设备","Peer");
  const iface = tr("本端接口","Local port"), remote = tr("对端接口","Peer port");
  const peerIP = tr("对端地址","Peer address"), service = tr("业务前缀","Service prefix");
  const addresses = [];
  const bgp = [];
  for (const c of ports) {
    const net = networkOf(c);
    addresses.push([vrf(c), c.Card+" · "+netdev(c), subnet(net.Addresses[name],net), c.ServiceIP+"/32",
      net.VLAN, net.Gateway, c.Leaf, switchPort(c.Leaf,c.LeafPort)]);
  }
  const accessNet = sw?.Role === "leaf" && plan.RailNetworks.find(n => n.Leaf === name);
  if (accessNet) {
    addresses.push([sw.Plane+"-R"+accessNet.Rail, "SVI", subnet(accessNet.Gateway,accessNet),
      accessNet.VLAN, "—", "—", "—"]);
  }
  const hostPeers = sessions.some(s => s.prefix);
  for (const s of sessions) {
    const other = s.peer.sw?.Name || s.peer.name;
    const port = sw ? switchPort(name,s.port) : s.port;
    const end = s.peer.sw ? switchPort(other,s.remote) : s.remote;
    if (!s.prefix)
      addresses.push([localVRF(s), port, s.ip+"/31", s.tag || "—", other, end, s.next+"/31"]);
    const row = [localVRF(s), port, s.tag || "—", s.ip, asn, other, end, s.next, s.peer.asn];
    if (hostPeers) row.push(s.bfd ? tr("启用","On") : "—", s.prefix || "—");
    if (simulation) row.push(s.down ? tr("中断","Down") : tr("正常","Up"));
    bgp.push(row);
  }
  const bgpNote = hostPeers ? tr(
    "Node 与 Leaf SVI 建邻。Node 只发布本卡 /32，禁止中转。Leaf 向 Node 发布其余同轨 /32，下一跳设为本侧 SVI。",
    "Nodes advertise only their own card /32. No transit. Leaves send other same-rail /32s with the local SVI as next hop.") :
    sw ? tr("eBGP · IPv4 单播 · 直连 /31 建邻，仅传递本轨许可的业务 /32。","eBGP · IPv4 unicast · Direct /31 peers exchange only allowed service /32s on this rail.") :
    tr("Node 不建立 BGP 会话。两侧 Leaf 各自验证邻居并发布业务 /32。","Nodes have no BGP sessions. Each Leaf verifies its local neighbor and advertises the service /32.");
  const tabs = [
    {label:tr("地址","Addresses"), rows:addresses,
      headers:sw ? ["VRF", iface, addr, "VLAN", peer, remote, peerIP] :
        ["VRF","HCA · "+iface,addr,service,"VLAN",tr("网关","Gateway"),"Leaf",remote],
      note:accessNet ? tr("接入子网 ","Access subnet ")+accessNet.Subnet+(sw.ProxyMAC ? " · "+tr("代理 ARP ","Proxy ARP ")+sw.ProxyMAC : " · Per-Node BGP") :
        sw ? tr("互联使用 /31，VLAN 为子接口标签。","Interconnects use /31s. VLAN indicates the subinterface tag.") :
        tr("同一张 HCA 的 A、B 口共享一个业务 /32。","Both ports on each HCA share one service /32.")},
    {label:tr("业务路由","Routes"), rows:routes,
      headers:["VRF",service,tr("目的主机","Destination"),tr("目的 Leaf","Destination Leaf"),
        tr("转发方式","Forwarding"),tr("下一跳 / 出接口","Next hop / interface"),...(asn ? ["AS_PATH"] : [])],
      note:node ? tr("每轨独立选路。A/B 是同一业务 /32 的两条候选路径，下一跳为各侧 Leaf 网关。","Per-rail routing. A/B are candidate paths to the same /32 via their respective Leaf gateways.") :
        sw ? tr("每个 VRF 仅接收同轨业务 /32。展开 ECMP 查看全部下一跳。","Each VRF carries only same-rail service /32s. Expand ECMP to see every next hop.") :
        tr("同轨对端按链路直连处理，由本侧 Leaf 代理 ARP。","Same-rail peers are on-link via proxy ARP on the local Leaf.")},
    {label:tr("BGP 会话","BGP sessions"), rows:bgp,
      headers:["VRF",iface,"VLAN",tr("源 IP","Source IP"),tr("本端 AS","Local AS"),peer,remote,tr("邻居 IP","Neighbor IP"),tr("对端 AS","Peer AS"),
        ...(hostPeers ? ["BFD", tr("Node 发布","Node export")] : []), ...(simulation ? [tr("模拟状态","Simulated state")] : [])],
      note:bgpNote},
  ];
  if (simulation) {
    const headers = [...tabs[1].headers];
    headers[5] = tr("原下一跳 / 出接口","Previous next hop / interface");
    tabs.push({label:tr("已撤销","Withdrawn"), rows:withdrawn, headers,
      note:tr("以下为故障前的路径，已从本设备的模拟路由表移除。","Pre-outage paths removed from this device’s simulated routing table.")});
  }

  body.innerHTML = `<div class="row"><strong>${esc(title)}</strong>
    <small>${simulation ? tr("模拟收敛后 · ","Simulated convergence · ")+esc(simulation.label) :
      tr("正常运行时的规划值 · 非实时采集","Healthy plan · No live data")}</small></div>
    <div class="row"><div class="buttons" role="group" aria-label="${tr("规划内容","Plan details")}">
    ${tabs.map(t => `<button>${t.label} · ${t.rows.length}</button>`).join("")}</div>
    <div class="actions"><select aria-label="VRF"><option value="">${tr("全部 VRF","All VRFs")}</option></select>
    <input type="search" aria-label="${tr("搜索网络规划","Search network plan")}" placeholder="${tr("IP / 设备 / 端口 / AS","IP / device / port / AS")}"></div></div>
    <small class="routingNote"></small><div class="routingTable"></div><small role="status"></small>`;
  const select = body.querySelector("select"), search = body.querySelector("input");
  for (const id of vrfs) select.add(new Option(id,id));
  if (railID || side) {
    const matches = vrfs.filter(id => (!side || id.startsWith(side+"-")) && (!railID || id.endsWith("-R"+railID)));
    if (matches.length === 1) select.value = matches[0];
  }
  const output = body.querySelector(".routingTable"), status = body.querySelector("[role=status]");
  const buttons = [...body.querySelectorAll(".buttons button")];
  const nextHops = new Map();
  function routeCells({target:c, port, path, hops}) {
    const cells = [vrf(c), c.ServiceIP+"/32", c.Name, c.Leaf];
    if (port) {
      const own = c.Name === name;
      if (node) return [...cells, own ? tr("本机","Local") : "eBGP",
        own ? port.Card : networkOf(port).Gateway+" · "+netdev(port), path.join(" ") || "—"];
      return [...cells, own ? tr("本机","Local") : tr("代理 ARP","Proxy ARP"),
        own ? port.Card : netdev(port)+" · "+port.Leaf+" · "+byName.get(port.Leaf).ProxyMAC];
    }
    if (!hops.size && c.BGPASN) return [...cells,"eBGP",
      networkOf(c).Addresses[c.Name]+" · "+switchPort(name,c.LeafPort), path.join(" ")];
    if (!path.length) return [...cells,tr("本地绑定","Local binding"),switchPort(name,c.LeafPort),"—"];
    if (!nextHops.has(hops)) nextHops.set(hops, [...hops].map(h => h.next+" · "+switchPort(name,h.port)+" · "+h.peer.sw.Name));
    return [...cells,"eBGP",nextHops.get(hops),path.join(" ")];
  }
  function cell(value) {
    if (!Array.isArray(value)) return esc(value);
    if (value.length === 1) return esc(value[0]);
    return `<details><summary>ECMP × ${value.length} · ${esc(value[0].split(" ")[0])}</summary>${value.map(esc).join("<br>")}</details>`;
  }
  let rows, tab;
  function filter() {
    const terms = deviceSearchText(search.value).toLowerCase().split(/\s+/).filter(Boolean);
    const match = row => (!select.value || row[0] === select.value) &&
      terms.every(term => row.some(v => String(v).toLowerCase().includes(term)));
    const matches = rows.filter(match);
    const pages = output.querySelector("gr-pages");
    // Only materialize the visible page, especially for large ECMP groups.
    pages.liveRows = matches;
    pages.renderRow = row => rowHTML(row.map(cell));
    pages.show(0);
    output.hidden = !matches.length;
    status.textContent = matches.length ? "" :
      tab.rows === routes && withdrawn.some(r => match(routeCells(r))) ?
        tr("匹配的路由已全部撤销，查看「已撤销」核对原下一跳。","All matching routes were withdrawn. See Withdrawn for the previous next hops.") :
      tab.rows === withdrawn && !withdrawn.length ? tr("本设备没有撤销的路由","No routes withdrawn on this device") :
      tab.rows.length ? tr("没有匹配的记录","No matches") : "";
  }
  function show(t, query = "") {
    const preserve = [routes,withdrawn].includes(tab?.rows) && [routes,withdrawn].includes(t.rows);
    tab = t;
    buttons.forEach((b,i) => b.setAttribute("aria-pressed",String(tabs[i] === t)));
    body.querySelector(".routingNote").textContent = t.note;
    if (!preserve) search.value = query;
    search.hidden = select.hidden = !t.rows.length;
    rows = [routes,withdrawn].includes(t.rows) ? t.rows.map(routeCells) : t.rows;
    output.innerHTML = table(t.headers,[]);
    filter();
  }
  buttons.forEach((b,i) => b.onclick = () => show(tabs[i]));
  search.oninput = select.onchange = filter;
  show(tabs[peerName ? 1 : 0],peerName);
  dialog.showModal();
}
