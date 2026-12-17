// Run with Node's test runner and Playwright on the module path; see README.md.
// Where a memory added in the Library's Memory tab holds, before the user
// picks (nonamelane, #8188): by its kind, as memory_save and memdistill
// keep it (memory.DefaultScope, named by /api/memory's globalKinds). A
// preference holds everywhere though the list is narrowed to a project; a
// fact holds in that project, and with the list narrowed to none,
// everywhere. Changing the kind moves the place along until the user picks
// one, and a place picked is kept. A memory edited keeps its own place.
// Every language, wide and narrow, Chromium and WebKit; no backend, the
// API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/mem";
const library = {
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [{ id: "codex", name: "Codex", icon: "", instructions: `${HOME}/.codex/AGENTS.md`, projectInstructions: "AGENTS.md" }],
  instructions: { shared: "", sets: [{ id: "default", name: "", on: true, text: "" }], agents: [] },
  foundServers: [], projects: [], foundSkills: [], skills: [], servers: [],
};
const at = (d) => `2026-11-0${d}T10:00:00Z`;
function memories() {
  return {
    memories: [
      { id: "m1", text: "Use pnpm, never npm, in this repo", kind: "rule", scope: "project:p1", origin: "user", status: "active", created: at(1), updated: at(5) },
      { id: "m2", text: "Answers in Chinese, code comments in English", kind: "preference", scope: "global", origin: "user", status: "active", created: at(1), updated: at(2) },
    ],
    projects: { p1: { key: "p1", name: "magpie", roots: [`${HOME}/magpie`] } },
    digest: true, agents: [], suggestions: [],
    globalKinds: ["profile", "preference", "rule"],
  };
}

