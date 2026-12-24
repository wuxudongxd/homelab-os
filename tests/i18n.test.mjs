import test from "node:test";
import assert from "node:assert/strict";
import { readFileSync, readdirSync } from "node:fs";
import { dirname, join, relative, resolve } from "node:path";
import { fileURLToPath } from "node:url";
import ts from "typescript";
import { activateLang, fillText, localizePayload, resolveLang, tr, trServer } from "../src/i18n/index.ts";
import { EN } from "../src/i18n/en.ts";
import { SERVER_EN } from "../src/i18n/server-en.ts";
import { createServerTranslator, NESTED } from "../src/i18n/server.ts";

const root = fileURLToPath(new URL("..", import.meta.url));
const HAN = /[\u4e00-\u9fff]/;
const CJK = /[\u3000-\u303f\u4e00-\u9fff\uff00-\uffef]/;
const walk = (dir, ok) =>
  readdirSync(join(root, dir), { withFileTypes: true }).flatMap((e) =>
    e.isDirectory() ? walk(`${dir}/${e.name}`, ok) : ok(e.name) ? [`${dir}/${e.name}`] : [],
  );
const parse = (file) =>
  ts.createSourceFile(file, readFileSync(join(root, file), "utf8"), ts.ScriptTarget.Latest, true, file.endsWith("x") ? ts.ScriptKind.TSX : ts.ScriptKind.TS);
const slots = (text) => [...new Set([...text.matchAll(/\{(\d+)/g)].map((m) => m[1]))].sort().join();

const sources = walk("src", (name) => /\.tsx?$/.test(name)).filter((f) => !f.startsWith("src/i18n/"));

// Chinese that is matched against data (device names, node names, agent text), never shown.
const MATCHERS = new Set(["includes", "startsWith", "endsWith", "indexOf", "match", "test", "split"]);
const DATA_LITERALS = {
  "src/data/ouiDatabase.ts": /./,
  "src/features/proxy/ProxyHelpers.ts": /^直连$/,
  "src/features/policy/zoneRuleText.ts": /^限制$/,
  "src/features/settings/LanguageSetting.tsx": /^中文$/,
};

test("I18N01: UI text goes through tr() and has an English version", () => {
  const loose = [];
  const used = new Set();
  for (const file of sources) {
    const source = parse(file);
    const visit = (node) => {
      let text;
      if (ts.isStringLiteralLike(node) || ts.isJsxText(node)) text = node.text;
      else if (ts.isTemplateExpression(node)) text = [node.head, ...node.templateSpans.map((s) => s.literal)].map((p) => p.text).join("");
      if (text && CJK.test(text)) {
        const call = node.parent;
        const inCall = ts.isCallExpression(call) && call.arguments[0] === node;
        if (inCall && call.expression.getText(source) === "tr") used.add(text);
        else if (!(inCall && ts.isPropertyAccessExpression(call.expression) && MATCHERS.has(call.expression.name.text)) && !DATA_LITERALS[file]?.test(text)) {
          loose.push(`${file}:${source.getLineAndCharacterOfPosition(node.getStart(source)).line + 1} ${text.trim()}`);
        }
      }
      ts.forEachChild(node, visit);
    };
    visit(source);
  }
  assert.deepEqual(loose, [], "wrap these texts in tr()");
  assert.deepEqual([...used].filter((key) => !Object.hasOwn(EN, key)), [], "add these texts to src/i18n/en.ts");
  assert.deepEqual(Object.keys(EN).filter((key) => !used.has(key)), [], "remove these unused texts from src/i18n/en.ts");
});

test("I18N02: translations keep their placeholders and contain no Chinese", () => {
  for (const dict of [EN, SERVER_EN]) {
    for (const [key, value] of Object.entries(dict)) {
      assert.equal(slots(value), slots(key), key);
      assert.doesNotMatch(value, /\u00b7/, key);
      // Search keywords stay bilingual on purpose.
      if (!(dict === EN && /^[a-z]/.test(value) && HAN.test(value) && /^[a-z]/.test(key))) assert.doesNotMatch(value, CJK, key);
    }
  }
});

// Agent text that never reaches the console in this form.
const AGENT_ONLY = {
  "agent/internal/policy/rescue.go": /./, // bilingual page, see rescue_lang_test.go
  "agent/internal/ops/notify.go": /^发现/, // labels of outgoing notices
  "agent/internal/config/site_proxy.go": /^本机$/,
  "agent/internal/gateway/wan_speed.go": /^(大学|学院|校园|电信|联通|移动)$/,
  "agent/routes_monitoring.go": /^(解锁|锁定)$/,
  "agent/internal/insights/ha_spatial.go": /^(待机|关机|空闲|关闭|休眠|已停止|已完成|\s*(电池|电量))/,
};

test("I18N03: every message of the agent has an English version", () => {
  const known = Object.keys(SERVER_EN).map((key) => key.replace(/\{\d+\}/g, "\u0000"));
  const missing = [];
  for (const file of walk("agent", (name) => name.endsWith(".go") && !name.endsWith("_test.go"))) {
    const code = readFileSync(join(root, file), "utf8");
    for (const [token] of code.matchAll(/\/\/[^\n]*|\/\*[\s\S]*?\*\/|`[^`]*`|"(?:\\.|[^"\\\n])*"|'(?:\\.|[^'\\\n])*'/g)) {
      if (!/^["`]/.test(token) || !HAN.test(token)) continue;
      const text = token[0] === "`" ? token.slice(1, -1) : JSON.parse(token);
      if (AGENT_ONLY[file]?.test(text)) continue;
      const shape = text.replace(/%%/g, "\u0001").replace(/%[-+.\d]*[a-z]/g, "\u0000").replace(/\u0001/g, "%");
      const part = shape.replace(/^[，；\s]+|[，；\s]+$/g, "");
      if (!known.some((key) => key === shape || (shape !== text || /^[\s，；]|[\s，；:]$/.test(text) || part.length < 12 ? key.includes(part) : false))) missing.push(`${file} ${text}`);
    }
  }
  assert.deepEqual(missing, [], "add these messages to src/i18n/server-en.ts");
});

