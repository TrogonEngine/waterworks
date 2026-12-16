// The page around the browser build of The Waterworks. It offers the game
// (cmd/game/browser_js.go) what a desktop gives it as files: the pak, the
// saves and the settings. It also tells the game about the tab.

const texts = {
  en: {
    loading: "Loading…",
    webgpu: "This game needs WebGPU, and this browser or graphics card does not offer it. Try a current Chrome or Edge, or Safari 26 or later, or play the desktop version.",
    open: "The game is already open in another tab.",
    failed: "The game stopped because of an error. Your last save was kept.",
    ended: "Thanks for playing.",
    reload: "Start again",
  },
  pt: {
    loading: "Carregando…",
    webgpu: "Este jogo precisa de WebGPU, que este navegador ou esta placa de vídeo não oferece. Tente um Chrome ou Edge atual, o Safari 26 ou mais novo, ou jogue a versão para computador.",
    open: "O jogo já está aberto em outra aba.",
    failed: "O jogo parou por causa de um erro. Seu último jogo salvo foi mantido.",
    ended: "Obrigado por jogar.",
    reload: "Começar de novo",
  },
};
const locale = navigator.language || "en";
const text = texts[locale.slice(0, 2)] ?? texts.en;

function show(key, detail) {
  const box = document.getElementById("message");
  const button = box.querySelector("button");
  box.hidden = false;
  box.dataset.state = key;
  box.querySelector("p").textContent = text[key];
  button.hidden = key === "loading" || key === "webgpu";
  button.textContent = text.reload;
  button.onclick = () => location.reload();
  if (detail) console.error(detail);
}

const hex = (buffer) => Array.from(new Uint8Array(buffer), (b) => b.toString(16).padStart(2, "0")).join("");

// Pak reads the pak by range, one block at a time. Blocks are kept in
// origin-private storage under the pak's hash, and checked each time they
// are read from there or from the network.
class Pak {
  constructor(build) {
    this.url = build.pak.name;
    this.size = build.pak.size;
    this.block = build.block;
    this.hashes = build.blocks;
    this.recent = new Map();
    this.fetched = 0;
    this.cached = 0;
    this.store = this.open(build.pak.name).catch((err) => {
      console.warn("no origin-private storage; the pak is not cached", err);
    });
  }

  async open(name) {
    const root = await navigator.storage.getDirectory();
    const paks = await root.getDirectoryHandle("paks", { create: true });
    for await (const old of paks.keys()) {
      if (old !== name) await paks.removeEntry(old, { recursive: true });
    }
    return paks.getDirectoryHandle(name, { create: true });
  }

  async valid(i, data) {
    return hex(await crypto.subtle.digest("SHA-256", data)) === this.hashes[i];
  }

  async load(i) {
    const dir = await this.store;
    if (dir) {
      try {
        const data = await (await (await dir.getFileHandle(String(i))).getFile()).arrayBuffer();
        if (await this.valid(i, data)) {
          this.cached++;
          return new Uint8Array(data);
        }
      } catch (err) {
        if (err.name !== "NotFoundError") console.warn("pak cache", err);
      }
    }
    const from = i * this.block;
    const to = Math.min(from + this.block, this.size) - 1;
    const response = await fetch(this.url, { headers: { Range: `bytes=${from}-${to}` } });
    if (response.status !== 206) throw new Error(`${this.url}: status ${response.status}, want 206`);
    const data = await response.arrayBuffer();
    if (!(await this.valid(i, data))) throw new Error(`${this.url}: block ${i} is damaged`);
    this.fetched++;
    if (dir) this.keep(dir, String(i), data);
    return new Uint8Array(data);
  }

  // A file of origin-private storage appears whole when its stream closes.
  async keep(dir, name, data) {
    try {
      const out = await (await dir.getFileHandle(name, { create: true })).createWritable();
      await out.write(data);
      await out.close();
    } catch (err) {
      console.warn("pak cache", err);
    }
  }

