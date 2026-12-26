// Against the synthetic Debian hosting lab only.
const { chromium } = require("playwright");
const assert = require("node:assert/strict");
const path = require("node:path");
const fs = require("node:fs");

(async () => {
  assert(/^https:\/\/127\.0\.0\.1:\d+$/.test(process.env.MP_TEST_URL));
  const browser = await chromium.launch({executablePath:process.env.CHROME_PATH});
  const p = await browser.newPage({ignoreHTTPSErrors:true, viewport:{width:1366,height:960}});
  const folder = process.env.MP_SCREENSHOTS;
  fs.mkdirSync(folder,{recursive:true});
  const errors=[];
  p.on("pageerror",e=>errors.push(e.message));
  p.on("console",m=>{if(m.type()==="error")errors.push(m.text())});
  const b=name=>p.getByRole("button",{name,exact:true}).first();
  const click=name=>b(name).click();
  const snap=async name=>p.screenshot({path:path.join(folder,name+".png"),fullPage:true});
  const wait=()=>p.waitForFunction(()=>!document.querySelector("#hosting-content").inert && !document.querySelector("#hosting-job").textContent);
  const fit=async()=>assert(await p.evaluate(()=>document.documentElement.scrollWidth<=innerWidth));
  p.setDefaultTimeout(12000);
  try {
    await p.goto(process.env.MP_TEST_URL);
    await p.fill("#signin [name=username]","tester");
    await p.fill("#signin [name=password]",process.env.MP_LAB_PASSWORD);
    await click("Sign in");
    await p.waitForSelector("#recent-sites .empty, #recent-sites .manage");
    await b("Add website").waitFor();
    if(await b("Manage").count()){
      await click("Manage");
    } else {
      await snap("empty");
      await click("Add website");
      await p.waitForSelector("#creator[open]");
      await snap("create");
      for (const kind of ["wordpress","node","php","python","proxy","static"]) {
        await p.locator('input[type=radio][value='+kind+']').check();
        await fit();
      }
      await p.fill("#websites [name=domain]","garden.example.test");
      await click("Create website");
    }
    await b("Files").waitFor();
    await wait();
    await p.locator("#toast").waitFor({state:"hidden"});
    await snap("website");
    await click("Files");
    await click("New file");
    await p.fill("#websites [name=name]","welcome.txt");
    await p.fill("#editor","Sample file");
    await click("Save file");
    await p.locator("#websites code:text('welcome.txt')").waitFor();
    await p.locator("#toast").waitFor({state:"hidden"});
    await snap("files");
    await click("Domains");
    await p.fill("#websites [name=aliases]","www.garden.example.test");
    await click("Save aliases");
    await p.waitForSelector("#toast:text('Changes saved')");
    await wait();
    await click("Database");
    await click("Create database");
    await b("Show credentials").waitFor();
    await click("Show credentials");
    await p.locator(".credentials:visible").waitFor();
    await click("Hide credentials");
    await p.setInputFiles("#websites [name=file]",{ name:"demo.sql", mimeType:"application/sql", buffer:Buffer.from("CREATE TABLE browser_test (id INT);") });
    await p.fill("#websites [name=confirm]:visible","garden.example.test");
    await click("Import SQL"); await p.click("#confirm");
    await p.waitForSelector("#toast:text('Database imported')");
    await b("Show credentials").waitFor();
    await click("Backups");
    // Import creates its own backup. Wait for the requested second archive.
    const archives=p.getByRole("link",{name:"Download archive",exact:true});
    await archives.first().waitFor();
    const previous=await archives.count();
    await click("Create backup");
    await archives.nth(previous).waitFor();
    await wait();
    await click("All websites");
    await p.locator("#toast").waitFor({state:"hidden"});
    await b("Add website").waitFor();
    await p.fill("[name=find]","www.garden.example.test");
    await b("Manage").waitFor();
    await p.selectOption("[name=status]","paused");
    await p.waitForSelector(".site-table p");
    await p.selectOption("[name=status]","");
    await p.fill("[name=find]","");
    await snap("websites");
    await p.click('nav a[href="#overview"]');
    await p.waitForSelector("#recent .manage");
    await snap("hosting-overview");
    await p.click("#recent .manage");
    await b("Files").waitFor();
    await p.click('nav a[href="#databases"]');
    await click("Manage database");
    await b("Show credentials").waitFor();
    await p.click('nav a[href="#backups"]');
    await click("Manage backups");
    await b("Create backup").waitFor();
    await p.keyboard.press("Control+k");
    await p.fill("#query","www.garden.example.test");
    await p.click("#results button");
    await b("Files").waitFor();
    await click("All websites");
    for(const width of [1024,768,390,320]){
      await p.setViewportSize({width,height:850});
      await fit();
      await click("Add website");
      await p.locator("input[value=wordpress]").check();
      await fit();
      if(width===390) await snap("create-mobile");
      await click("Cancel");
      await click("Manage");
      for(const label of ["Site","Files","Domains","Database","Backups","Logs"]){
        await click(label); await p.waitForTimeout(150); await fit();
        if(width===390 && label==="Files") await snap("files-mobile");
      }
      await click("All websites");
    }
    await p.setViewportSize({width:1200,height:900});
    await click("Manage");await click("Site");
    await p.locator("summary:text('Delete website')").click();
    await p.fill("#websites [name=confirm]:visible","garden.example.test");
    await click("Delete website");
    await p.click("#confirm");
    await b("Add website").waitFor();
    await p.click('a[href="#overview"]'); await p.waitForSelector("#top-processes .line");
    await p.click('nav a[href="#websites"]');
    // Overview has its own Add website button until the hash change is processed.
    await p.waitForSelector("#websites #hosting-content .empty");
    await p.locator("#websites").getByRole("button",{name:"Add website",exact:true}).first().waitFor();
    if (process.env.MP_TEST_RUNTIME_UI==="1") {
      p.setDefaultTimeout(75000);
      const field=name=>p.locator("#websites [name="+name+"]:visible");
      const settled=async()=>{
        await wait();
        await p.locator("#toast").waitFor({state:"hidden"});
      };
      for (const [kind,version] of [["wordpress","8.2"],["node","24"]]) {
        const domain=kind+"-ui.example.test";
        await click("Add website");
        await p.locator("input[value="+kind+"]").check();
        await field("domain").fill(domain);
        await field("runtime").selectOption(version);
        if(kind==="wordpress"){
          await field("title").fill("Example journal");
          await field("admin").fill("journaladmin");
          await field("email").fill("journal@example.test");
          await field("password").fill(require("node:crypto").randomBytes(20).toString("hex"));
        }else{
          await field("entry").fill("npm start");
        }
        await click("Create website");
        await b("Apply runtime").waitFor();
        await settled();
        assert.equal(await field("runtime").inputValue(),version);
        await snap(kind);
        if(kind==="wordpress"){
          await click("Repair file access");await p.click("#confirm");
          await p.waitForSelector("#toast:text('Changes saved')");
          await settled();
          await field("runtime").selectOption("8.4");
          await click("Apply runtime");
          await p.waitForSelector("#toast:text('Changes saved')");
          await settled();
          assert.equal(await field("runtime").inputValue(),"8.4");
        }else{
          await click("Pause website");await p.click("#confirm");
          await b("Resume website").waitFor();
          await settled();
          await click("Resume website");await p.click("#confirm");
          await b("Restart app").waitFor();await settled();
        }
        await p.locator("summary:text('Delete website')").click();
        await field("confirm").fill(domain);
        await click("Delete website"); await p.click("#confirm");
        await b("Add website").waitFor();await settled();
      }
      console.log("PASS WordPress setup and repair, PHP switch and Node.js pause and resume");
    }
    await click("Sign out");await b("Sign in").waitFor();
    assert.deepEqual(errors,[]);
    console.log("PASS hosting workflow, file editor, aliases, database credentials, SQL import, backup, deletion, all types, navigation and 5 widths");
  } catch(e) {
    console.log("UI errors",errors,await p.textContent("#notice"),await p.textContent("#hosting-job"));
    throw e;
  } finally {await browser.close();}
})().catch(e=>{console.error(e.message);process.exitCode=1});
