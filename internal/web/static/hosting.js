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
  let catalog, site, dir, section, next, generation = 0;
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
    closeCreator();
    text("hosting-job","");
    root().replaceChildren();
    root().inert = false;
    $("hosting-job").hidden = true;
    site = null;
  }
  function progress(msg, error = false) {
    const banner = $("creator").open ? $("create-error") : $("hosting-job");
    banner.hidden = !msg;
    banner.className = error ? "bad" : "";
    banner.textContent = msg;
    if (msg && $("creator").open) $("creator").scrollTop = 0;
  }
  async function open() {
    const epoch = ++generation;
    const target = next;
    next = null;
    show(hint("Reading websites and installed components…"));
    const data = await api("hosting");
    if (epoch !== generation) return;
    update(data);
    list();
    if (catalog.job?.running) await monitor(epoch);
    else if (target?.tab === "new") create();
    else if (target?.id) {
      const selected = catalog.sites.find(s => s.id === target.id);
      if (selected) await manage(selected,target.tab);
      else progress("This website is no longer available.",true);
    }
    else if (catalog.job?.error) progress(catalog.job.error, true);
  }
  async function monitor(epoch, previous, tab) {
    let current;
    root().inert = true;
    window.scrollTo(0,0);
    try {
      do {
        if (epoch !== generation) return;
        progress(catalog.job?.running ? catalog.job.step + "…" : "Applying changes…");
        await new Promise(resolve => setTimeout(resolve, 900));
        current = await api("hosting");
        if (epoch !== generation) return;
        update(current);
      } while (current.job.running);
      const job = current.job;
      const selected = current.sites.find(s => s.id === (job.id || previous));
      if (job.action === "create" && job.error && !selected && $("creator").open) {
        progress(job.error, true);
        return;
      }
      closeCreator();
      if (selected) await manage(selected, job.action === "create" ? "Site" : tab);
      else if (job.action === "install") modules();
      else list();
      progress(job.error, true);
      if (!job.error) toast(job.action === "create" ? "Website created" : "Changes saved");
    } catch (err) {
      if (epoch === generation) progress("Unable to follow the change. Refresh websites to check its status.", true);
      throw err;
    } finally {
      if (epoch === generation) root().inert = false;
    }
  }
  async function run(actionName, options = {}) {
    const epoch = generation;
    const id = site?.id;
    root().inert = true;
    try {
      await api("hosting", "POST", { action: actionName, id, ...options });
      if (epoch === generation) await monitor(epoch, id, section);
    } finally {
      if (epoch === generation) root().inert = false;
    }
  }
  function siteRow(s, home) {
    const title = home ? button(s.domain, () => jump(s.id), "domain") :
      link(s.domain, (s.tls ? "https://" : "http://") + s.domain);
    const domain = group("site-name", badge(s.kind), group("",title));
    if (!home) domain.lastChild.append(node("small", s.aliases.length ? s.aliases.join(", ") : s.id));
    const version = s.kind === "python" && s.runtime === "python3" ? "3" : s.runtime;
    const runtime = types[s.kind][0] + (version && s.kind !== "wordpress" && version !== "system" ? " " + version : "");
    const protocol = node("span", s.tls ? "HTTPS" : "HTTP", "protocol");
    protocol.prepend(icon(s.tls ? "lock" : "globe"));
    const control = button("Manage", () => home ? jump(s.id) : manage(s), "manage");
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
    const add = button("Add website", create, "primary");
    add.prepend(icon("plus"));
    const heading = between(node("h1","Websites"), line(button("Components", modules),add));
    if (!catalog.sites.length) {
      show(heading, empty());
      return;
    }
    const search = field("Find a website", "find", "", "search", false);
    const state = select("Status", "status", [["","All statuses"],["enabled","Enabled"],["paused","Paused"]]);
    const count = node("span", "", "minor");
    const table = group("site-table");
    function render() {
      const q = search.querySelector("input").value.toLowerCase().trim();
      const status = state.querySelector("select").value;
      const rows = catalog.sites.filter(s => (!status || status === (s.paused ? "paused" : "enabled")) &&
        [s.domain,...s.aliases].some(n => n.includes(q)));
      count.textContent = rows.length + (rows.length === 1 ? " website" : " websites");
      table.replaceChildren(tableHead(), ...rows.map(s => siteRow(s,false)));
      if (!rows.length) table.append(hint("No matches. Try a different domain, alias or status."));
    }
    search.oninput = state.onchange = render;
    render();
    const filters = between(group("line filters",search,state),line(count,button("Refresh",open)));
    show(heading, group("site-list",filters,table));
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
  function jump(id, tab = "Site") {
    next = {id,tab};
    if (page === "websites") navigate();
    else location.hash = "websites";
  }
  async function search() {
    return catalog?.sites || (await api("hosting")).sites;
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
    show(between(node("h1", "Server components"), button("All websites", list)),
      hint("Required software installs when you create a site. On a small server, leave unused components off. Docker and Redis are optional server packages."), rows);
  }
  function runtimes(kind, selected) {
    if (kind === "node") {
      const opts = (catalog.node || []).map(v => [v, v === "system" ? "System Node.js" : "Node.js " + v]);
      if (!catalog.modules.node) opts.unshift(["", "Install system Node.js"]);
      for (const v of catalog.node_releases) {
        if (!(catalog.node || []).includes(v)) opts.push([v,"Install Node.js " + v + " from nodejs.org"]);
      }
      return select("Node.js version", "runtime", opts, selected);
    }
    const opts = (catalog.php || []).map(v => [v, "PHP " + v]);
    if (!opts.length) opts.push(["", "Install system PHP"]);
    for (const v of catalog.php_releases) {
      if (!(catalog.php || []).includes(v)) opts.push([v,"PHP " + v + " if available from APT"]);
    }
    return select("PHP version", "runtime", opts, selected);
  }
  const aliases = value => value.split(",").map(n => n.trim()).filter(Boolean);
  function create() {
    progress("");
    site = null;
    const choices = node("fieldset");
    const grid = group("type-grid");
    choices.append(node("legend", "Website type"), grid);
    const extras = group("form-group");
    const email = field("Contact email", "email", "", "email");
    const ssl = check("tls","Request a Let’s Encrypt certificate","All domains must already point here. Allow inbound TCP ports 80 and 443.");
    function toggleEmail() {
      const needed = grid.querySelector(":checked").value === "wordpress" || ssl.querySelector("input").checked;
      email.hidden = email.querySelector("input").disabled = !needed;
    }
    ssl.onchange = toggleEmail;
    function choose(kind) {
      extras.replaceChildren();
      if (["node","php","wordpress"].includes(kind)) extras.append(runtimes(kind));
      if (kind === "wordpress") {
        extras.append(field("Website title", "title"), group("form-pair", field("WordPress administrator", "admin"),
          field("WordPress password (12+ characters)", "password", "", "password")),
          hint("WordPress and its database install automatically. Keep these sign-in details in your password manager."));
      }
      if (kind === "proxy") extras.append(field("Local HTTP port", "port", "", "number"),hint("MaxPanel forwards traffic to 127.0.0.1 on this port."));
      if (kind === "node" || kind === "python") extras.append(field(kind === "node" ? "Entry file or npm start" : "WSGI module:callable", "entry", kind === "node" ? "server.js" : "app:application"),
        hint("A starter app will run immediately. Upload your project in Files, install dependencies and restart the app."));
      if (kind !== "wordpress") extras.append(check("database", "Create a database", "Create a dedicated database and local user. Install MariaDB if needed."));
      toggleEmail();
    }
    for (const [kind, [title,desc]] of Object.entries(types)) {
      const radio = node("input");
      Object.assign(radio,{ type:"radio", name:"kind", value:kind, checked:kind === "static" });
      radio.onchange = () => choose(kind);
      const label = node("label", null, "type-choice");
      const span = node("span");
      span.append(node("strong",title),desc);
      label.append(radio,badge(kind),span);grid.append(label);
    }
    choose("static");
    const f = form("Create website", async data => {
      const payload = { ...data, aliases:aliases(data.aliases), port:Number(data.port || 0), database:!!data.database, tls:!!data.tls };
      const creator = $("creator");
      creator.setAttribute("aria-busy","true");
      f.inert = true;
      try { await run("create", payload); }
      finally {
        if (creator.contains(f)) {
          creator.removeAttribute("aria-busy");
          f.inert = false;
        }
      }
    }, choices, group("form-pair", field("Primary domain","domain"),field("Aliases, separated by commas","aliases","","text",false)),
      extras, ssl, email, hint("Creating a website installs missing packages from APT and adds a dedicated Linux account. WordPress downloads from wordpress.org."));
    const creator = $("creator");
    const title = node("h2","Add website");
    title.id = "create-title";
    const cancel = button("Cancel",() => {
      if (!creator.hasAttribute("aria-busy")) closeCreator();
    });
    const error = node("p");
    error.id = "create-error";
    error.setAttribute("role","status");
    f.elements.domain.placeholder = "blog.example.com";
    f.elements.domain.autofocus = true;
    creator.replaceChildren(between(title,cancel),error,f);
    creator.oncancel = e => {
      e.preventDefault();
      if (!creator.hasAttribute("aria-busy")) closeCreator();
    };
    creator.showModal();
    creator.scrollTop = 0;
  }
  function closeCreator() {
    const creator = $("creator");
    if (creator.open) creator.close();
    creator.removeAttribute("aria-busy");
    creator.replaceChildren();
  }
  function siteAPI(route, params = {}) {
    return "hosting/" + route + "?" + new URLSearchParams({ id:site.id, ...params });
  }
  function danger(label, description, job) {
    const details = node("details");
    const f = form(label, async data => {
      if (data.confirm !== site.domain) throw new Error("Enter the exact primary domain.");
      if (await promptAction(label + "?", description, label)) await job(data.confirm);
    }, field("Type " + site.domain + " to confirm", "confirm"));
    f.querySelector("button").className = "danger";
    details.append(node("summary",label,"bad"),hint(description),f);
    return details;
  }
  async function manage(selected, tab = "Site") {
    if (!selected) return;
    site = selected;
    section = tab;
    progress("");
    const tabs = group("choose");
    const body = group("");
    const symbols = {Site:"overview",Files:"folder",Domains:"globe",Database:"database",Backups:"backup",Logs:"processes"};
    const actions = {Site:summary,Files:files,Domains:domains,Database:database,Backups:backups,Logs:logs};
    if (site.kind === "proxy") delete actions.Files;
    for (const name of Object.keys(actions)) {
      const b = button(name, () => manage(selected,name));
      b.prepend(icon(symbols[name]));
      b.setAttribute("aria-pressed",String(name===tab));
      tabs.append(b);
    }
    const url = (site.tls ? "https://" : "http://") + site.domain;
    show(between(group("site-name",badge(site.kind), group("",node("h1",site.domain),hint(types[site.kind][0]+" · "+(site.paused ? "Paused" : "Enabled")+" · "+site.id))),
      line(link("Visit website",url),button("All websites",list))),tabs,body);
    if (!root().inert) tabs.querySelector('[aria-pressed="true"]').focus({preventScroll:true});
    body.append(hint("Loading website details…"));
    const data = await api(siteAPI("details"));
    if (site?.id !== selected.id || section !== tab) return;
    body.replaceChildren();
    await actions[tab](body,data);
  }
  function summary(container, data) {
    const app = ["python","node"].includes(site.kind);
    const wp = site.kind === "wordpress";
    const pause = site.paused ? "Resume" : "Pause";
    const status = article("Website settings", hint("Linux account " + site.id),node("p",site.kind === "proxy" ? "Upstream 127.0.0.1:" + site.port : "Files in " + data.path));
    if (app) status.append(hint("Listen on 127.0.0.1:" + site.port + ". The PORT environment variable is set automatically."));
    if (wp) status.append(link("WordPress admin", (site.tls ? "https://" : "http://") + site.domain + "/wp-admin/"));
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
  function domains(container) {
    container.append(
      article("Domains", hint("Point the A record for " + site.domain + " and each alias to this server. DNS records are managed at your provider."),
        form("Save aliases", data => run("domains",{aliases:aliases(data.aliases)}),field("Aliases, separated by commas","aliases",site.aliases.join(", "),"text",false))),
      article(site.tls?"HTTPS enabled":"Set up HTTPS",hint("Let’s Encrypt checks each domain over HTTP. Open ports 80 and 443 and verify all DNS records first. Certbot handles renewal."),
        form(site.tls?"Check certificate":"Enable HTTPS", data => run("ssl",data),field("Certificate contact","email",site.email||"","email"))));
  }
  function database(container) {
    if (!site.database) {
      container.append(article("No database for this site",hint("Create a database with a dedicated local user. If needed, MaxPanel installs MariaDB."),line(button("Create database",()=>run("database"),"primary"))));
      return;
    }
    const details = article("Database access",hint("Database and user " + site.id + " · Host localhost"));
    const secret = node("pre",null,"credentials");
    secret.hidden = true;
    const reveal = button("Show credentials",async () => {
      if (secret.hidden) {
        const data = await api(siteAPI("credentials"),"POST");
        secret.textContent = Object.entries(data).map(([k,v])=>k+" = "+v).join("\n");
      } else secret.textContent = "";
      secret.hidden = !secret.hidden;
      reveal.textContent = secret.hidden ? "Show credentials" : "Hide credentials";
    });
    details.append(line(reveal,link("Download SQL","/api/"+siteAPI("export"),true)),secret);
    if (site.kind!=="wordpress") {
      details.append(line(button("Reset database password",async ()=>{
        if(await promptAction("Reset database password?", "Update the password in your application immediately afterward to restore its database connection.", "Reset password")) await run("rotate");
      })),danger("Delete database","This removes the database and its user. A backup is created first.",confirm=>run("drop",{confirm})));
    } else details.append(hint("WordPress already uses these credentials."));
    const upload = field("Plain SQL file up to 64 MiB", "file", "", "file");
    const importer = form("Import SQL", async data => {
      if (data.confirm !== site.domain) throw new Error("Enter the exact primary domain.");
      if (!await promptAction("Import this database?", "Use a trusted SQL file for this site. This can replace tables. MaxPanel will make a backup first.", "Import SQL")) return;
      progress("Backing up and importing the database…");
      window.scrollTo(0,0);
      try {
        const response = await fetch("/api/" + siteAPI("import",{confirm:site.domain}), {
          method:"POST", headers:{"X-Requested-With":"maxpanel"}, body:data.file
        });
        if (response.status === 401) return location.reload();
        if (!response.ok) throw new Error((await response.json()).error || "Import failed");
        toast("Database imported");
        await manage(site,"Database");
      } finally { progress(""); }
    }, upload, field("Type " + site.domain + " to confirm","confirm"));
    container.append(details,article("Import database",hint("Import tables into the current database. The site account can access only this database."),importer));
  }
  function backups(container,data) {
    const card=article("Website backups",hint("Each backup includes your files, site settings and any attached database. Keep a private copy elsewhere. Local backups consume server disk space."),
      line(button("Create backup",()=>run("backup"),"primary")));
    for (const id of data.backups) {
      const when = id.slice(0,4)+"-"+id.slice(4,6)+"-"+id.slice(6,8)+" "+id.slice(9,11)+":"+id.slice(11,13)+":"+id.slice(13,15)+" UTC";
      card.append(group("rows",group("",between(node("strong",when),link("Download archive","/api/"+siteAPI("archive",{backup:id}),true)),
        danger("Restore files and database","Replace current files and import the saved database tables. Existing settings stay in place. A new backup is taken before the restore.",confirm=>run("restore",{confirm,backup:id})),
        danger("Remove backup","This permanently deletes this local backup.",confirm=>run("remove-backup",{confirm,backup:id})))));
    }
    if (!data.backups.length) card.append(hint("No local backups yet."));
    container.append(card);
  }
  async function logs(container) {
    const pre=node("pre");
    pre.tabIndex=0;
    const choices=line();
    const load = async type => {
      pre.textContent="Reading "+type+" log…";
      try {pre.textContent=(await api(siteAPI("logs",{type}))).logs || "No entries in this log yet.";}
      catch (e) {pre.textContent=e.message;}
    };
    for(const type of ["error","access",...(["node","python"].includes(site.kind)?["application"]:[])]) {
      choices.append(button(type[0].toUpperCase()+type.slice(1)+" log",()=>load(type)));
    }
    container.append(choices,pre);
    await load("error");
  }
  async function files(container) {
    dir=".";
    const target = name => dir==="."?name:dir+"/"+name;
    const fileAPI = (action,path,overwrite=false) => siteAPI("files",{action,path,replace:overwrite?"yes":"no"});
    async function transfer(path,body,overwrite) {
      const response=await fetch("/api/"+fileAPI("upload",path,overwrite),{method:"POST",headers:{"X-Requested-With":"maxpanel"},body});
      if(response.status===401){location.reload();return;}
      if(!response.ok)throw new Error((await response.json()).error || "Upload failed");
    }
    function filename(value) {
      if (!value || [".",".."].includes(value) || /[\\/]/.test(value)) throw new Error("Choose a name without slashes.");
      return target(value);
    }
    async function edit(path) {
      const editBox = node("textarea");
      editBox.id="editor";editBox.spellcheck=false;
      const label = node("label","Text content");
      label.append(editBox);
      if (path) editBox.value=(await api(fileAPI("read",path))).text;
      const save=form("Save file",async data=>{
        const blob=new Blob([editBox.value]);
        if (blob.size>256*1024) throw new Error("The editor supports files up to 256 KiB.");
        await transfer(path||filename(data.name),blob,!!path);
        await browse();toast("File saved");
      },...(path?[]:[field("Filename","name")]),label);
      container.replaceChildren(between(node("h2",path||"New text file"),button("Cancel",browse)),save);
    }
    async function browse() {
      const entries = group("rows");
      const picker = field("Select files or a ZIP (64 MiB per file)","upload","","file");
      const input = picker.querySelector("input");input.multiple=true;
      const uploader = form("Upload files",async data=>{
        for (const file of input.files) await transfer(filename(file.name),file,!!data.replace);
        await browse();toast("Upload complete");
      },picker,check("replace","Replace matching files","Leave off to keep existing files."));
      const folder = form("Create folder",async data=>{
        await api(fileAPI("mkdir",filename(data.name)),"POST");await browse();
      },field("Folder name","name"));
      const tools = node("details");tools.append(node("summary","Upload files or create a folder"),group("pair",uploader,folder));
      const bar = line(button("New file",()=>edit()),button("Refresh",browse));
      if (dir!==".")bar.prepend(button("Up one folder",()=>{dir=dir.includes("/")?dir.slice(0,dir.lastIndexOf("/")):".";return browse();}));
      container.replaceChildren(between(node("code",dir==="."?"/":"/"+dir,"crumb"),bar),tools,entries);
      entries.textContent="Reading folder…";
      const data = await api(fileAPI("list",dir));
      entries.replaceChildren();
      data.items.sort((a,b)=>Number(b.directory)-Number(a.directory)||a.name.localeCompare(b.name));
      for(const item of data.items) {
        const path=target(item.name);
        const controls=line();
        if(item.directory) controls.append(button("Open",()=>{dir=path;return browse();}));
        else {
          if(item.size<=256*1024)controls.append(button("Edit",()=>edit(path)));
          controls.append(link("Download","/api/"+fileAPI("download",path),true));
          if(item.name.toLowerCase().endsWith(".zip"))controls.append(button("Extract",async()=>{
            if(await promptAction("Extract "+item.name+"?", "This writes files in this folder and replaces matching files. Archives can be up to 32 MiB. Back up your site first.", "Extract and replace")){
              await api(fileAPI("extract",path,true),"POST");await browse();
            }
          }));
        }
        controls.append(button("Delete",async()=>{
          if(await promptAction("Delete "+item.name+"?", "This permanently removes the file or empty folder.","Delete")){
            await api(fileAPI("remove",path),"POST");await browse();
          }
        },"danger"));
        const name = node("code",item.name);
        if (item.directory) name.prepend(icon("folder"));
        entries.append(between(group("unit",name,hint(item.directory?"Folder":bytes(item.size))),controls));
      }
      if(!data.items.length)entries.append(hint("This folder is empty. Upload a file to get started."));
      if(data.limited)entries.append(hint("Showing the first 2,000 directory entries."));
    }
    await browse();
  }
  return { open, leave, overview, directory, jump, search, job: () => catalog?.job };
})();