test("I18N04: outgoing notices have an English label", () => {
  const notify = readFileSync(join(root, "agent/internal/ops/notify.go"), "utf8");
  const table = notify.slice(notify.indexOf("var noticeEnglish"), notify.indexOf("func (c *NotifyConfig) localized"));
  const labels = new Set();
  for (const file of walk("agent", (name) => name.endsWith(".go") && !name.endsWith("_test.go"))) {
    const code = readFileSync(join(root, file), "utf8");
    for (const [line] of code.matchAll(/^.*(?:\.[pP]ublish\(|\b(?:label|title) :?= ").*$/gm)) for (const [, text] of line.matchAll(/"([^"]*[\u4e00-\u9fff][^"]*)"/g)) labels.add(text);
  }
  assert.ok(labels.size >= 11, "publishers found");
  assert.deepEqual([...labels].filter((text) => !table.includes(`"${text}":`)), []);
});

test("I18N05: nothing translates while loading before the language is set", () => {
  const seen = new Set();
  const queue = ["src/main.tsx"];
  while (queue.length) {
    const file = queue.pop();
    if (seen.has(file)) continue;
    seen.add(file);
    const source = parse(file);
    for (const st of source.statements) {
      if ((ts.isImportDeclaration(st) || ts.isExportDeclaration(st)) && st.moduleSpecifier?.text.startsWith(".")) {
        const base = resolve(root, dirname(file), st.moduleSpecifier.text);
        const hit = [base, `${base}.ts`, `${base}.tsx`].find((p) => /\.tsx?$/.test(p) && ts.sys.fileExists(p));
        if (hit) queue.push(relative(root, hit));
      }
      const eager = (node) => {
        if (ts.isFunctionLike(node)) return;
        if (ts.isCallExpression(node) && node.expression.getText(source) === "tr") assert.fail(`${file}: ${node.getText(source)}`);
        ts.forEachChild(node, eager);
      };
      eager(st);
    }
  }
  assert.ok(seen.has("src/lib/http.ts") && !seen.has("src/App.tsx"));
});

test("I18N06: language choice, plurals and agent messages", () => {
  assert.equal(resolveLang("auto", ["zh-TW", "en"]), "zh");
  assert.equal(resolveLang("auto", ["en-US", "zh-CN"]), "en");
  assert.equal(resolveLang("auto", []), "zh");
  assert.equal(resolveLang("zh", ["en"]), "zh");
  assert.equal(fillText("{0} {0|item|items}", [1]), "1 item");
  assert.equal(fillText("{0} {0|item|items}", ["1,204"]), "1,204 items");
  assert.equal(tr("已移动 {0} 项至 {1}", 2, "/a{0}"), "已移动 2 项至 /a{0}");
  assert.equal(trServer("密码错误"), "密码错误");

  activateLang("en", EN, createServerTranslator(SERVER_EN));
  try {
    assert.equal(tr("已移动 {0} 项至 {1}", 1, "/a"), "Moved 1 item to /a");
    assert.equal(tr("我的节点"), "我的节点");
    assert.equal(trServer("SQM 队列变更，已手动还原"), "SQM queue change, reverted manually");
    assert.equal(trServer("配置写入失败，原配置已写回，服务恢复需人工检查"), "Config write failed. Previous config restored. Check the service manually");
    assert.equal(trServer("🇭🇰 香港 A 探测失败，切至 🇯🇵 日本 B"), "🇭🇰 香港 A failed its probe. Switched to 🇯🇵 日本 B.");
    assert.equal(trServer("客厅，未知的话"), "客厅，未知的话");
    // Names and paths are data. Translating them would break lookups and writes.
    const payload = { label: "客厅灯", name: "代理", alias: "无线", path: "/防火墙", entries: [{ name: "出口" }], error: "密码错误", rule: "GatewayDirect (内核直连)", evidence: ["该设备查询 3 次，最近 12:00"] };
    assert.deepEqual(localizePayload(payload), { ...payload, error: "Wrong password", rule: "GatewayDirect (kernel direct)", evidence: ["This device: 3 queries, last 12:00"] });
  } finally {
    activateLang("zh");
  }
});

const inEnglish = async (run) => {
  activateLang("en", EN, createServerTranslator(SERVER_EN));
  try {
    await run();
  } finally {
    activateLang("zh");
  }
};

test("I18N07: user data equal to a dictionary text is never translated", () => inEnglish(async () => {
  const { displayProtoPort, displayZoneRuleName } = await import("../src/features/policy/zoneRuleText.ts");
  const texts = Object.keys(SERVER_EN);
  for (const key of ["name", "path", "names", "alias", "hostname", "ssid", "egress", "chain", "now", "target", "device", "room", "note", "label", "model", "role", "mountPoint", "protoPort", "comment", "group"]) {
    const kept = texts.filter((text) => !(key === "ssid" && text === "有线直连 (ETH)") && !(key === "ssid" && text === "5G Mesh 回程") );
    const payload = { [key]: kept, items: kept.map((text) => ({ id: "nvme", [key]: text })) };
    assert.deepEqual(localizePayload(payload), payload, key);
  }
  assert.deepEqual(localizePayload([{ id: "cloud", label: "云服务与办公" }, { id: "nvme", label: "云服务与办公" }]), [{ id: "cloud", label: "Cloud & office" }, { id: "nvme", label: "云服务与办公" }]);

  assert.deepEqual(localizePayload([{ key: "网关直连", label: "网关直连" }, { id: "nvme", label: "网关直连" }, { key: "192.0.2.7", label: "网关直连" }, { key: "192.0.2.1", label: "主路由本机" }]).map((x) => x.label), [SERVER_EN["网关直连"], "网关直连", "网关直连", "主路由本机"]);
  assert.equal(localizePayload({ nftMessage: "已清空自定义安全域拦截规则" }).nftMessage, SERVER_EN["已清空自定义安全域拦截规则"]);
  const custom = { id: "zbf-1a2b", action: "limit", name: "禁止访问 NAS", protoPort: "TCP 443 / 8883 (非代理流)" };
  assert.equal(displayZoneRuleName(custom), custom.name);
  assert.equal(displayProtoPort(custom), custom.protoPort);
  assert.doesNotMatch(displayProtoPort({ ...custom, id: "zbf-iot-ext-lim" }), HAN);

  // A name inside a message stays too, even if it is itself a known text.
  for (const template of texts.filter((text) => /\{\d+\}/.test(text))) {
    if (template in NESTED) continue;
    const message = fillText(template, ["有线直连", "无线", "代理", "防火墙", "未知"]);
    assert.equal(trServer(message), fillText(SERVER_EN[template], ["有线直连", "无线", "代理", "防火墙", "未知"]).trim(), template);
  }
  assert.equal(trServer("目标文件已存在: 密码错误 (冲突于 密码错误)"), "Target already exists: 密码错误 (conflicts with 密码错误)");
  assert.equal(trServer("密码错误 探测失败，切至 有线直连"), "密码错误 failed its probe. Switched to 有线直连.");
  assert.equal(trServer("连入 密码错误"), "Joined 密码错误");
  assert.equal(trServer("连入 有线直连 (ETH)"), "Joined Wired (ETH)");
  assert.deepEqual(Object.keys(NESTED).filter((template) => !Object.hasOwn(SERVER_EN, template)), []);
}));

test("I18N08: deleting a file sends its real name in English", () => inEnglish(async () => {
  const { httpRaw } = await import("../src/lib/http.ts");
  const { deleteDriveFiles } = await import("../src/engine/api/driveFilesApi.ts");
  const names = ["有线直连", "Wired", "密码错误"];
  const sent = [];
  const realFetch = globalThis.fetch;
  globalThis.fetch = async (url, init) => {
    if (init?.body) sent.push(JSON.parse(init.body));
    const body = init?.body ? { ok: true, token: "t", confirmToken: "t", deleted: 1 } : { ok: true, entries: names.map((name) => ({ name, path: `/${name}` })) };
    return new Response(JSON.stringify(body), { status: 200, headers: { "Content-Type": "application/json" } });
  };
  try {
    const list = await (await httpRaw("/api/v1/files/list")).json();
    assert.deepEqual(list.entries.map((e) => e.name), names);
    await deleteDriveFiles("nvme", "/", [list.entries[0].name]);
    assert.ok(sent.length >= 2, "confirm and delete requests");
    assert.ok(sent.every((body) => JSON.stringify(body).includes('"names":["有线直连"]')), JSON.stringify(sent));
  } finally {
    globalThis.fetch = realFetch;
  }
}));

test("I18N09: every agent field written with Chinese text is translated", () => inEnglish(async () => {
  const files = walk("agent", (name) => name.endsWith(".go") && !name.endsWith("_test.go")).map((file) => readFileSync(join(root, file), "utf8"));
  const tags = new Map();
  for (const code of files) for (const [, field, tag] of code.matchAll(/^\s*(\w+)\s+[^`\n]*`json:"(\w+)/gm)) tags.set(field, (tags.get(field) ?? new Set()).add(tag));
  // Rule names and ports go through policyHelpers, labels are checked by id below, command output is not shown.
  const shownElsewhere = new Set(["name", "label", "interface", "output", "protoPort"]);
  // Keys of lookup tables inside the agent, not of its answers.
  for (const key of [
    "start", "stop", "restart", "nxdomain", "redial", "ipv4", "prefix", "failure", "recovered", "interrupted", "gap",
    "nyc", "sfo", "sin", "fra", "syd", "bom", "blr", "tok", "lhr", "dfw", "sea", "sao", "ord", "den", "ams", "jnb",
    "mia", "lax", "par", "mad", "hkg", "tor", "waw", "dbi", "hnl", "nai", "nue", "iad", "hel",
  ]) shownElsewhere.add(key);
  const missing = new Set();
  for (const code of files) {
    for (const [, key, field, set, text] of code.matchAll(/(?:"(\w+)":|\b([A-Z]\w+):|\.([A-Z]\w+)(?:, \w+(?:\.\w+)?)? \+?=)\s*(?:fmt\.Sprintf\()?[^,\n]*?"([^"\n]*[\u4e00-\u9fff][^"\n]*)"/g)) {
      for (const tag of key ? [key] : (tags.get(field ?? set) ?? [])) {
        if (shownElsewhere.has(tag) || !Object.hasOwn(SERVER_EN, text)) continue;
        if (HAN.test(localizePayload({ [tag]: text })[tag])) missing.add(`${tag}: ${text}`);
      }
    }
  }
  for (const text of ["Mihomo 控制接口暂不可达", "本地宽带 WAN 异常，已冻结自动切换", "检测到 3 台独立主机同时探测失败，疑似本地网络或目标异常，已冻结切换"]) assert.doesNotMatch(localizePayload({ freezeReason: text }).freezeReason, HAN);
  assert.deepEqual([...missing], []);
  const labels = files.join("\n").matchAll(/\{ID: "([\w-]+)", Label: "([^"]*[\u4e00-\u9fff][^"]*)"/g);
  for (const [, id, label] of labels) assert.doesNotMatch(localizePayload({ id, label }).label, HAN, `${id} ${label}`);
}));