  get(i) {
    let data = this.recent.get(i);
    this.recent.delete(i);
    if (!data) {
      data = this.load(i);
      data.catch(() => this.recent.delete(i)); // the next read tries again
    }
    this.recent.set(i, data);
    if (this.recent.size > 8) this.recent.delete(this.recent.keys().next().value);
    return data;
  }

  async read(off, n) {
    const blocks = [];
    for (let i = Math.floor(off / this.block); i * this.block < off + n; i++) blocks.push(this.get(i));
    const out = new Uint8Array(n);
    const first = Math.floor(off / this.block);
    (await Promise.all(blocks)).forEach((data, k) => {
      const at = (first + k) * this.block - off;
      const part = data.subarray(Math.max(0, -at), Math.max(0, n - at));
      out.set(part, Math.max(0, at));
    });
    return out;
  }
}

// Files keeps the saves in IndexedDB. One transaction replaces a save and
// moves the old one aside, so a tab that dies leaves both or neither.
class Files {
  open() {
    return (this.db ??= new Promise((resolve, reject) => {
      const r = indexedDB.open("waterworks", 1);
      r.onupgradeneeded = () => r.result.createObjectStore("files");
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    }).catch((err) => {
      this.db = undefined;
      throw err;
    }));
  }

  async read(name) {
    const db = await this.open();
    return new Promise((resolve, reject) => {
      const r = db.transaction("files").objectStore("files").get(name);
      r.onsuccess = () => resolve(r.result);
      r.onerror = () => reject(r.error);
    });
  }

  async replace(name, keep, data) {
    const db = await this.open();
    await new Promise((resolve, reject) => {
      const tx = db.transaction("files", "readwrite", { durability: "strict" });
      const files = tx.objectStore("files");
      tx.oncomplete = resolve;
      tx.onabort = tx.onerror = () => reject(tx.error ?? new Error("save aborted"));
      if (keep) {
        const old = files.get(name);
        old.onsuccess = () => {
          if (old.result) files.put(old.result, keep);
          files.put(data, name);
        };
      } else {
        files.put(data, name);
      }
    });
    // Ask once that the browser not clear the saves to free space.
    if (!this.asked) {
      this.asked = true;
      navigator.storage?.persist?.().catch(() => {});
    }
  }
}

// Pads puts the state of the gamepads in one buffer, which the game copies
// once a frame. cmd/internal/gamepad/web.go has the other half of the
// layout and gives the numbers their meaning.
const padSlots = 8, padButtons = 17, padAxes = 4;

class Pads {
  constructor(pressed) {
    this.state = new Float32Array(padSlots * (1 + 2 * padButtons + padAxes));
    this.bytes = new Uint8Array(this.state.buffer);
    this.list = [];
    this.onpress = pressed;
    this.down = 0;
  }

  // read returns false where there can be no pads: the browser has no
  // Gamepad API, or the page that embeds this one does not allow it.
  read() {
    try {
      this.list = navigator.getGamepads() ?? [];
    } catch {
      return false;
    }
    let at = 0;
    let down = 0;
    for (let i = 0; i < padSlots; i++) {
      const pad = this.list[i];
      const connected = pad?.connected;
      this.state[at++] = !connected ? 0 : pad.mapping === "standard" ? 2 : 1;
      for (let j = 0; j < padButtons; j++) {
        const button = connected ? pad.buttons[j] : undefined;
        this.state[at++] = button?.pressed ? 1 : 0;
        this.state[at++] = button?.value ?? 0;
        if (button?.pressed) down++;
      }
      for (let j = 0; j < padAxes; j++) this.state[at++] = connected ? (pad.axes[j] ?? 0) : 0;
    }
    // The game is in the middle of a frame; report the press after it.
    if (down > this.down) queueMicrotask(this.onpress);
    this.down = down;
    return true;
  }

  id(i) {
    return String(this.list[i]?.id);
  }
}

