"use strict";

const $ = id => document.getElementById(id);
const text = (id, value) => { $(id).textContent = value; };
function node(tag, value, cls) {
  const el = document.createElement(tag);
  if (value != null) el.textContent = value;
  if (cls) el.className = cls;
  return el;
}
function group(cls, ...children) {
  const div = node("div", null, cls);
  div.append(...children);
  return div;
}
const clock = date => new Date(date).toLocaleTimeString();
const percent = n => n.toFixed(1) + "%";
function bytes(n) {
  const units = ["B", "KiB", "MiB", "GiB", "TiB", "PiB"];
  let i = 0;
  while (n >= 1024 && i < units.length - 1) { n /= 1024; i++; }
  return n.toFixed(i && n < 100 ? 1 : 0) + " " + units[i];
}
function uptime(sec) {
  return Math.floor(sec / 86400) + "d " + Math.floor(sec / 3600 % 24) + "h " + Math.floor(sec / 60 % 60) + "m";
}

let statusInfo, page, timer, toastTimer, paused = false;
let services = [], firewall;
const login = $("signin");
async function api(path, method = "GET", body) {
  const res = await fetch("/api/" + path, {
    method, headers: { "X-Requested-With": "maxpanel", "Content-Type": "application/json" },
    body: body ? JSON.stringify(body) : undefined,
    signal: AbortSignal.timeout(path === "firewall/toggle" ? 120000 : 28000)
  });
  if (res.status === 401 && statusInfo?.authenticated) {
    location.reload();
    throw new Error("Your session expired. Sign in again.");
  }
  const data = await res.json();
  if (!res.ok) throw new Error(data.error || "Request failed. Refresh and try again.");
  return data;
}
function toast(message) {
  clearTimeout(toastTimer);
  text("toast", message);
  toastTimer = setTimeout(() => text("toast", ""), 4500);
}
function failure(err) {
  const msg = err.name === "TimeoutError" ? "Request timed out. Refresh before retrying." : err.message;
  const id = $("app").hidden ? "auth-error" : "notice";
  text(id, msg);
  $(id).scrollIntoView({ block: "nearest" });
}
async function busy(button, job) {
  if (button.disabled) return;
  button.disabled = true;
  text("notice", "");
  text("auth-error", "");
  try { await job(); } catch (err) { failure(err); }
  finally { button.disabled = false; }
}
function action(label, job, cls) {
  const button = node("button", label, cls);
  button.onclick = () => busy(button, job);
  return button;
}
function submit(id, handler) {
  const form = $(id);
  form.onsubmit = event => {
    event.preventDefault();
    busy(form.querySelector("button:not([type=button])"), () => handler(Object.fromEntries(new FormData(form))));
  };
}
function promptAction(title, detail, label) {
  const d = $("dialog");
  d.returnValue = "";
  text("title", title);
  text("detail", detail);
  $("confirm").hidden = !label;
  text("confirm", label || "");
  text("cancel", label ? "Cancel" : "Close");
  d.showModal();
  return new Promise(resolve => {
    d.onclose = () => {
      resolve(d.returnValue === "ok");
    };
  });
}

async function init() {
  $("retry").hidden = true;
  try {
    statusInfo = await api("status");
    if (statusInfo.authenticated) {
      $("auth").hidden = true;
      $("app").hidden = false;
      for (const item of document.querySelectorAll("[data-hosting]")) item.hidden = !statusInfo.hosting;
      if (!statusInfo.hosting) $("find").querySelector("span").textContent = "Search tools";
      text("account", statusInfo.username);
      text("avatar", statusInfo.username.slice(0,2).toUpperCase());
      text("server-name", location.host);
      text("version", "MaxPanel " + statusInfo.version);
      const enabled = statusInfo.totp_enabled;
      text("factor", enabled ? "Use a fresh code each time you sign in or turn off two-factor authentication." : "Add a code from your authenticator app to each sign-in.");
      text("configure", enabled ? "Disable two-factor authentication" : "Set up authenticator");
      $("disable-label").hidden = !enabled;
      $("two-factor").elements.code.required = enabled;
      navigate();
      return;
    }
    const setup = statusInfo.needs_setup;
    text("welcome", setup ? "Create your administrator" : "Sign in to MaxPanel");
    text("intro", setup ? "Choose a username and a password of at least 12 characters. Save both in your password manager." : "");
    text("submit", setup ? "Create account" : "Sign in");
    $("token-label").hidden = !setup;
    login.elements.token.required = setup;
    login.elements.password.minLength = setup ? 12 : 1;
    login.elements.password.autocomplete = setup ? "new-password" : "current-password";
    $("otp-label").hidden = setup;
    login.hidden = false;
  } catch (err) {
    text("welcome", "Unable to connect");
    $("retry").hidden = false;
    failure(err);
  }
}
$("retry").onclick = () => { text("auth-error", ""); init(); };
submit("signin", async ({ token, username, password, code }) => {
  if (statusInfo.needs_setup) await api("setup", "POST", { token, username, password });
  else await api("login", "POST", { username, password, totp_code: code });
  login.reset();
  login.hidden = true;
  await init();
});
$("logout").onclick = () => busy($("logout"), async () => {
  if (!canLeave()) return;
  Hosting.discard();
  await api("logout", "POST");
  location.reload();
});

