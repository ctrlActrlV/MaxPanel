"use strict";

function icon(name) {
  const svg = document.createElementNS("http://www.w3.org/2000/svg", "svg");
  const use = document.createElementNS(svg.namespaceURI, "use");
  svg.setAttribute("aria-hidden", "true");
  svg.setAttribute("class", "glyph");
  use.setAttribute("href", "/icons.svg#" + name);
  svg.append(use);
  return svg;
}

const Dashboard = (() => {
  let latest, samples = [], toolSession = 0;
  const preference = "maxpanel-theme";
  function theme(light) {
    document.documentElement.classList.toggle("light", light);
    $("theme").replaceChildren(icon(light ? "moon" : "sun"));
    $("theme").setAttribute("aria-label", light ? "Switch to dark theme" : "Switch to light theme");
  }

  function inspect(index, visible = true) {
    const point = samples[index];
    $("sample").hidden = !visible || !point;
    $("cursor").setAttribute("visibility", visible && point ? "visible" : "hidden");
    const chart = $("chart");
    const label = point ? clock(point.timestamp) + " · CPU " + percent(point.cpu) +
      " · Memory " + percent(point.memory) : "Waiting for the first reading";
    chart.setAttribute("aria-valuenow", point ? index : 0);
    chart.setAttribute("aria-valuetext", label);
    if (!point || !visible) return;
    for (const attr of ["x1","x2"]) $("cursor").setAttribute(attr, point.x);
    text("sample", label);
  }
  function plot(m) {
    latest = m;
    const seconds = Number($("period").value);
    const end = Date.parse(m.timestamp);
    const selected = !$("sample").hidden && samples[Number($("chart").getAttribute("aria-valuenow"))];
    samples = (m.history || []).map(point => ({
      ...point, x:600 * (1 - (end - Date.parse(point.timestamp)) / (seconds * 1000))
    })).filter(point => point.x >= 0);
    const first = samples[0], last = samples.at(-1);
    for (const [id, field] of [["cpu-line","cpu"], ["mem-line","memory"]]) {
      const line = samples.map(p => [p.x, 200 - 2 * p[field]]);
      const path = line.length ? "M" + line.join(" L") : "";
      $(id).setAttribute("d", path);
      if (field === "cpu") $("area").setAttribute("d", path ? path + " L" + last.x + " 200 L" + first.x + " 200 Z" : "");
    }
    $("chart").setAttribute("aria-valuemax", Math.max(0, samples.length - 1));
    const i = selected ? samples.findIndex(p => p.timestamp === selected.timestamp) : -1;
    inspect(i >= 0 ? i : samples.length - 1, i >= 0);
    $("axis").replaceChildren(...[1,.75,.5,.25,0].map(part => {
      const age = seconds * part;
      const mins = Math.floor(age / 60), secs = age % 60;
      const elapsed = (mins ? mins + "m " : "") + (secs ? secs + "s" : "");
      return node("span", age ? elapsed.trim() : "Now");
    }));
    text("samples", samples.length < 2 ? "Collecting the first samples…" : "");
  }

  function openTools(title, search) {
    const modal = $("tools");
    text("tools-title", title);
    $("query").hidden = !search;
    $("query").value = "";
    $("results").replaceChildren();
    modal.showModal();
    (search ? $("query") : $("tools-close")).focus();
    return ++toolSession;
  }
  async function find() {
    const session = openTools("Search", true);
    const choices = Array.from(document.querySelectorAll("nav a:not([hidden])"), a => ({
      name:a.dataset.label, symbol:a.dataset.icon, go:() => a.click()
    }));
    const render = () => {
      const term = $("query").value.trim().toLowerCase();
      const matches = choices.filter(c => (c.name + " " + (c.aliases || "")).toLowerCase().includes(term));
      const rows = matches.slice(0, 40).map(c => {
        const button = node("button");
        button.append(icon(c.symbol), node("span", c.name));
        button.onclick = () => { $("tools").close(); c.go(); };
        return button;
      });
      if (!rows.length) rows.push(node("p","No matches. Try another name or domain."));
      if (matches.length > 40) rows.push(node("p","Showing 40 matches. Type more to narrow the list."));
      $("results").replaceChildren(...rows);
    };
    $("query").oninput = render;
    $("query").onkeydown = e => {
      if (e.key === "Enter") $("results").querySelector("button")?.click();
      if (e.key === "ArrowDown") $("results").querySelector("button")?.focus();
    };
    render();
    if (!statusInfo.hosting) return;
    try {
      const sites = await Hosting.search();
      if (session !== toolSession) return;
      for (const site of sites) choices.push({
        name:site.domain, aliases:site.aliases.join(" "), symbol:site.kind,
        go:() => Hosting.jump(site.id)
      });
      render();
    } catch {
      if (session === toolSession) $("results").append(node("p","Website search unavailable. Reopen search to retry.","bad"));
    }
  }
  async function activity() {
    const session = openTools("Recent activity", false);
    text("results","Reading activity…");
    try {
      const {entries} = await api("audit");
      if (session !== toolSession) return;
      const view = action("View account security", () => { $("tools").close(); location.hash = "security"; });
      const rows = entries.slice(0,6).map(e => group("event",
        node("strong", e.action.replaceAll("_"," ") + " " + (e.target || "")),
        node("p", new Date(e.timestamp).toLocaleString() + " · " + e.status.replaceAll("_"," "))));
      const job = Hosting.job();
      if (job?.running || job?.error) {
        rows.unshift(action(job.error || job.step, () => { $("tools").close(); Hosting.jump(job.id); }, job.error ? "bad" : ""));
      }
      if (!rows.length) rows.push(node("p","No recorded activity yet."));
      $("results").replaceChildren(...rows,view);
    } catch (err) {
      if (session === toolSession) text("results",err.message);
    }
  }

  function setup() {
    for (const a of document.querySelectorAll("nav a")) {
      a.dataset.label = a.textContent;
      a.onclick = () => {
        if (location.hash === a.hash) navigate();
      };
    }
    document.querySelector(".skip").onclick = event => {
      event.preventDefault();
      $("content").focus();
    };
    for (const el of document.querySelectorAll("[data-icon]")) el.prepend(icon(el.dataset.icon));
    try { theme(localStorage.getItem(preference) === "light"); } catch { theme(false); }
    $("theme").onclick = () => {
      const light = !document.documentElement.classList.contains("light");
      theme(light);
      try { localStorage.setItem(preference, light ? "light" : "dark"); } catch { /* Session only. */ }
    };
    const drawer = $("drawer");
    $("menu").onclick = () => {
      drawer.append($("rail"));
      drawer.showModal();
      $("close-menu").focus();
    };
    const closeMenu = () => {
      if (!drawer.open) return;
      drawer.close();
      drawer.after($("rail"));
    };
    $("close-menu").onclick = closeMenu;
    drawer.oncancel = e => { e.preventDefault(); closeMenu(); };
    drawer.onclick = e => { if (e.target === drawer || e.target.closest("a")) closeMenu(); };
    matchMedia("(max-width: 1000px)").onchange = closeMenu;
    $("tools-close").onclick = () => $("tools").close();
    $("tools").onclose = () => { toolSession++; $("results").replaceChildren(); $("query").value = ""; };
    $("activity").onclick = activity;
    $("find").onclick = find;
    $("add-site").onclick = () => Hosting.jump(null, "new");
    document.addEventListener("keydown", e => {
      if ((e.ctrlKey || e.metaKey) && e.key.toLowerCase() === "k" && statusInfo?.authenticated && !document.querySelector("dialog[open]")) {
        e.preventDefault();
        find();
      }
    });
    $("address").append(node("span",location.host));
    $("address").onclick = async () => {
      try { await navigator.clipboard.writeText(location.host); toast("Panel address copied"); }
      catch { await promptAction("Panel address",location.host); }
    };
    $("period").onchange = () => { if (latest) plot(latest); };
    const chart = $("chart");
    chart.onpointermove = chart.onpointerdown = event => {
      if (!samples.length) return;
      const box = chart.getBoundingClientRect();
      const x = 600 * (event.clientX - box.left) / box.width;
      const nearest = samples.reduce((a,p) => Math.abs(p.x-x) < Math.abs(a.x-x) ? p : a);
      inspect(samples.indexOf(nearest));
    };
    chart.onblur = chart.onpointerleave = () => inspect(samples.length-1,false);
    chart.onkeydown = e => {
      const n = Number(chart.getAttribute("aria-valuenow"));
      const moves = {ArrowLeft:n-1,ArrowRight:n+1,ArrowDown:n-1,ArrowUp:n+1,Home:0,End:samples.length-1};
      if (Object.hasOwn(moves,e.key)) {
        e.preventDefault();
        inspect(Math.min(samples.length-1,Math.max(0,moves[e.key])));
      } else if (e.key === "Escape") inspect(samples.length-1,false);
    };
  }
  return {setup,plot};
})();
