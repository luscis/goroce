// Keep the shell and the current view visible until the next route has data.
const initialFabric = plan;
const pageTemplate = document.querySelector("main section").cloneNode(true);
const routePaths = new Set(navLinks.map(a => a.pathname));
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

function mountEnvironment(groups, selected, signal) {
  $(".envBar")?.remove();
  const canEdit = !currentUser.DeviceScope && currentUser.Permissions.some(p => p === "admin" || p === "devices");
  if (!groups.length && !canEdit) return;
  const all = tr("全部环境", "All environments");
  const add = tr("新增环境", "Add environment");
  const edit = tr("编辑环境标签", "Edit environment label");
  const examples = {
    "plan:hca-examples/core-g1-a01":"CE1 · Core2Core",
    "plan:hca-examples/core-g2-a01":"CE2 · Core2Spine",
    "plan:hca-examples/core-g3-a01":"CE3 · Core2Spine + Per-Node BGP",
  };
  const name = group => !group ? all : group.Conflict
    ? tr("标签冲突", "Conflicting labels") : group.Label || examples[group.ID] || group.Members[0];
  const bar = document.createElement("div");
  bar.className = "envBar";
  bar.innerHTML = `<button id="environment" type="button" popovertarget="envMenu">${glyph("topology")}<bdi></bdi>${glyph("next")}</button>
    <div id="envMenu" popover></div>`;
  $("#toggle").before(bar);
  const selector = $("#environment"), menu = $("#envMenu");
  function display(group) {
    selector.value = group?.ID || "";
    selector.title = name(group);
    selector.setAttribute("aria-label", tr("环境", "Environment") + " · " + selector.title);
    selector.querySelector("bdi").textContent = selector.title;
  }
  display(selected);
  function choose(group) {
    menu.hidePopover();
    const event = new CustomEvent("selectenvironment", {detail: group, cancelable: true});
    if (!selector.dispatchEvent(event)) {
      display(group);
      return;
    }
    const url = new URL(location.pathname, location.href);
    if (url.pathname === "/topology") {
      const params = new URLSearchParams(location.search);
      if (params.get("view") === "2d") url.searchParams.set("view", "2d");
      else if (params.get("view") === "3d") {
        url.searchParams.set("view", "3d");
        if (params.get("expanded") === "1") url.searchParams.set("expanded", "1");
      }
    }
    // An explicit empty value clears the scope inherited by internal links.
    url.searchParams.set("environment", group?.ID || "");
    navigate(url);
  }
  function options() {
    menu.innerHTML = `<div class="envOptions">${[null, ...groups].map(group => {
      const id = group?.ID || "", title = esc(name(group));
      return `<div><button data-env-id="${esc(id)}" title="${title}" ${id === selector.value ? 'aria-current="true" autofocus' : ""}>
        <bdi>${title}</bdi>${id === selector.value ? glyph("ok") : ""}</button>
        ${group && canEdit ? `<button data-env-edit="${esc(id)}" aria-label="${edit} · ${title}" title="${edit}">${glyph("edit")}</button>` : ""}</div>`;
    }).join("")}</div>
      ${canEdit ? `<button data-env-add>${glyph("add")}${add}</button>` : ""}`;
    menu.querySelectorAll("[data-env-id]").forEach(button => {
      button.onclick = () => choose(groups.find(g => g.ID === button.dataset.envId));
    });
    menu.querySelectorAll("[data-env-edit]").forEach(button => {
      button.onclick = () => editor(groups.find(g => g.ID === button.dataset.envEdit));
    });
    const create = menu.querySelector("[data-env-add]");
    if (create) create.onclick = () => editor();
  }
  menu.onbeforetoggle = event => {
    if (event.newState !== "open") return;
    options();
    const rect = selector.getBoundingClientRect();
    menu.style.left = Math.max(8, Math.min(rect.left, innerWidth - 296)) + "px";
    menu.style.top = rect.bottom + 5 + "px";
    menu.style.maxHeight = Math.max(0, innerHeight - rect.bottom - 13) + "px";
  };
  function editor(group) {
    const count = group?.Members.length;
    const hint = count
      ? tr(`应用到本组 ${count} 台设备，留空恢复自动分组。`, `Applies to all ${count} devices. Leave blank for automatic grouping.`)
      : tr("留空保存将移除此空环境。", "Save a blank name to remove this empty environment.");
    menu.innerHTML = `<form><label>${group ? edit : add}
      <input maxlength="48" autocomplete="off" placeholder="${tr("环境名称", "Environment name")}" value="${esc(group?.Label || "")}"></label>
      ${group ? `<small>${hint}</small>` : ""}
      ${count ? `<small>${esc(group.Members.slice(0, 3).map(deviceLabel).join(" · "))}${count > 3 ? " …" : ""}</small>` : ""}
      <small class="failure" role="alert"></small>
      <div class="buttons"><button type="button">${tr("取消", "Cancel")}</button>
      <button type="submit" class="add">${tr("保存", "Save")}</button></div></form>`;
    const input = menu.querySelector("input"), error = menu.querySelector("[role=alert]");
    const submit = menu.querySelector("[type=submit]");
    menu.querySelector("[type=button]").onclick = () => {
      options();
      menu.querySelector("[aria-current]").focus();
    };
    input.focus();
    input.select();
    input.oninput = () => error.textContent = "";
    menu.querySelector("form").onsubmit = async event => {
      event.preventDefault();
      const label = input.value.trim();
      if (!group && !label) {
        error.textContent = tr("请输入环境名称。", "Enter an environment name.");
        return;
      }
      const duplicate = tr("环境名称已存在。", "Environment already exists.");
      if (!group && groups.some(g => g.Label === label)) {
        error.textContent = duplicate;
        return;
      }
      submit.disabled = true;
      try {
        const r = await account.request("/api/v1/topology/labels", {
          method: group ? "PUT" : "POST", headers: {"Content-Type": "application/json"}, signal,
          body: JSON.stringify({ID: group?.ID, Count: count, Label: label}),
        });
        if (!r.ok) throw Error(!group && r.status === 409 ? duplicate : await account.errorText(r));
        if (signal.aborted) return;
        if (group) {
          menu.hidePopover();
          const url = new URL(location.href);
          if (group.ID === selector.value && label !== group.Label) {
            if (!label) url.searchParams.delete("environment");
            else if (!group.ID.startsWith("plan:")) url.searchParams.set("environment", "label:" + label);
          }
          navigate(url, "refresh");
        } else {
          const created = await r.json();
          if (signal.aborted) return;
          groups.push(created);
          choose(created);
        }
      } catch (err) {
        error.textContent = err.message;
        submit.disabled = false;
      }
    };
  }
}

