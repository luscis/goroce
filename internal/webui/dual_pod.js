// One physical link can carry many VRFs. Count it once, and match both
// sides of each Core before adding capacities. Rates are in Gbit/s.
function dualPodBudget(source, target, links, endpoints, switchesByName, available, cut) {
  const planes = new Map(["A", "B"].map(p => [p, {access:0, cores:new Map(), peers:new Map(), rate:new Set()}]));
  for (const c of endpoints) {
    if (switchesByName.get(c.Leaf)?.Pod !== source) continue;
    if (!c.LinkGbps || !planes.has(c.Plane)) return;
    planes.get(c.Plane).access += c.LinkGbps;
  }
  for (const u of links) {
    const spine = switchesByName.get(u.Leaf);
    if (!["spine","core"].includes(spine?.Role) || ![source, target].includes(spine.Pod)) continue;
    if (!u.LinkGbps || !planes.has(spine.Plane)) return;
    const p = planes.get(spine.Plane);
    p.rate.add(u.LinkGbps);
    if (!available(u.Leaf) || !available(u.Spine) || cut(u.Leaf,u.Spine)) continue;
    if (spine.Role === "core") {
      const [a,b] = spine.Pod === source ? [u.Leaf,u.Spine] : [u.Spine,u.Leaf];
      if (switchesByName.get(b)?.Pod !== target || switchesByName.get(a)?.Pod !== source) continue;
      const key = JSON.stringify([a,b]);
      p.peers.set(key,(p.peers.get(key) || 0)+u.LinkGbps);
      continue;
    }
    if (!p.cores.has(u.Spine)) p.cores.set(u.Spine, [0, 0]);
    p.cores.get(u.Spine)[spine.Pod === source ? 0 : 1] += u.LinkGbps;
  }
  for (const p of planes.values()) {
    if (!p.access || !p.rate.size) return;
    p.capacity = [...p.cores.values()].reduce((total,[a,b]) => total + Math.min(a,b), 0);
    // Each paired Core has exactly one remote peer. A failure can make
    // any of the three segments the bottleneck in either direction.
    const used = new Set();
    for (const [key,rate] of p.peers) {
      const [a,b] = JSON.parse(key);
      if (used.has(a) || used.has(b)) return;
      used.add(a);
      used.add(b);
      p.capacity += Math.min(p.cores.get(a)?.[0] || 0,rate,p.cores.get(b)?.[1] || 0);
    }
  }
  return planes;
}

function mountPodBudget(container, controls, changed) {
  const box = document.createElement("div");
  box.hidden = true;
  box.innerHTML = `<div class="actions"><strong>${tr("跨 Pod 单向出口","One-way inter-Pod egress")}</strong>
    <label>${tr("跨 Pod 占接入线速","Inter-Pod share of line rate")}
      <input id="podShare" type="number" min="0" max="100" step="any" value="10" required> %</label>
    <label>${tr("最忙链路 / 平均负载","Peak link / mean load")}
      <input id="podSkew" type="number" min="1" step="any" value="1" required> ×</label></div>
    <div id="podBudget"></div>`;
  container.before(box);
  const share = box.querySelector("#podShare"), skew = box.querySelector("#podSkew");
  const report = box.querySelector("#podBudget");
  const inputs = box.querySelector(".actions");
  if (controls) controls.append(inputs);
  let budget, failed, direction;
  const fmt = n => Number((n/1000).toFixed(4)) + " Tb/s";
  function render() {
    if (!share.checkValidity() || !skew.checkValidity()) {
      report.textContent = tr("占比应在 0–100% 之间，负载倍数至少为 1。","Enter 0–100% and a peak ratio of at least 1.");
      return;
    }
    const rows = [], loads = [];
    const advice = [];
    for (const [plane,p] of budget) {
      const moved = failed ? budget.get(failed).access : 0;
      const demand = failed === plane ? 0 : (p.access + moved)*share.valueAsNumber/100;
      const margin = p.capacity/skew.valueAsNumber - demand;
      if (demand > p.capacity) {
        advice.push(plane + tr(" 平面总量超限，先减少跨 Pod 流量。"," exceeds capacity. Reduce inter-Pod demand."));
      } else if (margin < 0) {
        const limit = Math.floor(100 * p.capacity / demand) / 100;
        advice.push(plane + tr(` 平面偏斜过高，目标峰均比 ≤ ${limit}×。检查 ECMP 成员及流量分布。`,
          ` needs a peak/mean ratio ≤ ${limit}×. Check ECMP members and flow distribution.`));
      }
      const status = failed === plane ? tr("离线","Offline") :
        (margin < 0 ? tr("缺口 ","Shortfall ") : tr("余量 ","Headroom ")) + fmt(Math.abs(margin));
      loads.push({plane, demand:fmt(demand), capacity:fmt(p.capacity),
        ratio:p.capacity ? demand*skew.valueAsNumber/p.capacity : 0, offline:!p.capacity});
      rows.push(["P"+esc(plane), [...p.rate].join(" / ")+"G", fmt(p.capacity), fmt(demand), status]);
    }
    report.innerHTML = scrollTable([tr("平面","Plane"), tr("链路速率","Link rates"), tr("出口上限","Egress limit"),
      tr("预计需求","Demand"), tr("计入偏斜","After skew")], rows) +
      advice.map(msg => `<p>${esc(msg)}</p>`).join("") +
      `<small>${esc(direction)} · ${tr("按全 Pod 所有轨道计算。仅一侧出口中断时假设需求全部转移。仅估算 Core 出口，端口切换和 RDMA 恢复须另测。",
        "All rails in this Pod. Losing one side shifts all demand to the other. Core egress estimate only. Verify endpoint failover and RDMA recovery separately.")}</small>`;
    return loads;
  }
  share.oninput = skew.oninput = changed;
  return (source, target, available, cut) => {
    box.hidden = inputs.hidden = true;
    if (!source || !target || !acrossPods(source,target) || !source.LinkGbps || !target.LinkGbps) return;
    const a = podOf(source), b = podOf(target);
    if (!plan.DualPlaneRails && ![a,b].every(id => plan.DualPlanePods?.includes(id))) return;
    budget = dualPodBudget(a, b, uplinks, access, byName, available, cut);
    if (!budget) return;
    // If both sides fail, report the unmet demand on each original side.
    const lost = [...budget.keys()].filter(side => !budget.get(side).capacity);
    failed = lost.length === 1 ? lost[0] : null;
    direction = podName(a) + " → " + podName(b);
    box.hidden = inputs.hidden = false;
    return render();
  };
}

