const iconPaths = {
  terminal: "M3 4h18v16H3zM6 8l4 4-4 4m6 0h6",
  assets: "M12 2 22 7V17L12 22 2 17V7Z M2 7l10 5 10-5 M12 12v10 M7 4.5l10 5v4",
  search: "M18 10.5a7.5 7.5 0 1 1-15 0 7.5 7.5 0 1 1 15 0M16 16l5 5",
  cpu: "M5 5h14v14H5zM9 9h6v6H9zM9 2v3m6-3v3M9 19v3m6-3v3M2 9h3m-3 6h3M19 9h3m-3 6h3",
  memory: "M2 6h20v11H2zM6 10v3m4-3v3m4-3v3m4-3v3M6 17v2m4-2v2m4-2v2m4-2v2",
  disk: "M3 14l3-10h12l3 10v6H3zM3 14h18M7 17h.1m3 0h.1",
  hca: "M2 4h3v16M5 6h16v11H5M9 17v3h8v-3M9 10h4v3H9zM17 10v3",
  ports: "M2 5h20v14H2zM6 9h4v5H6zM14 9h4v5h-4z",
  link: "M10 13a5 5 0 0 0 7 0l3-3a5 5 0 0 0-7-7l-2 2M14 11a5 5 0 0 0-7 0l-3 3a5 5 0 0 0 7 7l2-2",
  alert: "M12 3 2 21h20L12 3zM12 9v5m0 3v.2",
  mail: "M3 5h18v14H3z M3 6l9 7 9-7",
  bell: "M5 10a7 7 0 0 1 14 0v4l2 3H3l2-3zM10 20q2 3 4 0",
  chart: "M3 3v18h18M7 16v-5m6 5V5m6 11V8",
  list: "M5 3h14v18H5zM9 8h6m-6 4h6m-6 4h4",
  info: "M22 12a10 10 0 1 1-20 0 10 10 0 1 1 20 0M12 7v.2M11 11h1v6m-2 0h4",
  history: "M3 11a9 9 0 1 1 2 7M3 5v6h6M12 7v6l4 2",
  overview: "M3 3h7v7H3zM14 3h7v7h-7zM3 14h7v7H3zM14 14h7v7h-7z",
  tune: "M4 6h6m4 0h6M4 12h10m4 0h2M4 18h2m4 0h10M10 4h4v4h-4zM14 10h4v4h-4zM6 16h4v4H6z",
  key: "M14 14a6 6 0 1 0-4-4L2 18v4h4v-3h3v-3h3zM17 7h.01",
  add: "M12 4v16M4 12h16",
  minus: "M4 12h16",
  scan: "M3 9V4h5m8 0h5v5M3 15v5h5m8 0h5v-5M3 12h18",
  batch: "M3 8V3h5m8 0h5v5M3 16v5h5m8 0h5v-5M6 9h12M6 15h12",
  view: "M3 5h18v12h-5v3H8v-3H3zM7 5v5m5-5v5m5-5v5",
  diag: "M2 12h5l3-8 4 16 3-8h5",
  edit: "M4 16 16 4l4 4L8 20H4zM13 7l4 4",
  delete: "M3 6h18M9 6V3h6v3M6 6l1 15h10l1-15M10 10v7m4-7v7",
  more: "M5 11a1 1 0 1 0 .01 0M12 11a1 1 0 1 0 .01 0M19 11a1 1 0 1 0 .01 0",
  star: "M12 2l3 6.4 7 .9-5 5 1.2 7-6.2-3.4-6.2 3.4L7 14.3l-5-5 7-.9z",
  json: "M9 3H7Q5 3 5 6v3q0 3-3 3 3 0 3 3v3q0 3 2 3h2M15 3h2q2 0 2 3v3q0 3 3 3-3 0-3 3v3q0 3-2 3h-2",
  reload: "M21 4v6h-6M21 10a9 9 0 1 0-2 8",
  copy: "M9 9h12v12H9zM15 6V3H3v12h3",
  close: "M5 5l14 14M5 19 19 5",
  back: "M15 5l-7 7 7 7",
  next: "M9 5l7 7-7 7",
  fit: "M3 9V3h6m6 0h6v6M3 15v6h6m6 0h6v-6M8 9h8v6H8z",
  full: "M4 10V4h6m4 0h6v6M4 14v6h6m4 0h6v-6",
  exit: "M3 9h6V3m6 0v6h6M3 15h6v6m6 0v-6h6",
  topology: "M9 2h6v5H9z M2 17h6v5H2z M16 17h6v5h-6z M12 7v5 M5 17v-5h14v5",
  lldp: "M18.5 10.5a8 8 0 1 1-16 0 8 8 0 1 1 16 0ZM16.2 16.2l5.3 5.3M6 9h3v3H6zM12 9h3v3h-3zM9 10.5h3",
  reverse: "M3 7h18l-4-4M21 17H3l4 4",
  preview: "M3 11Q12-2 21 11 12 24 3 11zM15 11a3 3 0 1 1-6 0 3 3 0 1 1 6 0",
  approve: "M12 3l8 3v6q0 6-8 10-8-4-8-10V6zM8 12l3 3 5-6",
  apply: "M6 3v18l15-9z",
  rollback: "M9 4 3 10l6 6M3 10h11q7 0 7 7v3",
  reconcile: "M3 4h18v10H3zM7 19h10M12 14v5M8 9l2 2 5-5",
  ok: "M4 12l5 5L20 6",
  save: "M4 3h13l4 4v14H4zM8 3v6h8V3M8 21v-8h8v8",
};
function glyph(key) {
  return `<svg class="actionIcon" viewBox="0 0 24 24" aria-hidden="true"><path d="${iconPaths[key]}"/></svg>`;
}
// Keep older standalone inventories addressable by their original plan key.
const planDisplayName = () => plan.Name === "GoRoCE3 Host BGP" ? "GoRoCE3 Per-Node BGP" : plan.Name;
const fabricTitle = () => (discovered ? tr("接线发现", "LLDP") : planDisplayName());
if (english) {
  document.documentElement.lang = "en";
  document.querySelector("#deviceNav").setAttribute("aria-label", "Device type");
  document.querySelector(".top small").textContent =
    fabricTitle() + " · " + (discovered ? "Discovered" : "Planned");
  document.querySelector("#reload").textContent = "Refresh";
  document
    .querySelector(".top [role=group]")
    .setAttribute("aria-label", "Page actions");
  document.querySelector("#close").textContent = "Close";
  document.querySelector("#copy").textContent = "Copy JSON";
}
for (const [id, key] of Object.entries({
  reload: "reload",
  toggle: "back",
})) {
  const el = document.getElementById(id);
  if (id === "toggle") el.textContent = "";
  el.insertAdjacentHTML("afterbegin", glyph(key));
}
function plannedPortName(sw, port) {
  if (sw.PortNames?.[port - 1]) return sw.PortNames[port - 1];
  if (sw.Naming === "maipu-nss5820-54xqfp" && port >= 49)
    return (port >= 51 ? "100ge0/" : "40ge0/") + port;
  return sw.PortPrefix + port;
}
const switchPort = (device, port) => plannedPortName(byName.get(device), port);
const netdev = (c) => c.Netdev || c.Card + "/P" + c.Port;
const bondLabel = (c) =>
  c.Bond
    ? [
        c.Bond,
        { "802.3ad": "LACP", "active-backup": tr("主备", "Active-backup") }[
          c.BondMode
        ] || c.BondMode,
        {
          active: tr("活动", "Active"),
          backup: tr("备用", "Standby"),
          inactive: tr("未聚合", "Not aggregated"),
          down: tr("断开", "Down"),
        }[c.MemberState] || c.MemberState,
      ].join(" · ")
    : "";
const $ = (selector) => document.querySelector(selector);
let path, active;
const esc = (value) =>
  String(value)
    .replaceAll("&", "&amp;")
    .replaceAll("<", "&lt;")
    .replaceAll(">", "&gt;")
    .replaceAll('"', "&quot;");
// Keep any underlying editor open while the user reviews the action.
function actionDialog({ title, subject, message, warning, action, secondary }) {
  const dialog = document.createElement("dialog");
  dialog.className = "actionDialog";
  dialog.setAttribute("aria-labelledby", "actionTitle");
  dialog.setAttribute("aria-describedby", "actionDetails");
  dialog.innerHTML = `<div class="row"><h2 id="actionTitle">${icon("alert")}${esc(title)}</h2></div>
    <div id="actionDetails">
      ${subject ? `<strong>${esc(subject)}</strong>` : ""}
      ${message ? `<p>${esc(message)}</p>` : ""}
      ${warning ? `<p class="actionWarning">${esc(warning)}</p>` : ""}
    </div>
    <div class="actionButtons">
      ${action ? `<button type="button" data-cancel autofocus>${tr("取消", "Cancel")}</button>` : ""}
      ${secondary ? `<button type="button" data-secondary>${esc(secondary)}</button>` : ""}
      <button type="button" data-accept class="${action ? "destructive" : "add"}">${esc(action || tr("知道了", "OK"))}</button>
    </div>`;
  if (action) dialog.querySelector("[data-cancel]").onclick = () => dialog.close();
  if (secondary) dialog.querySelector("[data-secondary]").onclick = () => dialog.close("secondary");
  dialog.querySelector("[data-accept]").onclick = () => dialog.close("accept");
  document.body.append(dialog);
  return new Promise((resolve) => {
    dialog.onclose = () => {
      dialog.remove();
      resolve(secondary && dialog.returnValue === "secondary" ? "secondary" : dialog.returnValue === "accept");
    };
    dialog.showModal();
  });
}
const panelNote = (text) =>
  text ? `<small class="panelNote">${esc(text)}</small>` : "";
// Device labels are for display only. Keep ports, NICs and lookup keys raw.
const deviceLabel = (name) => name ? "[" + name.toUpperCase() + "]" : "";
const endpointLabel = (name, port) => [deviceLabel(name), port].filter(Boolean).join(" · ");
const deviceHTML = (name) => `<b class="deviceName">${esc(deviceLabel(name))}</b>`;
const portHTML = (port) => `<span class="portName">${esc(port)}</span>`;
const endpointHTML = (name, port) => {
  if (!name || !port) return name ? deviceHTML(name) : port ? portHTML(port) : "—";
  return `<span class="endpoint">${deviceHTML(name)}<span class="endpointDot"> · </span>${portHTML(port)}</span>`;
};
const deviceSearchText = (text) => text.replace(/\[([^\[\]]+)\](?:\s*·)?/g, "$1");
const link = (name, target = "/topology") =>
  `<a href="${target}?device=${encodeURIComponent(name)}">${deviceHTML(name)}</a>`;
function interfaceHref(device, port) {
  const server = device.Driver.startsWith("linux");
  const query = new URLSearchParams({id: device.ID, tab: server ? "network" : "ports"});
  if (port) query.set("port", port);
  return (server ? "/servers?" : "/switches?") + esc(query.toString());
}
function nicLink(device, port, content) {
  if (!device?.ID || !device.Driver.startsWith("linux") || !port) return content;
  return `<a class="nicLink" href="${interfaceHref(device, port)}" aria-label="${esc(endpointLabel(device.Name,port))}">${content}</a>`;
}
const topologyRoles = {
  node: { code: "H", name: "node" },
  leaf: { code: "L", name: "Leaf" },
  spine: { code: "S", name: "Spine" },
  core: { code: "C", name: "Core" },
};
const sharedCore = (s) => s?.Role === "core" && s.Plane === "shared";
const badge = (plane) => plane === "shared" ? tr("共享 Core", "Shared Core") : `<span class="${plane}">${plane}</span>`;
const railNames = (rs) =>
  [...rs]
    .sort()
    .map((r) => "R" + esc(r))
    .join(" / ");
const domain = s => {
  const pod = s.Pod || (s.Leaf && podOf(s));
  const name = pod && (plan.DualPlaneRails || plan.DualPlanePods?.includes(pod))
    ? esc(podPlaneName(pod,s.Plane)) : badge(s.Plane);
  return (s.Rail ? "R" + esc(s.Rail) : railNames(served.get(s.Name))) + " · " + name;
};
let switches,
  hosts,
  uplinks,
  byName,
  access,
  hcas,
  leaves,
  cores,
  rails,
  planes,
  served,
  railPlane,
  connections;
// Planned VLANs are independent of live counters and LLDP. A shared Core
// is a physical path only, never implicit permission to bridge rail tags.
let railNetworks;
const podOf = c => byName.get(c.Leaf)?.Pod || "";
// A/B identify matching Core paths. A local failure domain needs both
// the Pod and side, since the opposite Pod may still be fully healthy.
const podName = pod => {
  const match = /^pod-(?:(?:ha|g[123])-)?0*([1-9][0-9]*)$/.exec(pod);
  return match ? "Z"+match[1] : pod;
};
const podPlaneName = (pod, side) => podName(pod)+"-P"+side;
const podRailName = (pod, rail) => podName(pod)+"-R"+rail;
const dualPlanePod = pod => !!pod && (plan.DualPlaneRails || plan.DualPlanePods?.includes(pod));
function physicalPlaneCount(devices = switches) {
  if (!plan.DualPlaneRails && !plan.DualPlanePods?.length)
    return new Set(devices.filter(s => !sharedCore(s)).map(s => s.Plane)).size;
  return new Set(devices.filter(s => s.Role === "leaf").map(s => JSON.stringify([s.Pod,s.Plane]))).size;
}
const acrossPods = (a, b) => podOf(a) && podOf(b) && podOf(a) !== podOf(b);
const networkKey = (pod, rail, leaf) => JSON.stringify([pod || "", rail, leaf || ""]);
const networkOf = c => railNetworks.get(networkKey(podOf(c), c.Rail, c.Leaf)) ||
  railNetworks.get(networkKey(podOf(c), c.Rail));
function plannedAddress(c) {
  const net = networkOf(c);
  if (!net) return "";
  return `VLAN ${net.VLAN} · ${net.Addresses[c.Name]}/${net.Subnet.split("/")[1]}` + (c.ServiceIP ? " · " + c.ServiceIP + "/32" : "");
}

// The cabling view keeps a link on session loss. Routing also requires
// the Node and Leaf to exchange the /32 over that link.
function plannedOutage(outage, inScope) {
  const fault = outage?.selectedOptions[0]?.dataset || {};
  const downPlane = fault.plane;
  const downDevice = downPlane || fault.card || fault.port || fault.neighbor || fault.leafUplinks || fault.egress ? null : outage?.value;
  const cut = (lower,upper) => fault.leafUplinks === lower || !!fault.egress &&
    byName.get(lower).Pod !== byName.get(upper).Pod && fault.egress.includes(byName.get(lower).Plane);
  const attached = c => available(c.Leaf) && fault.card !== JSON.stringify([c.Name,c.Card]) &&
    fault.port !== JSON.stringify([c.Name,c.Netdev]);
  const available = name => inScope(name) && name !== downDevice &&
    (!downPlane || byName.get(name)?.Plane !== downPlane ||
      (fault.pod && byName.get(name)?.Pod !== fault.pod));
  const accessUp = c => attached(c) && fault.neighbor !== JSON.stringify([c.Name,c.Netdev]);
  const label = outage?.value ? outage.selectedOptions[0].text : "";
  return {fault,downDevice,cut,attached,available,accessUp,label};
}

