// Keep the shell and the current view visible until the next route has data.
const pageTemplate = document.querySelector("main section").cloneNode(true);
const routePaths = new Set(
  [...document.querySelectorAll("#navigation a")].map((a) => a.pathname),
);
let currentRoute, lifetime, pending, renderTab;

function sameDetail(from, to) {
  if (!from || from.pathname !== to.pathname || !$(".detailNav")) return false;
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

async function navigate(url, mode = "push") {
  pending?.abort();
  pending = new AbortController();
  const { signal } = pending;
  const tabOnly = sameDetail(currentRoute, url);
  let data, topology, traceEvent;
  $("#navigationError").textContent = "";
  const main = $("main");
  main.setAttribute("aria-busy", "true");
  try {
    if (!tabOnly) {
      const snapshot = url.searchParams.get("snapshot");
      [data, topology, traceEvent] = await Promise.all([
        readRouteData("devices", signal),
        mode === "initial" ? null : readRouteData("topology", signal),
        url.pathname === "/topology" && /^\d+$/.test(snapshot)
          ? readRouteData("events/" + snapshot, signal).catch(() => null)
          : null,
      ]);
    }
  } catch (e) {
    if (signal.aborted) return;
    if (mode === "pop") {
      location.reload();
      return;
    }
    if (mode !== "initial") {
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
  if (mode === "push") history.pushState(null, "", url);
  currentRoute = url;
  if (tabOnly) {
    renderTab();
  } else {
    lifetime?.abort();
    lifetime = new AbortController();
    if (topology) plan = topology.fabric;
    if (mode !== "initial")
      main.querySelector("section").replaceWith(pageTemplate.cloneNode(true));
    renderDashboard(lifetime.signal, traceEvent, data);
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