// One illustrative route per available rail and side, including each
// traversed Core. These are not observed ECMP decisions.
function plannedPathPreview(source, target, fault, available, cut) {
  const links = new Set(), devices = new Set(), routes = [], rails = new Set();
  const up = (lower,upper) => lower + "/" + upper;
  const through = (a,b,hops) => {
    if (fault.neighbor === JSON.stringify([a.Name,a.Netdev]) ||
        fault.neighbor === JSON.stringify([b.Name,b.Netdev])) return;
    if (a.Rail !== b.Rail || a.Plane !== b.Plane) return;
    links.add(cableKey(a));
    links.add(cableKey(b));
    for (const name of hops) devices.add(name);
    for (let i=1;i<hops.length;i++) {
      links.add(up(hops[i-1],hops[i]));
      links.add(up(hops[i],hops[i-1]));
    }
    rails.add(a.Rail);
    routes.push({rail:a.Rail,side:a.Plane,hops});
  };
  const matches = c => links.has(c.Spine ? up(c.Leaf,c.Spine) : cableKey(c));
  const role = names => {
    const src = names.includes(source), dst = names.includes(target);
    if (src || dst) return src && dst ? "both" : src ? "source" : "target";
    if (names.every(n => !available(n))) return "offline";
    return names.some(n => devices.has(n)) ? "via" : "";
  };
  const broken = u => cut(u.Leaf,u.Spine);
  return {source,target,through,matches,broken,role,routes,rails};
}

// Keep the two endpoints visible even when they share a folded Leaf group.
function previewGroups(items, preview, name) {
  if (!preview?.scope || items.length < 2) return [items];
  const endpoints = [], peers = [];
  for (const item of items) {
    const id = name(item);
    if (id === preview.source || id === preview.target) endpoints.push([item]);
    else peers.push(item);
  }
  if (peers.length) endpoints.push(peers);
  return endpoints;
}

function renderPathPreview(box, route) {
  box.hidden = !route;
  if (!route) {
    box.replaceChildren();
    return;
  }
  const {source,target,routes,rails,loads} = route;
  const sample = routes.map(r => "R"+r.rail+" / P"+r.side+" · "+r.hops.join(" → ")).join("\n");
  const load = (loads || []).map(p => {
    const status = p.offline ? tr("离线","Offline") : p.demand+" / "+p.capacity;
    return `<span class="pathLoad" data-side="${p.plane}" data-over="${p.ratio>1}"><b>P${p.plane}</b>
      <meter min="0" max="1" value="${Math.min(1,p.ratio)}"></meter>${esc(status)}
      ${p.ratio>1 ? tr("超限","Overload") : ""}</span>`;
  }).join("");
  box.innerHTML = `<strong>${route.scope ? esc(route.scope)+" · " : ""}${esc(source)} → ${esc(target)}</strong>
    <span title="${esc(sample)}">${tr("可达轨道","Reachable rails")} ${rails.size}/${route.total} ·
    ${routes.length} ${tr("条示例路径","sample paths")}</span>${load}
    <button type="button" id="clearPreview">${tr("取消高亮","Clear highlight")}</button>`;
}