function mountRailNetworks(container, inScope, previewChanged) {
  const tools = $("#routeTools");
  tools.replaceChildren();
  tools.hidden = true;
  if (!railNetworks.size) return () => {};
  const section = document.createElement("details");
  section.className = "panel";
  const perLeaf = plan.RailNetworks.some(n => n.Leaf && inScope(n.Leaf));
  const railOnly = switches.some(s => inScope(s.Name) && plan.RailOnlyPods?.includes(s.Pod));
  section.id = "railNetworks";
  section.open = true;
  section.innerHTML = `<summary>${icon("reverse")}${tr("VLAN 与地址规划", "VLAN and IP plan")} <strong id="hostRouteTitle" hidden></strong>${panelNote(railOnly && !perLeaf ? tr(
    "Rail-only 每轨独占一台交换机。同轨二层直达，跨轨需主机或通信库中转。模拟离线仅影响此表。",
    "Rail-only uses one dedicated switch per rail. Cross-rail transfers require a host or library relay. Outage simulation affects this table only."
  ) : perLeaf ? tr(
    "按同轨核对规划路径。跨 Pod 经同侧 Core，跨轨由节点内部中转。模拟不操作设备或验证实际路由。",
    "Check planned paths on one rail. Cross Pods via same-side Cores and change rails inside a node. Simulation does not modify devices or check live routes."
  ) : tr(
    "同 Pod 核对同轨道 VLAN 与二层接线，跨 Pod 核对 Core 候选路径。未检查路由表或发包。",
    "Check same-rail VLANs within a Pod and candidate Core paths between Pods. No routing tables or packets are checked."
  ))}</summary><div class="actions">
    <label>${tr("源服务器", "Source")} <select id="vlanFrom"></select></label>
    <span>↔</span><label>${tr("目标服务器", "Destination")} <select id="vlanTo"></select></label>
    ${perLeaf || railOnly ? `<label>${tr("模拟离线","Simulate outage")} <select id="vlanOutage"></select></label>` : ""}
    <button id="vlanCrossPod" type="button" hidden>${tr("选择对端 Pod","Select remote Pod")}</button>
    </div><div id="vlanPaths"></div>`;
  container.before(section);
  const from = $("#vlanFrom"), to = $("#vlanTo"), output = $("#vlanPaths");
  const outage = section.querySelector("#vlanOutage");
  const cross = section.querySelector("#vlanCrossPod");

  const corePods = new Set(uplinks.filter(u => inScope(u.Leaf) && byName.get(u.Spine)?.Role === "core")
    .map(u => byName.get(u.Leaf).Pod));
  const podPlanes = switches.filter(s => s.Role === "leaf" && corePods.has(s.Pod) &&
    (plan.DualPlaneRails || plan.DualPlanePods?.includes(s.Pod)) && inScope(s.Name));
  const localPlanes = new Map(podPlanes.map(s => [podPlaneName(s.Pod,s.Plane),s]));
  // Keep the selectors on the canvas, including in fullscreen. The detailed
  // address and BGP results stay below the map.
  const linked = podPlanes.length > 0;
  if (linked) tools.append(section.querySelector(".actions"));
  const showRoutes = mountHostRoutes(output, linked ? tools : null, outage);
  const showBudget = mountPodBudget(output, linked ? tools : null, () => compare(true));
  const routeButtons = document.createElement("div");
  routeButtons.className = "buttons";
  if (linked) {
    for (const [host,peer,label] of [[from,to,tr("源端路由表","Source routes")],[to,from,tr("目标路由表","Destination routes")]]) {
      const button = document.createElement("button");
      button.type = "button";
      button.textContent = label;
      button.onclick = () => openDeviceRouting($("#canvas"),host.value,goRoCEPods(host.value),inScope,"","",peer.value);
      routeButtons.append(button);
    }
    cross.after(routeButtons);
  }
  let endpointFaults;
  function updateEndpoints(interactive = true) {
    const source = eligible.find(c => c.Name === from.value);
    const remote = source?.LinkGbps && corePods.has(podOf(source)) &&
      eligible.find(c => c.LinkGbps && corePods.has(podOf(c)) && acrossPods(source,c));
    cross.hidden = !remote;
    cross.onclick = () => { to.value = remote.Name; updateEndpoints(); };
    if (outage) {
      const previous = outage.value;
      endpointFaults?.remove();
      endpointFaults = document.createElement("optgroup");
      endpointFaults.label = tr("当前服务器对","Selected servers");
      const cards = new Set();
      for (const c of eligible) {
        if (!c.LinkGbps || (c.Name !== from.value && c.Name !== to.value)) continue;
        const id = JSON.stringify([c.Name, c.Card]);
        if (!cards.has(id)) {
          const option = new Option(c.Name+" · "+c.Card+tr(" 整卡"," entire card"), "card:"+id);
          option.dataset.card = id;
          endpointFaults.append(option);
          cards.add(id);
        }
        const port = JSON.stringify([c.Name, c.Netdev]);
        const lane = "R"+c.Rail+"/"+(linked ? podPlaneName(podOf(c),c.Plane) : c.Plane);
        const option = new Option(c.Name+" · "+c.Netdev+" · "+lane, "port:"+port);
        option.dataset.port = port;
        endpointFaults.append(option);
        if (c.ServiceIP) {
          const miss = new Option(c.Name+" · "+lane+(c.BGPASN ? tr(" eBGP 会话中断"," eBGP session down") : tr(" 邻居失效"," neighbor loss")), "neighbor:"+port);
          miss.dataset.neighbor = port;
          endpointFaults.append(miss);
        }
      }
      if (endpointFaults.childElementCount) outage.options[0].after(endpointFaults);
      outage.value = previous;
      if (outage.selectedIndex < 0) outage.selectedIndex = 0;
    }
    compare(interactive);
  }
  const neighbors = new Map(), corePeers = new Map();
  for (const u of uplinks) {
    if (!neighbors.has(u.Leaf)) neighbors.set(u.Leaf, new Set());
    neighbors.get(u.Leaf).add(u.Spine);
    if (byName.get(u.Leaf)?.Role === "core") {
      for (const [local,remote] of [[u.Leaf,u.Spine],[u.Spine,u.Leaf]]) {
        if (!corePeers.has(local)) corePeers.set(local,new Map());
        const links = corePeers.get(local);
        links.set(remote,(links.get(remote) || 0)+1);
      }
    }
  }
  let eligible;
  function compare(interactive) {
    const {fault,downDevice,cut,attached,available} = plannedOutage(outage,inScope);
    const source = eligible.find(c => c.Name === from.value), target = eligible.find(c => c.Name === to.value);
    routeButtons.hidden = !source?.BGPASN || !target?.BGPASN || from.value === to.value || !goRoCEPods(from.value);
    const loads = showBudget(source, target, available, cut);
    if (from.value === to.value) {
      previewChanged(null,interactive);
      showRoutes(source, target);
      output.textContent = tr("请选择不同的服务器", "Select two different servers");
      return;
    }
    const endpoint = c => {
      const net = networkOf(c);
      return esc(c.Bond || netdev(c)) + "<br>" + esc(net.Addresses[c.Name]) +
        (net.Leaf ? "<br>" + esc(net.Leaf) + " · " + tr("网关 ", "GW ") + esc(net.Gateway) : "");
    };
    const rows = [];
    const pairs = new Map();
    const route = linked && source?.ServiceIP && target?.ServiceIP ?
      plannedPathPreview(from.value,to.value,fault,available,cut) : null;
    for (const c of eligible) {
      if (c.Name !== from.value && c.Name !== to.value) continue;
      if (c.Bond && c.MemberState !== "active") continue;
      const key = c.Rail + "/" + c.Plane;
      if (!pairs.has(key)) pairs.set(key, {src:[], dst:[]});
      const pair = pairs.get(key);
      (c.Name === from.value ? pair.src : pair.dst).push(c);
    }
    showRoutes(source, target, fault, downDevice, pairs);
    const reachable = new Set();
    const affected = new Set(), alternatives = new Map();
    let availablePairs = 0;
    for (const key of [...pairs.keys()].sort()) {
      const {src, dst} = pairs.get(key);
      const net = networkOf(src[0] || dst[0]);
      const nets = [...new Set([...src, ...dst].map(networkOf))];
      const via = new Set();
      for (const a of src) for (const b of dst) {
        if (!attached(a) || !attached(b)) continue;
        if (acrossPods(a,b)) {
          const gateways = c => {
            const result = new Map();
            for (const spine of networkOf(c).Spines || []) {
              if (!available(spine) || cut(c.Leaf,spine) || !neighbors.get(c.Leaf)?.has(spine)) continue;
              for (const core of neighbors.get(spine) || []) {
                if (!available(core) || cut(spine,core) || byName.get(core)?.Role !== "core") continue;
                if (!result.has(core)) result.set(core, []);
                result.get(core).push(spine);
              }
            }
            return result;
          };
          const ends = gateways(b);
          const choices = [];
          for (const [core, left] of gateways(a)) {
            for (const [peer,links] of corePeers.get(core) || [[core,1]]) {
              if (!ends.has(peer)) continue;
              const right = ends.get(peer);
              const n = left.length * right.length;
              const hops = peer === core ? [core] : [core,peer];
              choices.push([hops,left,right]);
              const label = hops.map(deviceLabel).join(" ↔ ") + (peer === core ? "" : " × "+links);
              via.add(label + tr(` · ${n} 种 Spine 组合，需核实跨 Pod 路由`,
                ` · ${n} Spine pairs, verify inter-Pod routing`));
            }
          }
          if (route && choices.length) {
            const index = Number(a.Rail) || 0;
            const [hops,left,right] = choices[index % choices.length];
            route.through(a,b,[a.Leaf,left[index % left.length],...hops,right[index % right.length],b.Leaf]);
          }
          continue;
        }
        if (a.Leaf === b.Leaf) {
          route?.through(a,b,[a.Leaf]);
          via.add(tr("同 Leaf", "Same Leaf") + " · " + deviceLabel(a.Leaf));
          continue;
        }
        const common = (net.Spines || []).filter(spine => available(spine) && !cut(a.Leaf,spine) && !cut(b.Leaf,spine) &&
          neighbors.get(a.Leaf)?.has(spine) && neighbors.get(b.Leaf)?.has(spine) &&
          networkOf(b).Spines?.includes(spine));
        if (common.length) route?.through(a,b,[a.Leaf,common[(Number(a.Rail)||0)%common.length],b.Leaf]);
        if (net.Leaf && common.length) {
          via.add(tr(`${common.length} 台共同 Spine · 跨 VLAN 路由`,
            `${common.length} common Spines · inter-VLAN routing`) +
            " · " + common[0] + (common.length > 1 ? " …" : ""));
        } else for (const spine of common) {
          via.add([a.Leaf,spine,b.Leaf].map(deviceLabel).join(" ↔ "));
        }
      }
      if (via.size) {
        reachable.add(src[0].Rail);
        availablePairs++;
        alternatives.set(src[0].Rail, [src[0],dst[0]]);
      } else if (src.length && dst.length && src[0].LinkGbps) {
        affected.add(src[0].Rail);
      }
      const sides = [...new Set([src[0],dst[0]].filter(Boolean).map(c => podPlaneName(podOf(c),c.Plane)))];
      const label = localPlanes.has(sides[0]) ? "R"+esc((src[0] || dst[0]).Rail)+" · "+esc(sides.join(" ↔ ")) : domain(src[0] || dst[0]);
      rows.push([label, nets.map(n => esc([n.Pod, "VLAN " + n.VLAN, n.Subnet].filter(Boolean).join(" · "))).join("<br>"),
        src.length ? endpoint(src[0]) : "—", dst.length ? endpoint(dst[0]) : "—",
        via.size ? [...via].map(esc).join("<br>") : tr("无可用规划路径", "No planned path")]);
    }
    if (route) {
      route.total = new Set([...pairs.values()].map(p => (p.src[0] || p.dst[0]).Rail)).size;
      route.loads = loads;
    }
    previewChanged(route,interactive);
    output.innerHTML = rows.length ? table([tr("轨道 / 平面","Rail / plane"), tr("VLAN / 子网","VLAN / subnet"),
      deviceHTML(from.value), deviceHTML(to.value), tr("双向规划路径","Planned paths in both directions")], rows)
      : tr("当前范围内没有同轨道地址", "No rail addresses in this scope");
    if (outage && rows.length) {
      const total = new Set([...pairs.keys()].map(key => key.split("/")[0])).size;
      const summary = document.createElement("div");
      summary.id = "vlanReachability";
      summary.textContent = tr(
        `当前筛选下有路径的轨道 ${reachable.size}/${total} · 可用轨道与平面组合 ${availablePairs}/${rows.length} · 仅按接线推算`,
        `Visible rails with a path: ${reachable.size}/${total} · Rail/plane pairs: ${availablePairs}/${rows.length} · Cabling only`);
      if (affected.size && !source?.BGPASN) {
        const decisions = document.createElement("div");
        decisions.id = "vlanFailover";
        for (const rail of affected) {
          const path = alternatives.get(rail);
          const line = document.createElement("div");
          line.textContent = "R"+rail+" · " + (path ?
            tr("备用端口 ","Fallback ")+path[0].Plane+" · "+path.map(c =>
              c.Netdev+" ("+networkOf(c).Addresses[c.Name]+")").join(" → ") :
            tr("当前范围无同轨备用路径","No same-rail fallback in scope"));
          decisions.append(line);
        }
        const notice = document.createElement("small");
        notice.textContent = source?.ServiceIP ? tr("上方为端口地址。业务 /32 保持不变，RDMA 连接恢复仍需验证。",
          "These are port addresses. Service /32s stay stable. Verify RDMA recovery separately.") : tr("仅显示同轨备选地址。停用失效端口的新流，双端重选地址和 GID，再验证 RDMA 连接。单口故障保留整段路由。",
          "Same-rail candidates only. Stop new flows on the failed port, rebind both endpoints and GIDs, then verify RDMA. Keep the subnet route for a port failure.");
        decisions.append(notice);
        summary.append(decisions);
      }
      output.prepend(summary);
    }
  }
  from.onchange = to.onchange = updateEndpoints;
  if (outage) outage.onchange = compare;
  return (ports, focus, visible) => {
    eligible = ports;
    if (outage) {
      const previous = outage.value;
      outage.replaceChildren(new Option(tr("无故障", "No outage"), ""));
      if (linked && ports.some(c => c.BGPASN)) {
        const group = document.createElement("optgroup");
        group.label = tr("Fabric 故障演练","Fabric outage drill");
        for (const side of ["A","B","AB"]) {
          const option = new Option(tr("跨 Pod 出口中断 · ","Inter-Pod cut · ")+side,"egress:"+side);
          option.dataset.egress = side;
          group.append(option);
        }
        for (const name of new Set(ports.filter(c => c.BGPASN).map(c => c.Leaf))) {
          const option = new Option(name+tr(" 上联全断"," uplinks down"),"uplinks:"+name);
          option.dataset.leafUplinks = name;
          group.append(option);
        }
        outage.append(group);
      }
      for (const [name,sw] of [...localPlanes].sort(([a],[b]) => a.localeCompare(b))) {
        if (!ports.some(c => podOf(c) === sw.Pod && c.Plane === sw.Plane)) continue;
        const option = new Option(name, "plane:"+sw.Pod+":"+sw.Plane);
        option.dataset.pod = sw.Pod;
        option.dataset.plane = sw.Plane;
        outage.add(option);
      }
      if (plan.DualPlaneRails || ports.some(c => plan.DualPlanePods?.includes(podOf(c)))) for (const plane of planes) {
        const label = localPlanes.size ? tr("全部 Pod 的 P", "All Pods · P") : tr("整个平面 ", "Entire plane ");
        const option = new Option(label + plane, "plane:" + plane);
        option.dataset.plane = plane;
        outage.add(option);
      }
      for (const sw of switches) {
        if (inScope(sw.Name) && (!linked || visible(sw))) outage.add(new Option(sw.Name, sw.Name));
      }
      outage.value = previous;
      if (outage.selectedIndex < 0) outage.selectedIndex = 0;
    }
    const names = [...new Set(ports.map(c => c.Name))];
    section.hidden = !names.length;
    tools.hidden = !linked || !names.length;
    // Keep the map neutral until a second endpoint is selected, even when
    // changing Pod filters replaces all the options in both selectors.
    const sameEndpoint = linked && from.value === to.value;
    const keepPair = outage?.value && ports.some(c => c.BGPASN && c.Name === from.value);
    const source = !keepPair && names.includes(focus) ? focus : from.value;
    const target = to.value;
    const options = names.map(n => `<option value="${esc(n)}">${esc(deviceLabel(n))}</option>`).join("");
    from.innerHTML = to.innerHTML = options;
    if (names.includes(source)) from.value = source;
    if (sameEndpoint) to.value = from.value;
    else to.value = names.includes(target) && target !== from.value ? target : names.find(n => n !== from.value) || "";
    updateEndpoints(false);
  };
}

function propagateToUplinks(sets) {
  for (const role of ["leaf", "spine"])
    for (const u of uplinks)
      if (byName.get(u.Leaf).Role === role)
        for (const value of sets.get(u.Leaf)) sets.get(u.Spine).add(value);
}

// A card is local to its host. Each validated connection uses one distinct
// physical port. Keep the same card identity across Leaves and parallel paths.
function indexHCAs() {
  const counts = new Map(), leafCards = new Map(), downstream = new Map();
  for (const s of switches) {
    downstream.set(s.Name, new Set(s.Role === "leaf" ? [s.Name] : []));
    if (s.Role === "leaf") leafCards.set(s.Name, new Set());
  }
  const portCounts = [];
  for (const h of hosts) {
    const ids = new Map();
    for (const c of h.Connections) {
      if (!ids.has(c.Card)) {
        ids.set(c.Card, portCounts.length);
        portCounts.push(0);
      }
      const id = ids.get(c.Card);
      portCounts[id]++;
      leafCards.get(c.Leaf).add(id);
    }
    counts.set(h.Name, {cards:ids.size, ports:h.Connections.length});
  }
  propagateToUplinks(downstream);

  function coverage(items) {
    const leaves = new Set(), cards = new Set();
    for (const s of items)
      for (const name of downstream.get(s.Name)) leaves.add(name);
    for (const name of leaves)
      for (const id of leafCards.get(name)) cards.add(id);
    return cards.size;
  }
  for (const s of switches) counts.set(s.Name, {cards:coverage([s])});
  function range(values) {
    let low = Infinity, high = 0;
    for (const value of values) {
      low = Math.min(low, value);
      high = Math.max(high, value);
    }
    return low === high ? String(low) : low + "–" + high;
  }
  function summary(items) {
    if (!items.length || items.some(item => !counts.has(item.Name))) return null;
    const values = items.map(item => counts.get(item.Name).cards);
    const total = items.length === 1 ? values[0] : downstream.has(items[0].Name)
      ? coverage(items) : values.reduce((n,v) => n+v,0);
    return {total, each:range(values), ports:items.length === 1 ? counts.get(items[0].Name).ports : undefined};
  }
  return {summary, total:portCounts.length, portsPerCard:portCounts.length ? range(portCounts) : ""};
}

function hcaEach(stats) {
  return stats.each + tr(" HCA/台", " HCA each");
}

function hcaPorts(stats) {
  return stats.total + " HCA · " + stats.ports + tr(" 口", " ports");
}

function indexFabric() {
  railNetworks = new Map((plan.RailNetworks || []).map(n => [networkKey(n.Pod, n.Rail, n.Leaf), n]));
  ({ Switches: switches, Hosts: hosts, Uplinks: uplinks } = plan);
  byName = new Map(switches.map((s) => [s.Name, s]));
  access = hosts.flatMap((h) =>
    h.Connections.map((c) => ({
      ...c,
      Name: h.Name,
      BGPASN: h.BGPASN, BFD: h.BFD,
      Plane: byName.get(c.Leaf).Plane,
    })),
  );
  hcas = indexHCAs();
  cores = switches.filter((s) => s.Role === "core").length;
  leaves = switches.filter((s) => s.Role === "leaf").length;
  rails = [...new Set(access.map((s) => s.Rail))].sort();
  planes = [...new Set(switches.filter(s => !sharedCore(s)).map((s) => s.Plane))].sort();
  served = new Map(switches.map((s) => [s.Name, new Set()]));
  railPlane = new Map();
  for (const c of access) {
    served.get(c.Leaf).add(c.Rail);
    if (!railPlane.has(c.Rail)) railPlane.set(c.Rail, new Set());
    railPlane.get(c.Rail).add(c.Plane);
  }
  propagateToUplinks(served);
  connections = new Map(switches.map((s) => [s.Name, []]));
  for (const u of uplinks) {
    connections.get(u.Leaf).push([u.LeafPort, u.Spine, u.SpinePort]);
    connections.get(u.Spine).push([u.SpinePort, u.Leaf, u.LeafPort]);
  }
  for (const c of access)
    connections.get(c.Leaf).push([c.LeafPort, c.Name, netdev(c), c]);
}
const symbols = [
  "M3 17a10 10 0 1 1 18 0v2H3z M12 15l5-6 M6 13h1 M12 7v1",
  "M2 6h20v12H2z M5 10h2 M10 10h2 M15 10h4 M5 14h14",
  "M3 4h18v6H3z M3 14h18v6H3z M6 7h2 M6 17h2",
  iconPaths.topology,
  iconPaths.diag,
];
const icon = (key) =>
  `<svg class="icon" viewBox="0 0 24 24" aria-hidden="true"><path d="${Number.isInteger(key) ? symbols[key] : iconPaths[key]}"/></svg>`;
const deviceNav = $("#deviceNav");
const devicesLink = $("#devicesLink");
const navLinks = [...document.querySelectorAll("#navigation a, #deviceNav a")];
const navItems = {
  "/": [0, "Dashboard"],
  "/switches": [1, "Switches"],
  "/servers": [2, "Servers"],
  "/topology": ["topology", "Topology"],
  "/performance": ["diag", "Live performance"],
};
navLinks.forEach(el => {
  const [symbol, label] = el === devicesLink ? ["assets", "Devices"] : navItems[el.pathname];
  if (english) el.querySelector("span").textContent = label;
  el.title = el.textContent;
  el.insertAdjacentHTML("afterbegin", icon(symbol));
  if (el.pathname !== "/" && el.pathname !== "/performance")
    el.insertAdjacentHTML("beforeend", "<em></em>");
});
$("#reload").onclick = () => location.reload();
const navToggle = $("#toggle");
function setNavCompact(compact) {
  document.body.classList.toggle("compact", compact);
  navToggle.setAttribute("aria-expanded", String(!compact));
  navToggle.title = compact
    ? tr("展开导航", "Expand navigation")
    : tr("收起导航", "Collapse navigation");
  navToggle.setAttribute("aria-label", navToggle.title);
}
setNavCompact(localStorage.getItem("goroce.nav") === "compact");
navToggle.onclick = () => {
  const compact = !document.body.classList.contains("compact");
  setNavCompact(compact);
  localStorage.setItem("goroce.nav", compact ? "compact" : "");
};
function renderHeading(deviceCount, scope) {
  const switchCount = scope?.switches ?? switches.length;
  const serverCount = scope?.servers ?? hosts.length;
  const linkCount = scope?.links ?? access.length + uplinks.length;
  const counts = { "/switches": switchCount, "/servers": serverCount, "/topology": linkCount };
  active = navLinks.find(el => el !== devicesLink && el.pathname === path);
  deviceNav.hidden = !deviceNav.contains(active);
  const heading = deviceNav.hidden ? active : devicesLink;
  navLinks.forEach(el => {
    const current = el === active || el === heading;
    el.classList.toggle("active", current);
    if (current) el.setAttribute("aria-current", el === active ? "page" : "location");
    else el.removeAttribute("aria-current");
    const count = el === devicesLink ? deviceCount : counts[el.pathname];
    if (count !== undefined) el.querySelector("em").textContent = count;
  });
  $(".top small").textContent =
    fabricTitle() +
    " · " +
    (discovered ? tr("实网推导", "Discovered") : tr("规划视图", "Planned"));

  $("h1").textContent = heading.title;
  document.title = active.title + " · " + fabricTitle() + " · GoRoCE";
  $("h1").insertAdjacentHTML(
    "afterbegin",
    heading.querySelector("svg").outerHTML,
  );
  $("#pageDesc").textContent = {
    "/": tr(
      "查看流量趋势、设备接入状态、交换机端口使用情况和各平面接线。",
      "Traffic trends, connected devices, switch port usage and cabling by plane.",
    ),
    "/servers": tr(
      "管理服务器接入，发现 HCA、网络接口和直连交换机，查看端口性能。",
      "Manage servers, HCAs and network connections.",
    ),
    "/switches": tr(
      "管理交换机接入，核对端口状态、接线发现结果和队列计数。",
      "Manage switches, LLDP neighbors and counters.",
    ),
    "/performance": tr(
      "按环境查看端口吞吐、拥塞和丢包，按事件追踪异常。",
      "Track port throughput, congestion, drops and events by environment.",
    ),
    "/topology": tr(
      "按轨道和平面查看物理接线，选择设备可高亮链路并核对两端接口。",
      "Explore cabling by rail and plane. Select a device to inspect its links.",
    ),
  }[path];
  const stats = $("#stats");
  stats.hidden = path !== "/";
  if (stats.hidden) return;
  const summary = [
    [
      1,
      tr("交换机", "Switches"),
      switchCount,
      switchCount > switches.length
        ? tr(`${switches.length} 台已分平面 · ${switchCount-switches.length} 台未分`, `${switches.length} assigned · ${switchCount-switches.length} unassigned`)
        : leaves + " Leaf · " + (switches.length - leaves - cores) + " Spine" + (cores ? " · " + cores + " Core" : ""),
      "/switches",
    ],
    [
      2,
      tr("服务器", "Servers"),
      serverCount,
      rails.length +
        tr(" 条轨道 · ", " rails \u00b7 ") +
        (scope?.planeCount ?? physicalPlaneCount()) +
        tr(" 个平面", " planes"),
      "/servers",
    ],
    [
      "hca",
      tr("独立 HCA", "HCAs"),
      hcas.total,
      access.length + tr(" 个接入端口", " access ports"),
      "/servers",
    ],
    [
      "link",
      tr("物理链路", "Physical links"),
      linkCount,
      scope?.extra ? tr(`含 ${scope.extra} 条额外确认的接线`, `Includes ${scope.extra} extra LLDP links`) : uplinks.length + tr(" 条上联", " uplinks"),
      "/topology",
    ],
  ];
  stats.innerHTML = summary
    .map(
      ([symbol, label, n, desc, url]) =>
        `<article><small>${icon(symbol)}${label}</small><b>${n}</b>${url ? `<a href="${url}">${desc} ↗</a>` : ""}</article>`,
    )
    .join("");
}
const pageSize = 10;
const rowHTML = (cells) =>
  `<tr>${cells.map((value) => `<td>${value}</td>`).join("")}</tr>`;
