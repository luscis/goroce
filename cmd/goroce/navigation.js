// Keep the shell and the current view visible until the next route has data.
const pageTemplate = document.querySelector("main section").cloneNode(true);
const routePaths = new Set(
  [...document.querySelectorAll("#navigation a")].map((a) => a.pathname),
);
let currentRoute, lifetime, pending, renderTab;

function sameDetail(from, to) {
  if (!from || from.pathname !== to.pathname || !$(".detailNav")) return false;
  if (from.searchParams.get("environment") !== to.searchParams.get("environment")) return false;
  const identity = (u) => ["id", "plan"].map((key) => u.searchParams.get(key));
  const [id, name] = identity(from),
    [nextID, nextName] = identity(to);
  return Boolean(id || name) && id === nextID && name === nextName;
}

async function readRouteData(resource, signal) {
  const r = await account.request("/api/v1/" + resource, {
    signal,
    cache: "no-store",
    redirect: "error",
  });
  if (!r.ok) throw Error(await r.text());
  return r.json();
}

function environmentPlan(fabric, members) {
  const included = d => members.has(d.Name);
  return {
    ...fabric,
    Switches: fabric.Switches.filter(included),
    Hosts: fabric.Hosts.filter(included).map(h => ({
      ...h, Connections: h.Connections.filter(c => members.has(c.Leaf)),
    })),
    Uplinks: fabric.Uplinks.filter(u => members.has(u.Leaf) && members.has(u.Spine)),
  };
}

function mountEnvironment(groups, selected, devices, signal) {
  $(".envBar")?.remove();
  if (!groups.length) return;
  const edit = tr("编辑标签", "Edit label");
  const canEdit = selected && currentUser.Permissions.some(p => p === "admin" || p === "devices");
  const bar = document.createElement("div");
  bar.className = "envBar";
  bar.innerHTML = `<select id="environment" aria-label="${tr("环境", "Environment")}">
    <option value="">${tr("全部环境", "All environments")}</option>
    ${groups.map(e => `<option value="${esc(e.ID)}"${e === selected ? " selected" : ""}>${esc(e.Conflict ? tr("标签冲突","Conflicting labels") : e.Label || e.Members[0])}</option>`).join("")}
  </select>${canEdit ? `<button type="button" data-env-edit aria-label="${edit}" title="${edit}">${glyph("edit")}</button>` : ""}`;
  $("#toggle").before(bar);
  const selector = $("#environment");
  selector.title = selector.selectedOptions[0].text;
  if (canEdit) bar.querySelector("button").onclick = () => editEnvironment(selected, signal, devices);
  selector.onchange = () => {
    const url = new URL(location.pathname, location.href);
    // An explicit empty value clears the scope inherited by internal links.
    url.searchParams.set("environment", selector.value);
    navigate(url);
  };
}

async function navigate(url, mode = "push") {
  const previous = new URLSearchParams(location.search).get("environment");
  if (mode === "push" && previous && !url.searchParams.has("environment"))
    url.searchParams.set("environment", previous);
  pending?.abort();
  pending = new AbortController();
  const { signal } = pending;
  const tabOnly = sameDetail(currentRoute, url);
  let data, topology, traceEvent, labels;
  $("#navigationError").textContent = "";
  const main = $("main");
  main.setAttribute("aria-busy", "true");
  try {
    if (!tabOnly) {
      const snapshot = url.searchParams.get("snapshot");
      [data, topology, traceEvent, labels] = await Promise.all([
        readRouteData("devices", signal),
        mode === "initial" ? null : readRouteData("topology", signal),
        url.pathname === "/topology" && /^\d+$/.test(snapshot)
          ? readRouteData("events/" + snapshot, signal).catch(() => null)
          : null,
        readRouteData("topology/labels", signal),
      ]);
    }
  } catch (e) {
    if (signal.aborted) return;
    if (mode === "pop") {
      location.reload();
      return;
    }
    if (mode !== "initial") {
      if ($("#environment")) $("#environment").value = previous || "";
      $("#navigationError").textContent = tr(
        "页面加载失败，请重试。",
        "Page could not load. Please try again.",
      );
      return;
    }
    data = [];
    $("#navigationError").textContent = tr(
      "设备列表加载失败，请刷新。",
      "Could not load devices. Refresh to retry.",
    );
  } finally {
    if (!signal.aborted) main.removeAttribute("aria-busy");
  }
  if (signal.aborted) return;
  document.querySelector("dialog.actionDialog[open]")?.close();
  const selected = labels?.find(e => e.ID === url.searchParams.get("environment"));
  if (labels && !selected) url.searchParams.delete("environment");
  if (mode === "push") history.pushState(null, "", url);
  else if (url.href !== location.href) history.replaceState(null, "", url);
  currentRoute = url;
  if (tabOnly) {
    renderTab();
  } else {
    lifetime?.abort();
    lifetime = new AbortController();
    if (topology) plan = topology.fabric;
    if (mode !== "initial")
      main.querySelector("section").replaceWith(pageTemplate.cloneNode(true));
    mountEnvironment(labels || [], selected, data, lifetime.signal);
    // The fullscreen canvas switches scope in place and needs the full graph.
    if (selected) {
      const members = new Set(selected.Members);
      if (plan.Hosts.some(h => !members.has(h.Name)) || plan.Switches.some(s => !members.has(s.Name)))
        $("#live")?.remove();
      if (url.pathname !== "/topology") plan = environmentPlan(plan, members);
    }
    renderDashboard(lifetime.signal, traceEvent, data, labels, selected);
    renderTab = mountDevices(data, lifetime.signal);
    if (
      typeof mountLive === "function" &&
      ["/performance", "/topology"].includes(path)
    )
      mountLive(data, lifetime.signal);
  }
  if (mode !== "initial") {
    window.scrollTo(0, 0);
    if (tabOnly) $(".tabs [aria-current]")?.focus({ preventScroll: true });
  }
}
document.addEventListener("click", (e) => {
  if (
    e.defaultPrevented ||
    e.button !== 0 ||
    e.metaKey ||
    e.ctrlKey ||
    e.altKey ||
    e.shiftKey
  )
    return;
  const link = e.target.closest("a[href]");
  if (!link || link.hasAttribute("target") || link.hasAttribute("download"))
    return;
  const url = new URL(link.getAttribute("href"), location.href);
  if (
    url.origin !== location.origin ||
    !routePaths.has(url.pathname) ||
    url.hash
  )
    return;
  e.preventDefault();
  if (currentRoute && url.href === location.href) {
    pending?.abort();
    $("main").removeAttribute("aria-busy");
    return;
  }
  navigate(url);
});
window.addEventListener("popstate", () =>
  navigate(new URL(location.href), "pop"),
);
navigate(new URL(location.href), "initial");
