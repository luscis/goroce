// Build one scene for the selected scope. A shared Core or server appears
// once even when it has links to multiple planes or LLDP-only devices.
function spatialLayout(scope, rail, expanded, observed, assets, groupByName, nodeGroups = new Map()) {
  const {Switches, Hosts, Uplinks} = scope;
  const nodes = [], byDevice = new Map(), bands = [];
  const servers = Hosts.map(host => ({host, ports:[]}));
  const known = new Set([...Switches, ...Hosts].map(d => d.Name));
  const other = [];
  for (const device of assets) {
    if (known.has(device.Name)) continue;
    if (device.Driver.startsWith("linux")) servers.push({host:device, ports:[]});
    else other.push({Name:device.Name, Role:displaySwitchRole(device.Name)});
  }
  const shared = Switches.filter(sharedCore);
  const domains = [...new Set(Switches.filter(s => !sharedCore(s)).map(s => s.Plane))].sort();
  // Name-based tiers affect placement only. Keep these devices unassigned.
  if (other.length) domains.push(null);
  const width = Math.max(1200, 600*domains.length);
  const center = (i, count, span) => ((i + .5) / count - .5) * span;
  const columns = domains.length === 1 ? 8 : 4;
  const rows = [0, 0, 0];
  let groupable = false;
  function add(items, level, x, color, label, lane, row = 0) {
    const node = {items, level, x, color, label, lane, row, edges:new Map()};
    rows[level] = Math.max(rows[level], row+1);
    nodes.push(node);
    for (const item of items) byDevice.set(item.Name, node);
  }
  function switchesAt(items, level, x, span, count, color, offset = 0) {
    for (let i=0; i<items.length; i+=count) {
      const batch = items.slice(i,i+count);
      batch.forEach((s,j) => add([s], level, x+center(j,batch.length,span),
        color, s.Name, "", offset+i/count));
    }
  }
  switchesAt(shared, 0, 0, shared.length <= 2 ? 660 : 1100, 4, "#f6b94c");
  const sharedRows = rows[0];
  for (const [index, plane] of domains.entries()) {
    const x = center(index, domains.length, width-40);
    const span = domains.length === 1 ? 1100 : 544;
    const color = plane === null ? "#a5c9ff" : plane === "A" ? "#3fd8b0" : plane === "B" ? "#bb9aff" :
      ["#69bcff","#f6b94c","#fd9aa1","#83d5da"][index%4];
    const here = plane === null ? other : Switches.filter(s => s.Plane === plane);
    const perRow = columns/2;
    switchesAt(here.filter(s => s.Role === "core"), 0, x, span, perRow, plane === null ? "#f6b94c" : color, sharedRows);
    switchesAt(here.filter(s => s.Role === "spine"), 1, x, span, perRow, color);
    const leaves = here.filter(s => s.Role === "leaf" || s.Role === "switch");
    const groups = new Map();
    for (const leaf of leaves) {
      const ids = served.get(leaf.Name);
      const lane = rail || (ids?.size === 1 ? [...ids][0] : "");
      // Keep switches from unrelated environments and unassigned LLDP
      // endpoints distinct, even if their rail numbers coincide.
      const key = JSON.stringify([groupByName.get(leaf.Name), lane, lane ? "" : leaf.Name]);
      if (!groups.has(key)) groups.set(key, {lane, items:[]});
      groups.get(key).items.push(leaf);
    }
    const stacks = [...groups.values()].sort((a,b) => a.lane.localeCompare(b.lane, undefined, {numeric:true}));
    if (stacks.some(g => g.items.length > 1)) groupable = true;
    const display = expanded && stacks.length === 1
      ? leaves.map(item => ({lane:stacks[0].lane, items:[item]})) : stacks;
    let first = 0;
    for (let start=0; start<display.length; start+=columns) {
      const row = display.slice(start, start+columns);
      row.forEach(({lane, items}, i) => {
        const at = x + center(i, row.length, domains.length === 1 ? 1140 : span);
        if (expanded || items.length === 1) {
          items.forEach((s,j) => add([s], 2, at, color, s.Name, lane, first+j));
        } else {
          add(items, 2, at, color, "R" + lane + " × " + items.length, lane, first);
        }
      });
      first += expanded ? Math.max(...row.map(g=>g.items.length)) : 1;
    }
    bands.push({x, plane, color, count:plane === null ? here.length : leaves.length});
  }
  for (const u of Uplinks) {
    const from = byDevice.get(u.Spine), to = byDevice.get(u.Leaf);
    if (!from || !to) continue;
    if (!from.edges.has(to)) from.edges.set(to, []);
    from.edges.get(to).push(u);
  }
  for (const server of servers) {
    const {host} = server;
    server.ports = (host.Connections || []).filter(c => byDevice.has(c.Leaf) && (!rail || c.Rail === rail))
      .map(c => ({...c, Name:host.Name}));
  }
  // Reserve only the tiers present, including in Leaf-only fabrics.
  const localCore = rows[0] > sharedRows;
  let top = rows[0] ? (localCore || shared.length > 2 ? 146 : 94) : 136;
  const levels = rows.map((count, level) => {
    const y = top;
    if (count) top += (count-1)*(level === 2 ? 88 : 124) + (level === 2 ? 163 : 185);
    return y;
  });
  // A folded group occupies one tile. Keep every member as a cable
  // endpoint so the link table and highlighted paths remain unchanged.
  const tiles = [], folded = new Map();
  for (const server of servers) {
    const group = nodeGroups.get(server.host.Name);
    if (group && !group.open) {
      if (!folded.has(group)) {
        const tile = {group, members:[]};
        folded.set(group, tile);
        tiles.push(tile);
      }
      folded.get(group).members.push(server);
    } else tiles.push({group, members:[server]});
  }
  return {nodes, bands, servers, tiles, byDevice, expanded, groupable, width, levels,
    bandY:nodes.length ? top : 0, observed};
}