const scrollTable = (titles, rows) =>
  `<div class="tableScroll"><table><thead><tr>${titles.map((t) => `<th scope="col">${t}</th>`).join("")}</tr></thead><tbody>${rows.map(rowHTML).join("")}</tbody></table></div>`;
const table = (titles, rows) => `<gr-pages>${scrollTable(titles, rows)}</gr-pages>`;

// Static pages keep their DOM nodes so selections and expanded cells survive page changes.
customElements.define(
  "gr-pages",
  class extends HTMLElement {
    connectedCallback() {
      if (this.controls) return;
      this.body = this.querySelector("tbody") || this.firstElementChild;
      // Keep an expandable detail row on the same page as its credential.
      this.rows = Array.from(this.hasAttribute("grouped") ? this.querySelector("table").tBodies : this.body.children);
      this.filtered = this.rows;
      this.controls = document.createElement("div");
      this.controls.className = "pager";
      this.controls.setAttribute("role", "group");
      this.controls.setAttribute("aria-label", tr("列表分页", "Pagination"));
      this.controls.onclick = (e) => {
        const btn = e.target.closest("button[data-page]");
        if (!btn || btn.disabled) return;
        this.show(+btn.dataset.page);
        if (this.getBoundingClientRect().top < 0)
          this.scrollIntoView({ block: "start" });
        this.controls
          .querySelector('[aria-current="page"]')
          ?.focus({ preventScroll: true });
      };
      this.append(this.controls);
      this.show(0);
    }
    filter(query, index) {
      const text = deviceSearchText(query).trim().toLowerCase();
      const terms = text.split(/\s+/).filter(Boolean);
      // Prefer the named device over devices mentioning it as a peer.
      const exact = [],
        direct = [],
        related = [];
      this.rows.forEach((row, i) => {
        const { name, fields } = index[i];
        if (!terms.every((t) => fields.includes(t))) return;
        if (name === text) exact.push(row);
        else if (name.includes(text)) direct.push(row);
        else related.push(row);
      });
      this.filtered = [...exact, ...direct, ...related];
      this.ranked = true;
      this.show(0);
    }
    show(index) {
      const total = (this.liveRows || this.filtered).length;
      const pages = Math.ceil(total / pageSize);
      const page = Math.max(0, Math.min(index, pages - 1));
      this.page = page;
      const start = page * pageSize;
      if (this.liveRows) {
        const html = this.liveRows
          .slice(start, start + pageSize)
          .map(this.renderRow || rowHTML)
          .join("");
        if (this.lastHTML !== html) {
          this.body.innerHTML = html;
          this.lastHTML = html;
        }
      } else {
        const visible = new Set(this.filtered.slice(start, start + pageSize));
        for (const row of this.rows) row.hidden = !visible.has(row);
        if (this.ranked) this.body.prepend(...visible);
      }
      if (this.lastPage === page && this.total === total) return;
      this.lastPage = page;
      this.total = total;
      this.controls.hidden = pages <= 1;
      if (pages > 1) {
        const btn = (n, label, title) =>
          `<button type="button" data-page="${n}" aria-label="${title}" ${n < 0 || n >= pages ? "disabled" : ""} ${n === page ? 'aria-current="page"' : ""}>${label}</button>`;
        let links = "";
        for (let n = 0; n < pages; n++) {
          if (n === 0 || n === pages - 1 || Math.abs(n - page) <= 1)
            links += btn(
              n,
              n + 1,
              tr("第 " + (n + 1) + " 页", "Page " + (n + 1)),
            );
          else if (n === 1 || n === page + 2) links += "<span>…</span>";
        }
        this.controls.innerHTML = `<small aria-live="polite">${start + 1}–${Math.min(start + pageSize, total)} / ${tr("共 " + total + " 条", total + " total")}</small>
      <div class="pageLinks">${btn(page - 1, glyph("back"), tr("上一页", "Previous"))}${links}${btn(page + 1, glyph("next"), tr("下一页", "Next"))}</div>`;
      } else this.controls.replaceChildren();
      this.dispatchEvent(new Event("pagechange"));
    }
  },
);

// Keep pagination controls and the horizontal scroll position mounted across SSE frames.
function liveTable(container, titles, rows, reset = false) {
  if (!container.querySelector("gr-pages"))
    container.innerHTML = table(titles, []);
  const pages = container.querySelector("gr-pages");
  pages.liveRows = rows;
  pages.show(reset ? 0 : pages.page);
}
// Keep the physical observations outside the routing and congestion indexes.
function fabricEdges() {
  const result = new Set();
  function add(a, port, b, remote) {
    result.add(JSON.stringify([a, port, b, remote]));
    result.add(JSON.stringify([b, remote, a, port]));
  }
  for (const c of access)
    add(c.Name, netdev(c), c.Leaf, switchPort(c.Leaf, c.LeafPort));
  for (const u of uplinks)
    add(u.Leaf, switchPort(u.Leaf, u.LeafPort), u.Spine, switchPort(u.Spine, u.SpinePort));
  return result;
}

function additionalCables(devices, assets) {
  const seen = fabricEdges();
  const cables = [];
  for (const d of devices) {
    for (const n of d.Snapshot?.Neighbors || []) {
      const peer = d.LLDPPeers?.[n.Local];
      if (!peer || peer.Conflict || !assets.has(peer.Name) || peer.Name === d.Name || !n.Local || !n.Port) continue;
      const other = assets.get(peer.Name);
      // Keep the reporter first on one-way links. Only reciprocal links have a second report.
      const server = d.Driver.startsWith("linux");
      if (peer.Reciprocal && (server !== other.Driver.startsWith("linux") ? server : d.Name > other.Name)) continue;
      const key = JSON.stringify([d.Name, n.Local, peer.Name, n.Port]);
      if (seen.has(key)) continue;
      seen.add(key);
      cables.push([{ name: d.Name, port: n.Local }, { name: peer.Name, port: n.Port }, !peer.Reciprocal]);
    }
  }
  const order = new Intl.Collator(undefined, { numeric: true });
  return cables.sort(([a,b], [c,d]) => order.compare(a.name, c.name) ||
    order.compare(b.name, d.name) || order.compare(a.port, c.port));
}

// Display only. Unclassified LLDP links have no routing plane or rail.
const defaultPlaneLabel = "default pannel";
function planeColor(plane) {
  if (plane === null) return "#a5c9ff";
  if (plane === "A") return "#3fd8b0";
  if (plane === "B") return "#bb9aff";
  return ["#69bcff", "#f6b94c", "#fd9aa1", "#83d5da"][planes.indexOf(plane) % 4];
}

// Keep the key outside the transformed drawing so it stays readable at any zoom.
function planeLegend(entries) {
  return [...entries].map(([plane, detail]) => {
    const label = plane === null ? defaultPlaneLabel : tr("平面 ", "Plane ") + plane;
    return `<span style="--plane-color:${planeColor(plane?.match(/-P([AB])$/)?.[1] || plane)}">${esc(label)}${detail ? `<small>· ${esc(detail)}</small>` : ""}</span>`;
  }).join("");
}
const oneWayColor = "#facc15", verifiedColor = "#49daba";
const lldpType = oneWay => oneWay ? tr("单向 LLDP", "One-way LLDP") : "LLDP";

// Management targets may be hostnames, IPv4:port or [IPv6]:port.
function managementIP(device) {
  const target = device?.Target || "";
  const v4 = /^(\d{1,3}(?:\.\d{1,3}){3})(?::\d+)?$/.exec(target);
  if (v4) return v4[1].split(".").every(part => Number(part) <= 255) ? v4[1] : "";
  const host = /^\[([^\]]+)\](?::\d+)?$/.exec(target)?.[1] || target;
  return host.includes(":") && URL.canParse("http://[" + host + "]") ? host : "";
}

function spatialModel(d) {
  return d?.Snapshot?.ProductModel || (d?.Driver && !d.Driver.startsWith("linux") ? switchModel(d.Driver) : "");
}

function spatialDescription(d) {
  if (!d) return "";
  const hostname = d.Hostname && d.Hostname.toLowerCase() !== d.Name.toLowerCase() ? d.Hostname : "";
  return [hostname,spatialModel(d)].filter(Boolean).join(" · ");
}

function switchCaption(d) {
  if (!d?.Driver || d.Driver.startsWith("linux")) return "";
  const hostname = d.Hostname && d.Hostname.toLowerCase() !== d.Name.toLowerCase() ? d.Hostname : "";
  return [hostname, switchModel(d.Driver)].filter(Boolean).join(" · ");
}

// Match the role hints used by the LLDP diagram without assigning a plane
// or inventing links for devices outside the inferred fabric.
function displaySwitchRole(name) {
  return byName.get(name)?.Role || /^(core|spine|leaf)(?:[-_]|$)/i.exec(name)?.[1].toLowerCase() || "switch";
}

// Use full physical adjacency so selecting one rail doesn't regroup hosts.
// Multiple ports on the same Leaf still count as one neighbor.
function topologyNodeGroups(hosts, observed, assets, environment) {
  const peers = new Map(hosts.map(h => [h.Name, new Set(h.Connections.map(c => c.Leaf))]));
  for (const [a,b] of observed) {
    for (const [end,other] of [[a,b],[b,a]]) {
      if (!assets.get(end.name)?.Driver.startsWith("linux") || assets.get(other.name)?.Driver.startsWith("linux")) continue;
      if (!peers.has(end.name)) peers.set(end.name, new Set());
      peers.get(end.name).add(other.name);
    }
  }
  const grouped = new Map(), membership = new Map();
  for (const [name, leaves] of peers) {
    if (!leaves.size) continue;
    const key = JSON.stringify([environment.get(name), [...leaves].sort()]);
    if (!grouped.has(key)) grouped.set(key, []);
    grouped.get(key).push(name);
  }
  const groups = [];
  for (const [key,names] of grouped) {
    if (names.length < 2) continue;
    names.sort((a,b) => a.localeCompare(b, undefined, {numeric:true}));
    const first = names[0], last = names.at(-1);
    const m = first.match(/^(.*?)(\d+)$/);
    const consecutive = m && names.every((name,i) =>
      name === m[1]+String(Number(m[2])+i).padStart(m[2].length,"0"));
    const label = consecutive ? first+"–"+last.slice(m[1].length) : first+tr(" 等"," et al.");
    const group = {id:groups.length, key, names, label};
    groups.push(group);
    for (const name of names) membership.set(name,group);
  }
  return {groups, membership};
}

function pendingBadge(x, y) {
  return `<g data-wiring="pending" transform="translate(${x} ${y})" aria-hidden="true">
    <circle r="9" fill="#ffce73"/><path d="M0 -5V0L4 2" fill="none" stroke="#30220c" stroke-width="2" stroke-linecap="round"/>
  </g>`;
}

// Give each device one box with ports facing its neighbors.
function observedMap(cables, pending, assets, focus, port, vertical, stretch, nodeGroups) {
  const boxes = new Map();
  const tiers = [[], [], [], []];
  function box(name, status) {
    const group = nodeGroups.get(name);
    const folded = group && !group.open;
    const key = folded ? group : name;
    if (boxes.has(key)) return boxes.get(key);
    const asset = assets.get(name);
    const server = status ? status.kind === "server" : asset.Driver.startsWith("linux");
    const role = displaySwitchRole(name);
    const rank = server ? 3 : role === "core" ? 0 : role === "spine" ? 1 : 2;
    const details = folded ? [group.names.length + " Node"] : [switchCaption(asset), managementIP(asset)].filter(Boolean);
    const item = { name, server, rank, details, status, ports: [[], []], summary:folded ? group : null };
    boxes.set(key, item);
    tiers[rank].push(item);
    return item;
  }
  function attach(end, peer) {
    const device = box(end.name), pin = { ...end };
    device.ports[device.rank < box(peer.name).rank ? 1 : 0].push(pin);
    return pin;
  }
  const links = cables.map(([a,b,oneWay]) => [attach(a,b), attach(b,a), oneWay]);
  for (const [name, status] of pending) box(name, status);
  const layers = tiers.filter(layer => layer.length);
  const twoLines = layers.some(layer => layer.some(item => item.details.length > 1));
  const gap = 16, depth = vertical ? 320 : twoLines ? 114 : 96;
  const lengths = layers.map(layer => {
    let length = -gap;
    for (const item of layer) {
      const lanes = item.summary ? 1 : Math.max(...item.ports.map(side => side.length));
      item.header = vertical ? 30 + item.details.length * 18 : 0;
      item.size = vertical ? item.header + 6 + lanes * 24 :
        Math.max(item.server ? 156 : 244, 8 + lanes * 116, ...item.details.map(s => 20 + Math.min(s.length,40)*7.5));
      length += gap + item.size;
    }
    return length;
  });
  const span = Math.max(vertical ? 100 : 1152, ...lengths);
  const inset = layers[0].some(item => item.ports[0].length) ? 60 : 24;
  const across = Math.max(vertical ? 1200 : 0, inset + depth * layers.length + (layers.length-1)*96 + 24);
  const stride = (across - inset - depth - 24) / Math.max(1, layers.length - 1);
  const point = (along, cross) => vertical ? [cross, along] : [along, cross];
  const [width, height] = point(span+48, across * stretch);
  const url = (name, p) => '/topology?device=' + encodeURIComponent(name) +
    (p ? '&amp;port=' + encodeURIComponent(p) : '');
  const text = (x,y,value,size,color,anchor="middle") =>
    `<text x="${x}" y="${y}" text-anchor="${anchor}" fill="${color}" style="font-size:${size}px">${esc(value)}</text>`;
  let nodes = "", wires = "";
  layers.forEach((layer, i) => {
    const center = vertical && layers.length === 1 ? across/2 : inset + i*stride + depth/2;
    const cross = center * stretch - depth/2;
    const spare = (span - lengths[i]) / layer.length;
    let start = 24 + spare/2;
    for (const {name, server, details, header, ports, size, summary, status} of layer) {
      const [x,y] = point(start,cross);
      const [w,h] = point(size,depth);
      const color = planeColor(null);
      const count = ports[0].length + ports[1].length;
      const label = summary ? summary.label : deviceLabel(name), max = Math.floor((w-(vertical ? 100 : 16)) / 9);
      const limit = Math.floor((w-20)/7.5);
      const tx = vertical ? x+10 : x+w/2, ty = y+(vertical ? 21 : h/2+5-details.length*9);
      const align = vertical ? "start" : "middle";
      const group = nodeGroups.get(name);
      nodes += `<a data-kind="${server ? "server" : "switch"}"${group ? ' data-node-start="'+group.id+'"' : ""}${summary ? ' data-node-group="'+summary.id+'"' : ""} href="${url(name)}"${name === focus && !port ? ' data-focus="true"' : ""}><title>${esc([label,...details,status?.hint].filter(Boolean).join(" · "))}</title>
        <rect x="${x}" y="${y}" width="${w}" height="${h}" rx="8" fill="${name === focus ? "#173a50" : "#12202e"}" stroke="${color}"/>
        ${text(tx,ty,label.length > max ? label.slice(0,max-2)+"…]" : label,14,color,align)}
        ${details.map((s,i) => text(tx,ty+18*(i+1),s.length > limit ? "…"+s.slice(1-limit) : s,12,"#b8cde2",align)).join("")}
        ${vertical && count ? text(x+w-10,y+21,tr(count+" 个接口",count+" ports"),13,"#a3b9d1","end") : ""}
        ${status ? pendingBadge(x+w-6,y) : ""}</a>`;
      ports.forEach((side,k) => side.forEach((end,j) => {
        end.along = start + header + (j+.5)*(size-header)/side.length;
        end.cross = cross + k*depth;
        end.layer = i;
        if (summary) return;
        const half = vertical ? (ports[1-k].length ? 70 : w/2-8) : 56;
        const [tx,ty] = point(end.along,end.cross + (k ? -1 : 1)*(vertical ? half+8 : 19));
        const active = name === focus && port === end.port;
        const limit = Math.floor((half*2-8)/8.5);
        const short = end.port.length <= limit ? end.port : end.port
          .replace(/^Ten-GigabitEthernet/i, "XGE").replace(/^GigabitEthernet/i, "GE");
        const href = server ? interfaceHref(assets.get(name), end.port) : url(name,end.port);
        nodes += `<a href="${href}"${active ? ' data-focus="true"' : ""}><title>${esc(endpointLabel(name,end.port))}</title>
          <rect x="${tx-half}" y="${ty-10}" width="${half*2}" height="20" rx="4" fill="${active ? "#285275" : "#1b3146"}"/>
          ${text(tx,ty+5,short.length > limit ? "…"+short.slice(1-limit) : short,14,"#edf5ff")}</a>`;
      }));
      start += size + gap + spare;
    }
  });
  for (const [a,b,oneWay] of links) {
    const hot = [a,b].some(e => e.name === focus && (!port || e.port === port));
    const mid = a.layer === b.layer ? a.cross-60 : (a.cross+b.cross)/2;
    let path = `M${point(a.along,a.cross)} C${point(a.along,mid)} ${point(b.along,mid)} ${point(b.along,b.cross)}`;
    if (Math.abs(a.layer-b.layer) > 1) {
      // Bypass intervening boxes via the outer margin.
      const bend = Math.sign(b.layer-a.layer)*36;
      path = `M${point(a.along,a.cross)} L${point(a.along,a.cross+bend)} ${point(span+36,a.cross+bend)} ${point(span+36,b.cross-bend)} ${point(b.along,b.cross-bend)} ${point(b.along,b.cross)}`;
    }
    const caption = (oneWay ? lldpType(true)+" · " : "") + endpointLabel(a.name,a.port) +
      (oneWay ? " → " : " ↔ ") + endpointLabel(b.name,b.port);
    wires += `<a href="${url(a.name,a.port)}"><title>${esc(caption)}</title>
      <path class="cable observed${oneWay ? " oneWay" : ""}" d="${path}" fill="none" stroke="${oneWay ? oneWayColor : verifiedColor}" stroke-width="${hot ? 3 : 2}" stroke-opacity="${hot ? 1 : focus ? .18 : .75}"/></a>`;
  }
  return `<svg class="observedMap" data-width="${width}" viewBox="0 0 ${width} ${height}">${wires}${nodes}</svg>`;
}

// Show a single key for the visible maps, independent of pan and zoom.
function topologyLegend(detail) {
  const sample = (color, label) =>
    `<span class="linkLegend"><svg width="32" height="12" aria-hidden="true"><line x1="2" x2="30" y1="6" y2="6" stroke="${color}" stroke-width="4" stroke-linecap="round"/></svg>${label}</span>`;
  const oneWay = detail.querySelector(".cable.observed.oneWay");
  const verified = detail.querySelector(".cable.observed:not(.oneWay)");
  return (oneWay ? sample(oneWayColor, lldpType(true)) : "") +
    (verified ? sample(verifiedColor, tr("双向确认","Verified both ways")) : "");
}

function topologyNodes(devices) {
  const isolated = new Map();
  const linked = new Set(access.map((c) => c.Name));
  for (const [name, ports] of connections)
    if (ports.length) linked.add(name);
  const assets = new Map(devices.map((d) => [d.Name, d]));
  const observed = additionalCables(devices, assets);
  const extra = new Set(observed.flatMap(([a,b]) => [a.name, b.name]));
  const names = new Set([...byName.keys(), ...hosts.map((h) => h.Name), ...assets.keys()]);
  for (const name of names) {
    if (linked.has(name) || extra.has(name)) continue;
    const d = assets.get(name);
    const sw = byName.has(name) || (d && !d.Driver.startsWith("linux"));
    const reason = !discovered
      ? tr("无规划接线", "No planned link")
      : !d?.Snapshot
        ? tr("未扫描", "Not scanned")
        : !d.Snapshot.Neighbors?.length
          ? tr("未发现邻居", "No neighbors reported")
          : tr("接线待确认", "Unverified links");
    const url = sw ? "/switches" : "/servers";
    const type = sw ? tr("交换机", "Switch") : tr("服务器", "Server");
    isolated.set(name, {
      hint: [d?.Environment, tr("待接线","Awaiting wiring"), type, reason].filter(Boolean).join(" · "),
      kind: sw ? "switch" : "server",
      type,
      reason,
      href: url + (d ? "?id=" + d.ID : "?plan=" + encodeURIComponent(name)),
    });
  }
  return { isolated, names: [...names], assets, observed, extra, linked };
}

