import test from "node:test";
import assert from "node:assert/strict";
import fs from "node:fs";
import path from "node:path";
import vm from "node:vm";
import { fileURLToPath } from "node:url";

const __dirname = path.dirname(fileURLToPath(import.meta.url));

function loadAppContext() {
  const sandbox = {
    console,
    URL,
    setTimeout,
    clearTimeout,
    __JOB_COMPASS_SKIP_AUTO_INIT__: true
  };
  sandbox.globalThis = sandbox;
  sandbox.window = sandbox;
  vm.createContext(sandbox);

  const code = fs.readFileSync(path.join(__dirname, "app.js"), "utf8");
  vm.runInContext(code, sandbox, { filename: "app.js" });
  return sandbox.JobCompass;
}

test("escapeHtml escapes HTML tags and quotes to prevent XSS", () => {
  const jc = loadAppContext();
  const payload = `<img src=x onerror="alert('xss')">&`;
  const escaped = jc.utils.escapeHtml(payload);
  assert.equal(/<img\b[^>]*onerror=/i.test(escaped), false);
  assert.equal(escaped, "&lt;img src=x onerror=&quot;alert(&#39;xss&#39;)&quot;&gt;&amp;");
  assert.equal(jc.utils.escapeHtml(null), "");
});

test("safeHttpUrl permits only http and https URLs", () => {
  const jc = loadAppContext();
  assert.equal(jc.utils.safeHttpUrl("https://jobs.example.com/roles/1"), "https://jobs.example.com/roles/1");
  assert.equal(jc.utils.safeHttpUrl(" http://localhost:8080/test "), "http://localhost:8080/test");
  assert.equal(jc.utils.safeHttpUrl("javascript:alert(1)"), "");
  assert.equal(jc.utils.safeHttpUrl("data:text/html,<script>alert(1)</script>"), "");
  assert.equal(jc.utils.safeHttpUrl("file:///etc/passwd"), "");
  assert.equal(jc.utils.safeHttpUrl("not a url"), "");
});

test("normalizeJob honors canonical JC-1 fields and defensive aliases", () => {
  const jc = loadAppContext();
  const canonical = jc.utils.normalizeJob({
    id: "j1",
    title: "Senior Go Engineer",
    company: "Acme",
    country: "sg",
    workMode: "Remote",
    track: "backend",
    status: "shortlist",
    matchScore: 9.2,
    stackMatched: ["Go", "SQLite"],
    healthStatus: "open",
    healthHttpCode: 200
  });
  assert.equal(canonical.country, "SG");
  assert.equal(canonical.workMode, "remote");
  assert.equal(canonical.track, "backend");
  assert.equal(canonical.status, "shortlist");
  assert.equal(canonical.matchScore, 9.2);
  assert.deepEqual(Array.from(canonical.stackMatched), ["Go", "SQLite"]);
  assert.equal(canonical.healthStatus, "open");
  assert.equal(canonical.healthHttpCode, 200);

  const legacy = jc.utils.normalizeJob({
    title: "Fullstack Dev",
    company: "Beta",
    countryCode: "nz",
    linkStatus: "closed",
    status: "To Apply",
    matchScore: 85,
    stackMatched: "Java, Angular"
  }, 3);
  assert.equal(legacy.country, "NZ");
  assert.equal(legacy.healthStatus, "closed");
  assert.equal(legacy.status, "saved");
  assert.equal(legacy.matchScore, 8.5);
  assert.deepEqual(Array.from(legacy.stackMatched), ["Java", "Angular"]);
});

test("filterAndSortJobs filters across country, workMode, track, status, health, score, and search", () => {
  const jc = loadAppContext();
  const jobs = [
    { id: "1", title: "Staff Go Engineer", company: "Alpha", country: "SG", workMode: "remote", track: "backend", status: "shortlist", healthStatus: "open", matchScore: 9.5, stackMatched: ["Go", "Kafka"], visaSignal: "EP" },
    { id: "2", title: "Frontend React Dev", company: "Beta", country: "DE", workMode: "hybrid", track: "frontend", status: "saved", healthStatus: "closed", matchScore: 7.5, stackMatched: ["React"], visaSignal: "Blue Card" },
    { id: "3", title: "AI Agent Engineer", company: "Gamma", country: "NZ", workMode: "remote", track: "ai", status: "applied", healthStatus: "open", matchScore: 9.0, stackMatched: ["TypeScript", "Go"], visaSignal: "AEWV" }
  ];

  const byCountry = jc.utils.filterAndSortJobs(jobs, { country: "NZ" });
  assert.deepEqual(byCountry.map((j) => j.id), ["3"]);

  const remoteOpenHigh = jc.utils.filterAndSortJobs(jobs, { workMode: "remote", healthStatus: "open", minScore: 9, sortBy: "score-desc" });
  assert.deepEqual(remoteOpenHigh.map((j) => j.id), ["1", "3"]);

  const bySearch = jc.utils.filterAndSortJobs(jobs, { search: "kafka" });
  assert.deepEqual(bySearch.map((j) => j.id), ["1"]);

  const byCountrySort = jc.utils.filterAndSortJobs(jobs, { sortBy: "country-asc" });
  assert.deepEqual(byCountrySort.map((j) => j.country), ["DE", "NZ", "SG"]);
});

