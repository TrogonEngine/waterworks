// Plays the browser demo for TestBrowser (browser_test.go) and prints what
// it measured as one JSON line. A failed check ends it with an error.
//
//   node browser.js DEV_URL RELEASE_URL MODE ROUTE SHOTS_DIR

const assert = require("node:assert/strict");
const fs = require("node:fs");
const os = require("node:os");
const path = require("node:path");
const { chromium } = require("playwright");

const [dev, release, mode, routeFile, shots] = process.argv.slice(2);
const route = fs.readFileSync(routeFile, "utf8");

const webgpu = ["--enable-unsafe-webgpu", "--enable-features=Vulkan", "--use-angle=vulkan"];
const software = mode !== "gpu";
const launch = software
  ? { args: [...webgpu, "--use-vulkan=swiftshader"] }
  : { headless: false, args: [...webgpu, "--ozone-platform=x11"] };
// A software adapter draws the High picture at less than a frame a second.
const viewport = software ? { width: 320, height: 180 } : { width: 1280, height: 720 };
const cheap = JSON.stringify({
  version: 1, language: "en", preset: "Low", resolution_scale: 0.5, anti_aliasing: "off", shadows: false, ssao: false, bloom: false,
});

// Screens and save states of game/ui.
const main = 0, play = 1, paused = 2, notice = 18;
const goodSave = 1, damagedSave = 2;

const measured = {};
const complaints = new Set();

function step(name) {
  console.error(`${(performance.now() / 1000).toFixed(1)}s ${name}`);
}

// open starts a tab on the demo and collects what the browser complains of.
async function open(context, url, options = {}) {
  const page = await context.newPage();
  page.on("pageerror", (err) => complaints.add(String(err)));
  page.on("console", (m) => {
    const text = m.text();
    if (m.type() === "error" || /validating|invalid|level=ERROR/i.test(text)) complaints.add(text.slice(0, 400));
  });
  await page.addInitScript(([route, settings]) => {
    globalThis.waterworksRoute = route;
    try {
      if (settings && !localStorage.getItem("waterworks.settings")) localStorage.setItem("waterworks.settings", settings);
    } catch {} // about:blank has none
  }, [route, software ? cheap : ""]);
  if (options.before) await options.before(page);
  await page.goto(url);
  return page;
}

// run evaluates f in the page. Playwright's own evaluate counts as a
// gesture of the player, which is what the sound waits for.
async function run(page, f, arg) {
  page.cdp ??= await page.context().newCDPSession(page);
  const r = await page.cdp.send("Runtime.evaluate", {
    expression: `(${f})(${JSON.stringify(arg)})`, awaitPromise: true, returnByValue: true, userGesture: false,
  });
  if (r.exceptionDetails) throw new Error(r.exceptionDetails.exception?.description ?? r.exceptionDetails.text);
  return r.result.value;
}

async function until(page, what, test, seconds = 60) {
  const end = performance.now() + seconds * 1000;
  for (;;) {
    const s = await run(page, () => {
      const w = globalThis.waterworks;
      const message = document.querySelector("#message:not([hidden])")?.dataset.state;
      if (!w) return { message };
      return { message, started: w.startedAt, ready: w.readyAt, code: w.code, error: w.error, memory: w.memory?.buffer.byteLength, ...(w.readyAt && w.code === undefined && w.state?.()) };
    });
    assert.equal(s.code, undefined, `game ended while waiting for ${what}: ${s.error}`);
    assert.equal(s.error, undefined, `${what}: ${s.error}`);
    if (test(s)) return s;
    assert(performance.now() < end, `no ${what} in ${seconds} s: ${JSON.stringify(s)}`);
    await page.waitForTimeout(100);
  }
}

const ready = (page) => until(page, "main menu", (s) => s.ready);
const message = (page) => page.waitForSelector("#message[data-state]:not([data-state=loading]):not([hidden])").then((e) => e.getAttribute("data-state"));

// hide pretends that the tab is in the background, which a headless
// browser's never is.
const hide = (page, hidden) => run(page, (hidden) => {
  Object.defineProperty(document, "hidden", { configurable: true, get: () => hidden });
  document.dispatchEvent(new Event("visibilitychange"));
}, hidden);