function facts(id, entries) {
  $(id).replaceChildren(...entries.flatMap(([k, v]) => [node("dt", k), node("dd", v)]));
}
function gauge(name, used, total) {
  const meter = node("progress");
  meter.setAttribute("aria-label", name);
  meter.max = total || 1;
  meter.value = used;
  const caption = total ? bytes(used) + " / " + bytes(total) : "Unavailable";
  return group("", group("line between", node("strong", name), node("span", caption)), meter);
}
function draw(m) {
  text("host", m.hostname);
  text("server-name", m.hostname);
  text("os", m.os + " · " + m.arch);
  text("uptime", uptime(m.uptime_seconds));
  text("online", "Online");
  $("online").className = "status good";
  text("sync", (paused ? "Paused at " : "Updated ") + clock(m.timestamp));
  $("sync").className = "";
  text("cpu", m.history?.length ? percent(m.cpu_percent) : "Sampling");
  text("memory", percent(m.mem_percent));
  text("mem-size", bytes(m.mem_used_bytes) + " / " + bytes(m.mem_total_bytes));
  Dashboard.plot(m);
  $("disk").replaceChildren(gauge("Root disk", m.disk_used_bytes, m.disk_total_bytes));
  $("usage").replaceChildren(
    gauge("Memory", m.mem_used_bytes, m.mem_total_bytes),
    m.swap_total_bytes ? gauge("Swap", m.swap_used_bytes, m.swap_total_bytes) :
      group("line between", node("strong", "Swap"), node("span", "Not configured"))
  );
  text("rss", bytes(m.panel_rss));
  const system = [["Kernel", m.kernel], ["CPU cores", m.cpu_cores],
    ["Load (1, 5, 15 min)", [m.load_1, m.load_5, m.load_15].map(n => n.toFixed(2)).join(" / ")]];
  if (m.temp_celsius != null) system.push(["Temperature", m.temp_celsius.toFixed(1) + " °C"]);
  facts("system", system);
  facts("traffic", [
    ["Receiving", bytes(m.rx_rate) + "/s"], ["Sending", bytes(m.tx_rate) + "/s"],
    ["Received total", bytes(m.net_rx_bytes)], ["Sent total", bytes(m.net_tx_bytes)]
  ]);
}
let reading = false;
async function refresh() {
  clearTimeout(timer);
  if (reading || page !== "overview" || document.hidden || paused) return;
  reading = true;
  try {
    const data = await api("metrics");
    if (!paused) draw(data);
  } catch {
    text("sync", "Update failed. Retrying in 5 seconds.");
    text("online","No reading");
    $("online").className = "status bad";
    $("sync").className = "bad";
  } finally {
    reading = false;
    if (page === "overview" && !paused && !document.hidden) timer = setTimeout(refresh, 5000);
  }
}
$("pause").onclick = () => {
  paused = !paused;
  text("pause", paused ? "Resume updates" : "Pause updates");
  if (paused) {
    text("sync", "Updates paused");
    text("online", "Paused");
    $("online").className = "status";
  }
  refresh();
};
document.addEventListener("visibilitychange", refresh);
async function processes() {
  text("top-processes", "Reading process memory…");
  text("process-state", "Reading process memory…");
  $("process-list").replaceChildren();
  try {
    const { processes } = await api("processes");
    $("top-processes").replaceChildren(...processes.slice(0,3).map(p =>
      group("line between", node("span", p.name), node("strong", bytes(p.rss)))));
    if (!processes.length) text("top-processes", "No readings available.");
    for (const p of processes) {
      const row = node("tr");
      row.append(node("td", p.name), node("td", p.pid), node("td", bytes(p.rss)));
      $("process-list").append(row);
    }
    text("process-state", processes.length ? "Snapshot at " + clock(Date.now()) : "No process memory readings available.");
  } catch (err) { text("process-state", err.message); text("top-processes", err.message); }
}