// Reserve cabled ports even when a link is down. A standalone Leaf may
// have verified HCA peers but no entry in the planned Spine fabric.
function accessCapacity(devices, planned) {
  const deployed = {cores: 0, spines: 0, leaves: 0, servers: 0, hcas: 0};
  const reserved = new Map(), standalone = new Set();
  function reserve(name, port) {
    if (!reserved.has(name)) reserved.set(name, new Set());
    reserved.get(name).add(port);
  }
  for (const [name, links] of connections)
    for (const [port] of links) reserve(name, switchPort(name, port));
  for (const d of devices) {
    const host = d.Driver.startsWith("linux");
    const physical = host && capacity.observed(d.Snapshot, true).items;
    const hca = host && new Set(physical.flatMap(c => c.ports.map(p => p.name)));
    if (host && d.Snapshot && !d.Snapshot.BeforeJoin && d.ConnectionStatus !== "pending") {
      deployed.servers++;
      deployed.hcas += physical.length;
    }
    for (const n of d.Snapshot?.Neighbors || []) {
      if (!host) reserve(d.Name, n.Local);
      const peer = d.LLDPPeers?.[n.Local];
      if (!peer?.Name || peer.Conflict) continue;
      reserve(peer.Name, n.Port);
      if (peer.Reciprocal && hca && hca.has(n.Local)) standalone.add(peer.Name);
    }
  }
  const free = new Map(), sizes = new Map(), leafPorts = [];
  for (const d of planned ? switches : devices) {
    if (!planned && (d.Driver.startsWith("linux") || nonFabricDevice(d))) continue;
    const sw = byName.get(d.Name);
    const leaf = sw?.Role === "leaf" || (!sw && standalone.has(d.Name));
    // A full switch or a failed rescan still belongs to the deployment.
    if (!planned && d.Snapshot) {
      if (leaf) deployed.leaves++;
      if (sw?.Role === "spine") deployed.spines++;
      if (sw?.Role === "core") deployed.cores++;
    }
    const ports = d.Snapshot?.Interfaces;
    if (!planned && (!ports?.length || d.Sync?.Failed)) continue;
    const count = planned ? d.Ports - connections.get(d.Name).length
      : ports.filter(p => capacity.state(p.State) === "free" && !reserved.get(d.Name)?.has(p.Name)).length;
    free.set(d.Name, count);
    sizes.set(d.Name, planned ? d.Ports : ports.length);
    if (leaf) leafPorts.push(count);
  }

  // A new Leaf consumes links on every Spine in its group. Never sum
  // individual Spine capacities, or treat Spine-to-Core links as downlinks.
  const bundles = new Map();
  for (const u of uplinks) {
    if (byName.get(u.Leaf).Role !== "leaf" || byName.get(u.Spine).Role !== "spine") continue;
    if (!bundles.has(u.Leaf)) bundles.set(u.Leaf, new Map());
    const counts = bundles.get(u.Leaf);
    counts.set(u.Spine, (counts.get(u.Spine) || 0) + 1);
  }
  const groups = new Map(), owners = new Map();
  for (const [name, counts] of bundles) {
    const keys = [...counts.keys()].sort();
    const id = JSON.stringify(keys);
    if (!groups.has(id)) groups.set(id, { spines: [], ports: Infinity, valid: true });
    const group = groups.get(id);
    for (const spine of keys) {
      const other = owners.get(spine);
      if (other && other !== group) other.valid = group.valid = false;
      owners.set(spine, group);
    }
    if (!sizes.has(name)) continue;
    group.ports = Math.min(group.ports, sizes.get(name));
    if (!group.spines.length)
      group.spines = keys.map(spine => ({name: spine, free: free.get(spine), links: counts.get(spine)}));
    if (group.spines.some(s => s.links !== counts.get(s.name) || s.free == null)) group.valid = false;
  }
  const expansions = [];
  for (const g of groups.values()) {
    if (!g.valid || !g.spines.length) continue;
    const leaves = Math.min(...g.spines.map(s => Math.floor(s.free / s.links)));
    const down = g.ports - g.spines.reduce((n,s) => n + s.links, 0);
    if (down >= 0) expansions.push({spines: g.spines, leaves, down});
  }
  return {deployed, leafPorts, expansions, incomplete: expansions.length !== groups.size};
}

function mountAccessCapacity(panel, devices, planned, plannedServers) {
  const {deployed, leafPorts, expansions, incomplete} = accessCapacity(devices, planned);
  function perDevice(items, zh, en) {
    const stats = hcas.summary(items);
    return stats ? tr("每台" + zh + stats.each + " 张 HCA", stats.each + " HCAs " + en) : "";
  }
  const metrics = planned ? [
    ...(cores ? [[tr("规划 Core", "Planned Cores"), cores,
      perDevice(switches.filter(s => s.Role === "core"), "覆盖 ", "downstream per Core")]] : []),
    [tr("规划 Spine", "Planned Spines"), switches.length - leaves - cores,
      perDevice(switches.filter(s => s.Role === "spine"), "覆盖 ", "downstream per Spine")],
    [tr("规划 Leaf", "Planned Leaves"), leaves,
      perDevice(switches.filter(s => s.Role === "leaf"), "直连 ", "directly per Leaf")],
  ] : [
    ...(deployed.cores ? [[tr("已部署 Core", "Deployed Cores"), deployed.cores]] : []),
    [tr("已部署 Spine", "Deployed Spines"), deployed.spines],
    [tr("已部署 Leaf", "Deployed Leaves"), deployed.leaves],
  ];
  metrics.push(...(plannedServers ? [
    [tr("规划服务器", "Planned servers"), hosts.length, perDevice(hosts, " ", "per server")],
    [tr("规划 HCA", "Planned HCAs"), hcas.total, hcas.total &&
      tr(`${access.length} 个接入口 · 每卡接 ${hcas.portsPerCard} 口`,
        `${access.length} ports · ${hcas.portsPerCard} connected per HCA`)],
  ] : [
    [tr("已部署服务器", "Deployed servers"), deployed.servers],
    [tr("已部署 HCA", "Deployed HCAs"), deployed.hcas],
  ]));
  const numbers = entries => entries.map(([label, value, detail]) =>
    `<div>${label}<strong>${value}</strong>${detail ? "<small>"+detail+"</small>" : ""}</div>`).join("");
  panel.innerHTML = `<div class="accessNumbers capacityMetrics">${numbers(metrics)}</div>`;
  if (!leafPorts.length) return;
  const leafCount = expansions.reduce((n,g) => n + g.leaves, 0);
  panel.insertAdjacentHTML("beforeend", `<details><summary>${icon("ports")}${tr("查看扩容估算", "Expansion estimates")}</summary>
    <div class="expansionNumbers capacityMetrics" aria-live="polite"></div>
    <div class="accessOptions"><label>${tr("每张 HCA 占用", "Ports per HCA")}
      <select><option value="1">${tr("1 个端口", "1 port")}</option><option value="2">${tr("2 个端口", "2 ports")}</option></select></label>
      <small>${planned ? tr("按规划余量估算", "Estimated from the plan") : tr("按最近扫描的空闲端口估算，扣除已知接线", "Free ports from successful scans, excluding known cables")}
      ${incomplete ? tr(" · 上联不一致或数据不全的组未计入扩容", " · Incomplete or inconsistent groups excluded")
        : !expansions.length ? tr(" · 未识别到 Spine 上联", " · No Spine uplinks identified") : ""}</small></div>
    ${expansions.length ? `
      <p>${tr("新增 Leaf 沿用同组最小端口规格和现有上联方式。每组以余量最小的 Spine 为准，新 Leaf 扣除上联后其余端口均用于 HCA。", "Each new Leaf uses the smallest port count and the same uplinks in its group. The most constrained Spine sets the limit. Remaining Leaf ports serve HCAs.")}</p>
      <div class="spineCapacity"></div>` : ""}</details>`);
  const selector = panel.querySelector("select");
  function update() {
    const cards = ports => Math.floor(ports / Number(selector.value));
    const current = leafPorts.reduce((n,p) => n + cards(p), 0);
    const extra = expansions.reduce((n,g) => n + g.leaves * cards(g.down), 0);
    const estimates = [
      [tr("现有 Leaf 可接入 HCA", "HCAs on existing Leaves"), current],
      [tr("Spine 可再接入 Leaf", "Additional Leaves"), expansions.length ? leafCount : "—"],
      [tr("新增 Leaf 可扩展 HCA", "HCAs on new Leaves"), expansions.length ? extra : "—"],
      [tr("扩容后共可再接入 HCA", "Total additional HCAs"), expansions.length ? current + extra : "—"],
    ];
    panel.querySelector(".expansionNumbers").innerHTML = numbers(estimates);
    if (!expansions.length) return;
    panel.querySelector(".spineCapacity").innerHTML = table(
      english ? ["Spine", "Free ports", "Links per Leaf", "Leaf slots", "Group limit", "HCAs per new Leaf"]
        : ["Spine", "可用端口", "每台 Leaf 占用", "单机可接 Leaf", "同组可接 Leaf", "每台新 Leaf 可接 HCA"],
      expansions.flatMap(g => g.spines.map(s => [deviceHTML(s.name), s.free, s.links,
        Math.floor(s.free / s.links), g.leaves, cards(g.down)])));
  }
  selector.onchange = update;
  update();
}

// Keep scan totals independent of plane assignment and planned cabling.
function mountSwitchPortOverview(panel, devices, planned) {
  const rows = (planned ? switches : devices).map(d => {
    const { total, used, free, unknown } = planned
      ? capacity.plannedSwitch(d, connections.get(d.Name))
      : capacity.observed(d.Snapshot, false);
    return total ? { d, total, used, free, unknown, ratio: used / total } : { d, ratio: -1 };
  });
  const reported = rows.filter(r => r.total);
  const sum = key => reported.reduce((n, r) => n + r[key], 0);
  const total = sum("total");
  const percent = (used, count) => count ? Number((100 * used / count).toFixed(1)) + "%" : "—";
  const note = !rows.length ? tr("当前环境暂无交换机。", "No switches in this environment.") : planned
    ? tr("按规划接线统计，尚无接入的交换机。", "Based on planned cabling. No switches enrolled.")
    : tr(`最近成功扫描 · ${reported.length} / ${rows.length} 台交换机有端口数据，链路在线计为已使用。`,
         `Last successful scan · ${reported.length} of ${rows.length} switches reported ports. Link up counts as used.`);
  const labels = [tr("已使用", "Used"), tr("空闲", "Free"), tr("未知", "Unknown")];
  const counts = [sum("used"), sum("free"), sum("unknown")];
  const detail = rows.sort((a,b) => b.ratio - a.ratio || a.d.Name.localeCompare(b.d.Name))
    .map(({d, total, used, free, unknown}) => {
      const target = planned ? "plan=" + encodeURIComponent(d.Name) : "id=" + d.ID + (total ? "&amp;tab=ports" : "");
      const status = d.Sync?.Failed
        ? tr("最近扫描失败", "Last scan failed")
        : !total ? tr("无端口数据", "No port data") : "";
      return [
        `<a href="/switches?${target}">${deviceHTML(d.Name)}</a>${status ? `<small>${status}</small>` : ""}`,
        total || "—", used ?? "—", free ?? "—", unknown ?? "—", percent(used, total),
      ];
    });
  panel.innerHTML = `<div class="row"><h2>${icon("ports")}${tr("交换机端口使用情况", "Switch port usage")}${panelNote(note)}</h2>
      <a href="/switches">${tr("查看交换机", "View switches")} ↗</a></div>
    ${!rows.length ? "" : total ? `<div class="row">
      <div class="portLegend">${counts.map((n,i) => `<span>${labels[i]} <b>${n}</b></span>`).join("")}</div>
      <div class="portTotals">${tr("端口总数", "Total ports")} <b>${total}</b> · ${tr("使用率", "Usage")} <strong>${percent(counts[0], total)}</strong></div>
    </div>
    <div class="portBar" aria-hidden="true">${counts.map(n => `<i style="flex:${n}"></i>`).join("")}</div>`
      : `<small>${tr("暂无端口数据，请扫描交换机。", "Scan switches to collect port data.")}</small>`}
    ${rows.length ? `<div class="liveSearch switchPortSearch">
      <label>${icon("search")}<input type="search" autocomplete="off" aria-label="${tr("搜索交换机", "Search switches")}"
        placeholder="${tr("搜索交换机名称、IP、角色或平面", "Search name, IP, role or plane")}"></label>
      <details><summary>${icon("list")}${tr("按交换机查看", "View by switch")} · <span aria-live="polite">${rows.length}</span></summary>
        <small hidden role="status">${tr("没有匹配的交换机", "No matching switches")}</small>
        ${table([tr("交换机", "Switch"), tr("端口总数", "Total ports"), ...labels, tr("使用率", "Usage")], detail)}
      </details>
    </div>` : ""}`;
  if (!rows.length) return;
  const input = panel.querySelector("input");
  const list = panel.querySelector("details");
  const pages = list.querySelector("gr-pages");
  const index = rows.map(({d}) => {
    const sw = planned ? d : byName.get(d.Name);
    const plane = sw?.Pod && sw.Plane ? podPlaneName(sw.Pod, sw.Plane) : sw?.Plane;
    const fields = [d.Name, d.Hostname, d.Target, sw?.Role, sw?.Pod, plane].join(" ").toLowerCase();
    return {name:d.Name.toLowerCase(), fields};
  });
  input.oninput = () => {
    const query = input.value.trim();
    pages.filter(query, index);
    list.open = true;
    list.querySelector("summary span").textContent = query ? pages.total + " / " + rows.length : rows.length;
    pages.hidden = !pages.total;
    list.querySelector("[role=status]").hidden = !!pages.total;
  };
}

// Capacity is based on classified fabric links. Additional reciprocal LLDP
// links count in the overview but may have no plane or known port capacity.
function renderResources(content) {
  if (!switches.length) {
    content.innerHTML = `<a href="/topology">${tr("查看拓扑接线", "View topology links")} ↗</a>`;
    return;
  }
  const percent = (used, total) => total ? Math.round(100 * used / total) + "%" : "—";
  const ranked = switches.map(sw => {
    const used = connections.get(sw.Name).length;
    return {sw, used, ratio: sw.Ports ? used / sw.Ports : 0};
  }).sort((a,b) => b.ratio - a.ratio || b.used - a.used || a.sw.Name.localeCompare(b.sw.Name));
  const allocation = [...new Set(switches.map(s => s.Plane))].sort().map(p => {
    const group = ranked.filter(({sw}) => sw.Plane === p);
    const total = group.reduce((sum, {sw}) => sum + sw.Ports, 0);
    const used = group.reduce((sum, row) => sum + row.used, 0);
    const n = access.filter(c => c.Plane === p).length;
    const upPorts = used - n;
    return `<div class="planeAllocation">
      <div class="row"><div class="actions">${badge(p)}${tr(`${group.length} 台交换机`, `${group.length} switches`)}</div>
      <strong>${used} / ${total}　${percent(used, total)}</strong></div>
      <div class="portBar" aria-hidden="true"><i style="width:${100*n/(total || 1)}%"></i><i style="width:${100*upPorts/(total || 1)}%"></i></div>
      <div class="portLegend"><span>${tr("接入", "Access")} ${n}</span><span>${tr("互联端口", "Inter-switch ports")} ${upPorts}</span><span>${tr("剩余", "Free")} ${Math.max(0,total-used)}</span></div>
    </div>`;
  }).join("");
  content.classList.add("resources");
  content.innerHTML = `<div class="row"><h2>${icon("topology")}${tr("网络资源", "Network resources")}</h2>
    <a href="/topology">${tr("查看拓扑接线", "View topology links")} ↗</a></div>
    <div class="panel"><h2>${icon("ports")}${tr("平面端口分配", "Ports by plane")}
      ${panelNote(tr("仅统计已划分平面的接线，每条上联占用两个端口。", "Only links assigned to a plane are counted. Each uplink uses two ports."))}</h2>${allocation}</div>
    <div class="panel"><div class="row"><h2>${icon("chart")}${tr("交换机接线占用", "Ports used by fabric links")}
      ${panelNote(tr("按占用率从高到低排列，选择交换机查看接线。", "Highest usage first. Select a switch to view its links."))}</h2>
      ${planes.length > 1 ? `<select id="usagePlane" aria-label="${tr("筛选平面", "Filter by plane")}">
        <option value="">${tr("全部平面", "All planes")}</option>
        ${planes.map(p => `<option value="${esc(p)}">${tr("平面 ", "Plane ")}${esc(p)}</option>`).join("")}</select>` : ""}
    </div><div class="switchUsage"></div></div>`;
  const filter = $("#usagePlane");
  function show() {
    const list = $(".switchUsage");
    list.innerHTML = ranked.filter(({sw}) => !filter?.value || sw.Plane === filter.value)
      .map(({sw, used, ratio}) => `<a href="/topology?device=${encodeURIComponent(sw.Name)}" title="${esc(deviceLabel(sw.Name))}">
        ${badge(sw.Plane)}${deviceHTML(sw.Name)}
        <div class="portBar" aria-hidden="true"><i style="width:${Math.min(100, 100*ratio)}%"></i></div>
        <small>${used} / ${sw.Ports}</small><strong>${percent(used,sw.Ports)}</strong>${icon("next")}</a>`).join("");
    list.scrollTop = 0;
  }
  if (filter) filter.onchange = show;
  show();
}

const rocePrioritySpec = tr(
  "GoRoCE 规范 · 默认 DSCP 映射固定为 RDMA 26 → UP 3、CNP 48 → UP 6，不支持自定义。",
  "GoRoCE specification · Fixed DSCP mappings for RDMA (26 → UP 3) and CNP (48 → UP 6).",
);
function rocePriorityOverview() {
  const hca = `<svg class="roceHCA" viewBox="0 0 128 64" aria-hidden="true" fill="none" stroke="currentColor" stroke-width="1.5">
    <rect x="9" y="8" width="113" height="43" rx="4" fill="var(--selected)"/>
    <path d="M26 51v7h18v-7m5 0v7h50v-7M14 15H3v12h11zm0 17H3v12h11z"/>
    <path d="M31 54h9m14 0h41" stroke-dasharray="2 2" stroke-width="4"/>
    <path d="M19 21h15l8 6h9m-32 11h15l8-6h9m28-9h7l6-6h18m-31 13h31m-31 7h7l6 6h18" opacity=".6"/>
    <rect x="51" y="16" width="28" height="27" rx="3" fill="var(--inset)"/>
    <path d="M57 21v17m5-17v17m6-17v17m5-17v17"/>
    <circle class="roceJack" cx="3" cy="21" r="2.5" fill="currentColor"/>
    <circle class="roceJack" cx="3" cy="38" r="2.5" fill="currentColor"/>
  </svg>`;
  const queues = Array.from({length: 8}, (_, q) => {
    const label = q === 3 ? "RDMA →" : q === 6 ? "← CNP" : "";
    return `<li data-queue="${q}"><span>Q${q}</span>${label}</li>`;
  }).join("");
  return `<div class="panel roceOverview">
    <h2>${icon("reverse")}${tr("RoCEv2 优先级与拥塞反馈", "RoCEv2 priorities and congestion feedback")}
      ${panelNote(rocePrioritySpec)}</h2>
    <div class="roceFlow">
      <div class="roceHost sender">
        <strong>${tr("发送端 A", "Sender A")} · HCA</strong>
        ${hca}
        <b>${tr("RP 反应点", "RP · Reaction point")} · UP 3</b>
        <span>${tr("收到 CNP 后，降低对应流的发送速率。", "On receiving a CNP, A slows the affected RDMA flow.")}</span>
        <div class="roceData">
          <span>${tr("RDMA 数据", "RDMA data")} · A → B</span>
          <span>DSCP 26 → UP 3 → Q3</span>
        </div>
      </div>
      <div class="roceSwitch">
        <strong>${icon(1)}${tr("交换机", "Switch")}<small>${tr("8 个优先级队列示例", "8 priority queues · example")}</small></strong>
        <div class="roceQueues">
          <ol aria-label="${tr("优先级队列", "Priority queues")}">${queues}</ol>
          <small>${tr("Q3 拥塞时，交换机将 RDMA 数据包的 ECN 标为 CE。", "When Q3 is congested, the switch marks RDMA packets with ECN CE.")}</small>
        </div>
      </div>
      <div class="roceHost receiver">
        <strong>${tr("接收端 B", "Receiver B")} · HCA</strong>
        ${hca}
        <b>${tr("NP 通知点", "NP · Notification point")} · UP 3</b>
        <span>${tr("收到 CE 标记后，向 A 发回 CNP。", "On receiving CE-marked data, B sends a CNP back to A.")}</span>
        <div class="roceFeedback">
          <span>${tr("CNP 拥塞通知", "CNP feedback")} · A ← B</span>
          <span>DSCP 48 → UP 6 → Q6</span>
        </div>
      </div>
      <svg class="roceCables" aria-hidden="true">
        <defs><marker id="rocePlug" markerWidth="8" markerHeight="8" refX="4" refY="4" markerUnits="userSpaceOnUse">
          <circle cx="4" cy="4" r="3" fill="var(--selected)" stroke="currentColor" stroke-width="2"/>
        </marker></defs>
        <path/><path/><path/><path/>
      </svg>
    </div>
    <small>${tr("NP 和 RP 都按 RDMA 数据的 UP 3 启用。图中以 Q3 转发 RDMA 数据、Q6 转发 CNP 为例。实际队列映射请在设备的「无损参数」中核对。",
      "NP and RP follow the RDMA data priority (UP 3). This example uses Q3 for RDMA data and Q6 for CNPs. Verify queue mappings in the device’s Lossless settings.")}</small>
  </div>`;
}