// plug gives the page a fake pad: navigator.getGamepads answers with a new
// object each time, as Chromium does, from what hold last set. No pad, or
// one that cannot be read, is null or "refused".
const plug = (page, pad) => run(page, (pad) => {
  globalThis.fakePad = pad;
  navigator.getGamepads = () => {
    const p = globalThis.fakePad;
    if (p === "refused") throw new DOMException("not allowed here", "SecurityError");
    if (!p) return [null, null, null, null];
    return [null, {
      id: p.id, index: 1, connected: true, mapping: p.mapping, timestamp: performance.now(),
      buttons: Array.from({ length: 17 }, (_, i) => ({ pressed: p.down.includes(i), touched: false, value: p.down.includes(i) ? 1 : 0 })),
      axes: [...p.axes],
    }, null, null];
  };
}, pad && pad !== "refused" ? { mapping: "standard", down: [], axes: [0, 0, 0, 0], ...pad } : pad);
const hold = (page, down, axes = [0, 0, 0, 0]) => run(page, ([down, axes]) => {
  Object.assign(globalThis.fakePad, { down, axes });
}, [down, axes]);

// ticks waits for the game to run a few, and returns its state.
async function ticks(page) {
  const { clock } = await until(page, "state", () => true);
  return until(page, "ticks", (s) => s.clock >= clock + 10, 20);
}
async function tap(page, button) {
  await hold(page, [button]);
  await ticks(page);
  await hold(page, []);
  return ticks(page);
}

// damage cuts each named save short. It closes the game first, from
// an empty page of the same origin: a closing game may save once more.
async function damage(context, page, url, names) {
  await page.close();
  const tab = await context.newPage();
  await tab.goto(new URL("/none", url).href);
  await run(tab, async (names) => {
    const db = await new Promise((resolve, reject) => {
      const r = indexedDB.open("waterworks", 1);
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    });
    const tx = db.transaction("files", "readwrite");
    const files = tx.objectStore("files");
    for (const name of names) {
      const r = files.get(name);
      r.onsuccess = () => {
        files.put(r.result.slice(0, r.result.length >> 1), name);
      };
    }
    await new Promise((resolve, reject) => {
      tx.oncomplete = resolve;
      tx.onabort = () => reject(tx.error);
    });
    db.close();
  }, names);
  await tab.close();
}

