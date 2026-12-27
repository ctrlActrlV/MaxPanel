"use strict";

const Hosting = (() => {
  const types = {
    static: ["Static HTML", "HTML, CSS and JavaScript files"],
    wordpress: ["WordPress", "Install WordPress with its own database"],
    php: ["PHP", "PHP-FPM with an optional database"],
    node: ["Node.js", "A JavaScript server or npm start"],
    python: ["Python", "A WSGI app in a virtual environment"],
    proxy: ["Reverse proxy", "Forward requests to a local HTTP port"]
  };
  const components = {
    nginx: "Nginx", php: "PHP-FPM", node: "Node.js and npm", python: "Python and Gunicorn",
    database: "MariaDB or MySQL", certbot: "Certbot", redis: "Redis", docker: "Docker"
  };
  let catalog, site, generation = 0;
  let filters = { find:"", status:"" };
  let dirty = () => false;
  const root = () => $("hosting-content");
  const line = (...children) => group("line", ...children);
  const between = (...children) => group("line between", ...children);
  const hint = label => node("p", label, "site-note");
  const article = (title, ...children) => {
    const box = node("article");
    box.append(node("h2", title), ...children);
    return box;
  };
  const link = (label, href, download = false) => {
    const a = node("a", label, "open");
    a.href = href;
    if (download) a.download = "";
    else { a.target = "_blank"; a.rel = "noopener noreferrer"; }
    return a;
  };
  const button = (label, handler, cls) => {
    const b = action(label, handler, cls);
    b.type = "button";
    return b;
  };
  const field = (label, name, value = "", type = "text", required = true) => {
    const el = node("label", label);
    const input = node("input");
    Object.assign(input, { name, type, required, value });
    if (type === "password") input.autocomplete = "new-password";
    if (type === "number") { input.min = 1024; input.max = 65535; }
    if (name === "password") input.minLength = 12;
    el.append(input);
    return el;
  };
  const check = (name, title, description) => {
    const label = node("label", null, "check");
    const input = node("input");
    Object.assign(input, { type: "checkbox", name });
    const span = node("span");
    span.append(node("strong", title), description);
    label.append(input, span);
    return label;
  };
  function select(label, name, options, selected) {
    const el = node("label", label);
    const menu = node("select");
    menu.name = name;
    for (const [value, title] of options) menu.add(new Option(title, value, false, selected === value));
    el.append(menu);
    return el;
  }
  function form(label, fn, ...children) {
    const f = node("form", null, "host-form");
    const submit = node("button", label, "primary");
    f.append(...children, submit);
    f.onsubmit = e => {
      e.preventDefault();
      busy(submit, () => fn(Object.fromEntries(new FormData(f))));
    };
    return f;
  }
  function show(...nodes) {
    text("notice", "");
    root().replaceChildren(...nodes);
    window.scrollTo(0,0);
  }
  function leave() {
    generation++;
    dirty = () => false;
    progress("");
    root().replaceChildren();
    root().inert = false;
    site = null;
  }
  function progress(msg, error = false) {
    const banner = $("hosting-job");
    banner.hidden = !msg;
    banner.className = error ? "bad" : "";
    banner.textContent = msg;
    if (error) banner.scrollIntoView({block:"nearest"});
  }
  function setup(certificate) {
    return websiteSetup({catalog, site, certificate, field, check, form, hint, line, between, article, button,
      badge, runtimes, types, run, jump, show, report:msg => progress(msg,true)});
  }
  async function activity(box) {
    const epoch = generation;
    try {
      const data = await api("hosting");
      if (epoch !== generation) return;
      update(data);
      const job = data.job;
      if (job?.running || job?.error) {
        box.replaceChildren(line(node("span", job.error || job.step, job.error ? "bad" : "minor"),
          button("Review websites", () => jump(job.id))));
        box.hidden = false;
      }
    } catch {
      if (epoch === generation) {
        box.textContent = "Unable to check website jobs. Refresh activity to try again.";
        box.hidden = false;
      }
    }
  }
  async function open() {
    const epoch = ++generation;
    show(hint("Reading websites and installed components…"));
    const data = await api("hosting");
    if (epoch !== generation) return;
    update(data);
    if (catalog.job?.running) return monitor(epoch);
    return display();
  }
  async function display() {
    const [,id,key] = route;
    if (!id) return list();
    if (id === "new") return setup();
    if (id === "components") return modules();
    const selected = catalog.sites.find(s => s.id === id);
    if (!selected) {
      show(node("h1","Website unavailable"),hint("This website was removed or the link is incorrect."),line(button("All websites", () => go("websites"))));
      return;
    }
    const tab = key ? key.charAt(0).toUpperCase() + key.slice(1) : "Site";
    await manage(selected,tab);
    const job = catalog.job;
    if (site === selected && job?.action === "create" && job.id === id && job.error && !selected.tls) {
      progress("Website created. HTTPS still needs attention. " + job.error, true);
      if (tab !== "Domains") $("hosting-job").append(" ", button("Review domains",() => jump(id,"Domains")));
    }
  }
  async function monitor(epoch, pending) {
    root().inert = true;
    window.scrollTo(0,0);
    let errors = 0;
    if (!pending) root().replaceChildren();
    while (epoch === generation) {
      progress(catalog.job?.running ? catalog.job.step + "…" : "Checking website status…");
      try {
        if (catalog.job?.running || errors) await new Promise(resolve => setTimeout(resolve, 1000));
        if (epoch !== generation) return;
        const current = await api("hosting");
        if (epoch !== generation) return;
        update(current);
        errors = 0;
      } catch {
        if (epoch !== generation) return;
        if (++errors < 3) continue;
        progress("Connection interrupted. Check the current job before trying again.",true);
        $("hosting-job").append(" ", button("Check status",() => monitor(epoch,pending)));
        return;
      }
      if (!catalog.job?.running) break;
    }
    if (epoch !== generation) return;
    progress("");
    root().inert = false;
    const job = catalog.job || {};
    const selected = catalog.sites.find(s => s.id === job.id);
    if (pending && (job.operation === pending.before || job.action !== pending.action)) {
      const existing = pending.domain && catalog.sites.find(s => s.domain === pending.domain);
      if (existing) return jump(existing.id);
      return progress(pending.error || "No matching job was found. Review Websites before retrying.",true);
    }
    if (job.action === "create" && selected) {
      if (!job.error) toast("Website created");
      if (route[1] !== selected.id) return go("websites/" + selected.id + "/site",true);
    } else if (job.error && pending) {
      if (pending.issue) pending.issue(job);
      else progress(job.error,true);
      return;
    } else if (!job.error) {
      toast("Changes saved");
      if (job.action === "delete") return go("websites",true);
      if (["restore","remove-backup"].includes(job.action) && selected && route[3]) return jump(selected.id,"Backups");
    }
    try {
      await display();
      if (epoch === generation && job.error && !(job.action === "create" && selected)) progress(job.error,true);
    } catch (err) {
      if (epoch === generation) {
        progress(err.message,true);
        $("hosting-job").append(" ",button("Retry",navigate));
      }
    }
  }
  async function run(action, options = {}, issue) {
    if (root().inert) return;
    const epoch = generation;
    const pending = {action, issue, before:catalog.job?.operation, domain:options.domain};
    root().inert = true;
    progress("Submitting changes…");
    window.scrollTo(0,0);
    try {
      await api("hosting", "POST", { action, id:site?.id, ...options });
    } catch (err) {
      pending.error = err.message;
    }
    if (epoch === generation) await monitor(epoch,pending);
  }
  function siteRow(s, home) {
    const title = home ? button(s.domain, () => jump(s.id), "domain") :
      link(s.domain, (s.tls ? "https://" : "http://") + s.domain);
    const domain = group("site-name", badge(s.kind), group("",title));
    if (!home) domain.lastChild.append(node("small", s.aliases.join(", ")));
    const version = s.kind === "python" && s.runtime === "python3" ? "3" : s.runtime;
    const runtime = types[s.kind][0] + (version && s.kind !== "wordpress" && version !== "system" ? " " + version : "");
    const protocol = node("span", s.tls ? "HTTPS" : "HTTP", "protocol");
    protocol.prepend(icon(s.tls ? "lock" : "globe"));
    const control = button("Manage", () => jump(s.id), "manage");
    control.append(icon("right"));
    control.title = "Manage " + s.domain;
    return group("site-row", domain, node("span", runtime),
      node("span", s.paused ? "Paused" : "Enabled", s.paused ? "status" : "status good"),
      protocol, control);
  }
  function tableHead() {
    return group("site-row site-head", ...["Domain","Runtime","Status","Connection",""].map(n => node("span", n)));
  }
  function empty() {
    return group("empty", node("h2", "Host your first website"),
      hint("Choose a domain and a site type. MaxPanel sets up Nginx, a Linux account and the software your site needs."),
      hint("Point the domain’s A record to this server. You can upload files before DNS is ready."));
  }
  function list() {
    site = null;
    progress("");
    const add = button("Add website", () => jump(null,"new"), "primary");
    add.prepend(icon("plus"));
    const heading = between(node("h1","Websites"), line(button("Components", () => go("websites/components")),add));
    if (!catalog.sites.length) {
      show(heading, empty());
      return;
    }
    const search = field("Find a website", "find", filters.find, "search", false);
    const state = select("Status", "status", [["","All statuses"],["enabled","Enabled"],["paused","Paused"]],filters.status);
    const count = node("span", "", "minor");
    const table = group("site-table");
    function render() {
      const q = search.querySelector("input").value.toLowerCase().trim();
      const status = state.querySelector("select").value;
      filters = {find:search.querySelector("input").value,status};
      const rows = catalog.sites.filter(s => (!status || status === (s.paused ? "paused" : "enabled")) &&
        [s.domain,...s.aliases].some(n => n.includes(q)));
      count.textContent = rows.length + (rows.length === 1 ? " website" : " websites");
      table.replaceChildren(tableHead(), ...rows.map(s => siteRow(s,false)));
      if (!rows.length) table.append(hint("No matches. Try a different domain, alias or status."));
    }
    search.oninput = state.onchange = render;
    render();
    const toolbar = between(group("line filters",search,state),line(count,button("Refresh",navigate)));
    show(heading, group("site-list",toolbar,table));
    if (catalog.job?.error && catalog.job.id && catalog.job.action === "create" && catalog.sites.some(s => s.id === catalog.job.id && !s.tls)) {
      progress("Website created. HTTPS still needs attention.",true);
      $("hosting-job").append(" ",button("Review domains",()=>jump(catalog.job.id,"Domains")));
    }
  }
  function badge(kind) {
    return group("runtime " + kind, icon(kind));
  }
  function update(data) {
    catalog = data;
    text("site-count", data.sites.length);
    text("total-sites", data.sites.length);
    $("activity").classList.toggle("attention", !!(data.job?.running || data.job?.error));
  }
  function jump(id, tab = "Site", ...parts) {
    const path = id ? [id,tab.toLowerCase(),...parts].map(encodeURIComponent).join("/") : tab === "new" ? "new" : "";
    go(path ? "websites/" + path : "websites");
  }
  async function search() {
    return (await api("hosting")).sites;
  }
  async function overview() {
    const epoch = generation;
    const recent = $("recent-sites");
    recent.replaceChildren(hint("Reading websites…"));
    try {
      do {
        const data = await api("hosting");
        if (epoch !== generation) return;
        update(data);
        recent.replaceChildren();
        if (data.job?.running || data.job?.error) {
          recent.append(node("p",data.job.error || data.job.step + "…",data.job.error ? "bad" : "site-note"));
        }
        if (data.sites.length) recent.append(tableHead(),...data.sites.slice(0,5).map(s => siteRow(s,true)));
        else if (!data.job?.running) recent.append(empty());
        if (!data.job?.running) break;
        await new Promise(resolve => setTimeout(resolve,2500));
      } while (epoch === generation);
    } catch (err) {
      if (epoch === generation) recent.replaceChildren(hint("Could not read websites. " + err.message), button("Retry", overview));
    }
  }
  async function directory() {
    const epoch = generation;
    const box = $(page);
    const db = page === "databases";
    const title = node("h1",db ? "Databases" : "Backups");
    box.replaceChildren(title,hint("Reading websites…"));
    const data = await api("hosting");
    if (epoch !== generation) return;
    update(data);
    const rows = group("rows directory");
    for (const s of data.sites) {
      const label = db ? s.database ? "Manage database" : "Set up database" : "Manage backups";
      rows.append(between(group("line",badge(s.kind),group("unit", node("strong",s.domain),
        hint(db ? s.database ? s.id + " · localhost" : "No database" : types[s.kind][0]))),
        button(label, () => jump(s.id, db ? "Database" : "Backups"))));
    }
    box.replaceChildren(between(title,button("Refresh", directory)));
    if (!data.sites.length) box.append(hint("Add a website to manage its " + (db ? "database." : "backups.")), button("Add website", () => jump(null,"new"), "primary"));
    else box.append(rows);
  }
  function modules() {
    const rows = group("rows");
    for (const [id, label] of Object.entries(components)) {
      const present = catalog.modules[id];
      const extra = id === "php" ? (catalog.php || []).join(", ") : "";
      const control = present ? node("span", "Installed", "good") : button("Install", async () => {
        if (await promptAction("Install " + label + "?", "Install system packages from the configured APT repositories. Network services may start and consume memory.", "Install")) await run("install", { module:id });
      });
      rows.append(between(node("strong", label + (extra ? " " + extra : "")), control));
    }
    show(between(node("h1", "Server components"), button("All websites", () => go("websites"))),
      hint("Required software installs when you create a site. On a small server, leave unused components off. Docker and Redis are optional server packages."), rows);
  }
  function runtimes(kind, selected) {
    if (kind === "node") {
      const opts = (catalog.node || []).map(v => [v, v === "system" ? "System Node.js · installed" : "Node.js " + v + " · installed"]);
      if (!catalog.modules.node) {
        const index = opts.findIndex(o => o[0] === "system");
        if (index >= 0) opts.splice(index,1);
        opts.push(["system", "System Node.js · install via APT"]);
      }
      for (const v of catalog.node_releases) {
        if (!(catalog.node || []).includes(v)) opts.push([v,"Install Node.js " + v + " from nodejs.org"]);
      }
      return select("Node.js version", "runtime", opts, selected);
    }
    const opts = (catalog.php || []).map(v => [v, "PHP " + v + " · installed"]);
    if (!opts.length) opts.push(["", "System PHP · install via APT"]);
    for (const v of catalog.php_releases) {
      if (!(catalog.php || []).includes(v)) opts.push([v,"PHP " + v + " · if available via APT"]);
    }
    return select("PHP version", "runtime", opts, selected);
  }
  function siteAPI(route, params = {}) {
    return "hosting/" + route + "?" + new URLSearchParams({ id:site.id, ...params });
  }
  function danger(label, description, job, expanded = false) {
    const details = node("details");
    const f = form(label, async data => {
      if (data.confirm !== site.domain) throw new Error("Enter the exact primary domain.");
      if (await promptAction(label + "?", description, label)) await job(data.confirm);
    }, field("Type " + site.domain + " to confirm", "confirm"));
    f.querySelector("button").className = "danger";
    details.append(node("summary",label,"bad"),hint(description),f);
    details.open = expanded;
    return details;
  }
  async function manage(selected, tab = "Site") {
    if (!selected) return;
    const epoch = generation;
    site = selected;
    progress("");
    const tabs = group("choose");
    const body = group("");
    const symbols = {Site:"overview",Files:"folder",Domains:"globe",Database:"database",Backups:"backup",Logs:"processes"};
    const actions = {Site:summary,Files:files,Domains:domains,Database:database,Backups:backups,Logs:logs};
    if (site.kind === "proxy") delete actions.Files;
    if (!Object.hasOwn(actions,tab)) {
      show(node("h1","View unavailable"),line(button("Return to " + site.domain,() => jump(selected.id))));
      return;
    }
    document.title = tab + " · " + site.domain + " · MaxPanel";
    for (const name of Object.keys(actions)) {
      const b = button(name, () => jump(selected.id,name));
      b.prepend(icon(symbols[name]));
      b.setAttribute("aria-pressed",String(name===tab));
      tabs.append(b);
    }
    const url = (site.tls ? "https://" : "http://") + site.domain;
    show(between(group("site-name",badge(site.kind), group("",node("h1",site.domain),hint(types[site.kind][0]+" · "+(site.paused ? "Paused" : "Enabled")))),
      line(link("Visit website",url),button("All websites",() => go("websites")))),tabs,body);
    if (!root().inert) tabs.querySelector('[aria-pressed="true"]').focus({preventScroll:true});
    body.append(hint("Loading website details…"));
    const inspect = tab === "Domains" && site.tls;
    const data = await api(siteAPI("details", inspect ? {certificate:1} : {}));
    if (epoch !== generation) return;
    body.replaceChildren();
    await actions[tab](body,data);
  }
  function summary(container, data) {
    const app = ["python","node"].includes(site.kind);
    const wp = site.kind === "wordpress";
    const pause = site.paused ? "Resume" : "Pause";
    const status = article("Website settings", hint("Linux account " + site.id),node("p",site.kind === "proxy" ? "Upstream 127.0.0.1:" + site.port : "Files in " + data.path));
    if (app) status.append(hint("Listen on 127.0.0.1:" + site.port + ". The PORT environment variable is set automatically."));
    const advice = {
      static:"Upload index.html and assets in Files. Replace the starter page when ready.",
      php:"Upload index.php or a project ZIP in Files. " + (site.database ? "Use Database to connect your application." : "You can add a database later."),
      wordpress:"Check HTTPS and DNS before signing in to WordPress.",
      node:"Upload your app and package.json. Install dependencies, restart the app and check Logs.",
      python:"Upload your WSGI app and requirements.txt. Install dependencies, restart and check Logs.",
      proxy:"Verify that the upstream service responds on the configured local port. Check Logs if requests fail."
    };
    const shortcuts = line();
    if (wp && site.tls) shortcuts.append(link("WordPress admin","https://" + site.domain + "/wp-admin/"));
    if (!wp && site.kind !== "proxy") shortcuts.append(button("Upload files",() => jump(site.id,"Files","upload"),"primary"));
    shortcuts.append(button("DNS and HTTPS",()=>jump(site.id,"Domains")));
    if (site.database) shortcuts.append(button("Database access",()=>jump(site.id,"Database")));
    if (app || site.kind === "proxy") shortcuts.append(button("View logs",()=>jump(site.id,"Logs")));
    container.append(article("Next steps",hint(advice[site.kind]),
      hint((site.paused ? "Server paused" : "Server configured") + " · Public DNS not checked · " + (site.tls ? "HTTPS configured" : "HTTP only")),shortcuts));
    const actions = line(button(pause + " website", async () => {
      if (await promptAction(pause+" "+site.domain+"?",site.paused ? "Website traffic will resume." : "Visitors will receive a temporary service unavailable response.",pause)) await run(site.paused?"resume":"pause");
    }));
    if (app && !site.paused) actions.append(button("Restart app", () => run("restart")));
    if (app) actions.append(button("Install dependencies", async () => {
      const manifest = site.kind === "node" ? "package.json" : "requirements.txt";
      if (await promptAction("Install dependencies?", "Read " + manifest + " from the app folder and run its installer as the website user. The app may restart.", "Install")) await run("dependencies");
    }));
    if (wp) actions.append(button("Repair file access", async () => {
      if (await promptAction("Repair WordPress file access?", "Back up this site, then restore Nginx group access for public files and folders. Use this if newly uploaded content returns a permission error.", "Repair file access")) await run("repair");
    }));
    status.append(actions);
    container.append(status);
    if (site.kind !== "static") {
      const inputs = [];
      if (site.kind === "proxy") inputs.push(field("Local HTTP port","port",site.port,"number"));
      if (site.kind === "node" || site.kind === "php" || wp) inputs.push(runtimes(site.kind,site.runtime));
      if (app) inputs.push(field(site.kind==="node"?"Entry file or npm start":"WSGI module:callable","entry",site.entry));
      container.append(article("Runtime",form("Apply runtime", data => run("runtime",{...data,port:Number(data.port||0)}),...inputs)));
    }
    container.append(article("Remove website",danger("Delete website","This removes the site files, account, database and managed configuration. MaxPanel first saves a private backup on the server. Download a copy before deletion.", confirm => run("delete",{confirm}))));
  }
  function domains(container, data) {
    container.append(...setup(data.certificate));
  }
  function database(container,data) {
    if (!site.database) {
      container.append(article("No database for this site",hint("Create a database with a dedicated local user. If needed, MaxPanel installs MariaDB."),line(button("Create database",()=>run("database"),"primary"))));
      return;
    }
    if (route[3] === "import") return importSQL(container,data);
    const details = article("Database access",hint("Database and user " + site.id + " · Host localhost"));
    const secret = node("pre",null,"credentials");
    secret.hidden = true;
    const reveal = button("Show credentials",async () => {
      if (secret.hidden) {
        const data = await api(siteAPI("credentials"),"POST");
        if (!secret.isConnected) return;
        secret.textContent = Object.entries(data).map(([k,v])=>k+" = "+v).join("\n");
      } else secret.textContent = "";
      secret.hidden = !secret.hidden;
      reveal.textContent = secret.hidden ? "Show credentials" : "Hide credentials";
    });
    details.append(line(reveal,link("Download SQL","/api/"+siteAPI("export"),true)),secret);
    details.append(line(button("Import SQL",()=>jump(site.id,"Database","import"))));
    if (site.kind!=="wordpress") {
      details.append(line(button("Reset database password",async ()=>{
        if(await promptAction("Reset database password?", "Update the password in your application immediately afterward to restore its database connection.", "Reset password")) await run("rotate");
      })),danger("Delete database","This removes the database and its user. A backup is created first.",confirm=>run("drop",{confirm})));
    } else details.append(hint("WordPress already uses these credentials."));
    container.append(details);
  }
  function importSQL(container,details) {
    const epoch = generation;
    const original = site;
    const upload = field("Plain SQL file up to 64 MiB", "file", "", "file");
    const importer = form("Import SQL", async data => {
      if (!data.file.size || data.file.size > 64*1024*1024) throw new Error("Choose a non-empty SQL file up to 64 MiB.");
      if (data.confirm !== site.domain) throw new Error("Enter the exact primary domain.");
      if (!await promptAction("Import into " + site.domain + "?", "Use a trusted SQL file for this site. This can replace tables. MaxPanel will make a backup first.", "Import SQL")) return;
      progress("Backing up and importing the database…");
      window.scrollTo(0,0);
      try {
        const response = await fetch("/api/" + siteAPI("import",{confirm:site.domain}), {
          method:"POST", headers:{"X-Requested-With":"maxpanel"}, body:data.file
        });
        if (response.status === 401) return location.reload();
        if (!response.ok) throw new Error((await response.json()).error || "Import failed");
        if (epoch !== generation) return;
        toast("Database imported");
        jump(original.id,"Database");
      } catch (err) {
        if (epoch === generation) throw new Error(err.message + ". Check the tables and review Backups before retrying.");
      } finally { if (epoch === generation) progress(""); }
    }, upload, field("Type " + site.domain + " to confirm","confirm"));
    container.append(article("Import into " + site.domain,
      hint("A trusted SQL file can replace tables in " + site.id + ". Files and site settings stay in place. MaxPanel saves a local backup before importing."),
      hint(details.backups.length ? "Latest local backup · " + backupTime(details.backups[0]) : "No local backups yet."),
      importer,line(button("Back to database",()=>jump(site.id,"Database")),button("Review backups",()=>jump(site.id,"Backups")))));
  }
  function backupTime(id) {
    return id.slice(0,4)+"-"+id.slice(4,6)+"-"+id.slice(6,8)+" "+id.slice(9,11)+":"+id.slice(11,13)+":"+id.slice(13,15)+" UTC";
  }
  function backups(container,data) {
    const back = button("All backups",()=>jump(site.id,"Backups"));
    const [, , , mode, backup] = route;
    if (mode) {
      if (!["restore","remove"].includes(mode) || !data.backups.includes(backup)) {
        container.append(article("Backup unavailable",line(back)));
        return;
      }
      const restore = mode === "restore";
      const description = restore ?
        "Replace the current files and import saved database tables. Runtime settings, domains, passwords, certificates and tables absent from the dump stay in place. A new backup is taken first. Check the website after recovery." :
        "Permanently delete this local archive. Live files and database tables stay in place.";
      container.append(article((restore ? "Restore " : "Remove a backup for ") + site.domain,
        hint(backupTime(backup) + " · " + backup),line(back,link("Download archive","/api/"+siteAPI("archive",{backup}),true)),
        danger(restore ? "Restore files and database" : "Remove backup",description,
          confirm => run(restore ? "restore" : "remove-backup",{confirm,backup}),true)));
      return;
    }
    const card=article("Website backups",hint("Each local backup includes your files, site settings and any attached database. Download a private copy elsewhere. Local backups consume server disk space."),
      line(button("Create backup",()=>run("backup"),"primary")));
    for (const id of data.backups) {
      card.append(group("rows",between(node("strong",backupTime(id)),
        line(link("Download archive","/api/"+siteAPI("archive",{backup:id}),true),
          button("Restore",()=>jump(site.id,"Backups","restore",id)),
          button("Remove backup",()=>jump(site.id,"Backups","remove",id),"danger")))));
    }
    if (!data.backups.length) card.append(hint("No local backups yet."));
    container.append(card);
  }
  async function logs(container) {
    const pre=node("pre");
    pre.tabIndex=0;
    pre.setAttribute("role","status");
    const choices=line();
    const types = ["error","access",...(["node","python"].includes(site.kind)?["application"]:[])];
    const current = types.includes(route[3]) ? route[3] : "error";
    async function load() {
      pre.textContent="Reading "+current+" log…";
      try { pre.textContent=(await api(siteAPI("logs",{type:current}))).logs || "No entries yet. Visit the site and refresh this log."; }
      catch (e) { pre.textContent="Could not read entries. " + e.message + " Check the service and refresh this log."; }
    }
    for (const type of types) {
      const choice = button(type[0].toUpperCase()+type.slice(1)+" log",()=>jump(site.id,"Logs",type));
      choice.setAttribute("aria-pressed",String(current === type));
      choices.append(choice);
    }
    container.append(between(choices,button("Refresh log",load)),pre);
    await load();
  }
  function files(container) {
    const url = siteAPI("files");
    const fileAPI = (action,path,replace) => url + "&" + new URLSearchParams({action,path,replace:replace?"yes":"no"});
    return websiteFiles(container,{ id:site.id, fileAPI, watch:fn => { dirty = fn || (() => false); },
      jump, line, between, field, check, hint, button, form, link });
  }
  return { open, leave, overview, directory, jump, search, activity,
    dirty:() => dirty(), discard:() => { dirty = () => false; } };
})();
