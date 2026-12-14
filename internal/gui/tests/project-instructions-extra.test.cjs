// Run with Node's test runner and Playwright on the module path; see README.md.
// (#9665) A project's card on the Instructions tab also holds what the
// project tells one agent alone, in a file only that agent reads there: a
// box for each agent that has some, and a menu for the others, Antigravity
// CLI and Antigravity 2.0 one entry as they read one file. The page's Save
// sends the agents' own as extra, apart from the text; clearing a box takes
// that agent's out. Closed, the card says which agents have their own. The
// clicks scroll nothing. Then the edges of a save: two projects sharing a
// text, the first one's save failing, keep the second one's drafts; what is
// typed while a save is out stays typed; a box for an agent no longer here
// stays while it is emptied, until saved; and a problem with an agent's own
// file is shown on Instructions, in its box and in the page's list. In
// English and Chinese. No backend: the API is faked here.
const assert = require("node:assert/strict");
const fs = require("node:fs/promises");
const path = require("node:path");
const { test } = require("node:test");
const { chromium, webkit } = require("playwright");

const assets = path.resolve(__dirname, "../assets");
const HOME = "/Users/emo";
const DIR = HOME + "/code/app";
const agent = (id, name, more = {}) => ({ id, name, icon: "", skills: `${HOME}/.${id}/skills`, mcp: `${HOME}/.${id}/mcp.json`, instructions: `${HOME}/.${id}/AGENTS.md`, ...more });
const lib = (pr) => ({
  dir: `${HOME}/.magpie/library`, backups: `${HOME}/.magpie/backups`, home: HOME,
  agents: [
    agent("claude", "Claude Code", { projectInstructions: "CLAUDE.md", projectInstrExtra: ".claude/rules/magpie.md" }),
    agent("codex", "Codex", { projectInstructions: "AGENTS.md" }),
    agent("agy", "Antigravity CLI", { projectInstructions: "AGENTS.md", projectInstrExtra: ".agents/rules/magpie.md" }),
    agent("antigravity", "Antigravity 2.0", { projectInstructions: "AGENTS.md", projectInstrExtra: ".agents/rules/magpie.md" }),
  ],
  instructions: {
    shared: "Be brief.",
    sets: [{ id: "default", name: "", text: "Be brief.", on: true }],
    agents: [
      { agent: "claude", name: "Claude Code", icon: "", path: `${HOME}/.claude/CLAUDE.md`, on: true, extra: "", own: 0 },
      { agent: "codex", name: "Codex", icon: "", path: `${HOME}/.codex/AGENTS.md`, on: false, extra: "", own: 0 },
    ],
  },
  servers: [], subagents: [], skills: [], foundServers: [], foundSkills: [],
  projects: [{ dir: DIR, name: "app", copy: false, skills: {}, placed: [], servers: {}, subagents: {}, wrote: {}, ...pr }],
});
const extraFile = { claude: ".claude/rules/magpie.md", antigravity: ".agents/rules/magpie.md" };