function connectRoceHCAs(signal) {
  const cables = $(".roceCables");
  const jacks = [...document.querySelectorAll(".roceFlow .roceJack")];
  const queues = $(".roceQueues");
  const observer = new ResizeObserver(() => {
    const origin = cables.getBoundingClientRect();
    const box = queues.getBoundingClientRect();
    cables.querySelectorAll("path").forEach((path, i) => {
      const jack = jacks[i].getBoundingClientRect();
      const receiver = jacks[i].closest(".receiver") !== null;
      const x = jack.left + jack.width / 2 - origin.left;
      const y = jack.top + jack.height / 2 - origin.top;
      if (jack.top >= box.top && jack.bottom <= box.bottom) {
        path.setAttribute("d", `M${x} ${y}H${(receiver ? box.right : box.left) - origin.left}`);
      } else {
        // Route the port farthest from the switch around the other cable.
        const outer = receiver ? i % 2 === 1 : i % 2 === 0;
        const lane = outer ? 5 : 15;
        const offset = outer ? 38 : 22;
        const end = (receiver ? box.bottom - offset : box.top + offset) - origin.top;
        const bend = receiver ? -6 : 6;
        path.setAttribute("d", `M${x} ${y}H${lane+6}q-6 0 -6 ${bend}V${end-bend}q0 ${bend} 6 ${bend}H${box.left-origin.left}`);
      }
    });
  });
  observer.observe(cables);
  observer.observe(queues);
  signal.addEventListener("abort", () => observer.disconnect(), { once: true });
}