async function navigate(url, mode = "push") {
  const previous = new URLSearchParams(location.search).get("environment");
  if (mode === "push" && previous && !url.searchParams.has("environment"))
    url.searchParams.set("environment", previous);
  pending?.abort();
  pending = new AbortController();
  const { signal } = pending;
  const tabOnly = sameDetail(currentRoute, url);
  let view, traceEvent;
  $("#navigationError").textContent = "";
  const main = $("main");
  main.setAttribute("aria-busy", "true");
  try {
    if (!tabOnly) {
      const snapshot = url.searchParams.get("snapshot");
      [view, traceEvent] = await Promise.all([
        readRouteData("navigation", signal),
        url.pathname === "/topology" && /^\d+$/.test(snapshot)
          ? readRouteData("events/" + snapshot + "?environment=" + encodeURIComponent(url.searchParams.get("environment") || ""), signal).catch(() => null)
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
    $("#navigationError").textContent = tr(
      "设备列表加载失败，请刷新。",
      "Could not load devices. Refresh to retry.",
    );
  } finally {
    if (!signal.aborted) main.removeAttribute("aria-busy");
  }
  if (signal.aborted) return;
  document.querySelector("dialog.actionDialog[open]")?.close();
  const {Devices: data = [], Environments: labels} = view || {};
  // Preserve bookmarks from the original Core2Spine showcase.
  if (labels?.some(e => e.ID === "plan:hca-examples/core-g2-a01")) {
    if (url.searchParams.get("environment") === "plan:hca-examples/core-ha-a01")
      url.searchParams.set("environment","plan:hca-examples/core-g2-a01");
    const device = url.searchParams.get("device");
    if (/^(node|leaf|spine|core)-ha-/.test(device))
      url.searchParams.set("device",device.replace("-ha-","-g2-"));
  }
  const selected = labels?.find(e => e.ID === url.searchParams.get("environment"));
  if (labels && !selected && url.pathname !== "/performance") url.searchParams.delete("environment");
  if (mode === "push") history.pushState(null, "", url);
  else if (url.href !== location.href) history.replaceState(null, "", url);
  currentRoute = url;
  if (tabOnly) {
    renderTab();
  } else {
    lifetime?.abort();
    lifetime = new AbortController();
    plan = discovered && view?.Fabric ? view.Fabric : initialFabric;
    if (mode !== "initial")
      main.querySelector("section").replaceWith(pageTemplate.cloneNode(true));
    mountEnvironment(labels || [], selected, lifetime.signal);
    // The fullscreen canvas switches scope in place and needs the full graph.
    if (selected) {
      const members = new Set(selected.Members);
      if (url.pathname !== "/performance" && (plan.Hosts.some(h => !members.has(h.Name)) || plan.Switches.some(s => !members.has(s.Name))))
        $("#live")?.remove();
      if (url.pathname !== "/topology") plan = environmentPlan(plan, members);
    }
    if (typeof mountLive === "function" && url.pathname === "/performance" && !$("#live"))
      $("#content").insertAdjacentHTML("beforebegin", '<div id="live" class="panel"></div>');
    window.dispatchEvent(new Event("monitor-scope"));
    renderDashboard(lifetime.signal, traceEvent, data, labels, selected);
    renderTab = mountDevices(data, lifetime.signal, labels || []);
    if (
      typeof mountLive === "function" &&
      ["/performance", "/topology"].includes(path)
    )
      mountLive(data, lifetime.signal, labels);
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
