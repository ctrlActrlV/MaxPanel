"use strict";

// Shared by creation and Domains. The server still validates every submitted name.
function websiteSetup({ catalog, site, certificate, field, check, form, hint, line, between, article, button,
  badge, runtimes, types, run, jump, show, report }) {
  const primary = field("Primary domain", "domain", site?.domain);
  const main = primary.querySelector("input");
  const rows = group("form-group");
  const limit = hint("");
  const add = button("Add another domain", () => append("").focus());
  const names = group("form-group", rows, line(add, limit),
    hint("Another address that opens this same website. You can paste a comma-separated list."));
  let sequence = 0;
  const extra = () => [...rows.querySelectorAll("input")];
  const submitted = () => extra().filter(i => i.value.trim());
  const fields = () => [main, ...extra()];
  let preview = () => {};
  const feedback = new WeakMap();
  function message(input, value = "", error = false, owner) {
    let note = feedback.get(input);
    if (!note) {
      note = node("span");
      note.id = "field-note-" + ++sequence;
      note.setAttribute("role", "status");
      input.setAttribute("aria-describedby", note.id);
      input.after(note);
      feedback.set(input, note);
    }
    note.className = error ? "bad" : "minor";
    note.textContent = value;
    if (owner) note.append(" ", button("Open " + owner.domain, () => jump(owner.id), "domain"));
    note.hidden = !value;
    if (error) input.setAttribute("aria-invalid", "true");
    else input.removeAttribute("aria-invalid");
  }
  function clean(input) {
    if (input.dataset.overflow) return {error:"List not added. Use at most 15 extra domains."};
    const value = input.value.trim();
    if (!value && input !== main) return {};
    const bare = value.replace(/^https?:\/\//i, "").replace(/\/$/, "");
    if (/[@:/?#\\]/.test(bare)) return { error:"Remove any login details, port, path, query or fragment. Use just the domain." };
    if (/[^\x00-\x7F]/.test(bare)) return { error:"Use ASCII or punycode, for example xn--bcher-kva.example for bücher.example." };
    const name = bare.toLowerCase().replace(/\.$/, "");
    const labels = name.split(".");
    if (labels.length < 2 || labels.at(-1).length < 2) {
      return { error:input === main ? "Enter a full domain like shop.example.com." : "Enter a full domain like store.example.com, or remove this field." };
    }
    if (name.length > 253 || !/[a-z]/.test(labels.at(-1)) ||
        labels.some(l => !/^[a-z0-9]([a-z0-9-]{0,61}[a-z0-9])?$/.test(l))) {
      return { error:"Use a domain name with letters, numbers and internal hyphens. Each part can have up to 63 characters." };
    }
    return { name };
  }
  function validate(all = false) {
    const used = new Set();
    let first;
    for (const input of fields()) {
      const {name, error} = clean(input);
      const owner = name && catalog.sites.find(s => s.id !== site?.id && [s.domain,...s.aliases].includes(name));
      const issue = error || (owner && "This domain belongs to another website.") ||
        (name && used.has(name) && "This address is already listed. Enter a different domain or remove this row.");
      if (name) used.add(name);
      if (!all && !input.dataset.touched) continue;
      if (issue) {
        message(input, issue, true, owner);
        first ||= input;
      } else if (name && name !== input.value) {
        input.value = name;
        message(input, "Using " + name + ". HTTPS is configured separately.");
      } else if (!name || input.hasAttribute("aria-invalid")) message(input);
    }
    preview();
    if (first && all) first.focus();
    return !first;
  }
  function count() {
    const n = extra().length;
    add.disabled = n >= 15;
    limit.textContent = n ? n + " of 15 extra domains" : "";
    extra().forEach((input,i) => {
      const row = input.closest(".address-row");
      input.parentNode.firstChild.textContent = "Additional domain " + (i+1);
      row.querySelector("button").setAttribute("aria-label", "Remove domain " + (i+1));
    });
  }
  function wire(input) {
    Object.assign(input, {placeholder:input === main ? "shop.example.com" : "store.example.com",
      spellcheck:false, autocapitalize:"none", autocomplete:"off", inputMode:"url"});
    input.oninput = () => { delete input.dataset.overflow; message(input); if (site) preview(); };
    input.onblur = () => { input.dataset.touched = "yes"; validate(); };
    input.onpaste = event => {
      const raw = event.clipboardData.getData("text");
      if (!raw.includes(",") || /[@?#]/.test(raw)) return;
      event.preventDefault();
      const values = raw.split(",").map(v => v.trim()).filter(Boolean);
      if (extra().length + values.length - 1 > 15) {
        input.dataset.overflow = "yes";
        message(input, "List not added. Use at most 15 extra domains.", true);
        return;
      }
      if (!values.length) return;
      delete input.dataset.overflow;
      input.value = values.shift();
      message(input);
      input.dataset.touched = "yes";
      for (const value of values) append(value).dataset.touched = "yes";
      validate();
    };
  }
  function append(value) {
    const label = field("Additional domain", "aliases", value, "text", false);
    const input = label.querySelector("input");
    wire(input);
    const remove = button("Remove", () => {
      const next = row.nextElementSibling?.querySelector("input");
      feedback.delete(input);
      row.remove();
      count();
      validate();
      (next || add).focus();
    });
    const row = group("address-row", label, remove);
    rows.append(row);
    count();
    return input;
  }
  // A blur message can move a button between pointer-down and click. Let
  // the button act first. Keyboard focus changes still validate on blur.
  function keepTarget(event) {
    if (event.target.closest("button") && fields().includes(document.activeElement)) {
      event.preventDefault();
    }
  }
  function problem(f, job) {
    const input = job.field === "aliases" ? submitted()[job.index] : f.elements.namedItem(job.field);
    if (input && input.focus && !input.disabled) {
      if (fields().includes(input) && !validate(true)) return;
      const help = job.field === "runtime" ? " Try an installed or system version, or check the package sources." : "";
      message(input, job.error + help, true);
      input.focus();
      input.addEventListener("input", () => message(input), { once:true });
    } else report(job.error);
  }
  // Only offer a numeric target when the browser is using an explicit public IPv4.
  function records(box) {
    const host = location.hostname;
    const publicIP = /^\d+(\.\d+){3}$/.test(host) &&
      !/^(0|10|127|169\.254|172\.(1[6-9]|2\d|3[01])|192\.168|100\.(6[4-9]|[78]\d|9\d|1[01]\d|12[0-7])|19[28]\.(0|18|19)|198\.51\.100|203\.0\.113|22[4-9]|2[3-5]\d)\./.test(host);
    const domains = [...new Set(fields().map(i => clean(i).name).filter(Boolean))];
    box.replaceChildren(hint("Public DNS · Not checked. At your DNS provider, point each A record to this server’s public IPv4 address. Only add AAAA if IPv6 also reaches this server."));
    for (const name of domains) box.append(node("code", name + "  A  " + (publicIP ? host : "server IPv4")));
    if (publicIP) box.append(line(button("Copy " + host, async () => {
      await navigator.clipboard.writeText(host);
      toast("IP address copied");
    }), hint("Confirm this panel address also receives website traffic.")));
  }
  wire(main);
  const dns = group("dns");
  if (site) {
    main.readOnly = true;
    for (const value of site.aliases) append(value);
    preview = () => records(dns);
    preview();
    const f = form("Save domains", async () => {
      if (validate(true)) await run("domains", {aliases:submitted().map(i => i.value)}, job => problem(f,job));
    }, primary, names, dns, hint(site.tls ? "Saving requests a certificate for all listed domains. Check DNS before adding a new address." :
      "Removing an address stops this site from answering for it. Update DNS separately."));
    f.onpointerdown = keepTarget;
    const https = form(site.tls ? "Run Certbot" : "Enable HTTPS",
      data => run("ssl",data,job => problem(https,job)),field("Certificate contact","email",site.email || "","email"));
    if (!site.tls) return [article("Domains", f), article("Set up HTTPS",
      hint("Let’s Encrypt checks every address. Verify DNS and inbound TCP ports 80 and 443 first. Certbot handles renewal."), https)];

    const state = certificate?.state;
    const expiry = certificate?.expires && new Date(certificate.expires);
    const when = expiry && expiry.toLocaleString(undefined, {dateStyle:"medium",timeStyle:"short"});
    const message = {
      current:"The local certificate covers all saved domains.",
      future:"The certificate is not valid yet. Check the server clock.",
      mismatch:"The certificate does not cover every saved domain. Check DNS before running Certbot.",
      expired:"The certificate has expired. Check DNS and HTTP access, then run Certbot."
    }[state] || "Could not read the local certificate. Check the Certbot files on this server.";
    const timer = {
      active:"The Certbot renewal timer is active.",
      inactive:"The Certbot timer is inactive. Check the timer on the server.",
      not_enabled:"The Certbot timer is running but may stop after a reboot."
    }[certificate?.timer] || "Could not verify the Certbot timer.";
    const status = article("HTTPS certificate", node("p",message,state === "current" ? "" : "bad"));
    if (when) status.append(hint((state === "expired" ? "Expired " : "Expires ") + when + " (local time)"));
    status.append(node("p",timer,certificate?.timer === "active" ? "site-note" : "bad"),
      hint("Certbot contacts the certificate authority and requests a certificate if needed."), https);
    return [article("Domains", f), status];
  }

  const back = node("a", "Websites");
  back.href = "#websites";
  const crumb = line(back, node("span","/","minor"), node("span","Add website","minor"));
  const heading = node("h1");
  const grid = group("type-grid");
  const picker = group("form-group", node("h2","Choose a website type"), grid);
  const selected = group("line between selected-kind");
  const settings = group("form-group");
  const address = group("form-pair",primary);
  const ssl = check("tls","Request a Let’s Encrypt certificate","Only if all domains already point here and TCP ports 80 and 443 are open. You can enable HTTPS later in Domains.");
  const email = field("Contact email","email","","email");
  const summary = node("dl",null,"setup-summary");
  const review = article("Before you create",summary,hint("MaxPanel adds a separate Linux account and configures Nginx for this site."));
  const help = node("details");
  help.append(node("summary","DNS instructions"), dns);
  const options = group("form-group", settings, ssl, email);
  const config = article("Website settings",group("form-group",selected,address,names,options));
  const f = form("Create website", async data => {
    if (!validate(true)) return;
    if (!f.reportValidity()) return;
    const payload = {...data,kind,aliases:submitted().map(i => i.value),port:Number(data.port || 0),
      database:kind === "wordpress" || !!data.database,tls:!!data.tls};
    await run("create",payload,job => problem(f,job));
  },config,group("review",review));
  f.onpointerdown = keepTarget;
  f.noValidate = true;
  f.classList.add("setup");
  const submit = f.lastChild;
  const actions = line(submit,button("Cancel",() => go("websites")));
  actions.classList.add("setup-actions");
  review.append(help,actions);
  let kind;
  function update() {
    const c = f.elements;
    const wp = kind === "wordpress";
    const db = wp || c.database?.checked;
    const secure = c.tls.checked;
    email.hidden = c.email.disabled = !(secure || wp);
    const packages = [];
    if (!catalog.modules.nginx) packages.push("Nginx");
    if (c.runtime && !(catalog[kind === "node" ? "node" : "php"] || []).includes(c.runtime.value))
      packages.push(kind === "node" ? "Node.js and npm" : "PHP-FPM");
    if (wp) packages.push("WordPress from wordpress.org and missing PHP extensions");
    if (kind === "python" && !catalog.modules.python) packages.push("Python and Gunicorn");
    if (db && !catalog.modules.database) packages.push("MariaDB");
    if (secure && !catalog.modules.certbot) packages.push("Certbot");
    const addresses = fields().map(i => clean(i).name).filter(Boolean);
    const rows = [
      ["Domains", addresses.join(", ") || "Enter your domain"],
      ["Runtime", c.runtime?.selectedOptions[0]?.text || (kind === "proxy" ? "Local HTTP" + (c.port.value ? " · " + c.port.value : "") : types[kind][0])],
      ["Install", packages.join(", ") || "No new packages expected"],
      ["Database", db ? "Create a local database and user" : "None"],
      ["HTTPS", secure ? "Request a certificate" : "Set up later"]
    ];
    summary.replaceChildren(...rows.flatMap(([key,value]) => [node("dt",key),node("dd",value)]));
    records(dns);
  }
  function choose(type) {
    const unchanged = kind === type;
    kind = type;
    picker.hidden = true;
    f.hidden = false;
    const title = types[kind][0];
    heading.textContent = {static:"Add a static website",wordpress:"Add a WordPress website",php:"Add a PHP website",
      node:"Add a Node.js website",python:"Add a Python website",proxy:"Add a reverse proxy"}[kind];
    document.title = heading.textContent + " · MaxPanel";
    selected.replaceChildren(line(badge(kind),node("strong",title)),button("Change",() => {
      picker.hidden = false;
      f.hidden = true;
      heading.textContent = "Change website type";
      grid.querySelector('[data-kind="' + kind + '"]').focus();
    }));
    if (unchanged) { main.focus(); return; }
    settings.replaceChildren();
    address.replaceChildren(primary);
    if (["node","php","wordpress"].includes(kind)) address.append(runtimes(kind));
    if (kind === "wordpress") {
      settings.append(field("Website title","title"),group("form-pair",field("WordPress administrator","admin"),
        field("WordPress password","password","","password")),
        hint("WordPress includes a database. Use 3 to 48 letters, numbers, dots, underscores or hyphens for the administrator. Save the password (12 or more characters) in your password manager."));
    } else {
      if (kind === "proxy") settings.append(field("Local HTTP port","port","","number"),
        hint("This domain makes the service at 127.0.0.1 on this port public. Use an HTTP application port from 1024 to 65535. Keep private services and management ports closed."));
      if (kind === "node" || kind === "python") settings.append(field(kind === "node" ? "Entry file or npm start" : "WSGI entry (module:callable)",
        "entry",kind === "node" ? "server.js" : "app:application"),hint("A starter app runs first. Upload your project, then install dependencies and restart from Site."));
      settings.append(check("database","Create a database","Adds a private database and local user. Installs MariaDB if needed."));
    }
    preview = update;
    f.oninput = f.onchange = update;
    update();
    main.focus({preventScroll:true});
  }
  for (const [id,[title,description]] of Object.entries(types)) {
    const choice = button("", () => {
      if (!kind) return go("websites/new/" + id);
      history.replaceState(null, "", "#websites/new/" + id);
      currentHash = location.hash;
      route[2] = id;
      choose(id);
    },"type-choice");
    choice.dataset.kind = id;
    choice.append(badge(id),group("",node("strong",title),node("span",description)));
    grid.append(choice);
  }
  heading.textContent = "Add website";
  document.title = "Add website · MaxPanel";
  f.hidden = true;
  show(crumb, heading, picker, f);
  if (Object.hasOwn(types, route[2])) choose(route[2]);
}