function renderDashboard(signal, traceEvent, devices, environments = [], selectedEnv) {
  path = location.pathname;
  indexFabric();
  const topology = topologyNodes(devices);
  let members = selectedEnv && new Set(selectedEnv.Members);
  const inScope = name => !members || members.has(name);
  const shown = topology.names.filter(inScope);
  let scope;
  if (selectedEnv || topology.observed.length || discovered) {
    const { assets, observed } = topology;
    const switchCount = shown.filter(name => byName.has(name) ||
      (assets.has(name) && !assets.get(name).Driver.startsWith("linux"))).length;
    const extra = observed.filter(([a,b]) => inScope(a.name) && inScope(b.name)).length;
    const links = access.filter(c => inScope(c.Name) && inScope(c.Leaf)).length +
      uplinks.filter(u => inScope(u.Leaf) && inScope(u.Spine)).length + extra;
    scope = {switches: switchCount, servers: shown.length - switchCount, links, extra,
      planeCount:physicalPlaneCount(switches.filter(s => inScope(s.Name)))};
  }
  renderHeading(shown.length, scope);
  const content = $("#content");
  if (selectedEnv && !switches.some(s => inScope(s.Name))) {
    $(".top small").textContent = "";
  }
  if (path === "/performance") {
    if (!$("#live"))
      content.innerHTML = `<div class="panel"><h2>${icon("chart")}${tr("性能采集不可用", "Performance unavailable")}</h2><p>${tr("请确认已启用后台采集，并且当前账号具有扫描权限。", "Check that background collection is enabled and you have scan permission.")}</p></div>`;
    return;
  }
  const focusName = new URLSearchParams(location.search).get("device") || "";
  if (path === "/") {
    if (typeof showOverviewCongestion === "function") {
      $("#stats").insertAdjacentHTML("beforebegin",
        `<a hidden id="overviewCongestion" href="/performance?alerts=congestion">
          ${icon("bell")}<span></span>${tr("查看拥塞告警", "View congestion alerts")} ↗</a>`);
      showOverviewCongestion();
    }
    if (typeof mountTraffic === "function") mountTraffic(signal);
    $("#assets").insertAdjacentHTML("beforebegin", rocePriorityOverview());
    connectRoceHCAs(signal);
    renderResources(content);
  } else if (path === "/topology") {
    const { isolated, names, assets, observed, extra, linked } = topology;
    const ips = new Map(devices.map(d => [d.Name, managementIP(d)]));
    const withIP = name => [deviceLabel(name), ips.get(name)].filter(Boolean).join(" · ");
    const topologyEndpoint = (name, port) => nicLink(assets.get(name), port, endpointHTML(name, port)) +
      (ips.get(name) ? " (" + esc(ips.get(name)) + ")" : "");
    const portCell = (name, port) => nicLink(assets.get(name), port, portHTML(port));
    const deviceCell = name => link(name) +
      (ips.get(name) ? `<small>${esc(ips.get(name))}</small>` : "");
    const groups = (environments || []).map(e => {
      const set = new Set(e.Members);
      const cables = observed.filter(([a,b]) => set.has(a.name) && set.has(b.name));
      return { ...e, set, cables };
    }).sort((a,b) => b.cables.length-a.cables.length);
    const deviceOptions = (allowed = inScope) => names.filter(allowed).map((name) => {
      if (isolated.has(name))
        return `<option value="${esc(name)}">${tr("游离", "Isolated")} · ${isolated.get(name).type} · ${esc(deviceLabel(name))}</option>`;
      if (extra.has(name) && !linked.has(name))
        return `<option value="${esc(name)}">LLDP · ${esc(deviceLabel(name))}</option>`;
      const role = topologyRoles[byName.get(name)?.Role ?? "node"];
      return `<option value="${esc(name)}">${role.code} · ${esc(deviceLabel(name))}</option>`;
    }).join("");
    const roleKey = Object.values(topologyRoles).filter((r) => cores || r !== topologyRoles.core)
      .map(({ code, name }) => `<span><b>${code}</b> = ${name}</span>`)
      .join("");
    content.innerHTML = `<div id="canvas"><div class="row tools"><div class="actions"><select id="rail" aria-label="${tr("轨道", "Rail")}"><option value="">${tr("全部轨道", "All rails")}</option></select><select id="plane" aria-label="${tr("平面", "Plane")}"><option value="">${tr("全部平面", "All planes")}</option></select><label for="device">${tr("设备", "Device")}</label><select id="device"><option value="">${tr("全部设备", "All devices")}</option></select><button id="reset">${glyph("topology")}${tr("全网", "Reset")}</button></div>
 <div class="buttons" role="group" aria-label="${tr("拓扑视图", "Topology view")}"><button id="flatView">${tr("平面","2D")}</button><button id="coreView">${tr("立体","3D")}</button><button id="orientation">横向</button><button id="grouping" hidden>展开设备</button><button id="minus" aria-label="${tr("缩小", "Zoom out")}">${glyph("minus")}</button><output id="zoom"></output><button id="plus" aria-label="${tr("放大", "Zoom in")}">${glyph("add")}</button><button id="fit">${glyph("fit")}${tr("适应窗口", "Fit")}</button><button id="full">${glyph("full")}${tr("全屏", "Full screen")}</button></div></div>
 <div id="portFocus" hidden></div>
 <div class="roleKey"><strong>${tr("命名规范", "Device codes")}</strong>${roleKey}</div>
 <div id="topologyControls">
 <div id="coreAngle" hidden><label for="yaw">${tr("水平视角","Rotation")}</label><input type="range" id="yaw" min="-28" max="28" value="17"><output for="yaw"></output><button id="toSwitches">${tr("交换机","Switches")} ↑</button><button id="toNodes"></button><small>${tr("左右拖动旋转 · 点击设备查看关联链路","Drag to rotate · Select a device to show its links")}</small></div>
 </div>
 <div id="routeTools" hidden></div>
 <div id="pathPreview" hidden></div>
 <div id="planeLegend" role="group" aria-label="${tr("平面图例","Plane legend")}"></div>
 <div id="viewport"><div id="detail"></div></div>
 <div id="topologyLegend"></div><div id="wires"></div></div>`;
    const select = $("#device"),
      canvas = $("#canvas"),
      viewport = $("#viewport"),
      detail = $("#detail");
    // Live samples and LLDP results can grow after the page has loaded.
    // Keep the diagram above them and the long port table below them.
    $("#stats").after(canvas);
    content.append($("#wires"));
    const previewBox = $("#pathPreview");
    let preview, previewEnabled = false;
    function previewChanged(route, interactive) {
      if (interactive || !route) previewEnabled = !!route;
      preview = previewEnabled ? route : null;
      if (preview) preview.scope = [rail,plane].filter(c => c.value).map(c => c.selectedOptions[0].text).join(" · ");
      renderPathPreview(previewBox,preview);
      detail.classList.toggle("routeActive",!!preview);
      for (const side of ["A","B"]) detail.classList.toggle("over"+side,
        !!preview?.loads?.some(p => p.plane === side && p.ratio>1));
      if (interactive) {
        if (select.value) choose("");
        else {
          drawMaps();
          revealPath();
        }
      }
    }
    previewBox.onclick = e => {
      if (e.target.closest("#clearPreview")) previewChanged(null,true);
    };
    let showNetworks = mountRailNetworks($("#wires"), inScope, previewChanged);
    const query = new URLSearchParams(location.search);
    const envSelector = $("#environment");
    const isFullscreen = () => document.fullscreenElement === canvas || canvas.classList.contains("expanded");
    const rail = $("#rail"), plane = $("#plane");
    // Store the native id separately: cabling and route calculations still
    // use R0..R7 and A/B, while each option belongs to a particular Pod.
    function addScopeOption(control, pod, id, label, multiple) {
      const option = new Option(label, multiple ? JSON.stringify([pod,id]) : id);
      option.dataset.pod = pod;
      option.dataset.id = id;
      control.add(option);
    }
    const selection = control => control.selectedOptions[0]?.dataset || {};
    function filterScope() {
      const r = selection(rail), p = selection(plane);
      const pod = r.pod || p.pod;
      const dualPod = dualPlanePod(pod) ? pod : "";
      return {pod, dualPod, railID:r.id || "", side:p.id || ""};
    }
    let deviceScope, hasPods;
    let observedHere, activeSwitches, compactNodes, changedInFullscreen = false;
    function scopeControls() {
      observedHere = observed.filter(([a,b]) => inScope(a.name) && inScope(b.name));
      activeSwitches = switches.filter(d => inScope(d.Name));
      // Keep small 3D scenes fully visible, fold large server grids.
      compactNodes = hosts.filter(h => inScope(h.Name)).length > 128;
      deviceScope = JSON.stringify(["",""]);
      select.innerHTML = `<option value="">${tr("全部设备", "All devices")}</option>` + deviceOptions();
      rail.length = plane.length = 1;
      const local = activeSwitches.filter(s => s.Role !== "core");
      const pods = [...new Set(local.map(s => s.Pod || ""))].sort();
      hasPods = pods.some(Boolean);
      for (const pod of pods) {
        const here = local.filter(s => (s.Pod || "") === pod);
        const prefix = pod && pods.length === 1 && /^pod-(hpn|rail|roft)-01$/.test(pod) ? "pod-01" : pod;
        const ids = new Set(here.flatMap(s => [...served.get(s.Name)]));
        for (const r of rails) if (ids.has(r))
          addScopeOption(rail,pod,r,pod ? podRailName(prefix,r) : "Rail "+r,pods.length > 1);
        for (const side of planes) if (here.some(s => s.Plane === side))
          addScopeOption(plane,pod,side,pod ? podPlaneName(prefix,side) : tr("平面 ","Plane ")+side,pods.length > 1);
      }
      rail.hidden = plane.hidden = $(".roleKey").hidden = !activeSwitches.length;
    }
    scopeControls();
    envSelector?.addEventListener("selectenvironment", event => {
      if (!isFullscreen()) return;
      event.preventDefault();
      // Removing the element that owns the Fullscreen API session exits
      // fullscreen. Change only the scope and children of this canvas.
      openSwitchGroups.clear();
      selectedEnv = event.detail;
      members = selectedEnv && new Set(selectedEnv.Members);
      $("#railNetworks")?.remove();
      previewChanged(null,false);
      showNetworks = mountRailNetworks($("#wires"), inScope, previewChanged);
      changedInFullscreen = true;
      expanded = preferences.expanded === true;
      traceEvent = null;
      query.delete("branch");
      scopeControls();
      choose("");
    });
    const groupByName = new Map((environments || []).flatMap(g=>g.Members.map(m=>[m,g.ID])));
    const nodeGroups = topologyNodeGroups(hosts, observed, assets, groupByName);
    // Only explicit display choices persist. Following a link to a device,
    // port or trace must not replace the user's normal topology view.
    const preferenceKey = "goroce.topology." + currentUser.Name;
    let preferences = {};
    try {
      const saved = JSON.parse(localStorage.getItem(preferenceKey));
      if (saved && typeof saved === "object" && !Array.isArray(saved)) preferences = saved;
    } catch { /* Browser storage can be disabled or contain invalid JSON. */ }
    function remember(changes) {
      Object.assign(preferences, changes);
      try {
        localStorage.setItem(preferenceKey, JSON.stringify(preferences));
      } catch { /* The current tab still keeps its settings. */ }
    }
    for (const group of nodeGroups.groups) {
      const open = preferences.groups?.[group.key];
      if (typeof open === "boolean") group.override = open;
    }
    function rememberGroups(changes = {}) {
      const groups = Object.fromEntries(nodeGroups.groups
        .filter(group => group.override !== undefined)
        .map(group => [group.key, group.override]));
      remember({...changes, groups});
    }
    const cross = (a,b) => groupByName.get(a) !== groupByName.get(b);
    // One-way reports cannot establish membership. Draw ungrouped links in the all-devices view.
    const ungrouped = groups.length ? observed.filter(([a,b,oneWay]) =>
      oneWay && (!groupByName.has(a.name) || cross(a.name,b.name))) : [];
    const boundary = observed.filter(([a,b])=>cross(a.name,b.name)).map(([a,b])=>[a.name,b.name])
      .concat(access.filter(c=>cross(c.Name,c.Leaf)).map(c=>[c.Name,c.Leaf]),
        uplinks.filter(u=>cross(u.Leaf,u.Spine)).map(u=>[u.Leaf,u.Spine]))
      .filter(([a,b])=>inScope(a)||inScope(b));
    if (boundary.length) {
      const notice = document.createElement("small");
      notice.className = "conflictNote";
      notice.textContent = tr(`跨环境接线 ${boundary.length} 条，请核对`,`${boundary.length} cross-environment links to review`);
      notice.title = boundary.map(([a,b])=>deviceLabel(a)+" ↔ "+deviceLabel(b)).join("\n");
      $("#stats").before(notice);
    }
    if (selectedEnv || observed.length) {
      if (!activeSwitches.length) {
        $("#pageDesc").textContent = tr("按主机名和端口核对 LLDP 接线，点击接口定位对端。","Review LLDP cables by hostname and port. Select a port to inspect its peer.");
      }
    }
    let focusPort = query.get("port") || "";
    let rank = Number(query.get("rank"));
    const ranking = query.has("rank") ? traceEvent?.Snapshot?.Ranking || [] : [];
    if (!Number.isInteger(rank) || rank < 0 || rank > ranking.length) rank = 0;
    let scale = 1,
      layerScale = 1,
      minScale = 0.1,
      auto = true,
      vertical = preferences.vertical !== false,
      expanded = preferences.expanded === true,
      groupedRail = false,
      fitAll = false;
    // A rail identifies the NICs on each host. Keep the all-rails view's
    // grouping preference when the filter is cleared.
    const expandAll = () => rail.value ? !groupedRail : expanded;
    const openSwitchGroups = new Set();
    const devicesExpanded = () => expandAll() || (!!select.value && !openSwitchGroups.size);
    const coreView = $("#coreView"), yaw = $("#yaw");
    let spatial = (query.get("view") || preferences.view) !== "2d";
    let spatialExpanded = query.has("expanded") ? query.get("expanded") === "1" : preferences.spatialExpanded === true;
    if (Number.isFinite(preferences.yaw)) yaw.value = preferences.yaw;
    const zoomKey = () => spatial ? "zoom3d" : "zoom2d";
    $("#toSwitches").onclick = () => viewport.scrollTo(0, 0);
    $("#toNodes").onclick = () => {
      const first = detail.querySelector('a[data-role="node"],a[data-role="node-group"]');
      if (!first) return;
      const pos = first.getBoundingClientRect(), frame = viewport.getBoundingClientRect();
      viewport.scrollBy(pos.left-frame.left-24*layerScale, pos.top-frame.top-62*layerScale);
    };
    let diagrams = [];
    let rotationFrame;
    function rotate() {
      $("#coreAngle output").textContent = yaw.value + "°";
      if (rotationFrame) return;
      rotationFrame = requestAnimationFrame(() => {
        rotationFrame = null;
        if (spatial && !signal.aborted) drawMaps();
      });
    }
    yaw.oninput = rotate;
    yaw.onchange = () => remember({yaw:Number(yaw.value)});
    let drag;
    detail.onpointerdown = e => {
      if (!spatial || !e.isPrimary || e.button !== 0 || e.target.closest("a")) return;
      detail.setPointerCapture(e.pointerId);
      drag = {id:e.pointerId, x:e.clientX, angle:Number(yaw.value)};
    };
    detail.onpointermove = e => {
      if (drag?.id !== e.pointerId) return;
      yaw.value = drag.angle + (e.clientX-drag.x)*90/viewport.clientWidth;
      rotate();
    };
    detail.onlostpointercapture = () => {
      if (drag) remember({yaw:Number(yaw.value)});
      drag = null;
    };
    function switchView(next) {
      if (spatial === next) return;
      openSwitchGroups.clear();
      spatial = next;
      remember({view:spatial ? "3d" : "2d"});
      render();
    }
    $("#flatView").onclick = () => switchView(false);
    coreView.onclick = () => switchView(true);
    // The SVG scales uniformly, so compensate on the layer axis before
    // drawing boxes and wire endpoints. Leave the surrounding UI at layerScale.
    function drawMaps() {
      const stretch = layerScale / scale;
      detail.innerHTML = diagrams.map(draw => draw(stretch)).join("") ||
        tr(
          "<p>等待接线发现。请先录入并扫描服务器和交换机，再核对邻居。</p>",
          "<p>Waiting for LLDP discovery. Enroll and scan the servers and switches, then check their neighbors.</p>",
        );
      let width = vertical || stretch === 1 ? 1200 : Math.min(1200, viewport.clientWidth / layerScale);
      for (const svg of detail.querySelectorAll("svg[data-width]")) {
        const w = Number(svg.dataset.width) / stretch;
        svg.style.width = w + "px";
        width = Math.max(width, w);
      }
      detail.style.width = width + "px";
    }
    function revealPath() {
      if (!preview?.scope) return;
      const source = detail.querySelector('[data-route-role="source"],[data-route-role="both"]');
      if (!source) return;
      const box = source.getBoundingClientRect(), frame = viewport.getBoundingClientRect();
      const shift = (start,end,size) => start < 0 ? start-12 : end > size ? end-size+12 : 0;
      viewport.scrollBy(shift(box.left-frame.left,box.right-frame.left,viewport.clientWidth),
        shift(box.top-frame.top,box.bottom-frame.top,viewport.clientHeight));
    }
    function fitDevices() {
      if (spatial) {
        resize(Math.min(1, viewport.clientWidth/detail.offsetWidth, viewport.clientHeight/detail.offsetHeight));
        fitAll = true;
        return;
      }
      const maps = [...detail.querySelectorAll("svg[data-width]")];
      if (!maps.length) return;
      // Keep the layer axis and the unscaled captions in place. Only fit the
      // axis along which devices are stacked, across all visible diagrams.
      const sizes = maps.map(svg => svg.getBoundingClientRect());
      const length = vertical ? sizes.reduce((sum, r) => sum + r.height, 0)
        : Math.max(...sizes.map(r => r.width));
      const available = vertical
        ? viewport.clientHeight - (detail.getBoundingClientRect().height - length)
        : viewport.clientWidth;
      if (length <= 0 || available <= 0) return;
      const fitted = Math.min(1, layerScale, scale * available / length);
      minScale = Math.min(minScale, fitted);
      resize(fitted);
      fitAll = true;
    }
    function resize(next) {
      fitAll = false;
      auto = next === undefined;
      const oldStretch = layerScale / scale;
      if (auto) {
        if (oldStretch !== 1) {
          scale = layerScale;
          drawMaps();
        }
        const readable = Math.min(1, viewport.clientHeight / detail.offsetHeight);
        const fillWidth = Math.min(1, viewport.clientWidth / detail.offsetWidth);
        const fit = Math.min(readable, fillWidth);
        minScale = Math.min(fit, 0.1);
        // Keep Node captions readable. Fit explicitly scales the whole fabric.
        const overview = Math.max(.72, viewport.clientHeight / 884);
        layerScale = scale = spatial ? (vertical ? Math.min(fillWidth, spatialExpanded ? 1 : overview) : Math.max(.68, readable))
          : vertical ? fillWidth : detail.offsetWidth > 1200 ? readable : fit;
      } else {
        scale = Math.max(minScale, Math.min(3, next));
        layerScale = spatial ? scale : Math.max(layerScale, scale);
        if (Math.abs(layerScale / scale - oldStretch) > 1e-8) drawMaps();
      }
      detail.style.zoom = layerScale;
      const percent = scale * 100;
      $("#zoom").textContent = (percent < 1 ? Number(percent.toPrecision(2)) : Math.round(percent)) + "%";
      const selected = detail.querySelector("a[data-focus] rect");
      if (selected) {
        const box = selected.getBoundingClientRect();
        const frame = viewport.getBoundingClientRect();
        viewport.scrollBy(
          box.left + box.width / 2 - frame.left - viewport.clientWidth / 2,
          box.top + box.height / 2 - frame.top - viewport.clientHeight / 2,
        );
      }
    }
    $("#orientation").onclick = () => {
      vertical = !vertical;
      remember({vertical});
      render();
    };
    $("#grouping").onclick = () => {
      if (openSwitchGroups.size) {
        openSwitchGroups.clear();
        choose("");
        return;
      }
      if (spatial) {
        spatialExpanded = !spatialExpanded;
        remember({spatialExpanded});
        if (compactNodes) {
          for (const group of nodeGroups.groups)
            if (inScope(group.names[0])) delete group.override;
          rememberGroups();
        }
        if (!spatialExpanded && (compactNodes || ["leaf","spine"].includes(byName.get(select.value)?.Role))) choose("");
        else render();
        return;
      }
      for (const group of nodeGroups.groups) delete group.override;
      if (rail.value) groupedRail = devicesExpanded();
      else expanded = !devicesExpanded();
      rememberGroups({expanded});
      choose("");
    };
    function zoomBy(factor) {
      resize(scale * factor);
      remember({[zoomKey()]:scale});
    }
    $("#minus").onclick = () => zoomBy(1/1.2);
    $("#plus").onclick = () => zoomBy(1.2);
    $("#fit").onclick = () => {
      fitDevices();
      remember({[zoomKey()]:"fit"});
    };
    const observer = new ResizeObserver(() => {
      if (signal.aborted) return;
      if (fitAll) fitDevices();
      else if (auto) resize();
    });
    observer.observe(viewport);
    signal.addEventListener("abort", () => observer.disconnect(), {
      once: true,
    });
    function fullscreen() {
      const active = isFullscreen();
      if (envSelector) {
        if (active) canvas.querySelector(".tools .actions").prepend(envSelector.parentElement);
        else $("#toggle").before(envSelector.parentElement);
      }
      if (!active && changedInFullscreen) {
        changedInFullscreen = false;
        // Update inventory, heading and path checks after leaving fullscreen.
        navigate(new URL(location.href),"refresh");
      }
      $("#full").innerHTML = active
          ? glyph("exit") + tr("退出全屏", "Exit full screen")
          : glyph("full") + tr("全屏", "Full screen");
      resize();
    }
    document.addEventListener("fullscreenchange", fullscreen, { signal });
    $("#full").onclick = async () => {
      if (document.fullscreenElement) return document.exitFullscreen();
      if (!canvas.classList.contains("expanded") && canvas.requestFullscreen) {
        try {
          await canvas.requestFullscreen();
          return;
        } catch {}
      }
      canvas.classList.toggle("expanded");
      fullscreen();
    };
    document.addEventListener(
      "keydown",
      (e) => {
        if (e.key === "Escape") {
          canvas.classList.remove("expanded");
          fullscreen();
        }
      },
      { signal },
    );
    function render(keepZoom = false) {
      const n = select.value;
      const node = isolated.get(n);
      const rows = [];
      const {pod, dualPod, railID, side} = filterScope();
      const showObserved = !railID && !side && !(focusPort && traceEvent);
      // A centralized Core can also be reached from the remote Pod.
      // A Core peer alone never brings the other Pod into a local view.
      const localSwitch = s => inScope(s.Name) && (!pod || s.Pod === pod) &&
        (!railID || served.get(s.Name).has(railID)) && (!side || s.Plane === side);
      const visible = s => {
        if (s.Leaf) return inScope(s.Name) && (!railID || s.Rail === railID) && localSwitch(byName.get(s.Leaf));
        if (s.Role !== "core" || !pod) return localSwitch(s) || (sharedCore(s) && inScope(s.Name) &&
          (!railID || served.get(s.Name).has(railID)));
        return inScope(s.Name) && connections.get(s.Name).some(([,peer]) => byName.get(peer).Role === "spine" && localSwitch(byName.get(peer)));
      };
      const visibleAccess = access.filter(visible);
      const visibleHosts = new Set(visibleAccess.map(c => c.Name));
      const scopeKey = JSON.stringify([rail.value,plane.value]);
      if (deviceScope !== scopeKey) {
        deviceScope = scopeKey;
        const allowed = name => inScope(name) && (!pod || visibleHosts.has(name) ||
          (byName.has(name) && visible(byName.get(name))));
        select.innerHTML = `<option value="">${tr("全部设备", "All devices")}</option>` + deviceOptions(allowed);
        select.value = n;
      }
      const endpoints = n ? devicePorts(n, visible).filter(e=>inScope(e.target)) : [];
      if (n && showObserved) for (const [a,b,oneWay] of observedHere) {
        const [self,peer] = a.name === n ? [a,b] : [b,a];
        if (self.name === n) endpoints.push({local:self.port,target:peer.name,remote:peer.port,observed:true,oneWay,reporter:a.name});
      }
      const pinned = focusPort ? endpoints.find((e) => e.local === focusPort) : null;
      const branch = pinned && query.get("branch");
      const trace = branch
        ? n === traceEvent?.Name && focusPort === traceEvent.Port ? traceBranch(traceEvent, branch) : null
        : pinned && traceEvent && ranking.length ? traceContributors(traceEvent, rank) : null;
      const banner = $("#portFocus");
      banner.hidden = !focusPort && !node && !ips.get(n);
      banner.innerHTML = pinned
        ? `<span>${pinned.oneWay ? lldpType(true)+" · " : ""}${topologyEndpoint(n, pinned.local)} ${pinned.oneWay ? (pinned.reporter === n ? "→" : "←") : "↔"} ${topologyEndpoint(pinned.target, pinned.remote)}</span>`
        : focusPort
          ? tr("当前拓扑未找到该端口", "Port not found in current topology") + " · " + topologyEndpoint(focusName, focusPort)
          : esc(withIP(n));
      if (spatial && n && !node && !focusPort) {
        const description = spatialDescription(assets.get(n));
        banner.hidden = false;
        banner.textContent = [withIP(n), description, endpoints.length + tr(" 条链路", " links")].filter(Boolean).join(" · ");
      }
      if (node) {
        const info = document.createElement("a");
        info.href = node.href;
        info.textContent = tr("设备详情", "Device details");
        banner.textContent = `${withIP(n)} · ${node.type} · ${node.reason}　`;
        banner.append(info);
      } else if (n && (extra.has(n) || (spatial && !focusPort)) && assets.has(n) && !traceEvent) {
        const d = assets.get(n);
        banner.hidden = false;
        const info = document.createElement("a");
        info.href = (d.Driver.startsWith("linux") ? "/servers" : "/switches") + "?id=" + d.ID;
        info.textContent = tr("设备详情","Device details");
        banner.append("　",info);
      } else if (branch) {
        const legend = document.createElement("span");
        legend.className = "traceLegend";
        legend.textContent = trace
          ? tr(`可能性 ${branch} · 橙色为告警链路，虚线为推测的上游路径`, `Possibility ${branch} · Orange marks the alert link, dashed lines indicate a possible upstream path`)
          : tr("无法按当前接线核对这条推测路径", "Cannot verify this branch against current cabling");
        banner.append(legend);
      } else if (trace) {
        const picker = document.createElement("select");
        picker.id = "rankFocus";
        picker.setAttribute("aria-label", tr("模拟路径", "Simulated path"));
        picker.add(new Option(tr("全部模拟路径", "All simulated paths") + " · " + ranking.length, "0"));
        ranking.forEach((p, i) => {
          const hops = p.Path.split(" → ");
          picker.add(new Option(`#${i + 1}  ${deviceLabel(hops[0])} → ${deviceLabel(hops.at(-1))}`, String(i + 1)));
        });
        picker.value = String(rank);
        picker.onchange = () => {
          rank = Number(picker.value);
          query.set("rank", rank);
          history.replaceState(null, "", "/topology?" + query);
          render();
          $("#rankFocus").focus({preventScroll:true});
        };
        const legend = document.createElement("span");
        legend.className = "traceLegend";
        legend.textContent = tr(`模拟路径 · 橙色为告警链路 · 共 ${trace.links.size} 条物理链路`, `Simulation · Orange marks the alert link · ${trace.links.size} physical links`);
        if (trace.complete < trace.total)
          legend.textContent += tr(` · ${trace.total - trace.complete} 条路径待确认`, ` · ${trace.total - trace.complete} unconfirmed paths`);
        banner.append(picker, legend);
      }
      if (trace || branch) {
        const back = document.createElement("a");
        back.href = "/performance?snapshot=" + encodeURIComponent(query.get("snapshot"));
        back.textContent = tr("返回快照", "Back to snapshot");
        banner.append(back);
      }
      const routingPods = goRoCEPods(n);
      if (routingPods) {
        const button = document.createElement("button");
        button.id = "openDeviceRouting";
        button.textContent = tr("地址、路由与 BGP","Addresses, routes & BGP");
        button.onclick = () => openDeviceRouting(canvas,n,routingPods,inScope,railID,side);
        banner.hidden = false;
        banner.append(button);
      }
      if (showObserved) for (const [a,b,oneWay] of observedHere) {
        if (n && ![a,b].some(e=>e.name===n && (!focusPort || e.port===focusPort))) continue;
        rows.push([defaultPlaneLabel,lldpType(oneWay),deviceCell(a.name),portCell(a.name,a.port),deviceCell(b.name),portCell(b.name,b.port)]);
      }
      for (const u of uplinks.filter((u) => visible(byName.get(u.Leaf)) && visible(byName.get(u.Spine))))
        if (trace ? trace.links.has(cableKey(u)) : matchesUplink(u, n, focusPort))
          rows.push([
            domain(byName.get(u.Leaf)),
            (byName.get(u.Leaf).Role === "core" ? "Core ↔ Core" : tr("上联", "Uplinks")) + [...served.get(u.Leaf)]
              .map(Rail => networkOf({Leaf:u.Leaf, Rail}))
              .filter(net => net?.Spines?.includes(u.Spine))
              .map(net => net.LeafIPs ? "<br>L3 · " + esc(net.LeafIPs[u.Spine]) + " ↔ " + esc(net.SpineIPs[u.Spine]) + " /31" :
                "<br>VLAN " + net.VLAN +
                (net.SpineIPs ? " · " + esc(net.SpineIPs[u.Spine]) : "")).join(""),
            deviceCell(u.Leaf),
            portHTML(switchPort(u.Leaf, u.LeafPort)),
            deviceCell(u.Spine),
            portHTML(switchPort(u.Spine, u.SpinePort)),
          ]);
      showNetworks(visibleAccess, n, visible);
      for (const c of visibleAccess)
        if (trace ? trace.links.has(cableKey(c)) : matchesAccess(c, n, focusPort))
          rows.push([
            domain(c),
            esc(bondLabel(c) || tr("接入", "Access")),
            deviceCell(c.Leaf),
            portHTML(switchPort(c.Leaf, c.LeafPort)),
            deviceCell(c.Name),
            portCell(c.Name, netdev(c)) + (railNetworks.size ? `<br><small>${esc(plannedAddress(c))}</small>` : ""),
          ]);
      const list = planes.filter((p) =>
        switches.some((s) => s.Plane === p && connections.get(s.Name).length && visible(s)),
      );
      if (spatial && trace) spatialExpanded = true;
      const focusGroup = nodeGroups.membership.get(n);
      for (const group of nodeGroups.groups) {
        const planned = linked.has(group.names[0]);
        group.open = !!trace || group === focusGroup ||
          (group.override ?? (spatial ? !compactNodes || spatialExpanded : !planned || devicesExpanded()));
      }
      const planeEntries = new Map();
      diagrams = [];
      function addObserved(cables, members) {
        const pending = members.filter(name => isolated.has(name)).map(name => [name, isolated.get(name)]);
        if (cables.length || pending.length)
          diagrams.push(stretch => observedMap(cables,pending,assets,n,focusPort,vertical,stretch,nodeGroups.membership));
      }
      const flatGroups = groups.length ? groups : [{set:null, cables:observedHere, Members:names}];
      if (!spatial) for (const group of flatGroups) {
        if (selectedEnv && group.ID !== selectedEnv.ID) continue;
        const contains = name => !group.set || group.set.has(name);
        if (n && !node && !contains(n)) continue;
        const envSwitches = activeSwitches.filter(d=>contains(d.Name) && visible(d));
        const envPlanes = list.filter(p=>envSwitches.some(d=>d.Plane===p));
        if (showObserved) addObserved(group.cables, group.Members);
        if (!envPlanes.length) continue;
        for (const p of envPlanes) {
          const ids = planeRails(p, railID);
          planeEntries.set(p, ids.map(id => "R"+id).join(" "));
        }
        const subset = {dualPod,openSwitchGroups,Switches:envSwitches,Hosts:hosts.filter(h=>contains(h.Name)),Uplinks:uplinks.filter(u=>contains(u.Leaf))};
        for (let i=0;i<envPlanes.length;i+=2)
          diagrams.push(stretch => cableMap(n,railID,envPlanes.slice(i,i+2),expandAll(),vertical,focusPort,trace,subset,assets,stretch,nodeGroups.membership,preview));
      }
      if (!spatial && showObserved && !selectedEnv && groups.length) {
        const showLinks = !n || node || ungrouped.some(([a,b]) => a.name === n || b.name === n);
        addObserved(showLinks ? ungrouped : [], [...isolated.keys()].filter(name => !groupByName.has(name)));
      }
      $("#flatView").setAttribute("aria-pressed", String(!spatial));
      coreView.setAttribute("aria-pressed", String(spatial));
      $("#coreAngle").hidden = !spatial;
      $(".roleKey").hidden = spatial || !activeSwitches.length;
      if (spatial) {
        // Use the whole active scope so a switch, shared host or LLDP
        // neighbor has just one position across all visible environments.
        const included = name => inScope(name) && (showObserved || !isolated.has(name));
        const scope = {
          isolated,
          Switches: activeSwitches.filter(s => visible(s) && included(s.Name)),
          Hosts: hosts.filter(h => included(h.Name) && (!pod || visibleHosts.has(h.Name))),
          compactNodes, dualPod, openSwitchGroups, focus:n,
          Uplinks: uplinks,
          Devices: devices.filter(d => included(d.Name) && (showObserved || (d.Driver.startsWith("linux") && (!pod || visibleHosts.has(d.Name))))),
        };
        const layout = spatialLayout(scope, railID, spatialExpanded,
          showObserved ? observedHere : [], assets, groupByName, nodeGroups.membership, vertical);
        for (const [p, count] of layout.planeCounts)
          planeEntries.set(p, count + (p === null ? tr(" 台交换机", " switches") : " Leaf"));
        $("#coreAngle output").textContent = yaw.value + "°";
        $("#toSwitches").hidden = !layout.nodes.length;
        $("#toNodes").hidden = !layout.servers.length;
        $("#toSwitches").textContent = tr("交换机", "Switches") + (vertical ? " ↑" : " ←");
        $("#toNodes").textContent = "Node · " + layout.servers.length + (vertical ? " ↓" : " →");
        if (layout.nodes.length || layout.servers.length)
          diagrams.push(() => spatialMap(layout, Number(yaw.value), n, focusPort, trace, preview));
      }
      const url = new URL(location.href);
      url.searchParams.set("view", spatial ? "3d" : "2d");
      if (spatial && spatialExpanded) url.searchParams.set("expanded","1");
      else url.searchParams.delete("expanded");
      if (url.href !== location.href) history.replaceState(null, "", url);
      if (!keepZoom) scale = layerScale;
      drawMaps();
      if (!planeEntries.has(null) && detail.querySelector(".cable.observed")) planeEntries.set(null, "");
      const local = new Map();
      for (const sw of activeSwitches) {
        if (sw.Role !== "leaf" || !visible(sw) || !sw.Pod ||
            !(plan.DualPlaneRails || plan.DualPlanePods?.includes(sw.Pod))) continue;
        const id = podPlaneName(sw.Pod,sw.Plane);
        local.set(id,(local.get(id) || 0)+1);
      }
      if (local.size && activeSwitches.some(s => s.Role === "core") &&
          activeSwitches.every(s => s.Role === "core" || plan.DualPlaneRails || plan.DualPlanePods?.includes(s.Pod))) {
        for (const side of planes) planeEntries.delete(side);
        for (const [name,count] of [...local].sort(([a],[b]) => a.localeCompare(b)))
          planeEntries.set(name, count + " Leaf");
      }
      $("#planeLegend").innerHTML = planeLegend(planeEntries);
      $("#topologyLegend").innerHTML = topologyLegend(detail);
      $("#orientation").textContent = vertical
        ? tr("横向", "Horizontal")
        : tr("纵向", "Vertical");
      const grouping = $("#grouping");
      grouping.hidden = (spatial && !!trace) || !detail.querySelector('svg[data-groupable="true"]');
      grouping.textContent = openSwitchGroups.size || (spatial ? spatialExpanded : devicesExpanded())
        ? tr("分组总览", "Overview")
        : tr("展开设备", "Expand devices");
      $("#wires").innerHTML =
        (n && !node ? portView(n, focusPort ? (pinned ? [pinned] : []) : endpoints, assets, withIP(n)) : "") +
        `<div class="panel"><div class="row"><h2>${icon("link")}${observedHere.length ? tr("拓扑接线","Topology links") : discovered ? tr("物理链路", "Physical links") : tr("规划链路", "Planned links")} · ` +
        rows.length +
        `${panelNote(tr("每条接线只计一次，显示当前筛选范围内的两端接口。", "One row per cable in the current filter, with both endpoints."))}</h2><input type="search" aria-label="${tr("查找端口", "Find port")}" placeholder="${tr("设备 / IP / HCA / 端口", "Device / IP / HCA / port")}"></div>` +
        table(
          english
            ? ["Rail / plane", "Type", "Device", "Local port", "Peer", "Peer port"]
            : [
                "轨道 / 平面",
                "类型",
                "设备",
                "本端接口",
                "对端设备",
                "对端接口",
              ],
          [],
        ) +
        "</div>";
      // Only mount the current page, even with tens of thousands of cables.
      const panel = $("#wires .panel:last-child");
      const pages = panel.querySelector("gr-pages");
      const search = panel.querySelector("input");
      let index;
      search.oninput = () => {
        const q = search.value.trim().toLowerCase();
        if (q && !index)
          index = rows.map((row) =>
            row
              .join(" ")
              .replace(/<[^>]+>/g, "")
              .toLowerCase(),
          );
        pages.liveRows = q ? rows.filter((_, i) => index[i].includes(q)) : rows;
        pages.show(0);
      };
      search.oninput();
      viewport.scrollTo(0, 0);
      resize(keepZoom ? scale : undefined);
      if (!keepZoom && !focusPort) {
        const zoom = preferences[zoomKey()];
        if (zoom === "fit") fitDevices();
        else if (Number.isFinite(zoom) && zoom > 0 && zoom <= 3) resize(zoom);
      }
      revealPath();
    }
    function choose(n, port = "", keepZoom = false) {
      focusPort = port;
      if (n) previewChanged(null,false);
      if (isolated.has(n) || extra.has(n)) {
        $("#rail").value = "";
        $("#plane").value = "";
      }
      const sw = byName.get(n);
      const {pod, railID} = filterScope();
      if (sw && !pod) {
        if (!served.get(sw.Name).has(railID)) rail.value = "";
        if (plane.value && !sharedCore(sw)) plane.value = sw.Plane;
      }
      select.value = n;
      const url = new URL("/topology",location.href);
      if (n) url.searchParams.set("device",n);
      if (port) url.searchParams.set("port",port);
      if (selectedEnv) url.searchParams.set("environment",selectedEnv.ID);
      history.replaceState(null,"",url);
      render(keepZoom);
    }
    select.onchange = () => choose(select.value);
    function changeFilter(changed, other) {
      openSwitchGroups.clear();
      const next = selection(changed), previous = selection(other);
      if (next.id && previous.id) {
        const {railID,side} = filterScope();
        if (next.pod !== previous.pod || !access.some(c => inScope(c.Leaf) &&
            podOf(c) === next.pod && c.Rail === railID && c.Plane === side)) other.value = "";
      }
      // Inventories without Pod boundaries retain the legacy auto-selection.
      if (changed === rail && !hasPods) {
        const ps = new Set(access.filter(c => c.Rail === next.id && inScope(c.Leaf)).map(c => c.Plane));
        plane.value = ps.size === 1 ? [...ps][0] : "";
      }
      // The next render computes the path from the newly filtered endpoints.
      previewEnabled = !!filterScope().dualPod;
      choose("");
    }
    rail.onchange = () => {
      groupedRail = !!filterScope().dualPod && !expanded;
      changeFilter(rail,plane);
    };
    plane.onchange = () => changeFilter(plane,rail);
    $("#reset").onclick = () => {
      openSwitchGroups.clear();
      previewChanged(null,false);
      for (const endpoint of document.querySelectorAll("#routeTools #vlanFrom, #routeTools #vlanTo"))
        endpoint.selectedIndex = -1;
      $("#rail").value = "";
      $("#plane").value = "";
      if ($("#vlanOutage")) $("#vlanOutage").value = "";
      expanded = false;
      spatialExpanded = false;
      for (const group of nodeGroups.groups) delete group.override;
      rememberGroups({expanded, spatialExpanded, zoom2d:undefined, zoom3d:undefined});
      choose("");
    };
    canvas.addEventListener("click", (e) => {
      const toggle = e.target.closest("a[data-node-group]");
      if (toggle) {
        e.preventDefault();
        const group = nodeGroups.groups[Number(toggle.dataset.nodeGroup)];
        const left = viewport.scrollLeft, top = viewport.scrollTop;
        group.override = true;
        rememberGroups();
        const focus = select.value;
        if (nodeGroups.membership.get(focus) === group || (!spatial && linked.has(focus))) choose("");
        else render(!auto);
        viewport.scrollTo(left,top);
        const target = detail.querySelector(`[data-node-start="${group.id}"]`);
        if (target) {
          if (e.detail === 0) target.focus({preventScroll:true});
          const box = target.getBoundingClientRect(), frame = viewport.getBoundingClientRect();
          viewport.scrollBy(
            box.left < frame.left || box.right > frame.right ? box.left - frame.left - 40 : 0,
            spatial || box.top < frame.top || box.bottom > frame.bottom ? box.top - frame.top - 40 : 0,
          );
        }
        return;
      }
      const a = e.target.closest('a[href^="/topology?device="]');
      if (!a || e.ctrlKey || e.metaKey || e.shiftKey) return;
      e.preventDefault();
      const params = new URL(a.getAttribute("href"),location.href).searchParams;
      // Clicking a device in the diagram keeps the other physical links in view.
      if (a.dataset.group) {
        const before = a.getBoundingClientRect();
        openSwitchGroups.add(a.dataset.group);
        render(!auto);
        const href = "/topology?device=" + encodeURIComponent(params.get("device"));
        const first = detail.querySelector('a[href^="' + CSS.escape(href) + '"]');
        if (first) {
          if (!e.detail) first.focus({preventScroll:true});
          const after = first.getBoundingClientRect();
          viewport.scrollBy(after.left-before.left, after.top-before.top);
        }
        return;
      }
      if (detail.contains(a) && !spatial && !openSwitchGroups.size) {
        if (rail.value) groupedRail = false;
        else expanded = true;
      }
      choose(params.get("device"),params.get("port") || "", !auto && detail.contains(a));
    });
    if (names.includes(focusName) && inScope(focusName)) select.value = focusName;
    render();
  } else {
    const sw = path === "/switches";
    const labTraffic = labMode && typeof mountDeviceTraffic === "function";
    const nameCell = (name) =>
      discovered
        ? link(name)
        : `<a href="${path}?plan=${encodeURIComponent(name)}">${deviceHTML(name)}</a>`;
    const rows = sw
      ? switches.map((s) => [
          nameCell(s.Name),
          ...(labTraffic ? [deviceTrafficCell(s.Name)] : []),
          domain(s),
          topologyRoles[s.Role].name,
          ...(discovered
            ? [connections.get(s.Name).length + " / " + s.Ports]
            : capacity.cells(
                {
                  total: s.Ports,
                  used: connections.get(s.Name).length,
                  free: s.Ports - connections.get(s.Name).length,
                },
                false,
              )),
          connections
            .get(s.Name)
            .sort((a, b) => a[0] - b[0])
            .map(([port, remote, r]) =>
              esc(
                switchPort(s.Name, port) +
                  " → " +
                  endpointLabel(remote, byName.has(remote) ? switchPort(remote, r) : r),
              ),
            )
            .join("<br>") || tr("未接线", "Not connected"),
        ])
      : hosts.map((h) => [
          nameCell(h.Name),
          ...(labTraffic ? [deviceTrafficCell(h.Name)] : []),
          ...(discovered
            ? [new Set(h.Connections.map((c) => c.Card)).size]
            : capacity.cells(
                capacity.plannedHost(h, h.Spec || plan.ServerDefaults),
                true,
                capacity.plannedHardware(h.Spec || plan.ServerDefaults),
              )),
          ...planes.map((p) =>
            h.Connections.filter((c) => byName.get(c.Leaf).Plane === p)
              .map((c) =>
                esc(
                  "R" +
                    c.Rail +
                    " · " +
                    netdev(c) +
                    " → " +
                    endpointLabel(c.Leaf, switchPort(c.Leaf, c.LeafPort)) +
                    (railNetworks.size ? " · " + plannedAddress({...c,Name:h.Name}) : ""),
                ),
              )
              .join("<br>"),
          ),
        ]);
    content.innerHTML =
      `<details class="panel planned"><summary>${icon(discovered ? "lldp" : "list")}${discovered ? tr("发现接线", "Discovered links") : tr("规划清单", "Planned inventory")}　${rows.length}${tr(" 台", " devices")}${panelNote(discovered ? tr("根据最近的接线发现快照汇总物理接线。", "Physical connections inferred from the latest LLDP snapshots.") : tr("展示规划清单中的设备和预期接线。", "Devices and expected connections in the plan."))}</summary><div class="row"><h2>${icon("topology")}${tr("设备与接线", "Devices and links")}${panelNote(tr("输入设备名或对端名称查找连接。", "Search by device or peer name."))}</h2><small id="plannedCount" aria-live="polite"></small></div>` +
      table(
        sw
          ? [
              tr("交换机", "Switches"),
              ...(labTraffic ? [deviceTrafficHeading(false)] : []),
              tr("轨道 / 平面", "Rail / plane"),
              tr("角色", "Role"),
              ...(discovered
                ? [tr("占用 / 总端口", "Used / total ports")]
                : capacity.titles(false)),
              tr("本端口 → 对端", "Port → peer"),
            ]
          : [
              tr("服务器", "Servers"),
              ...(labTraffic ? [deviceTrafficHeading(true)] : []),
              ...(discovered ? [tr("HCA 数", "HCAs")] : capacity.titles(true)),
              ...planes.map((p) => tr("平面 ", "Plane ") + p + " · HCA → Leaf"),
            ],
        rows,
      ) +
      "</details>";
    // Servers have one trailing cabling column per plane, switches only one.
    const cableColumns = sw ? 1 : planes.length;
    content.querySelectorAll(`tbody td:nth-last-child(-n+${cableColumns})`).forEach((td) => {
      const count = td.querySelectorAll("br").length + 1;
      if (count > 3)
        td.innerHTML = `<details><summary>${icon("link")}${count}${tr(" 条接线", " links")}</summary>${td.innerHTML}</details>`;
    });
  }
}

