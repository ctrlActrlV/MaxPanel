// Browser regressions using the actual embedded assets and an in-memory hosting API.
// No server, credentials, installer or network access required.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const path = require("node:path");
const fs = require("node:fs");

async function run() {
  const browser = await chromium.launch({ executablePath:process.env.CHROME_PATH });
  const page = await browser.newPage({viewport:{width:1366,height:920}});
  page.setDefaultTimeout(5000);
  const errors = [], posts = [];
  const host = "https://panel.example.test/";
  const existing = {id:"mp000000000001",domain:"one.example.com",aliases:["taken.example.com"],kind:"static"};
  const created = {id:"mp000000000002",domain:"shop.example.com",aliases:[],kind:"php",runtime:"8.2"};
  let data = {sites:[existing],modules:{nginx:true},job:{},php:[],node:[],node_releases:["24"],php_releases:["8.4","8.2"]};
  const api = {status:{authenticated:true,username:"tester",hosting:true,version:"v0.5.1"},hosting:data,"hosting/details":{path:"/srv/example",backups:[]}};
  let finish = false, unavailable = false, saves = 0;
  const others = Array.from({length:30},(_,i)=>({...existing,id:"mp"+String(100+i).padStart(12,"0"),domain:"test"+i+".example.com",aliases:[]}));
  const folder = process.env.MP_SCREENSHOTS;
  const snap = async name => {
    if (!folder) return;
    fs.mkdirSync(folder,{recursive:true});
    await page.screenshot({path:path.join(folder,name+".png"),fullPage:true});
  };
  page.on("pageerror",e=>errors.push(e.message));
  await page.route("**/*", async r=>{
    const request = r.request();
    const url = new URL(request.url());
    if (url.origin !== new URL(host).origin) return r.abort();
    const resource = url.pathname.slice(1);
    if (!resource.startsWith("api/")) {
      assert(!resource.includes("/"));
      return r.fulfill({path:path.join(__dirname,"../internal/web/static",resource||"index.html")});
    }
    const endpoint = resource.slice(4);
    if (endpoint === "hosting" && request.method() === "POST") {
      const body = request.postDataJSON();
      if (body.action === "domains") {
        finish = false;
        created.aliases=body.aliases;
        data.job={operation:"save"+(++saves),action:"domains",id:created.id};
        return r.fulfill({json:{ok:true}});
      }
      posts.push(body);
      if (posts.length === 1) {
        data.job={operation:"first",action:"create",error:"Package unavailable",field:"runtime"};
        return r.fulfill({json:{ok:true}});
      }
      data.job={operation:"second",action:"create",running:true,step:"Preparing the database"};
      return r.abort("timedout");
    }
    if (endpoint === "hosting" && unavailable) return r.fulfill({status:503,json:{error:"Try again shortly"}});
    if (endpoint === "hosting" && finish) {
      data.job={operation:"second",action:"create",id:created.id,error:"Certificate validation failed"};
      data.sites=[existing,created,...others];
    }
    if (endpoint === "hosting/details" && url.searchParams.has("certificate")) {
      assert.equal(url.searchParams.get("certificate"),"1");
      assert.equal(url.searchParams.get("id"),created.id);
      return r.fulfill({json:{...api[endpoint], certificate:created.status}});
    }
    return r.fulfill({json:api[endpoint] || {}});
  });
  const b = name=>page.getByRole("button",{name,exact:true}).first();
  const click=name=>b(name).click();
  const input=name=>page.locator('#hosting-content input[name="'+name+'"]');
  const field=input("domain");
  const fits=async()=>assert(await page.evaluate(()=>document.documentElement.scrollWidth<=innerWidth),"Horizontal overflow at "+JSON.stringify(page.viewportSize()));
  try {
    await page.goto(host+"#websites/new");
    await page.locator('[data-kind="php"]').focus();
    await page.keyboard.press("Enter");
    await field.waitFor();
    assert.equal(await page.locator("dialog[open]").count(),0);
    assert.equal(await page.locator("select[name=runtime]").inputValue(),"");
    await field.fill("https://SHOP.example.com/");
    await page.keyboard.press("Tab");
    assert.equal(await field.inputValue(),"shop.example.com");
    await snap("add-php");
    assert(!await page.locator(".setup").innerText().then(t=>t.includes("WordPress")));
    await click("Add another domain");
    const extra = input("aliases").first();
    await extra.fill("mxpanel");
    await click("Create website");
    assert(await extra.evaluate(i=>i===document.activeElement && i.getAttribute("aria-invalid")==="true"));
    assert.equal(await field.getAttribute("aria-invalid"),null);
    await snap("domain-error");
    for (const value of ["https://user:secret@example.test","example.com:8080","https://example.com/a","example.com?a","example.com#frag","例.example","192.168.0.1","shop.example.com.","taken.example.com"]) {
      await extra.fill(value);
      await click("Create website");
      assert.equal(await extra.getAttribute("aria-invalid"),"true",value);
      assert(!(await page.locator(".setup").innerText()).includes("secret"));
    }
    assert.equal(posts.length,0);
    await b("Open one.example.com").waitFor();
    await extra.fill("");
    const paste = text=>extra.evaluate((el,text)=>{
      const clip = new DataTransfer();
      clip.setData("text/plain",text);
      el.dispatchEvent(new ClipboardEvent("paste",{clipboardData:clip,cancelable:true,bubbles:true}));
    },text);
    await paste(Array.from({length:16},(_,i)=>i+".example.com").join(","));
    assert.equal(await input("aliases").count(),1);
    await paste("a.example.com, https://B.example.com/");
    assert.equal(await input("aliases").nth(1).inputValue(),"b.example.com");
    await click("Remove domain 1");
    await click("Remove domain 1");
    for (const kind of ["static","wordpress","node","python","proxy","php"]) {
      await click("Change");
      await page.locator('[data-kind="'+kind+'"]').click();
      assert.equal(await field.inputValue(),"shop.example.com");
      await fits();
    }
    for (let theme=0;theme<2;theme++) {
      for (const width of [1366,1024,768,390,320]) {
        await page.setViewportSize({width,height:844});
        await fits();
        if (width===390) await snap(theme?"php-mobile-light":"php-mobile");
      }
      await page.click("#theme");
    }
    await page.setViewportSize({width:1366,height:920});
    await page.locator("select[name=runtime]").selectOption("8.4");
    await click("Create website");
    await page.locator('select[aria-invalid="true"]').waitFor();
    assert.equal(posts.length,1);
    assert.equal(posts[0].domain,created.domain);
    assert.deepEqual(posts[0].aliases,[]);
    await page.locator("select[name=runtime]").selectOption("");
    await input("tls").check();
    await input("email").fill("tester@example.com");
    await click("Create website");
    await page.waitForSelector("#hosting-job:text('Preparing the database')");
    await page.reload();
    await page.waitForSelector("#hosting-job:text('Preparing the database')");
    finish = true;
    await b("Review domains").waitFor();
    assert.equal(posts.length,2);
    assert(!page.url().includes("tester"));
    await click("Review domains");
    await b("Enable HTTPS").waitFor();
    await click("Add another domain");
    await extra.fill("mxpanel");
    await click("Save domains");
    assert.equal(await extra.getAttribute("aria-invalid"),"true");
    await click("Remove domain 1");
    for (const width of [1366,390,320]) {
      await page.setViewportSize({width,height:850});
      if (!await input("aliases").count()) await click("Add another domain");
      const name = "s" + width + ".example.test";
      await extra.fill("https://" + name.toUpperCase() + "/");
      const old = await extra.elementHandle();
      await click("Save domains");
      await old.waitForElementState("hidden");
      await extra.waitFor();
      assert.equal(await extra.inputValue(),name);
      assert.deepEqual(created.aliases,[name]);
    }
    assert.equal(saves,3);
    created.tls=true;
    created.email="admin@example.test";
    data.job={};
    const readOnly = posts.length;
    for (const [state,timer,match,check] of [
      ["current","active","covers all saved domains","renewal timer is active"],
      ["expired","inactive","has expired","timer is inactive"],
      ["mismatch","not_enabled","does not cover","may stop after a reboot"],
      ["future","unknown","not valid yet","Could not verify"],
      ["unreadable","unknown","Could not read","Could not verify"]
    ]) {
      const expiry = new Date(Date.now() + (state==="expired" ? -2 : 45) * 86400000).toISOString();
      created.status={state,timer,expires:state==="unreadable" ? "" : expiry};
      await page.reload();
      await b("Run Certbot").waitFor();
      const panel = page.locator("#hosting-content article").filter({hasText:"HTTPS certificate"});
      const report = await panel.innerText();
      assert(report.includes(match) && report.includes(check),report);
      assert.equal(report.includes("(local time)"),state!=="unreadable");
      for (const width of [320,390,768,1024,1366]) {
        await page.setViewportSize({width,height:900});
        await fits();
        if (state==="current" && width===1366) await snap("certificate");
        await page.click("#theme");
        await fits();
        if (state==="expired" && width===390) await snap("certificate-warning-phone");
        await page.click("#theme");
      }
    }
    assert.equal(posts.length,readOnly);
    assert.equal(saves,3);
    console.log("PASS read-only Domains, certificate and renewal states, 5 widths and both themes");
    await page.setViewportSize({width:1366,height:850});
    await page.goto(host+"#websites/"+created.id+"/database");
    await b("Create database").waitFor();
    assert.equal(await page.locator("[aria-invalid=true]").count(),0);
    unavailable=true;
    await page.goto(host+"#websites/"+created.id+"/backups");
    await b("Retry").waitFor();
    unavailable=false;
    await click("Retry");
    await b("Create backup").waitFor();
    await page.goto(host+"#websites/mp000000000099/files");
    await b("All websites").waitFor();
    await click("All websites");
    await input("find").fill("example.com");
    await page.selectOption("[name=status]","enabled");
    await page.locator(".site-row .manage").nth(21).scrollIntoViewIfNeeded();
    const y = await page.evaluate(()=>scrollY);
    assert(y>0);
    await page.locator(".site-row .manage").nth(21).click();
    await b("Files").waitFor();
    await page.goBack();
    await input("find").waitFor();
    assert.equal(await page.inputValue("[name=status]"),"enabled");
    await page.waitForFunction(()=>scrollY>0);
    await input("find").fill("one.");
    await click("Manage");
    await b("Files").waitFor();
    await page.goBack();
    await input("find").waitFor();
    assert.equal(await input("find").inputValue(),"one.");
    await page.goForward();
    await b("Domains").waitFor();
    for (const kind of ["static","node","python","proxy","wordpress","php"]) {
      data.php=["8.2"];
      await page.goto(host+"#websites/new/"+kind);
      await field.waitFor();
      await field.fill("demo.example.com");
      await input("tls").check();
      await input("email").waitFor();
      if (kind==="php" || kind==="wordpress") assert.equal(await page.inputValue("[name=runtime]"),"8.2");
      for (const width of [320,390,768,1024,1366]) {
        await page.setViewportSize({width,height:850});
        await fits();
        await page.click("#theme");
        await fits();
        await page.click("#theme");
      }
    }
    await page.goto(host+"#websites/new");
    await page.locator(".type-choice").first().waitFor();
    await snap("website-types");
    assert.equal(posts.length,2);
    assert.deepEqual(errors,[]);
    console.log("PASS setup, keyboard, 6 types, names, paste, duplicate and runtime errors, timeout, reload, TLS recovery, history, both themes at 5 widths");
  } catch (err) {
    console.log("Page",page.url(),errors,(await page.locator("#notice").textContent()));
    await snap("setup-failure");
    throw err;
  } finally { await browser.close(); }
}
run().catch(e=>{console.error(e);process.exitCode=1});
