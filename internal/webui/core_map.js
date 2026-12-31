// Split the largest batches without merging rails or duplicating devices.
// Both diagrams use the number of visible Spine symbols as a lower bound.
function splitLeafBatches(batches, spineCount) {
  if (batches.length >= spineCount) return batches;
  const parts = batches.map(() => 1);
  for (let count = batches.length; count < spineCount; count++) {
    let largest = -1;
    for (let i = 0; i < batches.length; i++) {
      if (parts[i] >= batches[i].length) continue;
      if (largest < 0 || batches[i].length / parts[i] > batches[largest].length / parts[largest])
        largest = i;
    }
    if (largest < 0) break;
    parts[largest]++;
  }
  return batches.flatMap((items,i) => {
    const size = items.length / parts[i];
    return Array.from({length:parts[i]}, (_,j) =>
      items.slice(Math.round(j*size),Math.round((j+1)*size)));
  });
}

// Membership keeps stacks independent even when several Pods share a rail.
function switchGroupKey(items) {
  return JSON.stringify(items.map(item => item.Name));
}

function switchGroupAttribute(items) {
  return items.length > 1 ? ' data-group="' + esc(switchGroupKey(items)) + '"' : "";
}

// Build one scene for the selected scope. A shared Core or server appears
// once even when it has links to multiple planes or LLDP-only devices.
function spatialLayout(scope, rail, expanded, observed, inventory, groupByName, nodeGroups, vertical) {
  const {Switches, Hosts, Uplinks, Devices, compactNodes, dualPod} = scope;
  const open = items => expanded || scope.openSwitchGroups.has(switchGroupKey(items)) ||
    items.some(item => item.Name === scope.focus);
  const nodes = [], byDevice = new Map(), planeCounts = new Map();
  const servers = Hosts.map(host => ({host, ports:[]}));
  const known = new Set([...Switches, ...Hosts].map(d => d.Name));
  const other = [];
  for (const device of Devices) {
    if (known.has(device.Name)) continue;
    if (device.Driver.startsWith("linux")) servers.push({host:device, ports:[]});
    else other.push({Name:device.Name, Role:displaySwitchRole(device.Name)});
  }
  const shared = Switches.filter(sharedCore);
  const local = Switches.filter(s => s.Role !== "core");
  const pods = [...new Set(local.map(s => s.Pod).filter(Boolean))].sort();
  const paired = pods.length > 1 && local.every(s => dualPlanePod(s.Pod)) && !other.length;
  const scoped = paired || dualPod;
  const podPrefix = item => scoped ? podPlaneName(item.Pod,item.Plane)+" · " :
    pods.length > 1 && item.Pod ? podName(item.Pod)+" · " : "";
  const sides = [...new Set(Switches.filter(s => !sharedCore(s)).map(s => s.Plane))].sort();
  // Place the two local planes together. Each side's Core remains a
  // single physical tier with links to both Pods.
  const domains = paired ? pods.flatMap(pod => sides.filter(plane =>
    local.some(s => s.Pod === pod && s.Plane === plane)).map(plane => ({pod,plane})))
    : sides.map(plane => ({plane}));
  if (other.length) domains.push({plane:null});
  const width = Math.max(1200, 600*domains.length);
  const center = (i, count, span) => ((i + .5) / count - .5) * span;
  const columns = domains.length === 1 ? 8 : 4;
  const rows = [0, 0, 0];
  let groupable = compactNodes && Hosts.some(h => nodeGroups.has(h.Name));
  function add(items, level, x, color, label, lane, row = 0) {
    const node = {items, hca:hcas.summary(items), level, x, color, label, lane, row, edges:new Map()};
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
  if (paired) sides.forEach((side,i) => {
    const cores = Switches.filter(s => s.Role === "core" && !s.Pod && !sharedCore(s) && s.Plane === side);
    switchesAt(cores,0,center(i,sides.length,width-40),(width-40)/sides.length,4,planeColor(side),sharedRows);
  });
  for (const [index, {plane,pod}] of domains.entries()) {
    const x = center(index, domains.length, width-40);
    const span = domains.length === 1 ? 1100 : 544;
    const color = planeColor(plane);
    const here = plane === null ? other : Switches.filter(s => s.Plane === plane && (!pod || s.Pod === pod));
    const perRow = columns/2;
    switchesAt(here.filter(s => s.Role === "core"), 0, x, span, perRow, plane === null ? "#f6b94c" : color, sharedRows);
    const spines = here.filter(s => s.Role === "spine");
    const leaves = here.filter(s => s.Role === "leaf" || s.Role === "switch");
    const byEnvironment = new Map();
    function environment(item) {
      const id = JSON.stringify([groupByName.get(item.Name), item.Pod]);
      if (!byEnvironment.has(id)) byEnvironment.set(id, {spines:[], rails:new Map()});
      return byEnvironment.get(id);
    }
    function laneOf(leaf) {
      const ids = served.get(leaf.Name);
      return rail || (ids?.size === 1 ? [...ids][0] : "");
    }
    for (const spine of spines) environment(spine).spines.push(spine);
    for (const leaf of leaves) {
      const groups = environment(leaf).rails;
      // Without a known rail a switch remains its own group.
      const key = laneOf(leaf) || leaf;
      if (!groups.has(key)) groups.set(key, []);
      groups.get(key).push(leaf);
    }
    const display = [], spineRows = [];
    for (const env of byEnvironment.values()) {
      // Only stack dense, equivalent Spines. Compare the full set of
      // physical neighbors, including parallel links and Core uplinks.
      const stacks = new Map();
      for (const spine of env.spines) {
        const peers = connections.get(spine.Name);
        const key = env.spines.length > 4 && peers?.length
          ? JSON.stringify(peers.map(([,name]) => name).sort()) : spine;
        if (!stacks.has(key)) stacks.set(key, []);
        stacks.get(key).push(spine);
      }
      if (stacks.size < env.spines.length) groupable = true;
      for (const items of stacks.values()) {
        if (open(items)) spineRows.push(...items.map(s => [s]));
        else spineRows.push(items);
      }
      // The lower bound is the number of displayed stacks, not chassis.
      const batches = splitLeafBatches([...env.rails.values()], stacks.size);
      if (batches.some(items => items.length > 1)) groupable = true;
      const ordinal = new Map();
      for (const items of batches) {
        const lane = laneOf(items[0]);
        const split = lane && env.rails.get(lane).length > items.length;
        ordinal.set(lane, (ordinal.get(lane) || 0) + 1);
        const label = (scoped ? "" : podPrefix(items[0])) + "R" + lane + (split ? "·" + ordinal.get(lane) : "");
        if ((open(items) || (dualPod && rail)) && env.rails.size === 1)
          for (const item of items) display.push({lane, items:[item]});
        else display.push({lane, items, label});
      }
    }
    for (let i=0; i<spineRows.length; i+=perRow) {
      const row = spineRows.slice(i,i+perRow);
      row.forEach((items,j) => add(items, 1, x+center(j,row.length,span), color,
        items.length === 1 ? items[0].Name : podPrefix(items[0])+"Spine × "+items.length, "", i/perRow));
    }
    display.sort((a,b) => (a.items[0].Pod || "").localeCompare(b.items[0].Pod || "") ||
      a.lane.localeCompare(b.lane, undefined, {numeric:true}));
    let first = 0;
    for (let start=0; start<display.length; start+=columns) {
      const row = display.slice(start, start+columns);
      row.forEach(({lane, items, label}, i) => {
        const at = x + center(i, row.length, domains.length === 1 ? 1140 : span);
        if (items.length === 1 || open(items)) {
          items.forEach((s,j) => add([s], 2, at, color, s.Name, lane, first+j));
        } else {
          add(items, 2, at, color, label + " × " + items.length, lane, first);
        }
      });
      first += Math.max(...row.map(g => open(g.items) ? g.items.length : 1));
    }
    planeCounts.set(plane, (planeCounts.get(plane) || 0) + (plane === null ? here.length : leaves.length));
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
  const step = vertical ? [156, 156, scoped ? 146 : 116] : [245, 230, 174];
  let top = vertical ? (rows[0] > sharedRows || shared.length > 2 ? 146 : 126) : 184;
  if (paired) top += 85;
  const levels = rows.map((count, level) => {
    const y = top;
    if (count) top += (count-1)*step[level] + (vertical ? (level === 2 ? 164 : 188) : 268);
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
  for (const tile of tiles) tile.hca = hcas.summary(tile.members.map(m => m.host));
  // Align each Pod's servers under its own pair of planes, even when a
  // second row is needed. Unassigned devices retain the shared grid.
  const partitions = new Map(paired ? pods.map(pod => [pod,[]]) : []);
  if (paired) for (const tile of tiles) {
    const pod = byName.get(tile.members[0].ports[0]?.Leaf)?.Pod;
    if (!partitions.has(pod)) {
      partitions.clear();
      break;
    }
    partitions.get(pod).push(tile);
  }
  return {nodes, planeCounts, servers, tiles, byDevice, expanded, groupable, compactNodes, scoped, width, levels,
    partitions, inventory, isolated:scope.isolated, vertical, step, bandY:nodes.length ? top : 0, observed};
}

function spatialMap(layout, degrees, focus, focusPort, trace, preview) {
  const {nodes, servers, byDevice, expanded, levels, bandY, observed, inventory, vertical, step} = layout;
  const tiles = preview?.scope ? layout.tiles.flatMap(tile =>
    previewGroups(tile.members,preview,m => m.host.Name).map(members => ({
      group:tile.group, members, hca:hcas.summary(members.map(m => m.host))
    }))) : layout.tiles;
  const span = vertical ? layout.width : layout.width*.8;
  const middle = span/2;
  const tilt = .38*1200/layout.width;
  const hostStart = bandY + (vertical ? 92 : 82);
  const perLine = vertical ? 8 : 12;
  const pitch = vertical ? 64 : 152;
  const grids = layout.partitions.size ? [...layout.partitions] : [["",tiles]];
  const hostRows = Math.max(...grids.map(([,items]) => Math.ceil(items.length/perLine)));
  const length = servers.length ? hostStart + hostRows*pitch : bandY;
  const width = vertical ? layout.width : length;
  const height = vertical ? length : span;
  const yaw = degrees * Math.PI / 180, cos = Math.cos(yaw), sin = Math.sin(yaw);
  // Rotate the tier positions, keeping chassis and lettering upright.
  const point = (n, dx=0, depth=0, dy=0) => {
    const along = levels[n.level] + n.row*step[n.level];
    const across = middle + (vertical ? cos : .77)*n.x;
    const skew = tilt*sin*n.x;
    return [
      (vertical ? across : along + skew) + cos*dx - sin*depth,
      (vertical ? along + skew : across - 26) + tilt*sin*dx + .38*cos*depth + dy,
    ];
  };
  const trim = (text, max) => text.length > max ? text.slice(0,max-1)+"…" : text;
  const describe = name => {
    const device = inventory.get(name);
    return [name, spatialDescription(device), managementIP(device)].filter(Boolean).join(" · ");
  };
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
  // In a dense overview use a shared run per Leaf and a branch to each
  // Node. Keep one path per physical link for port lookup and tracing.
  const dense = !focus && servers.reduce((sum,s) => sum+s.ports.length, 0) > 32;
  let ordinary = "", bright = "", accessLines = "", boxes = "";
  for (const n of nodes) {
    const targets = [...n.edges.keys()].sort((a,b) => a.x-b.x);
    targets.forEach((to,i) => {
      const cables = n.edges.get(to);
      const selected = focus && cables.find(c => trace ? traced(c) : matchesUplink(c, focus, focusPort));
      const sample = preview && cables.find(preview.matches);
      const lost = preview ? cables.filter(preview.broken).length : 0;
      const hot = !!selected || !!sample || lost > 0;
      if (hot) {
        active.add(n);
        active.add(to);
      }
      const [x,y] = point(n, ((i+.5)/targets.length-.5)*120, 22, 13);
      const side = n.x < to.x ? -1 : 1;
      const [u,v] = point(to, side*18);
      const bend = (v-y)*.4;
      let d = `M${x},${y} C${x},${y+bend} ${u},${v-bend} ${u},${v}`;
      if (!vertical) {
        const [a,b] = point(n, n.level === 0 ? 92 : 79, 12, 10);
        const [c,e] = point(to, to.level === 2 ? -42 : -79);
        const mid = (a+c)/2;
        d = `M${a},${b} C${mid},${b} ${mid},${e} ${c},${e}`;
        if (to.row && to.level === 2) {
          const lane = e-40;
          const turn = c-to.row*step[2]-28;
          d = `M${a},${b} C${a+48},${b} ${turn-48},${lane} ${turn},${lane} H${c-24} Q${c},${lane} ${c},${e}`;
        }
      } else if (to.row && to.level === 2) {
        // Route past the other Leaf switches in the same column.
        const [a,b] = point(to, side*60);
        const turn = b-to.row*step[2]-38;
        d = `M${x},${y} C${x},${y+48} ${a},${turn-48} ${a},${turn} V${b-24} Q${a},${b} ${u},${v}`;
      }
      if (n.level === 0 && to.level === 0) {
        const [a,b] = point(n,0,-22), [c,e] = point(to,0,-22);
        const turn = 82 + (n.row+to.row)*step[0]/2;
        d = vertical ? `M${a},${b} C${a},${b-turn} ${c},${e-turn} ${c},${e}`
          : `M${a},${b} C${a-turn},${b} ${c-turn},${e} ${c},${e}`;
      }
      const c = selected || sample || cables[0];
      const title = cables.length === 1 || (hot && (focusPort || trace))
        ? `${c.Spine} ${switchPort(c.Spine,c.SpinePort)} ↔ ${c.Leaf} ${switchPort(c.Leaf,c.LeafPort)}`
        : n.label + " ↔ " + to.label + " · " + cables.length + tr(" 条链路"," links");
      const cuts = lost ? tr(` · 模拟中断 ${lost} 条`,` · ${lost} simulated cuts`) : "";
      const path = `<path d="${d}" stroke="#060709" stroke-width="7"/><path class="cable uplink${mark(selected)}${lost ? " fabricCut" : ""}${sample ? " routeLink route"+byName.get(c.Leaf).Plane : ""}" data-count="${cables.length}" d="${d}" stroke="${to.color}" stroke-width="${hot ? 4 : n.level ? 2 : 3}" stroke-opacity="${hot ? 1 : focus ? .17 : n.level ? .65 : .94}"><title>${esc(title+cuts)}</title></path>`;
      if (hot) bright += path;
      else ordinary += path;
    });
  }
  grids.forEach(([pod,items],index) => {
    const axis = span*(index+.5)/grids.length;
    const count = items.reduce((sum,t) => sum+t.members.length,0);
    if (count) boxes += label(vertical ? axis : hostStart, vertical ? bandY+48 : index*span/grids.length+30,
      (pod ? podName(pod)+" · " : "")+tr("服务器","Servers")+" · "+count, "#c8daee", 18);
    items.forEach((tile,i) => drawTile(tile,i,items.length,axis));
  });
  function drawTile({group, members, hca}, i, size, axis) {
    const {host} = members[0];
    const ports = members.flatMap(s => s.ports);
    const row = Math.floor(i/perLine), columns = Math.min(perLine, size-row*perLine);
    const along = hostStart + row*pitch;
    const across = axis + (i%perLine-(columns-1)/2)*(vertical ? 146 : 70);
    const x = vertical ? across : along, y = vertical ? along : across-10;
    const selected = host.Name === focus;
    for (const member of members) positions.set(member.host.Name, [x,y]);
    const related = focus ? ports.filter(c => trace ? traced(c) : matchesAccess(c, focus, focusPort)) : [];
    const shown = focus ? related : ports;
    // Collapsed server and Leaf groups can share hundreds of identical
    // paths. Retain individual port paths for focus and tracing.
    const bundles = new Map();
    if (layout.compactNodes && !focus && members.length > 1) {
      for (const c of shown) {
        const leaf = byDevice.get(c.Leaf);
        const bundle = bundles.get(leaf);
        if (bundle) {
          bundle.count++;
          if (preview?.matches(c)) bundle.port = c;
        }
        else bundles.set(leaf, {port:c, count:1});
      }
    }
    const paths = bundles.size ? [...bundles.values()].map(b => b.port) : shown;
    for (const [j,c] of paths.entries()) {
      const leaf = byDevice.get(c.Leaf);
      active.add(leaf);
      const count = bundles.get(leaf)?.count || 1;
      const title = count > 1
        ? leaf.label+" ↔ "+group.label+" · "+count+tr(" 条链路"," links")
        : c.Leaf + " " + switchPort(c.Leaf,c.LeafPort) +
        " ↔ " + c.Name + " " + netdev(c) + " · R" + c.Rail + (railNetworks.size ? " · " + plannedAddress(c) : "");
      let d;
      const side = leaf.x < 0 ? -1 : 1;
      if (dense) {
        const track = bandY + leaf.x/layout.width*64 - (vertical ? 0 : 46);
        // Use the gaps between rows and columns, outside the labels.
        if (vertical) {
          const [a,b] = point(leaf, side*40, 12, 7);
          const via = middle + cos*leaf.x + side*60;
          const gutter = x + side*69;
          const end = x + side*34;
          d = `M${a},${b} Q${via},${b} ${via},${b+18} V${track} H${gutter} V${y-20} Q${gutter},${y-12} ${end},${y-12} V${y}`;
        } else {
          const [a,b] = point(leaf,42,12,6);
          const lane = y + (side < 0 ? -14 : 52);
          d = `M${a},${b} Q${a+18},${b} ${a+18},${b-40} H${track} V${lane} H${x-74} Q${x-68},${lane} ${x-68},${y+20} H${x-60}`;
        }
      } else if (vertical) {
        const [a,b] = point(leaf, side*40, 12, 7);
        const via = middle + cos*leaf.x + side*60;
        const end = x + (j-(paths.length-1)/2)*Math.min(11,94/paths.length);
        const gutter = x + (a < x ? -72 : 72);
        d = `M${a},${b} Q${via},${b} ${via},${b+20} V${bandY-18} C${via},${bandY+28} ${gutter},${bandY+46} ${gutter},${hostStart-24} V${y-22} Q${gutter},${y-12} ${end},${y-12} V${y}`;
      } else {
        const [u,v] = point(leaf,42,12,6);
        const lane = y-16;
        const endY = y+20+(j-(paths.length-1)/2)*Math.min(6,32/paths.length);
        d = `M${u},${v} Q${u+18},${v} ${u+18},${v-42} H${bandY-82} C${bandY-40},${v-42} ${bandY-40},${lane} ${bandY},${lane} H${x-76} Q${x-69},${lane} ${x-69},${endY} H${x-60}`;
      }
      accessLines += `<path class="cable access${mark(c)}${preview?.matches(c) ? " routeLink route"+byName.get(c.Leaf).Plane : ""}" d="${d}" data-count="${count}" stroke="${leaf.color}"><title>${esc(title)}</title></path>`;
    }
    const routeRole = preview?.role(members.map(m => m.host.Name)) || "";
    const highlighted = related.length || members.some(m => peers.has(m.host.Name));
    if (members.length > 1) {
      const range = members.length === group.names.length ? group.label.replace(/^node-(?=\d)/i,"")
        : members[0].host.Name + tr(" 等"," et al.");
      const caption = trim(range,15);
      const summary = members.length+" Node"+(hca ? " · "+hca.total+" HCA" : "");
      boxes += `<a href="#detail" data-role="node-group" data-route-role="${routeRole}" data-node-group="${group.id}" data-node-start="${group.id}">
        <title>${esc(tr("展开 ", "Expand ")+group.label+" · "+summary+(hca ? " · "+hcaEach(hca) : ""))}</title>
        <rect x="${x-64}" y="${y-8}" width="128" height="44" rx="6" stroke="${highlighted ? "#ffce73" : "#76baff"}" fill="#17324a"/>` +
        label(x,y+9,caption,"#e1edfc",14) + label(x,y+27,"+ "+summary,"#98ccff",12) + "</a>";
      return;
    }
    const status = layout.isolated.get(host.Name);
    const color = selected ? "#ffce73" : highlighted ? "#80c7ff" : "#849eb9";
    const name = trim(host.Name.length > 12 ? host.Name.replace(/^node-(?=\d)/i,"") : host.Name,12);
    const ip = managementIP(inventory.get(host.Name));
    const detail = hca ? hcaPorts(hca) : ip || (ports.length ? ports.length + tr(" 个接入口", " ports") : spatialDescription(inventory.get(host.Name)));
    const dx = -sin*16;
    boxes += `<a data-role="node" data-route-role="${routeRole}"${group ? ' data-node-start="'+group.id+'"' : ""} href="/topology?device=${encodeURIComponent(host.Name)}&amp;view=3d${expanded ? "&amp;expanded=1" : ""}"${selected ? ' data-focus="true"' : ""}>
      <title>${esc([describe(host.Name),status?.hint,...ports.map(c=>"R"+c.Rail+" "+netdev(c)+" ↔ "+c.Leaf)].filter(Boolean).join(" · "))}</title>
      <path d="M${x-61} ${y}l${dx} -7h122l${-dx} 7z" fill="#293748" stroke="${color}"/>
      <rect x="${x-61}" y="${y}" width="122" height="${detail ? 44 : 30}" rx="3" fill="${selected ? "#49371c" : highlighted ? "#173955" : "#15202c"}" stroke="${color}" stroke-width="${selected ? 2 : 1}"/>
      <circle cx="${x-51}" cy="${y+15}" r="3" fill="${color}"/>` +
      label(x+4,y+(detail ? 19 : 21),name,selected ? color : "#e1edfc",16) +
      (detail ? label(x,y+36,trim(detail,15),"#acc6de",13,400) : "") + (status ? pendingBadge(x+55,y-4) : "") + "</a>";
  }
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
    const grouped = n.items.length > 1;
    const scopeLabel = layout.scoped && item.Pod && (!grouped || leaf) ?
      (leaf && !grouped && n.lane ? podRailName(item.Pod,n.lane)+" · P"+item.Plane : podPlaneName(item.Pod,item.Plane)) : "";
    const lane = !scopeLabel && leaf && !grouped && n.lane && !n.row ? "R"+n.lane : "";
    const name = leaf && !grouped && n.label.length > 11 ? n.label.replace(/^leaf-/i,"") : n.label;
    const caption = lane && !vertical ? trim(lane+" · "+name,14) : trim(name,leaf ? 11 : 18);
    const cy = y+offset+count*(h+2)+20;
    const device = inventory.get(item.Name);
    const model = spatialModel(device);
    const commonModel = model && n.items.every(s => spatialModel(inventory.get(s.Name)) === model);
    const details = [
      scopeLabel,
      n.hca ? (grouped ? hcaEach(n.hca) : n.hca.total+" HCA") : "",
      grouped && n.hca && n.hca.each !== String(n.hca.total) ? tr("合计 ", "Total ")+n.hca.total+" HCA" : "",
      commonModel ? model : (grouped && leaf && !n.hca ? "Leaf" : ""),
      grouped ? "" : managementIP(device),
    ].filter(Boolean);
    const href = "/topology?device=" + encodeURIComponent(item.Name) + "&amp;view=3d" +
      (expanded ? "&amp;expanded=1" : "");
    const names = n.items.map(s => s.Name);
    const status = layout.isolated.get(item.Name);
    const title = [names.map(describe).join("\n"), status?.hint].filter(Boolean).join(" · ");
    boxes += `<a data-role="${esc(item.Role)}" data-route-role="${preview?.role(names) || ""}"${switchGroupAttribute(n.items)} href="${href}"${chosen ? ' data-focus="true"' : ""} opacity="${!focus || chosen || active.has(n) ? 1 : .46}"><title>${esc(title)}</title>`;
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
    const w = leaf ? 116 : 204;
    boxes += `<rect class="deviceHit" x="${x-w/2}" y="${y}" width="${w}" height="${cy-y+6+details.length*16}" fill="transparent"/>` +
      label(x,cy,caption,chosen ? edge : "#eef4fb",16);
    details.forEach((line,index) => {
      boxes += label(x,cy+16*(index+1),trim(line,leaf ? 15 : 25),"#adc2d7",13,400);
    });
    if (lane && vertical) boxes += label(x,y-offset-9,lane,edge,15);
    if (status) boxes += pendingBadge(...point(n,half,-depth));
    boxes += "</a>";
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
    let d;
    if (!vertical) {
      d = Math.abs(u-x)<110
        ? `M${x},${y} Q${Math.max(12,Math.min(x,u)-136-bend)},${(v+y)/2} ${u},${v}`
        : `M${x},${y} C${(x+u)/2},${y+bend} ${(x+u)/2},${v+bend} ${u},${v}`;
    } else {
      d = Math.abs(v-y)<110
        ? `M${x},${y} Q${(x+u)/2},${Math.max(-Math.min(y,v)+12,Math.min(y,v)-100-bend)} ${u},${v}`
        : `M${x},${y} C${x+bend},${(y+v)/2} ${u+bend},${(y+v)/2} ${u},${v}`;
    }
    const title = lldpType(oneWay)+" · "+endpointLabel(a.name,a.port)+(oneWay ? " → " : " ↔ ")+endpointLabel(b.name,b.port);
    const path = `<a href="/topology?device=${encodeURIComponent(a.name)}&amp;port=${encodeURIComponent(a.port)}&amp;view=3d"><title>${esc(title)}</title><path class="cable observed${oneWay ? " oneWay" : ""}" d="${d}" stroke="${oneWay ? oneWayColor : verifiedColor}" stroke-width="${hot ? 4 : 2}" stroke-opacity="${hot ? 1 : focus ? .18 : .8}"/></a>`;
    if (hot) bright += path;
    else ordinary += path;
  }
  return `<svg data-layout="3d" data-orientation="${vertical ? "vertical" : "horizontal"}" data-groupable="${layout.groupable}" data-width="${width}" viewBox="0 0 ${width} ${height}" aria-label="${tr("立体网络拓扑","3D network topology")}"><g fill="none">${ordinary}${bright}<g stroke-width="${dense ? 1.7 : 2}" opacity="${preview ? 1 : focus ? .85 : .55}" stroke-linejoin="round">${accessLines}</g></g>${boxes}</svg>`;
}