// A Leaf port identifies one physical cable, including parallel uplinks.
const cableKey = (c) => JSON.stringify([c.Leaf, c.LeafPort]);
// Recheck every saved cable against today's topology before highlighting it.
// A hypothesis ends at the alert port, with no inferred downstream segment.
function traceBranch(event, number) {
  if (!event?.Snapshot || !/^\d+(\.\d+){0,4}$/.test(number)) return null;
  const s = event.Snapshot;
  const links = new Set(), participants = new Set();
  function attach(name, p) {
    if (!p?.Matched || !byName.has(name)) return false;
    const candidates = byName.has(p.Peer)
      ? uplinks.filter((u) => matchesUplink(u, name, p.Port) && matchesUplink(u, p.Peer, p.Remote))
      : access.filter((c) => matchesAccess(c, name, p.Port) && matchesAccess(c, p.Peer, p.Remote) &&
          (!c.Bond || c.MemberState === "active"));
    if (candidates.length !== 1) return false;
    const cable = candidates[0];
    if (!cable.Spine) participants.add(cable.Name);
    links.add(cableKey(cable));
    return true;
  }
  let name = event.Name, rows = s.Ports, options = s.Options;
  if (!attach(name, rows?.find((p) => p.Port === event.Port))) return null;
  const point = links.values().next().value;
  for (const n of number.split(".")) {
    const option = options?.[Number(n)-1];
    const p = rows?.find((p) => p.Port === option?.Port);
    if (!option || option.Stop === "peer" || !attach(name, p)) return null;
    name = p.Peer;
    rows = s.Devices?.[name];
    options = option.Upstream;
  }
  return {links, participants, point, branch:number};
}

function traceContributors(event, rank) {
  const s = event.Snapshot;
  const paths = s.Ranking;
  const links = new Set(), participants = new Set();
  const hot = (c) => c.Spine
    ? matchesUplink(c, event.Name, event.Port)
    : matchesAccess(c, event.Name, event.Port);
  const peer = devicePorts(event.Name, () => true).find((e) => e.local === event.Port);
  const unique = (rows) => rows.length === 1 ? rows[0] : null;
  const endpoint = (name, leaf, nic) => nic && unique(access.filter((c) =>
    c.Name === name && c.Leaf === leaf && c.Plane === event.Plane &&
    netdev(c) === nic.Netdev && switchPort(leaf, c.LeafPort) === nic.LeafPort &&
    (!c.Bond || c.MemberState === "active"),
  ));
  let complete = 0, point;
  const selected = rank ? paths.slice(rank - 1, rank) : paths;
  for (const p of selected) {
    const hops = p.Path.split(" → ");
    if (hops.length !== 3 && hops.length !== 5) continue;
    const a = endpoint(hops[0], hops[1], p.SourceNIC);
    const b = endpoint(hops.at(-1), hops.at(-2), p.DestinationNIC);
    if (!a || !b || a.Rail !== b.Rail) continue;
    const cables = [a, b];
    if (hops.length === 5) {
      // The simulator records the Spine egress port. Never light up a
      // parallel cable merely because it shares the same switch pair.
      const [, spine, out] = /^(.*):(\d+)$/.exec(hops[2]) || [];
      if (!spine) continue;
      const incoming = uplinks.filter((u) => u.Spine === spine && u.Leaf === a.Leaf);
      const first = unique(incoming.filter(hot)) || unique(incoming);
      const last = unique(uplinks.filter((u) =>
        u.Spine === spine && u.SpinePort === Number(out) && u.Leaf === b.Leaf,
      ));
      if (!first || !last) continue;
      cables.push(first, last);
    }
    const congested = cables.find(hot);
    if (!congested) continue;
    if (!peer || peer.target !== s.Peer || peer.remote !== s.Remote) continue;
    point = cableKey(congested);
    for (const c of cables) links.add(cableKey(c));
    participants.add(a.Name);
    participants.add(b.Name);
    complete++;
  }
  return { links, participants, point, complete, total: selected.length };
}

function matchesUplink(u, name, port) {
  return !name ||
    (u.Leaf === name && (!port || switchPort(name, u.LeafPort) === port)) ||
    (u.Spine === name && (!port || switchPort(name, u.SpinePort) === port));
}
function matchesAccess(c, name, port) {
  return !name ||
    (c.Leaf === name && (!port || switchPort(name, c.LeafPort) === port)) ||
    (c.Name === name && (!port || netdev(c) === port));
}
function devicePorts(name, visible) {
  const sw = byName.get(name);
  return sw
    ? connections
        .get(name)
        .filter(([, target, , c]) => visible(c || byName.get(target)))
        .sort((a, b) => a[0] - b[0])
        .map(([p, target, remote, c]) => ({
          local: switchPort(name, p),
          target,
          remote: byName.has(target) ? switchPort(target, remote) : remote,
          plane: sharedCore(sw) ? byName.get(target).Plane : sw.Plane,
          device: c || (sw.Role === "leaf" || sharedCore(byName.get(target)) ? sw : byName.get(target)),
        }))
    : access
        .filter((c) => c.Name === name && visible(c))
        .map((c) => ({
          local: netdev(c),
          target: c.Leaf,
          remote: switchPort(c.Leaf, c.LeafPort),
          plane: c.Plane,
          device: c,
        }));
}
function portView(name, endpoints, assets, title) {
  const asset = assets.get(name);
  const sw = byName.get(name);
  const isSwitch = sw || (asset && !asset.Driver.startsWith("linux"));
  return `<div class="panel"><div class="row"><h2>${icon(isSwitch ? 1 : "hca")}${esc(title)}　·　${sw ? sw.Role.toUpperCase() : isSwitch ? tr("交换机","Switch") : tr("服务器接口","Server interfaces")}${panelNote(tr("从本端接口追踪到对端设备和接口。", "Trace a local port to its peer device and port."))}</h2><small>${endpoints.length}${tr(" 条物理链路", " physical links")}</small></div>
 <gr-pages><div class="portgrid ${endpoints.length > 12 ? "dense" : ""}">${endpoints.map((e) => `<div class="wire" style="--accent:${e.oneWay ? oneWayColor : e.observed || e.plane === "A" ? verifiedColor : "#b699ff"}">${e.observed ? lldpType(e.oneWay) : domain(e.device)}<strong>${nicLink(asset,e.local,esc(e.local))}</strong><i></i>${link(e.target)}<small>${nicLink(assets.get(e.target),e.remote,esc(e.remote))}</small></div>`).join("")}</div></gr-pages></div>`;
}
function ranges(name, list) {
  const parts = [];
  for (const n of list.sort((a, b) => a - b)) {
    const last = parts.at(-1);
    if (last && last[1] + 1 === n) last[1] = n;
    else parts.push([n, n]);
  }
  return (
    parts
      .map(([a, b]) => switchPort(name, a) + (a === b ? "" : "–" + b))
      .join(", ") || "—"
  );
}
function planeRails(plane, rail) {
  return rails.filter(r => railPlane.get(r).has(plane) && (!rail || rail === r));
}