function server(lang, state, sent) {
  const lib = { ...library, projects: [] };
  return async (route) => {
    const url = new URL(route.request().url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib });
    if (url.pathname === "/api/library/projects/add") {
      const { dir } = route.request().postDataJSON();
      const name = path.basename(dir), key = "dir:" + dir;
      lib.projects.push({ dir, name, instrAgents: [] });
      state.projects[key] = { key, name, roots: [dir] };
      return route.fulfill({ json: lib });
    }
    if (url.pathname === "/api/library/projects/instructions") {
      const body = route.request().postDataJSON();
      sent.push({ path: url.pathname, body });
      lib.projects.find((p) => p.dir === body.dir).instrAgents = body.agents;
      return route.fulfill({ json: lib });
    }
    if (url.pathname.startsWith("/api/memory/distill")) return route.fulfill({ json: { on: false, model: "", auto: "", running: false, models: [] } });
    if (url.pathname.startsWith("/api/memory")) {
      if (route.request().method() === "POST") {
        const body = route.request().postDataJSON();
        sent.push({ path: url.pathname, body });
        if (url.pathname === "/api/memory" && body.id) Object.assign(state.memories.find((m) => m.id === body.id), body);
        else if (url.pathname === "/api/memory") state.memories.push({ id: "n" + sent.length, origin: "user", status: "active", created: at(6), updated: at(6), ...body });
      }
      return route.fulfill({ json: state });
    }
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const view = "#view-library";
const words = {
  en: { everywhere: "Everywhere", fact: "Fact", rule: "Rule", preference: "Preference" },
  zh: { everywhere: "所有地方", fact: "事实", rule: "规则", preference: "偏好" },
  "zh-TW": { everywhere: "所有地方", fact: "事實", rule: "規則", preference: "偏好" },
  ja: { everywhere: "どこでも", fact: "事実", rule: "ルール", preference: "好み" },
  de: { everywhere: "Überall", fact: "Fakt", rule: "Regel", preference: "Vorliebe" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": a memory added holds where its kind says until the user picks", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of Object.keys(words)) for (const width of [980, 420]) {
      await t.test(`${lang} ${width}`, async () => {
        const w = words[lang];
        const ctx = await browser.newContext({ viewport: { width, height: 860 }, reducedMotion: "reduce" });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "memory"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(5000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        const sent = [];
        const state = memories();
        await page.route("**/*", server(lang, state, sent));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const rows = page.locator(`${view} .lib-mems .lib-mem`);
        await rows.first().waitFor();

        const item = (name) => page.locator(".proto-menu .pm-item").filter({ has: page.locator(".pm-name", { hasText: new RegExp(`^${name}$`) }) });
        const kindPick = page.locator(`${view} .lib-memdetail .lib-mempick`).nth(0);
        const scopePick = page.locator(`${view} .lib-memdetail .lib-mempick`).nth(1);
        // narrow, the form is under the fold: a reader's wheel brings it up,
        // as the view puts back a scroll it didn't ask for (Playwright's own)
        // (narrow, the tab bar covers the bottom 70px)
        const reach = async (selector, i = 0) => {
          const bottom = 860 - (width < 600 ? 70 : 0);
          const b = await page.locator(selector).nth(i).boundingBox();
          if (b.y >= 0 && b.y + b.height <= bottom) return;
          await page.mouse.move(width / 2, 400);
          await page.mouse.wheel(0, b.y - 400);
          await page.waitForFunction(([selector, i, bottom]) => {
            const r = document.querySelectorAll(selector)[i].getBoundingClientRect();
            return r.top >= 0 && r.bottom <= bottom;
          }, [selector, i, bottom]);
        };
        const picks = view + " .lib-memdetail .lib-mempick";
        const pickKind = async (name) => { await reach(picks); await kindPick.click(); await item(name).click(); };
        const pickScope = async (name) => { await reach(picks, 1); await scopePick.click(); await item(name).click(); };
        const filter = async () => {
          const selector = view + " .lib-memscope";
          await reach(selector);
          await page.locator(selector).click();
        };
        const add = async () => {
          await page.locator(`${view} .lib-memadd`).click();
          await page.locator(`${view} textarea[data-lib="mem:new"]`).waitFor();
        };
        // saved: what it was sent with
        const remember = async (text) => {
          const n = sent.length;
          await page.locator(`${view} textarea[data-lib="mem:new"]`).fill(text);
          await page.locator(`${view} .lib-memdetail .primary`).click();
          await page.waitForFunction(() => !document.querySelector("#view-library .lib-memdetail"));
          assert.equal(sent.length, n + 1);
          const s = sent.at(-1);
          assert.equal(s.path, "/api/memory");
          return [s.body.kind, s.body.scope];
        };

        // narrowed to the project: a preference still holds everywhere
        await filter();
        await item("magpie").click();
        await page.waitForFunction(() => document.querySelectorAll("#view-library .lib-mems .lib-mem").length === 1);
        await add();
        assert.equal(await scopePick.textContent(), w.everywhere);
        assert.deepEqual(await remember("Answers stay short"), ["preference", "global"]);

        // a fact holds in that project, and a rule after it everywhere again
        await add();
        await pickKind(w.fact);
        assert.equal(await scopePick.textContent(), "magpie");
        await pickKind(w.rule);
        assert.equal(await scopePick.textContent(), w.everywhere);
        await pickKind(w.fact);
        assert.deepEqual(await remember("Deploys go out with make ship"), ["fact", "project:p1"]);

        // a place picked by hand stays when the kind changes: Everywhere
        // for a fact, the project for a preference
        await add();
        await pickScope(w.everywhere);
        await pickKind(w.fact);
        assert.equal(await scopePick.textContent(), w.everywhere);
        assert.deepEqual(await remember("Heavy tests run on mote"), ["fact", "global"]);
        await add();
        await pickScope("magpie");
        await pickKind(w.rule);
        await pickKind(w.preference);
        assert.equal(await scopePick.textContent(), "magpie");
        assert.deepEqual(await remember("Tabs, not spaces, here"), ["preference", "project:p1"]);

        // edited: its own place, whatever the kind becomes
        await rows.filter({ hasText: "Use pnpm" }).click();
        await page.locator(`${view} textarea[data-lib="mem:m1"]`).waitFor();
        await pickKind(w.preference);
        assert.equal(await scopePick.textContent(), "magpie");
        await page.locator(`${view} .lib-memdetail .primary`).click();
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-memdetail"));
        const e = sent.at(-1).body;
        assert.deepEqual([e.id, e.kind, e.scope], ["m1", "preference", "project:p1"]);

        // narrowed to none: no project to hold in, so a fact holds everywhere
        await filter();
        await page.locator(".proto-menu .pm-item").first().click();
        await add();
        await pickKind(w.fact);
        assert.equal(await scopePick.textContent(), w.everywhere);
        assert.deepEqual(await remember("Ships on Tuesdays"), ["fact", "global"]);

        // A folder added on Memory is available to the editor straight
        // away, but not to the filter until a memory is kept there.
        const dir = HOME + "/magpie/tools";
        const projects = page.locator(view + " .lib-memprojects");
        await projects.locator(".lib-memproject-add").click();
        await projects.locator('input[data-lib="project"]').fill(dir);
        await projects.locator(".lib-find .action").click();
        const chip = projects.locator('.lib-memproject .lib-ag[data-agent="codex"]');
        const count = projects.locator(".lib-memproject .lib-tag");
        assert.match(await count.textContent(), /· 0$/);
        await Promise.all([page.waitForResponse((r) => r.url().endsWith("/api/library/projects/instructions")), chip.click()]);
        await page.waitForFunction(() => document.querySelector('.lib-memproject .lib-ag.on[data-agent="codex"]'));
        assert.equal(sent.at(-1).path, "/api/library/projects/instructions");
        assert.deepEqual(sent.at(-1).body, { dir, name: "", agents: ["codex"] });
        await filter();
        await item("magpie").waitFor();
        assert.equal(await item("tools").count(), 0);
        await page.keyboard.press("Escape");
        await rows.filter({ hasText: "Use pnpm" }).click();
        await pickScope("tools");
        await page.locator(view + " .lib-memdetail .primary").click();
        await page.waitForFunction(() => !document.querySelector("#view-library .lib-memdetail"));
        assert.equal(sent.at(-1).body.scope, "project:dir:" + dir);
        await add();
        await pickScope("tools");
        assert.deepEqual(await remember("Scripts live here"), ["preference", "project:dir:" + dir]);
        assert.match(await count.textContent(), /· 2$/);
        await projects.locator(".chev").click();
        assert.equal(await projects.locator(".lib-memproject").count(), 0);
        await projects.locator(".chev").click();
        assert.equal(await chip.getAttribute("aria-pressed"), "true");

        assert.ok(await page.evaluate(() => document.documentElement.scrollWidth <= window.innerWidth + 1), "the page scrolls sideways");
        await ctx.close();
      });
    }
    assert.deepEqual(errors, []);
  });
}