function spatialMap(layout, degrees, focus, focusPort, trace) {
  const {nodes, bands, servers, tiles, byDevice, expanded, width, levels, bandY, observed} = layout;
  const middle = width/2;
  const tilt = .38*1200/width;
  const hostY = bandY + 125;
  const height = servers.length ? hostY + Math.ceil(tiles.length/8)*56 + 12 : bandY + 49;
  const yaw = degrees * Math.PI / 180, cos = Math.cos(yaw), sin = Math.sin(yaw);
  // Orthographic projection at a fixed elevation. Keep labels upright.
  const point = (n, dx=0, depth=0, dy=0) => [
    middle + cos*(n.x+dx) - sin*depth,
    levels[n.level] + n.row*(n.level === 2 ? 88 : 124) + tilt*sin*(n.x+dx) + .38*cos*depth + dy,
  ];
  const label = (x,y,value,color,size=18,weight=500) =>
    `<text x="${x}" y="${y}" text-anchor="middle" style="fill:${color};font-size:${size}px;font-weight:${weight}">${esc(value)}</text>`;
  const active = new Set(), positions = new Map();
  const peers = new Set();
  for (const [a,b] of observed) {
    if (a.name === focus && (!focusPort || a.port === focusPort)) peers.add(b.name);
    if (b.name === focus && (!focusPort || b.port === focusPort)) peers.add(a.name);
  }
  const traced = c => trace.links.has(cableKey(c));
  const mark = c => !trace || !c ? "" : trace.point === cableKey(c) ? " congestedLink"
    : trace.branch ? " inferredLink" : " contributorLink";
  const drawAccess = !focus && servers.reduce((sum,s) => sum+s.ports.length, 0) <= 32;
  let ordinary = "", bright = "", boxes = "";
  for (const n of nodes) {
    const targets = [...n.edges.keys()].sort((a,b) => a.x-b.x);
    targets.forEach((to,i) => {
      const cables = n.edges.get(to);
      const selected = focus && cables.find(c => trace ? traced(c) : matchesUplink(c, focus, focusPort));
      const hot = !!selected;
      if (hot) {
        active.add(n);
        active.add(to);
      }
      const [x,y] = point(n, ((i+.5)/targets.length-.5)*120, 22, 13);
      const side = n.x < to.x ? -1 : 1;
      const [u,v] = point(to, side*18);
      const bend = (v-y)*.4;
      let d = `M${x},${y} C${x},${y+bend} ${u},${v-bend} ${u},${v}`;
      if (to.row && to.level === 2) {
        // Route past the other Leaf switches in the same column.
        const [a,b] = point(to, side*60);
        const turn = b-to.row*88-38;
        d = `M${x},${y} C${x},${y+48} ${a},${turn-48} ${a},${turn} V${b-24} Q${a},${b} ${u},${v}`;
      }
      const c = selected || cables[0];
      const title = cables.length === 1 || (hot && (focusPort || trace))
        ? `${c.Spine} ${switchPort(c.Spine,c.SpinePort)} ↔ ${c.Leaf} ${switchPort(c.Leaf,c.LeafPort)}`
        : n.label + " ↔ " + to.label + " · " + cables.length + tr(" 条链路"," links");
      const path = `<path d="${d}" stroke="#060709" stroke-width="7"/><path class="cable uplink${mark(selected)}" data-count="${cables.length}" d="${d}" stroke="${to.color}" stroke-width="${hot ? 4 : n.level ? 2 : 3}" stroke-opacity="${hot ? 1 : focus ? .17 : n.level ? .65 : .94}"><title>${esc(title)}</title></path>`;
      if (hot) bright += path;
      else ordinary += path;
    });
  }
  if (servers.length) {
    boxes += label(middle, bandY+80, tr("服务器","Servers")+" · "+servers.length, "#c8daee", 20);
  }
  tiles.forEach(({group, members}, i) => {
    const {host} = members[0];
    const ports = members.flatMap(s => s.ports);
    const row = Math.floor(i/8), columns = Math.min(8, tiles.length-row*8);
    const x = middle + (i%8-(columns-1)/2)*146, y = hostY + row*56;
    const selected = host.Name === focus;
    for (const member of members) positions.set(member.host.Name, [x,y]);
    const related = focus ? ports.filter(c => trace ? traced(c) : matchesAccess(c, focus, focusPort)) : [];
    const shown = drawAccess ? ports : related;
    // Draw access lines on selection so a dense fabric never obscures
    // server labels. Each end still identifies the actual interface.
    for (const [j,c] of shown.entries()) {
      const leaf = byDevice.get(c.Leaf);
      active.add(leaf);
      const side = leaf.x < 0 ? -1 : 1;
      const [a,b] = point(leaf, side*40, 12, 7);
      const via = middle + cos*leaf.x + side*60;
      const end = x + (j-(shown.length-1)/2)*Math.min(11,94/shown.length);
      const title = c.Leaf + " " + switchPort(c.Leaf,c.LeafPort) +
        " ↔ " + c.Name + " " + netdev(c) + " · R" + c.Rail;
      const gutter = x + (a < x ? -72 : 72);
      const d = `M${a},${b} Q${via},${b} ${via},${b+20} V${bandY-18} C${via},${bandY+28} ${gutter},${bandY+46} ${gutter},${hostY-24} V${y-22} Q${gutter},${y-12} ${end},${y-12} V${y}`;
      bright += `<path class="cable access${mark(c)}" d="${d}" data-count="1" stroke="${leaf.color}" stroke-width="2" stroke-opacity="${drawAccess ? .45 : .85}"><title>${esc(title)}</title></path>`;
    }
    const highlighted = related.length || members.some(m => peers.has(m.host.Name));
    if (members.length > 1) {
      const caption = group.label.length > 15 ? group.label.slice(0,14)+"…" : group.label;
      boxes += `<a href="#nodeGroups" data-role="node-group" data-node-group="${group.id}" data-node-start="${group.id}">
        <title>${esc(tr("展开 ", "Expand ")+group.label+" · "+members.length+" Node")}</title>
        <rect x="${x-64}" y="${y-8}" width="128" height="44" rx="6" stroke="${highlighted ? "#ffce73" : "#76baff"}" fill="#17324a"/>` +
        label(x,y+9,caption,"#e1edfc",14) + label(x,y+27,"+ "+members.length+" Node","#98ccff",13) + "</a>";
      return;
    }
    const color = selected ? "#ffce73" : highlighted ? "#80c7ff" : "#849eb9";
    const name = host.Name.length > 12 ? host.Name.slice(0,11)+"…" : host.Name;
    const dx = -sin*16;
    boxes += `<a data-role="node"${group ? ' data-node-start="'+group.id+'"' : ""} href="/topology?device=${encodeURIComponent(host.Name)}&amp;view=3d${expanded ? "&amp;expanded=1" : ""}"${selected ? ' data-focus="true"' : ""}>
      <title>${esc([host.Name,...ports.map(c=>"R"+c.Rail+" "+netdev(c)+" ↔ "+c.Leaf)].join(" · "))}</title>
      <path d="M${x-61} ${y}l${dx} -7h122l${-dx} 7z" fill="#293748" stroke="${color}"/>
      <rect x="${x-61}" y="${y}" width="122" height="30" rx="3" fill="${selected ? "#49371c" : highlighted ? "#173955" : "#15202c"}" stroke="${color}" stroke-width="${selected ? 2 : 1}"/>
      <circle cx="${x-51}" cy="${y+15}" r="3" fill="${color}"/>` +
      label(x+4,y+21,name,selected ? color : "#e1edfc",16) + "</a>";
  });
  for (const n of nodes) {
    const leaf = n.level === 2, core = n.level === 0;
    const chosen = n.items.find(s => s.Name === focus);
    const item = chosen || n.items[0];
    const half = leaf ? 44 : core ? 95 : 82, depth = leaf ? 17 : 30;
    const h = leaf ? 7 : 18, count = Math.min(n.items.length,4);
    const edge = n.color;
    const poly = (pts,fill) =>
      `<polygon points="${pts.join(" ")}" fill="${fill}" stroke="${edge}" stroke-width="${chosen ? 2 : 1}" stroke-linejoin="round"/>`;
    const [x,y] = point(n);
    if (n.items.some(s => peers.has(s.Name))) active.add(n);
    for (const device of n.items) positions.set(device.Name, [x,y]);
    const offset = tilt*Math.abs(sin)*half + .38*cos*depth;
    const limit = leaf ? 11 : 18;
    const caption = n.label.length > limit ? n.label.slice(0,limit-1)+"…" : n.label;
    const cy = core ? y-offset-14 : y+offset+count*(h+2)+23;
    const grouped = n.items.length > 1;
    const href = "/topology?device=" + encodeURIComponent(item.Name) + "&amp;view=3d" +
      (expanded || grouped ? "&amp;expanded=1" : "");
    boxes += `<a data-role="${esc(item.Role)}"${grouped ? ' data-group="true"' : ""} href="${href}"${chosen ? ' data-focus="true"' : ""} opacity="${!focus || chosen || active.has(n) ? 1 : .46}"><title>${esc(n.items.map(s=>s.Name).join(" · "))}</title>`;
    for (let row=count-1;row>=0;row--) {
      const p = (dx,z,dy=0) => point(n,dx,z,row*(h+2)+dy);
      const side = sin > 0 ? half : -half;
      boxes += poly([p(side,-depth),p(side,depth),p(side,depth,h),p(side,-depth,h)],"#12202c");
      boxes += poly([p(-half,depth),p(half,depth),p(half,depth,h),p(-half,depth,h)],"#192531");
      boxes += poly([p(-half,-depth),p(half,-depth),p(half,depth),p(-half,depth)],
        `color-mix(in srgb,${edge} ${chosen ? 45 : 18}%,#131c26)`);
      const ports = leaf ? 8 : 14;
      for (let i=0;i<ports;i++) {
        const dx = (2*(i+.5)/ports-1)*(half-7);
        boxes += `<path d="M${p(dx,depth,h*.27)} L${p(dx,depth,h*.73)}" stroke="${edge}" stroke-width="5"/>`;
      }
    }
    const w = Math.max(74,caption.length*10+12);
    boxes += `<rect x="${x-w/2}" y="${cy-19}" width="${w}" height="26" rx="5" fill="#060709"/>` +
      label(x,cy,caption,chosen ? edge : "#eef4fb");
    if (leaf && !grouped && n.lane && !n.row)
      boxes += label(x,y-offset-9,"R"+n.lane,edge,15);
    boxes += "</a>";
  }
  for (const band of bands) {
    const x = middle + band.x;
    const title = band.plane === null ? defaultPlaneLabel + " · " + band.count + tr(" 台交换机"," switches")
      : tr("平面 ","Plane ")+band.plane+" · "+band.count+" Leaf";
    boxes += `<path d="M${x-236},${bandY}h472" stroke="${band.color}" stroke-opacity=".6" stroke-width="1"/>` +
      label(x,bandY+24,title,band.color,15,400);
  }
  // Preserve reporter direction and port navigation for LLDP-only
  // links, including same-tier peers outside the planned fabric.
  const parallels = new Map();
  for (const [a,b,oneWay] of observed) {
    if (!positions.has(a.name) || !positions.has(b.name)) continue;
    const [x,y] = positions.get(a.name), [u,v] = positions.get(b.name);
    const key = JSON.stringify([a.name,b.name].sort());
    const i = parallels.get(key) || 0;
    parallels.set(key,i+1);
    const hot = [a,b].some(e => e.name===focus && (!focusPort || e.port===focusPort));
    const bend = (i%8)*12;
    const d = Math.abs(v-y)<110
      ? `M${x},${y} Q${(x+u)/2},${Math.max(-Math.min(y,v)+12,Math.min(y,v)-100-bend)} ${u},${v}`
      : `M${x},${y} C${x+bend},${(y+v)/2} ${u+bend},${(y+v)/2} ${u},${v}`;
    const title = lldpType(oneWay)+" · "+endpointLabel(a.name,a.port)+(oneWay ? " → " : " ↔ ")+endpointLabel(b.name,b.port);
    const path = `<a href="/topology?device=${encodeURIComponent(a.name)}&amp;port=${encodeURIComponent(a.port)}&amp;view=3d"><title>${esc(title)}</title><path class="cable observed${oneWay ? " oneWay" : ""}" d="${d}" stroke="${oneWay ? oneWayColor : verifiedColor}" stroke-width="${hot ? 4 : 2}" stroke-opacity="${hot ? 1 : focus ? .18 : .8}"/></a>`;
    if (hot) bright += path;
    else ordinary += path;
  }
  return `<svg data-layout="3d" data-groupable="${layout.groupable}" data-width="${width}" viewBox="0 0 ${width} ${height}" aria-label="${tr("立体网络拓扑","3D network topology")}"><g fill="none">${ordinary}${bright}</g>${boxes}</svg>`;
}