function cableMap(focus, rail, visible, expandAll, vertical, focusPort, trace, plan, assets, stretch, nodeGroups, preview) {
  const expanded = expandAll || (!!focus && !plan.openSwitchGroups.size);
  // A single server can expose all its rails in one view, even on a large fabric.
  const selectedHost = trace || expandAll ? undefined : plan.Hosts.find((h) => h.Name === focus);
  const focusHost =
    selectedHost &&
    new Set(selectedHost.Connections.map((c) => c.Rail)).size > 2;
  const localLeaves = new Set(selectedHost?.Connections.map((c) => c.Leaf));
  const switches = plan.Switches.filter(
    (s) =>
      connections.get(s.Name).length &&
      (visible.includes(s.Plane) || (sharedCore(s) && connections.get(s.Name).some(
        ([, peer]) => visible.includes(byName.get(peer).Plane) && (!rail || served.get(peer).has(rail))))) &&
      (!rail || served.get(s.Name).has(rail)) &&
      (!focusHost || s.Role !== "leaf" || localLeaves.has(s.Name)),
  );
  const leaves = new Set(
    switches.filter((s) => s.Role === "leaf").map((s) => s.Name),
  );
  const visibleSwitches = new Set(switches.map((s) => s.Name));
  const uplinks = plan.Uplinks.filter((u) => visibleSwitches.has(u.Leaf) && visibleSwitches.has(u.Spine));
  const hosts = (focusHost ? [selectedHost] : plan.Hosts)
    .map((h) => ({
      ...h,
      Connections: h.Connections.filter(
        (c) => leaves.has(c.Leaf) && (!rail || c.Rail === rail),
      ),
    }))
    .filter((h) => h.Connections.length);
  const access = hosts.flatMap((h) =>
    h.Connections.map((c) => ({
      ...c,
      Name: h.Name,
      Plane: byName.get(c.Leaf).Plane,
    })),
  );
  const planes = visible;
  const left = visible[0];

  const shade = Object.fromEntries(planes.map(p => [p, planeColor(p)]));
  const grouped = new Map(),
    location = new Map();
  for (const h of hosts) {
    const key = nodeGroups.get(h.Name) || h.Name;
    if (!grouped.has(key)) grouped.set(key, []);
    grouped.get(key).push(h);
  }
  const groups = [...grouped.values()];
  const layer = (role, p) =>
    switches.filter((s) => s.Plane === p && s.Role === role);
  // Use the long axis for devices and the cross axis for network layers.
  const columns = 8;
  const switchCount = Math.max(
    ...planes.flatMap((p) =>
      ["core", "spine", "leaf"].map((role) => layer(role, p).length),
    ),
  );
  const foldedRows = groups.flatMap(items => {
    const group = nodeGroups.get(items[0].Name);
    return (group?.open ?? expanded) ? items.map(h => [h]) : [items];
  });
  const hostRows = foldedRows.flatMap(items => previewGroups(items,preview,h => h.Name));
  const count = Math.max(switchCount, hostRows.length);
  const railPorts = rail && (expanded || hostRows.length > groups.length) ? hosts.reduce((n, h) => Math.max(n, h.Connections.length), 0) : 0;
  const groupable = groups.length < hosts.length || count > columns;
  const overview = !expanded && count > columns;
  const singlePlane = planes.length === 1;
  const coreGap = (vertical ? 234 : 106) * stretch;
  const coreSpace = coreGap + (uplinks.some(u => byName.get(u.Leaf).Role === "core") ? 52 : 0);
  const before = layer("core", left).length ? coreSpace : 0;
  const after = !singlePlane && layer("core", visible[1]).length ? coreSpace : 0;
  // Place each shared Core between the two Spine columns, ahead of
  // the first host row. Draw each Core once in the two-plane view.
  const bridges = switches.filter(sharedCore);
  const bridgeSpace = bridges.length * (vertical ? 100 : 170);
  // Keep each folded Node group independently clickable in large overviews.
  const paired = !plan.dualPod && switches.some(s => s.Role === "core") &&
    switches.filter(s => s.Role === "leaf").every(s => dualPlanePod(s.Pod));
  // Reserve a separate row for each Pod's copy of the same rail.
  const railRows = paired ? Math.max(...planes.map(p => new Set(layer("leaf",p)
    .flatMap(s => [...served.get(s.Name)].map(id => podRailName(s.Pod,id)))).size)) : 0;
  const groupRows = (items, limit = columns) => {
    const step = overview ? Math.ceil(items.length / limit) : 1;
    const result = [];
    for (let i = 0; i < items.length; i += step)
      result.push(items.slice(i, i + step));
    return result;
  };
  const switchRows = new Map();
  let maxRow = 0;
  for (const p of planes) {
    const ids = planeRails(p, rail);
    let spineCount = 0;
    for (const role of ["core", "spine", "leaf"]) {
      const list = layer(role, p), sp = role !== "leaf";
      // Group by actual rail membership, independent of switch naming and order.
      const perRail =
        ids.length > 1 &&
        ids.length <= columns &&
        list.every((d) => served.get(d.Name).size === 1);
      const batches =
        overview && !sp && perRail
          ? ids
              .map((id) => list.filter((d) => served.get(d.Name).has(id)))
              .filter((batch) => batch.length)
          : groupRows(list, sp && ids.length > 1 ? 4 : columns);
      if (role === "spine") spineCount = batches.length;
      const byPod = batches.flatMap(items => {
        const groups = new Map();
        for (const item of items) {
          if (!groups.has(item.Pod)) groups.set(item.Pod, []);
          groups.get(item.Pod).push(item);
        }
        return [...groups.values()];
      });
      if (paired) byPod.sort((a,b) => a[0].Pod.localeCompare(b[0].Pod));
      const batchesByRole = sp ? byPod : splitLeafBatches(byPod, spineCount);
      const row = batchesByRole.flatMap(items => items.length > 1 && plan.openSwitchGroups.has(switchGroupKey(items))
        ? items.map(item => [item]) : [items]);
      switchRows.set(p + "/" + role, row);
      maxRow = Math.max(maxRow, row.length);
    }
  }
  const slots = overview ? Math.max(columns, hostRows.length, railRows, maxRow) : count;
  const width = vertical ? 1200 * stretch : bridgeSpace + (overview && slots === columns ? 1200 : Math.max(1200, 120 + slots * 155));
  const height = vertical
    ? bridgeSpace + Math.max(
        540,
        88 + (overview ? slots * (plan.openSwitchGroups.size ? 96 : 76) : count * Math.max(88, (railPorts + 2) * 16 + 12)),
      )
    : (singlePlane ? Math.max(284, 250 + (railPorts + 2) * 7) : 488) * stretch;
  const start = bridgeSpace + (vertical ? 76 : 112);
  const span = (vertical ? height : width) - start - 8;
  const hostLayer = (vertical ? (singlePlane ? 1000 : 600) : 244) * stretch;
  // Project the wiring axis independently of the text so labels stay upright.
  const point = (along, across) =>
    vertical ? [across, along] : [along, across];
  const center = (i, n) => start + ((i + 0.5) * span) / n;
  function label(x, y, text, color = "#e7edf5", size = 13) {
    return `<text x="${x}" y="${y}" text-anchor="middle" style="font-size:${size}px;fill:${color}">${esc(text)}</text>`;
  }
  const shorten = (v, n) => (v.length > n ? v.slice(0, n - 1) + "…" : v);
  function caption(items) {
    const first = items[0].Name,
      last = items.at(-1).Name;
    if (items.length === 1) return shorten(first, 16);
    const a = first.match(/^(.*?)(\d+)$/),
      b = last.match(/^(.*?)(\d+)$/);
    if (
      a &&
      b &&
      a[1] === b[1] &&
      items.every(
        (v, i) =>
          v.Name === a[1] + String(+a[2] + i).padStart(a[2].length, "0"),
      )
    )
      return shorten(first + "–" + b[2], 17);
    return shorten(first, 12) + tr(" 等", " et al.");
  }
  const attached = new Set(
    access.filter((c) => c.Name === focus).map((c) => c.Leaf),
  );
  const traced = (c) => {
    const key = cableKey(c);
    return key === trace.point ? "congestion" : trace.links.has(key);
  };
  const highlighted = (u) =>
    trace ? traced(u) : focus && (matchesUplink(u, focus, focusPort) || (!focusPort && attached.has(u.Leaf)));
  const hotAccess = (c) => trace ? traced(c) : focus && matchesAccess(c, focus, focusPort);
  const adjacent = new Set([focus]);
  for (const u of uplinks)
    if (highlighted(u)) {
      adjacent.add(u.Leaf);
      adjacent.add(u.Spine);
    }
  for (const c of access) {
    if (hotAccess(c)) {
      adjacent.add(c.Name);
      adjacent.add(c.Leaf);
    }
  }
  let backdrop = "",
    boxes = "",
    normal = "",
    bright = "";
  function box(items, x, y, w, h, color, lines, title, nicDevice, nicNames = []) {
    const chosen = items.find((i) => i.Name === focus) || items.find((i) => trace?.participants.has(i.Name)) || items[0];
    const active = chosen.Name === focus;
    const muted = focus && !items.some((i) => adjacent.has(i.Name));
    if (vertical) {
      w = y === hostLayer ? 202 : 174;
      h = lines.length > 2 ? 70 : 60;
    }
    if (rail && y === hostLayer) h = Math.max(h, lines.length * (vertical ? 16 : 14) + 4);
    const model = items.length === 1 && y !== hostLayer ? switchModel(assets.get(chosen.Name)?.Driver) : "";
    if (model) {
      lines = [lines[0], model, ...lines.slice(1)];
      title += " · " + switchCaption(assets.get(chosen.Name));
    }
    const ip = items.length === 1 && managementIP(assets.get(chosen.Name));
    if (ip) {
      title += " · " + ip;
      // Narrow fabric boxes keep long IPv6 addresses in the tooltip and focus bar.
      if (ip.length * 7 <= w - 8) {
        lines.push(ip);
        h = Math.max(h, lines.length * (vertical ? 16 : 14) + 4);
      }
    }
    const hca = hcas.summary(items);
    if (hca) {
      const total = hca.total + " HCA";
      lines.push(items.length > 1 && y !== hostLayer ? hcaEach(hca) : total);
      title += " · " + total + (items.length > 1 ? " · " + hcaEach(hca) : "");
      h = Math.max(h, lines.length * (vertical ? 16 : 14) + 4);
    }
    const pos = { x, y, h: vertical ? w : h, span: vertical ? h : w, name: deviceLabel(caption(items)) };
    for (const item of items) location.set(item.Name, pos);
    const group = y === hostLayer && nodeGroups.get(chosen.Name);
    const summary = group && !group.open && items.length > 1;
    [x, y] = point(x, y);
    boxes +=
      `<g data-route-role="${preview?.role(items.map(i=>i.Name)) || ""}" opacity="${muted ? 0.52 : 1}"><a${group ? ' data-node-start="'+group.id+'"' : ""}${summary ? ' data-node-group="'+group.id+'"' : ""}${group || y === hostLayer ? "" : switchGroupAttribute(items)} href="/topology?device=${encodeURIComponent(chosen.Name)}"${active ? ' data-focus="true"' : ""}><title>${esc(title)}</title><rect x="${x - w / 2}" y="${y - h / 2}" width="${w}" height="${h}" rx="7" fill="${active ? "#244663" : "#171e26"}" stroke="${color}" stroke-width="${active ? 2 : 1}"/></a>` +
      lines
        .map((t, i) => nicLink(nicDevice, nicNames[i-1], label(
            x,
            y + 4 + (i - (lines.length - 1) / 2) * (lines.length > 3 ? (vertical ? 16 : 14) : 17),
            t,
            i === 0 ? "#f3f6fb" : color,
            i === 0 ? (vertical ? 14 : 13) : model && i === 1 ? Math.min(12,(w-8)/(model.length*.62)) : vertical ? 14 : 12,
          )))
        .join("") +
      "</g>";
  }
  bridges.forEach((s, i) => {
    const title = tr("共享 Core", "Shared Core");
    box([s], (vertical ? 76 : 112) + (i + 0.5) * bridgeSpace / bridges.length,
        (vertical ? 600 : singlePlane ? 137 : 244) * stretch, 154, 64, "#f6b94c",
        [deviceLabel(shorten(s.Name, 15)), title], title + " · " + deviceLabel(s.Name));
    location.get(s.Name).shared = true;
  });
  for (const p of planes) {
    const upper = p === left,
      color = shade[p];
    const ids = planeRails(p, rail);
    const sy = (vertical ? (upper ? 104 : 1096) : upper ? 32 : 456) * stretch;
    const ly = (vertical ? (singlePlane ? 540 : upper ? 340 : 860) : upper ? 137 : 351) * stretch;
    for (const role of ["core", "spine", "leaf"]) {
      if (role === "core" && !layer(role, p).length) continue;
      const list = layer(role, p),
        sp = role !== "leaf",
        y = role === "core" ? sy + (upper ? -coreGap : coreGap) : sp ? sy : ly;
      const { code, name } = topologyRoles[role];
      const scope = plan.dualPod && role !== "core" ? podPlaneName(plan.dualPod,p) : "";
      const text = `${scope || code} · ${name} · ${list.length}`;
      backdrop += vertical
        ? label(y, 60, text, "#afbbc9", 13)
        : label(56, y + 4, text, "#afbbc9");
      const row = switchRows.get(p + "/" + role);
      row.forEach((items, i) => {
        const name = items[0].Name;
        const lanes = [...served.get(name)].filter((r) => ids.includes(r));
        const railID = !sp && rails.length > 2 && lanes.length === 1 ? "R"+lanes[0] : "";
        const local = paired && items[0].Pod ? podPlaneName(items[0].Pod,p) : "";
        const lines = [
          railID && items.length > 1
            ? railID + " · " + items.length + " Leaf"
            : (railID ? railID + " · " : "") + deviceLabel(shorten(caption(items), railID ? 10 : 15)),
        ];
        if (local) lines.unshift(local);
        if (items.length > 1 && railID && !local) lines.push(deviceLabel(caption(items)));
        else if (items.length > 1 && !railID)
          lines.push(
            items.length +
              tr(" 台 · ", " × ") +
              items.reduce(
                (sum, d) => sum + connections.get(d.Name).length,
                0,
              ) +
              tr(" 口", " ports"),
          );
        else if (!sp && items.length === 1) {
          const up = ranges(
            name,
            uplinks.filter((u) => u.Leaf === name).map((u) => u.LeafPort),
          );
          const ports = ranges(
            name,
            access.filter((c) => c.Leaf === name).map((c) => c.LeafPort),
          );
          lines.push(
            shorten(tr("上联 ", "Up ") + up, 18),
            shorten(tr("接入 ", "Down ") + ports, 18),
          );
        }
        box(
          items,
          center(i, row.length),
          y,
          Math.min(144, span / row.length - 10),
          sp ? 46 : 60,
          color,
          lines,
          items.map((i) => deviceLabel(i.Name)).join(" · "),
        );
      });
    }
  }
  const focusLabel = focusHost && deviceLabel(focus) + " · " + hcaPorts(hcas.summary([selectedHost]));
  const hostLabel = (plan.dualPod && rail ? podRailName(plan.dualPod,rail) : topologyRoles.node.code)
    + " · " + tr("服务器", "Servers");
  backdrop += vertical
    ? label(
        hostLayer,
        28,
        hostLabel + " · " + hosts.length + tr(" 台", ""),
        "#f1f5fa",
        14,
      ) +
      label(
        hostLayer,
        60,
        focusHost
          ? focusLabel
          : tr("HCA 接入", "HCA access"),
        "#afbbc9",
        15,
      )
    : label(56, hostLayer - 4, hostLabel, "#f1f5fa", 15) +
      label(56, hostLayer + 16, hosts.length + tr(" 台", ""), "#abc0d3");
  const hcaPositions = new Map();
  if (focusHost) {
    // Align each HCA with its Leaf. The shared chassis stays between A and B.
    const cx = start + span / 2;
    if (vertical) {
      boxes += `<a href="/topology?device=${encodeURIComponent(focus)}" data-focus="true"><rect x="${hostLayer - 126}" y="${start + 4}" width="252" height="${span - 8}" rx="10" stroke="#7094b4" fill="#162333"/></a>`;
      if (!singlePlane)
        boxes += `<path d="M${hostLayer} ${start + 16}v${span - 32}" stroke="#314760"/>`;
    } else
      boxes += `<a href="/topology?device=${encodeURIComponent(focus)}" data-focus="true"><rect x="${start + 4}" y="${hostLayer - 39}" width="${span - 8}" height="78" rx="9" stroke="#7094b4" fill="#162333"/>${label(cx, hostLayer + 5, focusLabel, "#f2f7ff", 15)}</a>`;
    for (const p of planes) {
      const ports = access
        .filter((c) => c.Plane === p)
        .sort((a, b) => location.get(a.Leaf).x - location.get(b.Leaf).x);
      const y = hostLayer + (p === left ? -24 : 24);
      ports.forEach((c, i) => {
        const x = center(i, ports.length);
        hcaPositions.set(c, {
          x,
          y: hostLayer,
          h: vertical ? 252 : 78,
          name: deviceLabel(focus),
        });
        if (vertical) {
          const col = hostLayer + (singlePlane ? 0 : p === left ? -63 : 63);
          boxes += nicLink(assets.get(c.Name), netdev(c),
            label(
              col,
              x - 5,
              shorten("R" + c.Rail + " · " + c.Card, 16),
              shade[p],
              15,
            ) + label(col, x + 16, shorten(netdev(c), 15), "#dfedf6", 14));
          return;
        }
        boxes += nicLink(assets.get(c.Name), netdev(c), label(
          x,
          y + 4,
          shorten(
            "R" + c.Rail + " · " + c.Card + " · " + netdev(c),
            Math.floor(span / ports.length / 8),
          ),
          shade[p],
          13,
        ));
      });
    }
  } else
    hostRows.forEach((items, i) => {
      const chosen = items.find((h) => h.Name === focus);
      const ports = items.reduce((n, h) => n + h.Connections.length, 0);
      const contributing = trace ? items.filter((h) => trace.participants.has(h.Name)) : [];
      const title = contributing.length ? caption(contributing) : chosen?.Name || caption(items);
      const single = chosen || (items.length === 1 ? items[0] : null);
      const details = single
        ? single.Connections.map(netdev)
        : [items.length + tr(" 台 · ", " × ") + ports + tr(" 口", " ports")];
      const nicHost = contributing.length === 1 ? contributing[0] : !contributing.length && single;
      const nics = contributing.length === 1 ? nicHost.Connections.filter(hotAccess).map(netdev)
        : nicHost && (rail || details.length <= 2) ? details : [];
      const desc = nics.length ? nics : contributing.length
        ? [tr(`${contributing.length} 台关联主机`, `${contributing.length} associated hosts`)]
        : details.length > 2 ? [details.length + tr(" 个接口", " ports")] : details;
      box(
        items,
        center(i, hostRows.length),
        hostLayer,
        Math.min(150, span / hostRows.length - 8),
        56,
        "#a3b9d1",
        [deviceLabel(shorten(title, 14)), ...desc.map((d) => shorten(d, 18))],
        [deviceLabel(title), ...(rail && single ? ["R" + rail, single.Connections[0].Card] : []), ...details].join(" · "),
        assets.get(nicHost?.Name), nics,
      );
    });

  // Give each cable a separate slot on both device edges. Ordering slots by
  // peer position keeps parallel links in the same order at both ends.
  const bundles = new Map(), wires = [];
  function wire(a, b, plane, kind, tip, hot, path, broken = false) {
    if (overview) {
      const key = [a.x, a.y, b.x, b.y].join("/");
      const bundle = bundles.get(key);
      if (bundle) { bundle.count++; bundle.path ||= path; bundle.lost += Number(broken); }
      else bundles.set(key, { a, b, plane, kind, count: 1, path, lost:Number(broken) });
      return;
    }
    const line = { a, b, plane, kind, tip, hot, path, lost:Number(broken), x: a.x, end: b.x };
    wires.push(line);
    const sides = a.y < b.y ? ["right", "left"] : ["left", "right"];
    (a[sides[0]] ??= []).push(line);
    (b[sides[1]] ??= []).push(line);
  }
  function draw({a, b, plane, kind, tip, hot, x, end, lost, path:previewLink}) {
    const dir = Math.sign(b.y - a.y),
      y = a.y + (dir * a.h) / 2,
      to = b.y - (dir * b.h) / 2,
      mid = (y + to) / 2;
    const dense = !a.shared && kind === "uplink" && !overview && switchCount > columns;
    const opacity = hot
      ? 1
      : focus
        ? dense
          ? 0.009
          : 0.06
        : kind === "access"
          ? 0.68
          : overview
            ? 0.44
            : dense
              ? 0.035
              : 0.48;
    const stroke = hot
      ? dense
        ? 1.15
        : 2.4
      : overview
        ? kind === "access" && rails.length <= 2
          ? 4
          : 1.4
        : 1;
    const mark = hot === "congestion" ? " congestedLink" : trace && hot ? (trace.branch ? " inferredLink" : " contributorLink") : "";
    // Approach the Spine from the free edge so the Core cable does not
    // disappear behind the first Leaf group or its parallel uplinks.
    // Core peers occupy the same column. Route their bundle outside it.
    const edge = a.y < hostLayer ? -1 : 1;
    const startY = a.y === b.y ? a.y + edge*a.h/2 : y;
    const curve = a.y === b.y
      ? `C${point(x,startY+edge*46)} ${point(end,startY+edge*46)} ${point(end,startY)}`
      : a.shared
      ? `Q${point(x, b.y)} ${point(b.x - b.span / 2, b.y)}`
      : `C${point(x, mid)} ${point(end, mid)} ${point(end, to)}`;
    if (lost) tip += tr(` · 模拟中断 ${lost} 条`,` · ${lost} simulated cuts`);
    const path = `<path class="cable ${kind}${mark}${lost ? " fabricCut" : ""}${previewLink ? " routeLink route"+plane : ""}" d="M${point(x, startY)} ${curve}" stroke="${shade[plane]}" stroke-opacity="${opacity}" stroke-width="${stroke}" fill="none"><title>${esc(tip)}</title></path>`;
    if (hot || previewLink || lost) bright += path;
    else normal += path;
  }
  for (const u of uplinks) {
    wire(
      location.get(u.Spine),
      location.get(u.Leaf),
      byName.get(u.Leaf).Plane,
      "uplink",
      endpointLabel(u.Spine, switchPort(u.Spine, u.SpinePort)) +
        " ↔ " + endpointLabel(u.Leaf, switchPort(u.Leaf, u.LeafPort)),
      highlighted(u), preview?.matches(u), preview?.broken(u),
    );
  }
  for (const c of access) {
    const tip = endpointLabel(c.Leaf, switchPort(c.Leaf, c.LeafPort)) +
      " ↔ " + endpointLabel(c.Name, netdev(c));
    wire(
      location.get(c.Leaf),
      hcaPositions.get(c) || location.get(c.Name),
      c.Plane,
      "access",
      [tip, bondLabel(c), "R" + c.Rail, plannedAddress(c)].filter(Boolean).join(" · "),
      hotAccess(c), preview?.matches(c),
    );
  }
  for (const box of new Set(location.values())) {
    const peer = line => line.a === box ? line.b : line.a;
    for (const side of [box.left, box.right]) {
      if (!side || side.length < 2) continue;
      side.sort((a, b) => peer(a).x - peer(b).x);
      const gap = Math.min(14, (box.span - 16) / (side.length - 1));
      side.forEach((line, i) => {
        line[line.a === box ? "x" : "end"] = box.x + (i - (side.length - 1) / 2) * gap;
      });
    }
  }
  for (const line of wires) draw(line);
  for (const { a, b, plane, kind, count, path, lost } of bundles.values()) {
    const tip = a.name + " ↔ " + b.name + " · " + count + tr(" 条物理链路", " physical links");
    draw({ a, b, plane, kind, tip, path, lost, x: a.x, end: b.x });
  }
  const hint = focusHost
    ? tr(
        "当前服务器 · 按轨道核对网卡与接入端口",
        "Selected server · Check NICs and access ports by rail",
      )
    : overview
      ? tr(
          "分组总览 · 悬停查看链路数量 · 点击 Node 组展开",
          "Grouped view · Hover for link counts or click a Node group to expand it",
        )
      : tr(
          "每条线对应一个物理连接 · 悬停查看两端端口 · 点击设备高亮接线",
          "Each line represents a cable. Hover for ports or select a device to highlight its links.",
        );
  return `<div class="row"><small>${hint}</small><small>${uplinks.length}${tr(" 条上联", " uplinks")}　${access.length}${tr(" 条 HCA 接入", " HCA links")}</small></div>
  <svg viewBox="${vertical ? -before : 0} ${vertical ? 0 : -before} ${width + (vertical ? before + after : 0)} ${height + (vertical ? 0 : before + after)}" data-width="${width + (vertical ? before + after : 0)}" data-groupable="${groupable}" data-layout="${vertical ? "vertical" : "horizontal"}" aria-label="${tr("轨道与平面物理接线", "Cabling by rail and plane")}">${backdrop}${normal}${bright}${boxes}</svg>`;
}

function environmentField(label, groups) {
  const values = [...new Set(groups.map(g => g.Label).filter(Boolean))].sort();
  return `<label>${tr("环境标签","Environment label")}<input name="Environment" list="environmentChoices" maxlength="48" value="${esc(label || "")}" placeholder="${tr("选择或输入，留空自动分组","Select or type, blank for automatic grouping")}"></label>
    <datalist id="environmentChoices">${values.map(v=>`<option value="${esc(v)}"></option>`).join("")}</datalist>`;
}

function editDeviceEnvironments(group, signal, groups) {
  const dialog = document.createElement("dialog");
  dialog.className = "envEditor";
  dialog.innerHTML = `<form><h2>${tr("编辑环境标签","Edit environment label")}</h2>
    <p>${tr(`已选 ${group.Devices.length} 台设备，同标签设备归入同一环境。留空恢复自动分组。`,`Label ${group.Devices.length} selected devices. Leave blank for automatic grouping.`)}</p>
    <small>${esc(group.Members.slice(0,4).map(deviceLabel).join(" · "))}${group.Members.length>4?" …":""}</small>
    ${environmentField(group.Label, groups)}
    <p class="failure" role="alert"></p><div class="buttons"><button type="button">${tr("取消","Cancel")}</button>
    <button class="add" type="submit">${tr("保存","Save")}</button></div></form>`;
  dialog.querySelector("button").onclick = () => dialog.close();
  dialog.onclose = () => dialog.remove();
  dialog.querySelector("form").onsubmit = async event => {
    event.preventDefault();
    const submit = dialog.querySelector("[type=submit]");
    submit.disabled = true;
    try {
      const r = await account.request("/api/v1/topology/labels", {
        method:"PUT", headers:{"Content-Type":"application/json"}, signal,
        body: JSON.stringify({Devices:group.Devices, Label:dialog.querySelector("input").value.trim()}),
      });
      if (!r.ok) throw Error(await account.errorText(r));
      dialog.close();
      const url = new URL(location.href);
      if (url.searchParams.has("environment")) url.searchParams.delete("environment");
      if (!signal.aborted) navigate(url,"refresh");
    } catch (err) {
      dialog.querySelector("[role=alert]").textContent = err.message;
      submit.disabled = false;
    }
  };
  document.body.append(dialog);
  signal.addEventListener("abort",()=>dialog.close(),{once:true});
  dialog.showModal();
}