const settingsKey = "waterworks.settings";

// start loads and runs the game a build describes.
export async function start(build) {
  document.documentElement.lang = text === texts.pt ? "pt-BR" : "en";
  show("loading");
  const adapter = await navigator.gpu?.requestAdapter().catch(() => null);
  if (!adapter) return show("webgpu");
  if (!(await onlyTab())) return show("open");

  const host = (globalThis.waterworks = {
    pak: new Pak(build),
    files: new Files(),
    pads: new Pads(() => host.pressed()),
    silent: true,
    onchange: () => {},
    loadSettings() {
      try {
        return localStorage.getItem(settingsKey);
      } catch {
        return null;
      }
    },
    saveSettings(s) {
      try {
        localStorage.setItem(settingsKey, s);
        return true;
      } catch {
        return false;
      }
    },
    ready() {
      host.readyAt = performance.now(); // since the navigation started
      document.getElementById("message").hidden = true;
      document.querySelector("canvas").focus();
    },
    failed(detail) {
      host.error = detail;
    },
  });
  followTab(host);
  limitCanvas(Math.min(adapter.limits.maxTextureDimension2D, 8192));

  const go = new Go();
  go.argv = ["game"];
  go.env = { LANG: locale };
  go.exit = (code) => {
    host.code = code;
  };
  try {
    const { instance } = await WebAssembly.instantiateStreaming(fetch(build.wasm.name, { credentials: "same-origin" }), go.importObject);
    host.startedAt = performance.now();
    host.memory = instance.exports.mem;
    await go.run(instance);
  } catch (err) {
    host.code = -1;
    host.error ??= String(err);
  }
  // The game's listeners are still on the page, and its timers would try
  // again for ever.
  go._resume = () => {};
  for (const timer of go._scheduledTimeouts.values()) clearTimeout(timer);
  if (document.pointerLockElement) document.exitPointerLock();
  show(host.code ? "failed" : "ended", host.error);
}

// onlyTab takes the lock that keeps two tabs from writing the same saves.
// The browser releases it with the tab, but a tab just closed or reloaded
// may hold it a moment longer, so a new one waits before it gives up.
function onlyTab() {
  if (!navigator.locks) return true;
  return new Promise((resolve) => {
    navigator.locks.request("waterworks", { signal: AbortSignal.timeout(3000) }, () => {
      resolve(true);
      return new Promise(() => {});
    }).catch(() => resolve(false));
  });
}

// followTab keeps host.silent and reports what happens to the tab. A
// browser plays sound only after a gesture on the page.
function followTab(host) {
  let gesture = false;
  const update = () => {
    const silent = !gesture || document.hidden;
    if (silent !== host.silent) {
      host.silent = silent;
      host.onchange("silent");
    }
  };
  const acted = (unknown) => {
    // Escape alone, for one, is no gesture. A touch is when it ends.
    gesture ||= navigator.userActivation ? navigator.userActivation.hasBeenActive : unknown;
    update();
    if (gesture) host.onchange("gesture");
  };
  for (const type of ["pointerdown", "pointerup", "keydown"]) {
    addEventListener(type, () => acted(true), { capture: true });
  }
  // A pad's button sends no event, and is a gesture in some browsers only.
  host.pressed = () => acted(false);
  document.addEventListener("visibilitychange", () => {
    update();
    if (document.hidden) host.onchange("hidden");
  });
  document.addEventListener("pointerlockchange", () => {
    if (!document.pointerLockElement) host.onchange("unlocked");
  });
}

// limitCanvas keeps the canvas within most device pixels a side. The game
// follows its size in CSS pixels and the device pixel ratio.
function limitCanvas(most) {
  const apply = () => {
    document.documentElement.style.setProperty("--most", `${Math.floor(most / devicePixelRatio)}px`);
    matchMedia(`(resolution: ${devicePixelRatio}dppx)`).addEventListener("change", apply, { once: true });
  };
  apply();
}