function server(lang, posts) {
  let pr = { instr: "", instrAgents: [], instrFiles: [], instrExtra: { claude: "Use the Opus rules." }, instrExtraFiles: [extraFile.claude] };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: lib(pr) });
    if (url.pathname === "/api/library/projects/instructions") {
      const b = req.postDataJSON();
      posts.push(b);
      pr = { ...pr, instrExtra: { ...pr.instrExtra } };
      if (b.instr !== undefined) pr.instr = b.instr;
      if (b.agents) pr.instrAgents = b.agents;
      for (const [k, v] of Object.entries(b.extra || {})) if (v.trim()) pr.instrExtra[k] = v.trim(); else delete pr.instrExtra[k];
      pr.instrFiles = [...new Set(pr.instrAgents.map((id) => (id === "claude" ? "CLAUDE.md" : "AGENTS.md")))].sort();
      pr.instrExtraFiles = Object.keys(pr.instrExtra).map((k) => extraFile[k]).sort();
      return route.fulfill({ json: { ...lib(pr), result: { changed: [], problems: [] } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const scrolled = (page) => page.evaluate(() => [window.scrollX, window.scrollY, ...[...document.querySelectorAll("*")].filter((e) => e.scrollTop || e.scrollLeft).map((e) => `${e.className}:${e.scrollTop},${e.scrollLeft}`)].join(" "));
// a click Playwright aims itself, waiting for the element to be there and
// still: never at a box read before the page settled
const press = (page, loc) => loc.click();
const status = (page, s) => page.waitForFunction((s) => document.querySelector("#status").textContent.trim() === s, s);

const words = {
  en: {
    own: "+ for Claude Code alone", none: "No instructions yet", claude: "Only for Claude Code, in .claude/rules/magpie.md",
    add: "Only for one agent", agy: "Antigravity CLI, Antigravity 2.0",
    saved: "app's instructions for Antigravity CLI, Antigravity 2.0, Claude Code alone are saved",
    out: "app tells Antigravity CLI, Antigravity 2.0 nothing of its own now",
    text: "app's instructions are in its files for Claude Code",
  },
  zh: {
    own: "+ 单独给 Claude Code", none: "还没有指令", claude: "仅给 Claude Code，写在 .claude/rules/magpie.md",
    add: "仅给某个智能体", agy: "Antigravity CLI, Antigravity 2.0",
    saved: "app 只给 Antigravity CLI, Antigravity 2.0, Claude Code 的指令已保存",
    out: "app 不再单独给 Antigravity CLI, Antigravity 2.0 任何指令",
    text: "app 的指令已写入 Claude Code 读取的文件",
  },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": what a project tells one agent alone", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const w = words[lang], posts = [];
        const ctx = await browser.newContext({ viewport: { width: 860, height: 1000 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(20000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", server(lang, posts));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const card = page.locator("#view-library .lib-project");
        await card.waitFor();
        // no shared text, but Claude Code's own: said, not "No instructions yet"
        const tags = (await card.locator(".lib-tags").textContent()).trim();
        assert.ok(tags.includes(w.own) && !tags.includes(w.none), tags);

        await card.locator(".lib-projhead").scrollIntoViewIfNeeded();
        const before = await scrolled(page);
        await press(page, card.locator(".lib-projhead"));
        const claude = card.locator('.lib-projextra[data-agent="claude"]');
        await claude.waitFor();
        assert.equal(await claude.locator(".lib-lab").textContent(), w.claude);
        assert.equal(await claude.locator("textarea").inputValue(), "Use the Opus rules.");
        assert.deepEqual(await card.locator(".lib-projextra").evaluateAll((bs) => bs.map((b) => b.dataset.agent)), ["claude"], "Codex reads no file of its own; Antigravity has none yet");

        // the menu lists Antigravity's two names as one agent, one file
        const add = card.locator(".lib-projextra-add .lib-projpick");
        assert.equal((await add.textContent()).trim(), w.add);
        await press(page, add);
        const items = page.locator(".proto-menu .pm-item");
        await items.first().waitFor();
        assert.deepEqual(await items.locator(".pm-name").allTextContents(), [w.agy]);
        assert.deepEqual(await items.locator(".pm-note").allTextContents(), [".agents/rules/magpie.md"]);
        await press(page, items.first());
        const agy = card.locator('.lib-projextra[data-agent="antigravity"] textarea');
        await agy.waitFor();
        await page.waitForFunction(() => document.activeElement?.dataset.lib?.endsWith(":antigravity"));
        assert.equal(await card.locator(".lib-projextra-add").count(), 0, "every agent with a file of its own has its box");
        // closing an empty newly-opened box hides it and returns the agent to the menu
        await press(page, card.locator('.lib-projextra[data-agent="antigravity"] .lib-projextra-close'));
        await page.waitForFunction(() => !document.querySelector('#view-library .lib-projextra[data-agent="antigravity"]'));
        assert.equal(await card.locator(".lib-projextra-add").count(), 1, "closing returns the agent to the menu");
        await press(page, add);
        await items.first().waitFor();
        await press(page, items.first());
        await agy.waitFor();

        const bar = page.locator("#view-library .lib-savebar");
        assert.equal(await bar.isHidden(), true);
        await agy.fill("Keep the plan short.");
        await claude.locator("textarea").fill("");
        await bar.waitFor();
        await press(page, bar.locator("button.primary"));
        await status(page, w.saved);
        assert.equal(await bar.isHidden(), true);
        // Claude Code's taken out: its box goes back into the menu
        await page.waitForFunction(() => !document.querySelector('#view-library .lib-projextra[data-agent="claude"]'));
        assert.equal(await card.locator('.lib-projextra[data-agent="antigravity"] textarea').inputValue(), "Keep the plan short.");

        // the shared text saves alone, the agents' own left as they are
        await card.locator('textarea[data-lib^="projinstr:"]').fill("Use pnpm here.");
        await press(page, bar.locator("button.primary"));
        await status(page, w.text);
        // and Antigravity's taken out by itself
        await card.locator('.lib-projextra[data-agent="antigravity"] textarea').fill("");
        await press(page, bar.locator("button.primary"));
        await status(page, w.out);
        assert.deepEqual(posts, [
          { dir: DIR, extra: { antigravity: "Keep the plan short.", claude: "" } },
          { dir: DIR, instr: "Use pnpm here.", agents: ["claude"] },
          { dir: DIR, extra: { antigravity: "" } },
        ]);
        assert.equal(await scrolled(page), before, "the clicks scroll nothing");

        // closed, the card shows the text's first line, and no agent's own
        await press(page, card.locator(".lib-projhead"));
        await page.waitForFunction(() => document.querySelector("#view-library .lib-project .lib-tags")?.textContent.includes("Use pnpm here."));
        assert.ok(!(await card.locator(".lib-tags").textContent()).includes("+"));
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}

// Two projects, a and b, sharing one text; a has its own for Claude Code
// and for Cline, which isn't here any more; b has its own for Claude Code.
const DIR_B = HOME + "/code/b";
const bad = ".claude/rules/magpie.md is in the project already and isn't magpie's: it's left as it is";
function edgeServer(lang, posts, ctl) {
  const projects = {
    [DIR]: { dir: DIR, name: "app", instr: "Old.", instrAgents: ["codex"], instrFiles: ["AGENTS.md"], instrWith: [DIR_B], instrExtra: { claude: "A claude.", cline: "Old cline." }, instrExtraFiles: [extraFile.claude, ".clinerules/magpie.md"] },
    [DIR_B]: { dir: DIR_B, name: "b", instr: "Old.", instrAgents: ["codex"], instrFiles: ["AGENTS.md"], instrWith: [DIR], instrExtra: { claude: "B claude." }, instrExtraFiles: [extraFile.claude] },
  };
  let problems = [];
  const view = () => {
    const l = lib({});
    l.projects = Object.values(projects).map((p) => ({ copy: false, skills: {}, placed: [], servers: {}, subagents: {}, wrote: {}, ...p }));
    l.problems = problems;
    return l;
  };
  return async (route) => {
    const req = route.request(), url = new URL(req.url());
    if (url.pathname === "/boot.js") return route.fulfill({ contentType: "text/javascript", body: `window.bootPrefs = {lang:"${lang}",theme:"light",web:true};` });
    if (url.pathname === "/wails/runtime.js") return route.fulfill({ contentType: "text/javascript", body: "export const Window = {};" });
    if (url.pathname === "/api/state") return route.fulfill({ json: { agents: [], profiles: [], settings: { lang, theme: "light" } } });
    if (url.pathname === "/api/library") return route.fulfill({ json: view() });
    if (url.pathname === "/api/library/projects/instructions") {
      const b = req.postDataJSON();
      posts.push(b);
      if (ctl.hold) { const h = ctl.hold; ctl.hold = null; await h; }
      if (ctl.fail === b.dir) return route.fulfill({ status: 500, json: { error: "disk is full" } });
      const p = projects[b.dir];
      if (b.instr !== undefined) for (const d of [b.dir, ...p.instrWith]) projects[d].instr = b.instr;
      p.instrExtra = { ...p.instrExtra };
      for (const [k, v] of Object.entries(b.extra || {})) if (v.trim()) p.instrExtra[k] = v.trim(); else delete p.instrExtra[k];
      p.problems = undefined;
      problems = [];
      if (ctl.problem) {
        ctl.problem = false;
        p.problems = { "instructions:claude": bad };
        problems = [{ agent: b.dir, what: "project:instructions:claude", error: bad }];
      }
      return route.fulfill({ json: { ...view(), result: { changed: [], problems } } });
    }
    if (url.pathname === "/api/plugins") return route.fulfill({ json: { plugins: [] } });
    if (url.pathname === "/api/usage/quotas") return route.fulfill({ json: [] });
    if (url.pathname === "/api/groups") return route.fulfill({ json: { groups: [] } });
    if (url.pathname === "/api/providers") return route.fulfill({ json: { providers: [], gateway: { running: true } } });
    if (url.pathname.startsWith("/api/")) return route.fulfill({ json: {} });
    const file = path.join(assets, url.pathname === "/" ? "index.html" : url.pathname);
    const contentType = { ".html": "text/html", ".js": "text/javascript", ".css": "text/css", ".svg": "image/svg+xml", ".png": "image/png" }[path.extname(file)];
    await route.fulfill({ body: await fs.readFile(file), contentType });
  };
}

const edgeWords = {
  en: { saved: "app's instructions are in its files for Codex", cline: "Only for cline", problem: "Only for Claude Code" },
  zh: { saved: "app 的指令已写入 Codex 读取的文件", cline: "仅给 cline", problem: "仅给 Claude Code" },
};

for (const engine of (process.env.BROWSER ? [process.env.BROWSER] : ["chromium", "webkit"])) {
  test(engine + ": the edges of saving what a project tells one agent alone", async (t) => {
    assert(["chromium", "webkit"].includes(engine), "BROWSER must be chromium or webkit");
    const browser = await (engine === "webkit" ? webkit.launch() : chromium.launch({ channel: "chromium" }));
    const errors = [];
    t.after(async () => {
      if (errors.length) console.log(errors);
      await browser.close();
    });
    for (const lang of ["en", "zh"]) {
      await t.test(lang, async () => {
        const w = edgeWords[lang], posts = [], ctl = {};
        const ctx = await browser.newContext({ viewport: { width: 860, height: 1400 } });
        await ctx.addInitScript(() => { try { localStorage.setItem("magpie.libTab", "instructions"); } catch {} });
        const page = await ctx.newPage();
        page.setDefaultTimeout(20000);
        page.setDefaultNavigationTimeout(60000);
        page.on("pageerror", (e) => errors.push(e.message));
        await page.route("**/*", edgeServer(lang, posts, ctl));
        await page.goto("http://magpie.test/");
        await page.locator('button[data-view="library"]').click();
        const cards = page.locator("#view-library .lib-project");
        await cards.nth(1).waitFor();
        // by place, as a closed card has no detail to know it by
        const a = cards.nth(0), b = cards.nth(1);
        const box = (card, k) => card.locator(`.lib-projextra[data-agent="${k}"] textarea`);
        const bar = page.locator("#view-library .lib-savebar");
        for (const c of [a, b]) await press(page, c.locator(".lib-projhead"));
        await box(a, "claude").waitFor();
        await box(b, "claude").waitFor();
        assert.equal(await a.locator(".lib-detail[data-detail]").first().getAttribute("data-detail"), "proj:" + DIR);
        assert.equal(await b.locator(".lib-detail[data-detail]").first().getAttribute("data-detail"), "proj:" + DIR_B);

        // a's save fails: b's text, typed the same through a, and b's own stay
        await a.locator('textarea[data-lib^="projinstr:"]').fill("New shared.");
        assert.equal(await b.locator('textarea[data-lib^="projinstr:"]').inputValue(), "New shared.");
        await box(b, "claude").fill("B claude 2.");
        ctl.fail = DIR;
        await press(page, bar.locator("button.primary"));
        await status(page, "disk is full");
        assert.deepEqual(posts, [{ dir: DIR, instr: "New shared." }], "nothing is sent after a save that failed");
        assert.equal(await b.locator('textarea[data-lib^="projinstr:"]').inputValue(), "New shared.");
        assert.equal(await box(b, "claude").inputValue(), "B claude 2.");
        assert.equal(await bar.isVisible(), true, "the drafts are still unsaved");

        // again, working: a's text reaches b, and b's own goes by itself
        ctl.fail = null;
        posts.length = 0;
        await press(page, bar.locator("button.primary"));
        await bar.waitFor({ state: "hidden" });
        assert.deepEqual(posts, [{ dir: DIR, instr: "New shared." }, { dir: DIR_B, extra: { claude: "B claude 2." } }]);
        assert.equal(await box(b, "claude").inputValue(), "B claude 2.");

        // Cline isn't here any more: its box, emptied, stays through a
        // redraw until it is saved, and then goes
        const cline = a.locator('.lib-projextra[data-agent="cline"]');
        assert.equal(await cline.locator(".lib-lab").textContent(), w.cline);
        await box(a, "cline").fill("");
        await press(page, a.locator(".lib-projhead"));
        await press(page, a.locator(".lib-projhead"));
        await box(a, "cline").waitFor();
        assert.equal(await box(a, "cline").inputValue(), "");
        posts.length = 0;
        await press(page, bar.locator("button.primary"));
        await page.waitForFunction(() => !document.querySelector('#view-library .lib-projextra[data-agent="cline"]'));
        assert.deepEqual(posts, [{ dir: DIR, extra: { cline: "" } }]);

        // typed while a save is out: kept, and saved next
        let release;
        ctl.hold = new Promise((r) => { release = r; });
        posts.length = 0;
        await box(a, "claude").fill("Draft 1.");
        await press(page, bar.locator("button.primary"));
        await page.waitForFunction(() => document.querySelector("#view-library")?.getAttribute("aria-busy") === "true");
        await box(a, "claude").fill("Draft 2.");
        release();
        await page.waitForFunction(() => !document.querySelector("#view-library")?.hasAttribute("aria-busy"));
        assert.equal(await box(a, "claude").inputValue(), "Draft 2.");
        await bar.waitFor();
        ctl.problem = true;
        await press(page, bar.locator("button.primary"));
        // the problem with Claude Code's file: in its box, and in the
        // page's list on Instructions, not left for the Skills tab
        await a.locator('.lib-projextra[data-agent="claude"] .lib-err').waitFor();
        assert.equal(await a.locator('.lib-projextra[data-agent="claude"] .lib-err').textContent(), bad);
        const list = page.locator("#view-library > .lib-problems");
        await list.waitFor();
        const said = await list.textContent();
        assert.ok(said.includes(w.problem) && said.includes(bad), said);
        assert.equal(await list.locator('.lib-problems-away button[data-tab="skills"]').count(), 0, "not counted on Skills");
        assert.deepEqual(posts, [{ dir: DIR, extra: { claude: "Draft 1." } }, { dir: DIR, extra: { claude: "Draft 2." } }]);
        assert.deepEqual(errors, []);
        await ctx.close();
      });
    }
  });
}