async function serviceAction(name, verb) {
  const label = verb[0].toUpperCase() + verb.slice(1);
  if (!await promptAction(label + " " + name + "?", "This can interrupt applications that depend on the service.", label)) return;
  await api("services/action", "POST", { name, action: verb });
  toast(label + " completed for " + name);
  await loadServices();
}
async function serviceLogs() {
  const name = route[1];
  text("journal-name", name || "Service logs");
  document.title = (name || "Service") + " logs · MaxPanel";
  text("logs", "Reading journal…");
  try {
    const data = await api("services/logs?lines=100&name=" + encodeURIComponent(name));
    if (page === "journal" && route[1] === name) text("logs", data.logs || "No recent entries. Check the service status or refresh after the next request.");
  } catch (err) {
    if (page === "journal" && route[1] === name) text("logs", "Unable to read the journal. " + err.message + " Return to Services or refresh the logs.");
  }
}
function renderServices() {
  const query = $("search").value.trim().toLowerCase();
  const state = $("state").value;
  const filtered = services.filter(s => (!state || state === s.active) && (s.name + " " + s.description).toLowerCase().includes(query));
  text("service-count", filtered.length ? filtered.length + " of " + services.length + " services" : "No matches. Try a different name or state.");
  $("service-list").replaceChildren(...filtered.map(s => {
    const active = s.active === "active";
    const buttons = group("line actions", action("Logs", () => go("services/" + encodeURIComponent(s.name))));
    if (!s.protected) {
      for (const verb of active ? ["Reload", "Restart", "Stop"] : ["Start"]) {
        buttons.append(action(verb, () => serviceAction(s.name, verb.toLowerCase()), verb === "Stop" ? "danger" : ""));
      }
    } else buttons.append(node("span", "Read only", "minor"));
    const info = group("unit", node("code", s.name), node("p", s.description));
    const badge = node("span", s.active + " · " + s.sub, active ? "good" : s.active === "failed" ? "bad" : "minor");
    return group("line between", info, badge, buttons);
  }));
}
async function loadServices() {
  services = [];
  $("service-list").replaceChildren();
  text("service-count", "Reading systemd services…");
  try {
    services = (await api("services")).services || [];
    renderServices();
  } catch (err) { text("service-count", "Could not list systemd services. " + err.message); }
}
$("search").oninput = $("state").onchange = renderServices;

async function deleteRule(rule) {
  if (!await promptAction("Delete this rule?", rule.raw + ". Removing this rule can change which clients can connect immediately.", "Delete rule")) return;
  await api("firewall/rule?" + new URLSearchParams({ number: rule.number, rule: rule.raw }), "DELETE");
  await loadFirewall();
}
async function loadFirewall() {
  text("ufw", "Checking UFW…");
  text("fw-help", "");
  $("toggle").hidden = $("rule").hidden = true;
  $("rules").replaceChildren();
  try {
    firewall = await api("firewall");
    if (!firewall.available || firewall.problem) {
      text("ufw", firewall.available ? "UFW status unavailable" : "UFW is not installed");
      text("fw-help", firewall.problem || "To manage firewall rules here, install UFW on this server with sudo apt install ufw.");
      return;
    }
    $("toggle").hidden = $("rule").hidden = false;
    text("toggle", firewall.active ? "Disable UFW" : "Enable UFW");
    text("ufw", firewall.active ? "UFW is active" : "UFW is inactive");
    text("fw-help", "Protected TCP ports include SSH (" + firewall.ssh_port + ") and MaxPanel (" + firewall.panel_port + "). Review custom rules over SSH.");
    const rules = firewall.rules || [];
    if (!rules.length) text("rules", firewall.active ? "No numbered rules." : "New rules take effect when you enable UFW. Review pending rules with sudo ufw show added.");
    for (const rule of rules) {
      $("rules").append(group("line between", node("code", rule.number + ". " + rule.raw),
        rule.protected ? node("span", "Read only", "minor") : action("Delete", () => deleteRule(rule), "danger")));
    }
  } catch (err) { text("ufw", "Unable to read UFW"); text("fw-help", err.message); }
}
$("toggle").onclick = () => busy($("toggle"), async () => {
  const enable = !firewall.active;
  const note = enable ? "Verify the actual SSH port and keep your server console open. Firewall changes can block remote access." : "Services may become accessible from other networks.";
  if (!await promptAction($("toggle").textContent + "?", note, $("toggle").textContent)) return;
  await api("firewall/toggle", "POST", { enable });
  await loadFirewall();
});
submit("rule", async ({ action, port, proto }) => {
  if (!await promptAction("Add firewall rule?", action + " inbound traffic on port " + port + " (" + (proto === "any" ? "TCP and UDP" : proto.toUpperCase()) + ") from any address. " + (firewall.active ? "This may immediately change access to a running service." : "Takes effect when UFW is enabled."), "Add rule")) return;
  await api("firewall/rule", "POST", { action, port: Number(port), proto });
  $("rule").reset();
  toast("Rule submitted");
  await loadFirewall();
});

