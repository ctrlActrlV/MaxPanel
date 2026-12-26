// Run only against a disposable MaxPanel instance with the fixtures on PATH.
const { chromium } = require("playwright");
const { randomBytes, createHmac } = require("node:crypto");
const assert = require("node:assert/strict");
const fs = require("node:fs");
const path = require("node:path");

function otp(secret) {
  const alphabet = "ABCDEFGHIJKLMNOPQRSTUVWXYZ234567";
  const bits = [...secret].map(c => alphabet.indexOf(c).toString(2).padStart(5, "0")).join("");
  const key = Buffer.from(bits.match(/.{8}/g).map(b => parseInt(b, 2)));
  const count = Buffer.alloc(8);
  count.writeBigUInt64BE(BigInt(Math.floor(Date.now() / 30000)));
  const digest = createHmac("sha1", key).update(count).digest();
  return String((digest.readUInt32BE(digest[19] & 15) & 0x7fffffff) % 1000000).padStart(6, "0");
}
async function nextCode(secret, used) {
  for (let i = 0; i < 3; i++) {
    const code = otp(secret);
    if (code !== used) return code;
    await new Promise(resolve => setTimeout(resolve, 30500 - Date.now() % 30000));
  }
  throw new Error("Authenticator did not advance");
}
async function run() {
  const { MP_TEST_URL: url, MP_SCREENSHOTS: folder } = process.env;
  assert(/^https:\/\/127\.0\.0\.1:\d+$/.test(url));
  const browser = await chromium.launch({ executablePath: process.env.CHROME_PATH });
  const page = await browser.newPage({ ignoreHTTPSErrors: true, viewport: { width: 1366, height: 980 } });
  const errors = [];
  page.on("pageerror", e => errors.push(e.message));
  page.on("console", msg => { if (msg.type() === "error") errors.push(msg.text()); });
  page.setDefaultTimeout(6000);
  const click = s => page.locator(s).first().click();
  const input = (form, name, value) => page.fill("#" + form + " [name=" + name + "]", value);
  const wait = s => page.waitForSelector(s);
  const snap = async name => {
    if (folder) {
      fs.mkdirSync(folder, {recursive:true});
      await page.screenshot({path:path.join(folder,name + ".png"),fullPage:true});
    }
  };
  const fits = async label => assert(await page.evaluate(() =>
    document.documentElement.scrollWidth <= innerWidth), label + " overflows");
  const initial = randomBytes(18).toString("hex");
  const password = randomBytes(18).toString("hex");
  const signIn = async (pw, code) => {
    await wait("#signin");
    await input("signin", "username", "test-admin");
    await input("signin", "password", pw);
    if (code) await input("signin", "code", code);
    await click("#submit");
    await wait("#app");
  };
  try {
    await page.goto(url);
    await wait("#token-label");
    await snap("setup");
    await input("signin", "token", process.env.MP_TEST_TOKEN);
    await signIn(initial);
    await wait("#top-processes .line");
    assert.equal(await page.locator("nav a[data-hosting]:visible").count(),0);
    for (const path of ["mark.svg","server.svg","icons.svg","favicon.ico","favicon.svg","apple-touch-icon.png","app-192.png","app-512.png","manifest.webmanifest"]) {
      const asset = await page.request.get(url + "/" + path);
      assert.equal(asset.status(),200,path);
      if (path.endsWith(".svg")) assert.match(asset.headers()["content-type"],/image\/svg/);
    }
    // Two 5-second samples are needed for a line, even when CPU usage is flat.
    await page.waitForSelector("#cpu-line[d^=M][d*=' L']", { state: "attached", timeout: 18000 });
    await snap("overview");
    await page.selectOption("#period","60");
    await wait("#axis span:text('1m')");
    await page.focus("#chart");
    await page.keyboard.press("ArrowLeft");
    await wait("#sample");
    await page.keyboard.press("Escape");
    await page.selectOption("#period","300");
    await click("#theme");
    await wait("html.light");
    await snap("light");
    await click("#theme");
    await page.keyboard.press("Control+k");
    await page.fill("#query","process");
    await page.keyboard.press("Enter");
    await wait("#process-list tr");
    await click("#process-refresh");
    await wait("#process-list tr");
    await click("#activity");
    await wait("#history #audit > div");
    assert(page.url().endsWith("#activity"));
    assert.equal(await page.locator("dialog[open]").count(),0);
    await page.reload();
    await wait("#history #audit > div");
    await click('nav a[href="#overview"]');
    await click("#pause");
    await wait("#pause:text('Resume')");
    await click("#pause");
    for (const w of [1366, 1024, 768, 390, 320]) {
      await page.setViewportSize({width:w, height:900});
      for (const section of ["services","firewall","security","processes","overview"]) {
        if (await page.isVisible("#menu")) await click("#menu");
        await click('nav a[href="#' + section + '"]');
        await wait({services:"#service-list button",firewall:"#rules button",security:"#two-factor",processes:"#process-list tr",overview:"#top-processes .line"}[section]);
        await fits(section + " " + w);
        if (w === 390) await snap(section + "-mobile");
      }
    }
    await page.setViewportSize({width:1280,height:960});
    await click('a[href="#services"]');
    await page.selectOption("#state", "failed");
    await wait("#service-list code:text('demo.service')");
    assert.equal(await page.locator("#service-list code").count(), 1);
    await click("#service-list button");
    await wait("#logs:text('Test journal')");
    assert(page.url().endsWith("#services/demo.service"));
    await page.reload();
    await wait("#logs:text('Test journal')");
    await click('#journal a');
    await wait("#service-list button");
    await page.selectOption("#state", "failed");
    await click("#service-list button");
    await wait("#logs:text('Test journal')");
    await page.goBack();
    await wait("#service-list button");
    assert.equal(await page.inputValue("#state"), "failed");
    await click("#service-list button:text('Start')");
    await click("#confirm");
    await wait("#toast:text('completed')");
    await click('a[href="#firewall"]');
    await wait("#rules button");
    assert.equal(await page.locator("#rules button").count(), 1);
    await click("#rules button");
    await click("#cancel");
    await input("rule","port","8081");
    await click("#rule button");
    await click("#confirm");
    await wait("#toast:text('Rule submitted')");
    if (process.env.MP_TEST_SLOW_UFW === "1") {
      // Only use this option with the isolated slow UFW fixture.
      await click("#toggle");
      const response = page.waitForResponse(r => r.url() === url + "/api/firewall/toggle", { timeout: 120000 });
      const started = Date.now();
      await click("#confirm");
      assert.equal((await response).status(), 200);
      assert(Date.now() - started >= 31000, "the synthetic firewall delay was not exercised");
      console.log("PASS slow UFW toggle beyond the normal client and server deadlines");
    }
    await click('nav a[href="#security"]');
    await input("password","current_password",initial);
    await input("password","new_password",password);
    await click("#password button");
    await signIn(password);
    await input("two-factor","password",password);
    await click("#configure");
    await wait("#secret");
    const secret = await page.textContent("#secret");
    const enrolled = otp(secret);
    await input("verify","code",enrolled);
    await click("#verify button");
    await wait("#otp-label");
    const loginCode = await nextCode(secret, enrolled);
    await signIn(password,loginCode);
    await input("two-factor","password",password);
    await input("two-factor","code",await nextCode(secret,loginCode));
    await click("#configure");
    await signIn(password);
    await click("#logout");
    await wait("#signin");
    assert.deepEqual(errors, []);
    console.log("PASS setup, chart, pause, process memory, 5 widths, service filter, journal and activity pages, Back, service action, firewall, password and TOTP lifecycle, logout");
  } catch (err) {
    console.error("Last visible message", await page.innerText("#notice"), await page.innerText("#auth-error"), errors);
    throw err;
  } finally { await browser.close(); }
}
run().catch(err => {console.error(err.message); process.exitCode = 1;});