(async () => {
  step("a browser without WebGPU");
  let browser = await chromium.launch({ args: ["--disable-features=WebGPU", "--disable-gpu"] });
  let page = await open(await browser.newContext(), release);
  assert.equal(await message(page), "webgpu");
  await browser.close();
  complaints.clear();

  step("release build, cold, at 25 Mbit/s and 40 ms");
  // A profile on disk keeps what a player's browser keeps. The cache of a
  // private window is too small for the wasm.
  const profile = fs.mkdtempSync(path.join(os.tmpdir(), "waterworks-browser-"));
  let context = await chromium.launchPersistentContext(profile, { ...launch, viewport });
  let s;
  try {
    const throttle = async (page) => {
      const cdp = await context.newCDPSession(page);
      await cdp.send("Network.enable");
      await cdp.send("Network.emulateNetworkConditions", { offline: false, latency: 40, downloadThroughput: 25e6 / 8, uploadThroughput: 5e6 / 8 });
    };
    page = await open(context, release, { before: throttle });
    s = await ready(page);
    measured.coldMs = s.ready;
    measured.menuMemory = s.memory;
    assert.equal(await run(page, () => waterworks.state), undefined, "a release has no test hooks");
    await page.waitForTimeout(3000); // the browser also keeps the compiled code, a little later
    step("release build again, from the caches");
    await page.close();
    page = await open(context, release, { before: throttle });
    measured.warmMs = (await ready(page)).ready;
  } finally {
    await context.close();
    fs.rmSync(profile, { recursive: true, force: true });
  }

  browser = await chromium.launch(launch);
  try {
    step("dev build");
    context = await browser.newContext({ viewport });
    const pak = [];
    context.on("response", (r) => {
      if (r.url().endsWith(".pak")) pak.push(r.status());
      if (r.url().endsWith(".wasm")) {
        assert.equal(r.headers()["content-type"], "application/wasm");
        assert.equal(r.headers()["content-encoding"], "gzip");
      }
    });
    page = await open(context, dev);
    s = await ready(page);
    measured.adapter = await run(page, async () => {
      const i = (await navigator.gpu.requestAdapter()).info;
      return `${i.vendor} ${i.architecture}`;
    });
    assert.equal(s.saved, 0);

    step("no sound before a gesture");
    await page.waitForTimeout(1500);
    s = await until(page, "state", () => true);
    assert.equal(s.starts, 0, "audio started without a gesture");
    assert.equal(await run(page, () => navigator.userActivation.hasBeenActive), false);
    await page.keyboard.press("x");
    s = await until(page, "sound after a key press", (s) => s.starts === 1 && s.audio > 4800, 20);

    step("rooms 1 to 3");
    const before = s;
    const began = performance.now();
    await run(page, () => waterworks.play());
    s = await until(page, "end of the route", (s) => s.done && s.pumps, 600);
    measured.routeSeconds = (performance.now() - began) / 1000;
    measured.routeTicks = s.tick;
    measured.routeFrames = s.frames - before.frames;
    measured.routeMemory = s.memory;
    measured.routeHeap = s.heap;
    measured.underruns = s.underruns;
    assert(s.saves >= 1, "no autosave at the checkpoint");
    assert(s.audio > before.audio, "the sound stopped");
    assert(pak.length > 0 && pak.every((status) => status === 206), `pak responses: ${pak}`);
    measured.pakRequests = pak.length;
    await page.screenshot({ path: path.join(shots, "pumps.png") });

    step("a second tab");
    const second = await open(context, dev);
    assert.equal(await message(second), "open");
    await second.close();
    await page.bringToFront();

    step("a hidden tab saves, stands still and is silent");
    const saves = s.saves;
    await hide(page, true);
    s = await until(page, "save", (s) => s.saves === saves + 1, 20);
    await page.waitForTimeout(500);
    const quiet = await until(page, "state", () => true);
    await page.waitForTimeout(1000);
    s = await until(page, "state", () => true);
    assert.equal(s.audio, quiet.audio, "sound in a hidden tab");
    assert.equal(s.tick, quiet.tick, "time passes in a hidden tab");
    const kept = s;
    await hide(page, false);
    await until(page, "pause menu and sound in a shown tab", (s) => s.screen === paused && s.audio > kept.audio, 20);

    step("reload: the save and the pak come from the browser");
    pak.length = 0;
    // The new tab loads while the old one still has the saves.
    const next = await open(context, dev);
    await next.waitForTimeout(1000);
    await page.close();
    page = next;
    s = await ready(page);
    assert.equal(s.saved, goodSave);
    await page.keyboard.press("Enter"); // Continue has the focus
    s = await until(page, "the saved game", (s) => s.screen === play && s.tick >= kept.tick, 120);
    assert(s.pumps, "the pumps are off again");
    assert(Math.hypot(s.x - kept.x, s.z - kept.z) < 0.05, `at ${s.x},${s.z}, saved at ${kept.x},${kept.z}`);
    measured.continueMemory = s.memory;
    step("the pointer is held in play, and letting it go pauses");
    assert(await run(page, async () => {
      for (let i = 0; i < 50 && !document.pointerLockElement; i++) await new Promise((r) => setTimeout(r, 100));
      return document.pointerLockElement === document.querySelector("canvas");
    }), "no pointer lock");
    await run(page, () => document.exitPointerLock());
    await until(page, "pause", (s) => s.screen === paused, 20);
    const cache = await run(page, () => [waterworks.pak.fetched, waterworks.pak.cached]);
    assert.equal(pak.length, 0, "the pak was fetched again");
    assert.equal(cache[0], 0);
    assert(cache[1] > 0);

    step("a damaged save falls back to the one before it");
    await damage(context, page, dev, ["auto.sav"]);
    page = await open(context, dev);
    s = await ready(page);
    assert.equal(s.saved, goodSave);
    await page.keyboard.press("Enter");
    s = await until(page, "the notice", (s) => s.screen === notice, 120);
    assert(s.tick > 0);

    step("two damaged saves leave the menu");
    await damage(context, page, dev, ["auto.sav", "auto.prev.sav"]);
    page = await open(context, dev);
    s = await ready(page);
    assert.equal(s.saved, damagedSave);
    assert.equal(s.screen, main);

    step("quitting ends the page's game");
    await page.keyboard.press("ArrowUp"); // from New game around to Quit
    await page.waitForTimeout(500);
    await page.keyboard.press("Enter");
    assert.equal(await message(page), "ended");
    await context.close();

    step("a gamepad alone, with no gesture on the page");
    context = await browser.newContext({ viewport });
    page = await open(context, dev);
    const ignored = [];
    page.on("console", (m) => { if (m.text().includes("gamepad: ignored")) ignored.push(m.text()); });
    await ready(page);
    await run(page, () => {
      waterworks.steady();
      // A headless browser grants the lock without a gesture. Others refuse.
      HTMLCanvasElement.prototype.requestPointerLock = () => {
        globalThis.refused = true;
        return Promise.reject(new DOMException("no gesture", "NotAllowedError"));
      };
    });
    const south = 0, start = 9, down = 13;
    const dualSense = { id: "DualSense Wireless Controller (STANDARD GAMEPAD Vendor: 054c Product: 0ce6)" };
    await plug(page, { id: "Flight Stick (Vendor: 044f Product: b10a)", mapping: "", down: [down] });
    s = await ticks(page);
    assert.equal(ignored.length, 1, "a pad that is not standard is logged once");
    const first = s.focus;
    await plug(page, null);
    await ticks(page);
    await plug(page, { ...dualSense, down: [south] });
    s = await ticks(page);
    assert.equal(s.screen, main, "the press that shows the pad started a game");
    assert.equal(s.south, "\u00d7", "the prompts of a DualSense");
    await hold(page, []);
    await ticks(page);
    s = await tap(page, down);
    assert.notEqual(s.focus, first, "the d-pad moves the focus");
    await hold(page, [], [0, -1, 0, 0]);
    s = await until(page, "the stick to move the focus back", (s) => s.focus === first, 20);
    await hold(page, []);
    await ticks(page);
    await tap(page, south); // New game
    await until(page, "play", (s) => s.screen === play, 120);
    let from = await ticks(page);
    await hold(page, [], [0, -1, 0, 0]);
    await until(page, "the Keeper to walk", (s) => Math.hypot(s.x - from.x, s.z - from.z) > 0.3, 60);
    await hold(page, []);
    s = await ticks(page);
    assert.equal(s.screen, play);
    assert(await run(page, () => globalThis.refused && !document.pointerLockElement), "the pointer was not asked for");
    assert.equal(await run(page, () => navigator.userActivation.hasBeenActive), false);
    assert.equal(s.starts, 0, "audio started without a gesture");
    // Where a pad's button is a gesture it sends no event either.
    await page.cdp.send("Runtime.evaluate", { expression: "0", userGesture: true });
    assert.equal((await ticks(page)).starts, 0);
    await tap(page, start);
    await until(page, "pause menu and sound", (s) => s.screen === paused && s.starts === 1, 20);
    await tap(page, south); // Resume
    await until(page, "play", (s) => s.screen === play, 20);

    step("a gamepad is ignored while the page is not in use, and until let go");
    await run(page, () => document.querySelector("canvas").blur());
    await until(page, "the pause menu without the focus", (s) => s.screen === paused, 20);
    await ticks(page);
    await hold(page, [start], [1, 0, 0, 0]);
    s = await ticks(page);
    assert.deepEqual([s.screen, s.axis], [paused, 0], "input without the focus");
    await run(page, () => document.querySelector("canvas").focus());
    s = await ticks(page);
    assert.deepEqual([s.screen, s.axis], [paused, 0], "input held from before the focus");
    await hold(page, []);
    await ticks(page);
    await hold(page, [], [1, 0, 0, 0]);
    await until(page, "the stick to count again", (s) => s.axis === 1, 20);
    await hold(page, []);
    await ticks(page);
    await tap(page, start); // Resume
    await until(page, "play", (s) => s.screen === play, 20);
    await hide(page, true);
    await hold(page, [south], [0, 1, 0, 0]);
    await page.waitForTimeout(200);
    await hide(page, false);
    await until(page, "pause", (s) => s.screen === paused, 20);
    const entered = (await ticks(page)).focus;
    s = await ticks(page);
    assert.deepEqual([s.screen, s.focus], [paused, entered], "input held from a hidden tab");
    await hold(page, []);
    await ticks(page);
    await tap(page, south);
    await until(page, "play", (s) => s.screen === play, 20);

    step("a gamepad that goes away pauses");
    for (const [how, away] of [
      ["unplugged", () => plug(page, null)],
      ["replaced between two frames", () => run(page, () => dispatchEvent(Object.assign(new Event("gamepaddisconnected"), { gamepad: { index: 1 } })))],
      ["refused", () => plug(page, "refused")],
    ]) {
      await away();
      await until(page, `the notice of a pad ${how}`, (s) => s.screen === notice, 20);
      await plug(page, dualSense);
      await ticks(page);
      await tap(page, south);
      await until(page, "play", (s) => s.screen === play, 20);
    }
    await page.screenshot({ path: path.join(shots, "gamepad.png") });
    await context.close();

    step("a canvas wider than a texture may be");
    context = await browser.newContext({ viewport: { width: 5000, height: 60 }, deviceScaleFactor: 2 });
    page = await open(context, release);
    await ready(page);
    const size = await run(page, () => { const c = document.querySelector("canvas"); return [c.width, c.height]; });
    assert.deepEqual(size, [8192, 120]);
    await context.close();
  } finally {
    await browser.close();
  }
  assert.deepEqual([...complaints], []);
  console.log(JSON.stringify(measured));
})().catch((err) => {
  console.error(err);
  for (const c of complaints) console.error("browser:", c);
  process.exit(1);
});