async function audit() {
  const jobBox = $("activity-job");
  jobBox.hidden = true;
  if (statusInfo.hosting) Hosting.activity(jobBox);
  text("audit", "Reading account activity…");
  try {
    const data = await api("audit");
    $("audit").replaceChildren(...data.entries.map(entry => group("line between",
      group("unit", node("strong", entry.action.replaceAll("_", " ") + " " + (entry.target || "")),
        node("p", entry.actor + (entry.ip ? " · " + entry.ip : ""))),
      node("span", new Date(entry.timestamp).toLocaleString(), "minor"),
      node("span", entry.status.replaceAll("_", " "), entry.status === "ok" ? "good" : "bad")
    )));
    if (!data.entries.length) text("audit", "No recorded activity yet.");
  } catch (err) { text("audit", err.message); }
}
function cancelSetup() {
  text("secret", "");
  $("verify").reset();
  $("verify").hidden = true;
  $("two-factor").hidden = false;
}
$("cancel-setup").onclick = cancelSetup;
async function change(endpoint, body) {
  await api("security/" + endpoint, "POST", body);
  location.reload();
}
submit("password", body => change("password", body));
submit("verify", body => change("totp/enable", body));
submit("two-factor", async ({ password, code }) => {
  if (statusInfo.totp_enabled) return change("totp/disable", { password, code });
  const turn = navigation;
  const data = await api("security/totp/init", "POST", { password });
  if (turn !== navigation) return;
  $("two-factor").reset();
  $("two-factor").hidden = true;
  text("secret", data.secret);
  $("verify").hidden = false;
  $("verify").elements.code.focus();
});

const loaders = {
  overview: () => Promise.all([processes(), statusInfo.hosting && Hosting.overview()]),
  websites: Hosting.open, databases: Hosting.directory, backups: Hosting.directory,
  processes, services: loadServices, journal: serviceLogs, firewall: loadFirewall, history: audit, security: async () => {}
};
for (const [id, task] of Object.entries({ process: processes, services: loadServices, journal: serviceLogs, firewall: loadFirewall, audit })) {
  const button = $(id + "-refresh");
  button.onclick = () => busy(button, task);
}
// Keep list filters and scroll positions only in this tab's memory.
let route = [], currentHash, navigation = 0;
const positions = new Map();
history.scrollRestoration = "manual";
function canLeave() {
  return !Hosting.dirty() || window.confirm("Discard unsaved file changes?");
}
window.addEventListener("beforeunload", event => {
  if (!Hosting.dirty()) return;
  event.preventDefault();
  event.returnValue = true;
});
function go(path, replace = false) {
  if (replace) {
    history.replaceState(null, "", "#" + path);
    navigate();
  } else if (location.hash !== "#" + path) location.hash = path;
}
async function navigate() {
  if (!statusInfo?.authenticated) return;
  if (!canLeave()) {
    history.replaceState(null, "", currentHash || location.pathname);
    return;
  }
  const turn = ++navigation;
  if (currentHash !== undefined) {
    if (positions.size >= 120) positions.delete(positions.keys().next().value);
    positions.set(currentHash, window.scrollY);
  }
  currentHash = location.hash;
  try { route = currentHash.slice(1).split("/").map(decodeURIComponent); }
  catch { route = [currentHash.startsWith("#websites/") ? "websites" : "overview","invalid"]; }
  Hosting.leave();
  let tab = route[0];
  const activity = tab === "activity";
  if (activity) tab = "security";
  const links = [...document.querySelectorAll("nav a")];
  const selected = links.find(a => !a.hidden && a.hash === "#" + tab) || links[0];
  tab = selected.hash.slice(1);
  page = activity ? "history" : tab === "services" && route[1] ? "journal" : tab;
  text("notice", "");
  text("logs", "");
  cancelSetup();
  $("password").reset();
  $("two-factor").reset();
  for (const link of links) {
    if (link === selected) link.setAttribute("aria-current", "page");
    else link.removeAttribute("aria-current");
  }
  for (const view of document.querySelectorAll("#content > section")) view.hidden = view.id !== page;
  document.title = (activity ? "Recent activity" : selected.dataset.label) + " · MaxPanel";
  $("content").focus({preventScroll:true});
  window.scrollTo(0, 0);
  refresh();
  const y = positions.get(currentHash);
  try {
    await loaders[page]();
    if (turn === navigation && y && !window.scrollY && !document.querySelector('[aria-invalid=true]')) window.scrollTo(0, y);
  } catch (err) {
    if (turn !== navigation) return;
    failure(err);
    $("notice").append(" ", action("Retry", navigate));
    if (page === "websites") $("notice").append(" ", action("All websites", () => go("websites")));
  }
}
window.addEventListener("hashchange", navigate);
Dashboard.setup();
init();