test("computeKanbanTransition validates pipeline statuses and updates immutably", () => {
  const jc = loadAppContext();
  const jobs = [
    { id: "j1", title: "Backend", status: "saved" },
    { id: "j2", title: "Frontend", status: "shortlist" }
  ];
  const res = jc.utils.computeKanbanTransition(jobs, "j1", "interview");
  assert.equal(res.valid, true);
  assert.equal(res.changed, true);
  assert.equal(res.prevStatus, "saved");
  assert.equal(res.nextStatus, "interview");
  assert.equal(res.updatedJobs[0].status, "interview");
  assert.equal(jobs[0].status, "saved");

  const missing = jc.utils.computeKanbanTransition(jobs, "nope", "applied");
  assert.equal(missing.valid, false);
  assert.equal(missing.reason, "not_found");
});

test("parseJobsImportInput handles JSON array, state object, and window.NZ_JOBS JS wrapper", () => {
  const jc = loadAppContext();
  const arr = JSON.parse(JSON.stringify(jc.utils.parseJobsImportInput('[{"title":"Dev","company":"Acme"}]')));
  assert.equal(arr.mode, "json");
  assert.equal(arr.jobs.length, 1);

  const stateObj = JSON.parse(JSON.stringify(jc.utils.parseJobsImportInput('{"jobs":[{"id":"a"}],"statuses":{"a":"applied"},"notes":{"a":"hi"}}')));
  assert.equal(stateObj.mode, "json");
  assert.equal(stateObj.statuses.a, "applied");
  assert.equal(stateObj.notes.a, "hi");

  const jsJson = JSON.parse(JSON.stringify(jc.utils.parseJobsImportInput('window.NZ_JOBS = [{"title":"Eng","company":"Co"}];')));
  assert.equal(jsJson.mode, "json");
  assert.equal(jsJson.jobs[0].title, "Eng");

  const jsLiteral = JSON.parse(JSON.stringify(jc.utils.parseJobsImportInput("window.NZ_JOBS = [{ title: 'Eng', company: 'Co' }];")));
  assert.equal(jsLiteral.mode, "rawJs");
  assert.equal(jsLiteral.rawJs.includes("window.NZ_JOBS"), true);

  assert.throws(() => jc.utils.parseJobsImportInput("   "), /trống/);
});

test("parseMarkdownKits splits Markdown headings and fillPlaceholders replaces bracket and mustache tokens", () => {
  const jc = loadAppContext();
  const md = [
    "## Cover Letter Backend",
    "Hello [Hiring Manager], applying for [Role Title] at [Company Name] in [Location].",
    "### Screening Notice",
    "My notice period is [Notice Period] for {{COMPANY}} ({{ROLE}})."
  ].join("\n");

  const sections = JSON.parse(JSON.stringify(jc.utils.parseMarkdownKits(md, {
    kind: "cover_letter",
    market: "sg",
    track: "backend"
  })));
  assert.equal(sections.length, 2);
  assert.equal(sections[0].market, "SG");
  assert.equal(sections[0].title, "Cover Letter Backend");
  assert.equal(sections[1].title, "Screening Notice");

  const filled = jc.utils.fillPlaceholders(sections[0].content + "\n" + sections[1].content, {
    company: "Acme Labs",
    role: "Staff Go Engineer",
    location: "Singapore",
    manager: "Engineering Lead",
    notice: "30 days"
  });
  assert.equal(filled.includes("Hello Engineering Lead, applying for Staff Go Engineer at Acme Labs in Singapore."), true);
  assert.equal(filled.includes("My notice period is 30 days for Acme Labs (Staff Go Engineer)."), true);
});

test("static hygiene: zero CDN URLs, zero inline on* handlers, zero PII, valid embed.go", () => {
  const files = ["index.html", "styles.css", "app.js", "kanban.js", "kits.js", "sources.js"];
  for (const file of files) {
    const content = fs.readFileSync(path.join(__dirname, file), "utf8");
    assert.equal(/https?:\/\//i.test(content), false, `${file} must have zero external http(s):// URLs`);
    assert.equal(/setAttribute\s*\(\s*['"]on/i.test(content), false, `${file} must not call setAttribute('on...')`);
    assert.equal(/\son[a-z]+\s*=\s*['"]/i.test(content), false, `${file} must not contain inline on* HTML attributes`);
    assert.equal(/\+84\s*\d{2,3}/.test(content), false, `${file} must not hardcode personal phone numbers`);
    assert.equal(/\b[a-z0-9._%+-]+@(gmail|outlook)\.com\b/i.test(content), false, `${file} must not hardcode personal emails`);
    assert.equal(/window\.NZ_JOBS/.test(content), false, `${file} must not hardcode legacy NZ_JOBS dataset`);
  }

  const embedGo = fs.readFileSync(path.join(__dirname, "embed.go"), "utf8");
  assert.match(embedGo, /^package web/m);
  for (const asset of files) {
    assert.equal(embedGo.includes(asset), true, `embed.go missing ${asset}`);
  }
  assert.match(embedGo, /var Assets embed\.FS/);
});

test("shouldAutoSyncSources enforces enabled sources and cooldown window", () => {
  const jc = loadAppContext();
  const cd = 15 * 60 * 1000;
  const now = 2_000_000;
  assert.equal(jc.utils.shouldAutoSyncSources([], 0, now, cd), false);
  assert.equal(jc.utils.shouldAutoSyncSources([{ enabled: false }], 0, now, cd), false);
  assert.equal(jc.utils.shouldAutoSyncSources([{ enabled: true }], 0, now, cd), true);
  assert.equal(jc.utils.shouldAutoSyncSources([{ enabled: true }], now - 60_000, now, cd), false);
  assert.equal(jc.utils.shouldAutoSyncSources([{ enabled: true }], now - cd, now, cd), true);
});
