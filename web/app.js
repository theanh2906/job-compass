(function (global) {
  "use strict";

  var STORAGE_THEME = "job_compass_theme_v1";
  var STORAGE_VIEW_MODE = "job_compass_view_mode_v1";
  var STORAGE_LAST_AUTO_SYNC = "job_compass_last_auto_sync_ms";
  var AUTO_SYNC_COOLDOWN_MS = 15 * 60 * 1000;
  var TAB_TITLES = {
    jobs: "Danh sách việc làm",
    kanban: "Kanban Pipeline",
    kits: "Bộ hồ sơ ứng tuyển",
    sources: "Nguồn tin & Link Health"
  };
  var KANBAN_STATUSES = ["saved", "shortlist", "applied", "interview", "offer", "rejected"];
  var ALL_STATUSES = ["saved", "shortlist", "applied", "interview", "offer", "rejected", "archived"];

  var STATUS_LABELS = {
    saved: "Đã lưu (Saved)",
    shortlist: "Ưu tiên (Shortlist)",
    applied: "Đã nộp (Applied)",
    interview: "Phỏng vấn (Interview)",
    offer: "Offer",
    rejected: "Từ chối / Bỏ qua",
    archived: "Lưu trữ (Archived)"
  };

  var WORK_MODE_LABELS = {
    remote: "Remote",
    hybrid: "Hybrid",
    onsite: "Onsite",
    unknown: "Chưa rõ"
  };

  var TRACK_LABELS = {
    fullstack: "Full-Stack",
    backend: "Backend",
    ai: "AI / Automation",
    frontend: "Frontend",
    platform: "Platform",
    other: "Khác"
  };

  var HEALTH_LABELS = {
    open: "Open",
    closed: "Closed",
    unverified: "Unverified",
    unknown: "Unknown"
  };

  var COUNTRY_META = {
    NZ: { code: "NZ", flag: "\uD83C\uDDF3\uD83C\uDDFF", label: "New Zealand" },
    AU: { code: "AU", flag: "\uD83C\uDDE6\uD83C\uDDFA", label: "Australia" },
    SG: { code: "SG", flag: "\uD83C\uDDF8\uD83C\uDDEC", label: "Singapore" },
    DE: { code: "DE", flag: "\uD83C\uDDE9\uD83C\uDDEA", label: "Germany" },
    GB: { code: "GB", flag: "\uD83C\uDDEC\uD83C\uDDE7", label: "United Kingdom" },
    UK: { code: "GB", flag: "\uD83C\uDDEC\uD83C\uDDE7", label: "United Kingdom" },
    US: { code: "US", flag: "\uD83C\uDDFA\uD83C\uDDF8", label: "United States" },
    CA: { code: "CA", flag: "\uD83C\uDDE8\uD83C\uDDE6", label: "Canada" },
    JP: { code: "JP", flag: "\uD83C\uDDEF\uD83C\uDDF5", label: "Japan" },
    VN: { code: "VN", flag: "\uD83C\uDDFB\uD83C\uDDF3", label: "Vietnam" },
    NL: { code: "NL", flag: "\uD83C\uDDF3\uD83C\uDDF1", label: "Netherlands" },
    IE: { code: "IE", flag: "\uD83C\uDDEE\uD83C\uDDEA", label: "Ireland" },
    CH: { code: "CH", flag: "\uD83C\uDDE8\uD83C\uDDED", label: "Switzerland" },
    REMOTE: { code: "REMOTE", flag: "\uD83C\uDF10", label: "Remote Global" },
    GLOBAL: { code: "GLOBAL", flag: "\uD83C\uDF0D", label: "Global" }
  };

  function escapeHtml(value) {
    return String(value == null ? "" : value)
      .replace(/&/g, "&amp;")
      .replace(/</g, "&lt;")
      .replace(/>/g, "&gt;")
      .replace(/"/g, "&quot;")
      .replace(/'/g, "&#39;");
  }

  function safeHttpUrl(raw) {
    if (!raw || typeof raw !== "string") return "";
    try {
      var u = new URL(raw.trim());
      return u.protocol === "https:" || u.protocol === "http:" ? u.href : "";
    } catch (_) {
      return "";
    }
  }

  function countryMeta(code) {
    var norm = String(code || "").trim().toUpperCase();
    if (!norm) return { code: "GLOBAL", flag: "\uD83C\uDF0D", label: "Global" };
    if (COUNTRY_META[norm]) return COUNTRY_META[norm];
    return { code: norm, flag: "\uD83C\uDFF3\uFE0F", label: norm };
  }

  function normalizeStatus(raw) {
    var s = String(raw || "").trim().toLowerCase();
    if (ALL_STATUSES.indexOf(s) >= 0) return s;
    if (s === "to apply" || s === "new" || s === "backlog") return "saved";
    if (s === "skipped" || s === "declined") return "rejected";
    return "saved";
  }

  function normalizeWorkMode(raw) {
    var s = String(raw || "").trim().toLowerCase();
    if (s === "remote" || s === "hybrid" || s === "onsite" || s === "unknown") return s;
    if (s.indexOf("remote") >= 0) return "remote";
    if (s.indexOf("hybrid") >= 0) return "hybrid";
    if (s.indexOf("on-site") >= 0 || s.indexOf("onsite") >= 0) return "onsite";
    return "unknown";
  }

  function normalizeTrack(raw) {
    var s = String(raw || "").trim().toLowerCase();
    if (s === "fullstack" || s === "full-stack" || /track\s*a/.test(s) || s === "a") return "fullstack";
    if (s === "backend" || /track\s*b/.test(s) || s === "b") return "backend";
    if (s === "ai" || s === "automation" || /track\s*c/.test(s) || s === "c") return "ai";
    if (s === "frontend" || s === "front-end") return "frontend";
    if (s === "platform" || s === "devops" || s === "sre") return "platform";
    if (s === "other") return "other";
    return s || "fullstack";
  }

  function normalizeHealthStatus(raw) {
    var s = String(raw || "").trim().toLowerCase();
    if (s === "open" || s === "closed" || s === "unverified" || s === "unknown") return s;
    if (s === "ok" || s === "active" || s === "200") return "open";
    if (s === "expired" || s === "404" || s === "410") return "closed";
    return "unverified";
  }

  function normalizeScore(raw) {
    var n = Number(raw);
    if (!isFinite(n) || n < 0) return 0;
    if (n > 10) n = Math.round((n / 10) * 10) / 10;
    return Math.min(10, Math.round(n * 10) / 10);
  }

  function normalizeStack(stack) {
    if (Array.isArray(stack)) {
      return stack.map(function (x) { return String(x || "").trim(); }).filter(Boolean);
    }
    if (typeof stack === "string") {
      return stack.split(/[,;|]/).map(function (x) { return x.trim(); }).filter(Boolean);
    }
    return [];
  }

  function normalizeJob(raw, idx) {
    var j = raw && typeof raw === "object" ? raw : {};
    var country = String(j.country || j.countryCode || j.country_code || "GLOBAL").trim().toUpperCase();
    var healthStatus = normalizeHealthStatus(j.healthStatus || j.health_status || j.linkStatus || j.link_status);
    var id = String(j.id || ((j.source || "manual") + "-" + (j.company || "org") + "-" + (idx || 0)));
    return {
      id: id,
      title: String(j.title || "Untitled Role"),
      company: String(j.company || "Unknown Company"),
      country: country || "GLOBAL",
      location: String(j.location || ""),
      workMode: normalizeWorkMode(j.workMode || j.work_mode),
      track: normalizeTrack(j.track),
      status: normalizeStatus(j.status),
      matchScore: normalizeScore(j.matchScore != null ? j.matchScore : j.match_score),
      stackMatched: normalizeStack(j.stackMatched != null ? j.stackMatched : j.stack_matched),
      visaSignal: String(j.visaSignal || j.visa_signal || "Check Visa"),
      salary: String(j.salary || ""),
      currency: String(j.currency || ""),
      url: String(j.url || ""),
      source: String(j.source || "manual"),
      externalId: String(j.externalId || j.external_id || ""),
      whyFit: String(j.whyFit || j.why_fit || ""),
      notes: String(j.notes || ""),
      verifiedDate: String(j.verifiedDate || j.verified_date || ""),
      isNew: Boolean(j.isNew != null ? j.isNew : j.is_new),
      appliedAt: String(j.appliedAt || j.applied_at || ""),
      healthStatus: healthStatus,
      healthHttpCode: Number(j.healthHttpCode != null ? j.healthHttpCode : j.health_http_code) || 0,
      healthDetail: String(j.healthDetail || j.health_detail || ""),
      lastCheckedAt: String(j.lastCheckedAt || j.last_checked_at || ""),
      createdAt: String(j.createdAt || j.created_at || ""),
      updatedAt: String(j.updatedAt || j.updated_at || "")
    };
  }

  function unwrapItems(payload) {
    if (Array.isArray(payload)) return payload;
    if (!payload || typeof payload !== "object") return [];
    if (Array.isArray(payload.items)) return payload.items;
    if (Array.isArray(payload.jobs)) return payload.jobs;
    if (Array.isArray(payload.kits)) return payload.kits;
    if (Array.isArray(payload.sources)) return payload.sources;
    return [];
  }

  function unwrapItem(payload) {
    if (payload && typeof payload === "object" && payload.item && typeof payload.item === "object") {
      return payload.item;
    }
    return payload;
  }

  function filterAndSortJobs(jobs, filters) {
    var f = filters || {};
    var q = String(f.search || "").trim().toLowerCase();
    var country = f.country || "ALL";
    var workMode = f.workMode || "ALL";
    var track = f.track || "ALL";
    var status = f.status || "ALL";
    var visa = f.visa || "ALL";
    var healthStatus = f.healthStatus || "ALL";
    var minScore = Number(f.minScore) || 0;
    var sortBy = f.sortBy || "score-desc";

    var list = (Array.isArray(jobs) ? jobs : []).map(function (item, idx) {
      return normalizeJob(item, idx);
    });

    var filtered = list.filter(function (j) {
      if (country !== "ALL" && j.country !== country) return false;
      if (workMode !== "ALL" && j.workMode !== workMode) return false;
      if (track !== "ALL" && j.track !== track) return false;
      if (status !== "ALL" && j.status !== status) return false;
      if (visa !== "ALL" && j.visaSignal !== visa) return false;
      if (healthStatus !== "ALL" && j.healthStatus !== healthStatus) return false;
      if (minScore > 0 && j.matchScore < minScore) return false;
      if (q) {
        var hay = [
          j.id, j.title, j.company, j.country, countryMeta(j.country).label,
          j.location, j.workMode, j.track, j.status, j.visaSignal,
          j.salary, j.source, j.whyFit, j.notes, j.stackMatched.join(" ")
        ].join(" ").toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });

    filtered.sort(function (a, b) {
      if (sortBy === "score-desc") {
        var diff = b.matchScore - a.matchScore;
        if (diff !== 0) return diff;
        return String(b.verifiedDate || b.updatedAt).localeCompare(String(a.verifiedDate || a.updatedAt));
      }
      if (sortBy === "date-desc") {
        return String(b.verifiedDate || b.updatedAt || b.createdAt).localeCompare(String(a.verifiedDate || a.updatedAt || a.createdAt));
      }
      if (sortBy === "country-asc") {
        var cmp = a.country.localeCompare(b.country);
        return cmp !== 0 ? cmp : b.matchScore - a.matchScore;
      }
      if (sortBy === "company-asc") return a.company.localeCompare(b.company);
      if (sortBy === "status") return ALL_STATUSES.indexOf(a.status) - ALL_STATUSES.indexOf(b.status);
      return 0;
    });

    return filtered;
  }

  function computeKanbanTransition(jobs, jobId, nextStatus) {
    var normNext = normalizeStatus(nextStatus);
    if (ALL_STATUSES.indexOf(normNext) < 0) {
      return { valid: false, reason: "invalid_status" };
    }
    var list = Array.isArray(jobs) ? jobs : [];
    var idx = list.findIndex(function (j) { return String(j.id) === String(jobId); });
    if (idx < 0) return { valid: false, reason: "not_found" };
    var target = list[idx];
    var prevStatus = normalizeStatus(target.status);
    var updated = list.slice();
    updated[idx] = Object.assign({}, target, { status: normNext });
    return {
      valid: true,
      changed: prevStatus !== normNext,
      job: updated[idx],
      prevStatus: prevStatus,
      nextStatus: normNext,
      updatedJobs: updated
    };
  }

  function parseJobsImportInput(rawText) {
    var trimmed = String(rawText || "").trim();
    if (!trimmed) throw new Error("Nội dung nhập đang trống.");

    try {
      var parsed = JSON.parse(trimmed);
      if (Array.isArray(parsed)) {
        return { mode: "json", jobs: parsed, statuses: null, notes: null };
      }
      if (parsed && typeof parsed === "object" && Array.isArray(parsed.jobs)) {
        return {
          mode: "json",
          jobs: parsed.jobs,
          statuses: parsed.statuses && typeof parsed.statuses === "object" ? parsed.statuses : null,
          notes: parsed.notes && typeof parsed.notes === "object" ? parsed.notes : null
        };
      }
    } catch (_) {
      // Fall through to JS wrapper detection.
    }

    var stripped = trimmed
      .replace(/^\s*(?:window\.[A-Za-z0-9_$]+|(?:const|let|var)\s+[A-Za-z0-9_$]+)\s*=\s*/, "")
      .replace(/;\s*$/, "");

    if (stripped.charAt(0) === "[") {
      try {
        var arr = JSON.parse(stripped);
        if (Array.isArray(arr)) {
          return { mode: "json", jobs: arr, statuses: null, notes: null };
        }
      } catch (_) {
        // Non-strict JS object literal: hand off rawJs to backend parser.
      }
      return { mode: "rawJs", rawJs: trimmed, jobs: null };
    }

    throw new Error("Không nhận dạng được JSON hoặc mảng jobs-data.js hợp lệ.");
  }

  function parseMarkdownKits(markdown, defaults) {
    var opts = defaults || {};
    var text = String(markdown || "").replace(/\r\n/g, "\n").trim();
    if (!text) return [];
    var lines = text.split("\n");
    var sections = [];
    var currentTitle = "";
    var buffer = [];

    lines.forEach(function (line) {
      var m = line.match(/^#{1,3}\s+(.+?)\s*$/);
      if (m) {
        if (currentTitle || buffer.join("\n").trim()) {
          sections.push({
            title: currentTitle || "Imported Section",
            content: buffer.join("\n").trim()
          });
        }
        currentTitle = m[1];
        buffer = [];
      } else {
        buffer.push(line);
      }
    });

    if (currentTitle || buffer.join("\n").trim()) {
      sections.push({
        title: currentTitle || "Imported Section",
        content: buffer.join("\n").trim()
      });
    }

    return sections
      .filter(function (s) { return s.content.length > 0; })
      .map(function (s) {
        return {
          kind: opts.kind || "cover_letter",
          market: String(opts.market || "GLOBAL").toUpperCase(),
          track: opts.track || "",
          title: s.title,
          content: s.content
        };
      });
  }

  function fillPlaceholders(template, vars) {
    var v = vars || {};
    var map = {
      "company": v.company,
      "company name": v.company,
      "role": v.role,
      "role title": v.role,
      "position": v.role,
      "location": v.location,
      "city": v.location,
      "manager": v.manager,
      "hiring manager": v.manager,
      "hiring manager name": v.manager,
      "hiring manager name / team": v.manager,
      "notice": v.notice,
      "notice period": v.notice,
      "salary": v.salary,
      "salary expectation": v.salary
    };

    Object.keys(v).forEach(function (k) {
      var val = v[k];
      if (val != null && String(val).trim() !== "") {
        map[k.trim().toLowerCase()] = val;
      }
    });

    var out = String(template || "");
    out = out.replace(/\{\{\s*([A-Za-z0-9_ -]+)\s*\}\}/g, function (full, key) {
      var val = map[key.trim().toLowerCase()];
      return val != null && String(val).trim() !== "" ? String(val).trim() : full;
    });
    out = out.replace(/\[([^\[\]\n]{1,60})\]/g, function (full, key) {
      var val = map[key.trim().toLowerCase()];
      return val != null && String(val).trim() !== "" ? String(val).trim() : full;
    });
    return out;
  }

  function shouldAutoSyncSources(sources, lastSyncMs, nowMs, cooldownMs) {
    var list = Array.isArray(sources) ? sources : [];
    var hasEnabled = list.some(function (s) { return Boolean(s && s.enabled); });
    if (!hasEnabled) return false;
    var cd = Number(cooldownMs) > 0 ? Number(cooldownMs) : AUTO_SYNC_COOLDOWN_MS;
    var last = Number(lastSyncMs) || 0;
    if (last <= 0) return true;
    return (Number(nowMs) - last) >= cd;
  }

  var utils = {
    escapeHtml: escapeHtml,
    safeHttpUrl: safeHttpUrl,
    countryMeta: countryMeta,
    normalizeStatus: normalizeStatus,
    normalizeWorkMode: normalizeWorkMode,
    normalizeTrack: normalizeTrack,
    normalizeHealthStatus: normalizeHealthStatus,
    normalizeScore: normalizeScore,
    normalizeStack: normalizeStack,
    normalizeJob: normalizeJob,
    unwrapItems: unwrapItems,
    unwrapItem: unwrapItem,
    filterAndSortJobs: filterAndSortJobs,
    computeKanbanTransition: computeKanbanTransition,
    parseJobsImportInput: parseJobsImportInput,
    parseMarkdownKits: parseMarkdownKits,
    fillPlaceholders: fillPlaceholders,
    shouldAutoSyncSources: shouldAutoSyncSources
  };

  var state = {
    jobs: [],
    stats: null,
    kits: [],
    sources: [],
    activeTab: "jobs",
    viewMode: "cards",
    refreshing: false,
    lastRefreshedAt: 0,
    activeQuickFilter: "all",
    activeKpiFilter: "",
    auth: { authenticated: false, authRequired: false, needsSetup: false, email: "" },
    health: { ok: false, version: "" },
    kitVars: { company: "", role: "", location: "", manager: "", notice: "", salary: "" }
  };

  var modules = {};

  function registerModule(name, mod) {
    modules[name] = mod;
  }

  function showToast(msg) {
    var toastEl = document.getElementById("toast");
    if (!toastEl) return;
    toastEl.textContent = msg;
    toastEl.classList.add("show");
    clearTimeout(showToast._timer);
    showToast._timer = setTimeout(function () {
      toastEl.classList.remove("show");
    }, 2400);
  }

  function copyText(text) {
    if (typeof navigator !== "undefined" && navigator.clipboard && navigator.clipboard.writeText) {
      navigator.clipboard.writeText(text).then(
        function () { showToast("Đã sao chép vào bộ nhớ tạm"); },
        function () { fallbackCopy(text); }
      );
      return;
    }
    fallbackCopy(text);
  }

  function fallbackCopy(text) {
    if (typeof document === "undefined") return;
    var ta = document.createElement("textarea");
    ta.value = text;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try {
      document.execCommand("copy");
      showToast("Đã sao chép vào bộ nhớ tạm");
    } catch (_) {
      showToast("Không sao chép được — vui lòng copy thủ công");
    }
    document.body.removeChild(ta);
  }

  function apiRequest(method, path, body) {
    var opts = {
      method: method,
      credentials: "same-origin",
      headers: { Accept: "application/json" }
    };
    if (body !== undefined) {
      opts.headers["Content-Type"] = "application/json";
      opts.body = JSON.stringify(body);
    }
    return fetch(path, opts).then(function (res) {
      return res.text().then(function (txt) {
        var data = null;
        try { data = txt ? JSON.parse(txt) : null; } catch (_) { data = { raw: txt }; }
        if (!res.ok) {
          var err = new Error((data && (data.error || data.message)) || ("HTTP " + res.status));
          err.status = res.status;
          err.data = data;
          if (res.status === 401 && path.indexOf("/api/v1/auth/") !== 0) {
            state.auth.authenticated = false;
            state.auth.authRequired = true;
            renderAuthGate();
          }
          throw err;
        }
        return data;
      });
    });
  }

  var api = {
    getHealth: function () { return apiRequest("GET", "/api/v1/health"); },
    getAuthMe: function () { return apiRequest("GET", "/api/v1/auth/me"); },
    postAuthSetup: function (email, password) { return apiRequest("POST", "/api/v1/auth/setup", { email: email, password: password }); },
    postAuthLogin: function (email, password) { return apiRequest("POST", "/api/v1/auth/login", { email: email, password: password }); },
    postAuthLogout: function () { return apiRequest("POST", "/api/v1/auth/logout"); },
    getStats: function () { return apiRequest("GET", "/api/v1/stats"); },
    listJobs: function () { return apiRequest("GET", "/api/v1/jobs"); },
    createJob: function (payload) { return apiRequest("POST", "/api/v1/jobs", payload); },
    patchJob: function (id, patch) { return apiRequest("PATCH", "/api/v1/jobs/" + encodeURIComponent(id), patch); },
    deleteJob: function (id) { return apiRequest("DELETE", "/api/v1/jobs/" + encodeURIComponent(id)); },
    importJobs: function (payload) { return apiRequest("POST", "/api/v1/jobs/import", payload); },
    exportJobs: function () { return apiRequest("GET", "/api/v1/jobs/export"); },
    checkJobLink: function (id) { return apiRequest("POST", "/api/v1/jobs/" + encodeURIComponent(id) + "/check"); },
    checkAllJobs: function () { return apiRequest("POST", "/api/v1/jobs/check-all"); },
    listKits: function () { return apiRequest("GET", "/api/v1/kits"); },
    createKit: function (payload) { return apiRequest("POST", "/api/v1/kits", payload); },
    patchKit: function (id, patch) { return apiRequest("PATCH", "/api/v1/kits/" + encodeURIComponent(id), patch); },
    deleteKit: function (id) { return apiRequest("DELETE", "/api/v1/kits/" + encodeURIComponent(id)); },
    importKitsMarkdown: function (payload) { return apiRequest("POST", "/api/v1/kits/import-markdown", payload); },
    listSources: function () { return apiRequest("GET", "/api/v1/sources"); },
    createSource: function (payload) { return apiRequest("POST", "/api/v1/sources", payload); },
    patchSource: function (id, patch) { return apiRequest("PATCH", "/api/v1/sources/" + encodeURIComponent(id), patch); },
    deleteSource: function (id) { return apiRequest("DELETE", "/api/v1/sources/" + encodeURIComponent(id)); },
    syncSource: function (id) { return apiRequest("POST", "/api/v1/sources/" + encodeURIComponent(id) + "/sync"); },
    syncAllSources: function () { return apiRequest("POST", "/api/v1/sources/sync-all"); }
  };

  function byId(id) {
    return typeof document !== "undefined" ? document.getElementById(id) : null;
  }

  function applyTheme(theme) {
    var next = theme === "dark" ? "dark" : "light";
    document.documentElement.setAttribute("data-theme", next);
    var btn = byId("btnThemeToggle");
    if (btn) btn.textContent = next === "dark" ? "Chế độ Sáng" : "Chế độ Tối";
    try { localStorage.setItem(STORAGE_THEME, next); } catch (_) {}
  }

  function renderAuthGate() {
    var gate = byId("authGate");
    var title = byId("authTitle");
    var subtitle = byId("authSubtitle");
    var confirmWrap = byId("authConfirmWrap");
    var submitBtn = byId("authSubmitBtn");
    var userPill = byId("authUserPill");
    var logoutBtn = byId("btnLogout");
    var errEl = byId("authError");
    if (!gate) return;

    if (errEl) {
      errEl.textContent = "";
      errEl.classList.add("hidden");
    }

    var locked = Boolean(state.auth.authRequired && !state.auth.authenticated);
    gate.classList.toggle("hidden", !locked);

    if (state.auth.needsSetup) {
      if (title) title.textContent = "Thiết lập tài khoản Job Compass";
      if (subtitle) subtitle.textContent = "Tạo tài khoản quản trị lần đầu để bảo vệ dữ liệu cá nhân";
      if (confirmWrap) confirmWrap.classList.remove("hidden");
      if (submitBtn) submitBtn.textContent = "Tạo tài khoản & Bắt đầu";
    } else {
      if (title) title.textContent = "Đăng nhập Job Compass";
      if (subtitle) subtitle.textContent = "Nhập email và mật khẩu để mở khóa không gian làm việc";
      if (confirmWrap) confirmWrap.classList.add("hidden");
      if (submitBtn) submitBtn.textContent = "Đăng nhập";
    }

    if (userPill) {
      var showUser = Boolean(state.auth.authenticated && state.auth.email);
      userPill.classList.toggle("hidden", !showUser);
      if (showUser) userPill.textContent = state.auth.email;
    }
    if (logoutBtn) {
      logoutBtn.classList.toggle("hidden", !(state.auth.authenticated && state.auth.authRequired));
    }
  }

  function renderHealthBadge(ok, label) {
    var el = byId("healthBadge");
    if (!el) return;
    el.className = "status-pill " + (ok ? "ok" : "warn");
    el.textContent = label || (ok ? "API Online" : "Offline / Local");
  }

  function renderKpis() {
    var stats = state.stats;
    var jobs = state.jobs;
    var total = stats && stats.total != null ? stats.total : jobs.length;
    var high = jobs.filter(function (j) { return j.matchScore >= 8.5; }).length;
    var byStatus = (stats && stats.byStatus) || {};
    var byHealth = (stats && stats.byHealth) || {};

    var shortlistCount = (byStatus.saved != null || byStatus.shortlist != null)
      ? (Number(byStatus.saved || 0) + Number(byStatus.shortlist || 0))
      : jobs.filter(function (j) { return j.status === "saved" || j.status === "shortlist"; }).length;
    var appliedCount = byStatus.applied != null
      ? Number(byStatus.applied)
      : jobs.filter(function (j) { return j.status === "applied"; }).length;
    var interviewCount = (byStatus.interview != null || byStatus.offer != null)
      ? (Number(byStatus.interview || 0) + Number(byStatus.offer || 0))
      : jobs.filter(function (j) { return j.status === "interview" || j.status === "offer"; }).length;
    var openCount = byHealth.open != null
      ? Number(byHealth.open)
      : jobs.filter(function (j) { return j.healthStatus === "open"; }).length;

    if (byId("tabJobCount")) byId("tabJobCount").textContent = String(jobs.length);
    if (byId("tabKanbanCount")) byId("tabKanbanCount").textContent = String(jobs.filter(function (j) { return j.status !== "archived"; }).length);
    if (byId("tabKitCount")) byId("tabKitCount").textContent = String(state.kits.length);
    if (byId("tabSourceCount")) byId("tabSourceCount").textContent = String(state.sources.length);

    if (byId("kpiTotal")) byId("kpiTotal").textContent = String(total);
    if (byId("kpiHigh")) byId("kpiHigh").textContent = stats && stats.avgScore != null ? (Number(stats.avgScore).toFixed(1) + " / " + high) : String(high);
    if (byId("kpiShortlist")) byId("kpiShortlist").textContent = String(shortlistCount);
    if (byId("kpiApplied")) byId("kpiApplied").textContent = String(appliedCount);
    if (byId("kpiInterview")) byId("kpiInterview").textContent = String(interviewCount);
    if (byId("kpiOpen")) byId("kpiOpen").textContent = String(openCount);
  }

  function populateSelectOptions(selectEl, values, defaultLabel, formatter) {
    if (!selectEl) return;
    var prev = selectEl.value;
    var uniq = Array.from(new Set(values.filter(Boolean))).sort();
    selectEl.innerHTML = "";
    var optAll = document.createElement("option");
    optAll.value = "ALL";
    optAll.textContent = defaultLabel;
    selectEl.appendChild(optAll);
    uniq.forEach(function (val) {
      var opt = document.createElement("option");
      opt.value = val;
      opt.textContent = formatter ? formatter(val) : val;
      selectEl.appendChild(opt);
    });
    if (uniq.indexOf(prev) >= 0) selectEl.value = prev;
  }

  function refreshJobFilterOptions() {
    populateSelectOptions(
      byId("filterCountry"),
      state.jobs.map(function (j) { return j.country; }),
      "Tất cả quốc gia",
      function (code) {
        var meta = countryMeta(code);
        return meta.flag + " " + meta.code + " — " + meta.label;
      }
    );
    populateSelectOptions(
      byId("filterVisa"),
      state.jobs.map(function (j) { return j.visaSignal; }),
      "Tất cả Visa"
    );
  }

  function getCurrentFilters() {
    return {
      search: byId("filterSearch") ? byId("filterSearch").value : "",
      country: byId("filterCountry") ? byId("filterCountry").value : "ALL",
      workMode: byId("filterWorkMode") ? byId("filterWorkMode").value : "ALL",
      track: byId("filterTrack") ? byId("filterTrack").value : "ALL",
      status: byId("filterStatus") ? byId("filterStatus").value : "ALL",
      visa: byId("filterVisa") ? byId("filterVisa").value : "ALL",
      healthStatus: byId("filterHealth") ? byId("filterHealth").value : "ALL",
      minScore: byId("filterScore") ? Number(byId("filterScore").value) : 0,
      sortBy: byId("sortBy") ? byId("sortBy").value : "score-desc"
    };
  }

  function scoreClass(score) {
    if (score >= 8.5) return "score-badge high";
    if (score >= 7) return "score-badge mid";
    return "score-badge low";
  }

  function healthBadgeHtml(j) {
    var hs = normalizeHealthStatus(j.healthStatus);
    var cls = hs === "open" ? "badge-health-open" : (hs === "closed" ? "badge-health-closed" : "badge-health-unverified");
    var codeStr = j.healthHttpCode ? (" (" + j.healthHttpCode + ")") : "";
    return '<span class="badge ' + cls + '">' + escapeHtml((HEALTH_LABELS[hs] || hs) + codeStr) + "</span>";
  }

  function workModeBadgeHtml(mode) {
    var norm = normalizeWorkMode(mode);
    var cls = norm === "remote" ? "badge-mode-remote" : (norm === "hybrid" ? "badge-mode-hybrid" : "");
    return '<span class="badge ' + cls + '">' + escapeHtml(WORK_MODE_LABELS[norm] || norm) + "</span>";
  }

  function renderJobStatusOptions(current) {
    return ALL_STATUSES.map(function (st) {
      return '<option value="' + escapeHtml(st) + '"' + (st === current ? " selected" : "") + ">" + escapeHtml(STATUS_LABELS[st] || st) + "</option>";
    }).join("");
  }

  function countActiveAdvancedFilters() {
    var count = 0;
    if (byId("filterCountry") && byId("filterCountry").value !== "ALL") count += 1;
    if (byId("filterWorkMode") && byId("filterWorkMode").value !== "ALL") count += 1;
    if (byId("filterTrack") && byId("filterTrack").value !== "ALL") count += 1;
    if (byId("filterStatus") && byId("filterStatus").value !== "ALL") count += 1;
    if (byId("filterVisa") && byId("filterVisa").value !== "ALL") count += 1;
    if (byId("filterHealth") && byId("filterHealth").value !== "ALL") count += 1;
    if (byId("filterScore") && (Number(byId("filterScore").value) || 0) > 0) count += 1;
    if (byId("sortBy") && byId("sortBy").value !== "score-desc") count += 1;
    return count;
  }

  function syncFilterIndicators() {
    var f = getCurrentFilters();
    var advCount = countActiveAdvancedFilters();
    var badge = byId("advancedFilterCount");
    if (badge) {
      badge.textContent = String(advCount);
      badge.classList.toggle("hidden", advCount === 0);
    }

    var activeQuick = "all";
    if (f.workMode === "remote" && f.status === "ALL" && f.minScore === 0 && f.healthStatus === "ALL") {
      activeQuick = "remote";
    } else if (f.minScore >= 8.5 && f.status === "ALL" && f.workMode === "ALL") {
      activeQuick = "high";
    } else if (f.status === "shortlist") {
      activeQuick = "shortlist";
    } else if (f.status === "applied") {
      activeQuick = "applied";
    } else if (advCount > 0) {
      activeQuick = "";
    }
    state.activeQuickFilter = activeQuick;
    document.querySelectorAll("#quickFilterBar [data-quick-filter]").forEach(function (btn) {
      btn.classList.toggle("active", btn.getAttribute("data-quick-filter") === activeQuick);
    });

    var activeKpi = "";
    if (f.minScore >= 8.5 && f.status === "ALL" && f.healthStatus === "ALL") activeKpi = "high";
    else if (f.status === "shortlist") activeKpi = "shortlist";
    else if (f.status === "applied") activeKpi = "applied";
    else if (f.status === "interview") activeKpi = "interview";
    else if (f.healthStatus === "open") activeKpi = "open";
    else if (advCount === 0 && !f.search) activeKpi = "all";
    state.activeKpiFilter = activeKpi;
    document.querySelectorAll("#kpiGrid [data-kpi-filter]").forEach(function (card) {
      card.classList.toggle("active", card.getAttribute("data-kpi-filter") === activeKpi);
    });
  }

  function resetAllJobFilters() {
    if (byId("filterSearch")) byId("filterSearch").value = "";
    ["filterCountry", "filterWorkMode", "filterTrack", "filterStatus", "filterVisa", "filterHealth"].forEach(function (id) {
      if (byId(id)) byId(id).value = "ALL";
    });
    if (byId("filterScore")) byId("filterScore").value = "0";
    if (byId("filterScoreVal")) byId("filterScoreVal").textContent = "Tất cả";
    if (byId("sortBy")) byId("sortBy").value = "score-desc";
  }

  function renderJobs() {
    renderKpis();
    syncFilterIndicators();
    var container = byId("jobsContainer");
    var emptyEl = byId("jobsEmptyState");
    var summaryEl = byId("resultsSummary");
    if (!container || !emptyEl) return;

    var items = filterAndSortJobs(state.jobs, getCurrentFilters());
    if (summaryEl) {
      summaryEl.textContent = "Đang hiển thị " + items.length + " / " + state.jobs.length + " việc làm";
    }

    if (state.jobs.length === 0) {
      container.innerHTML = "";
      emptyEl.classList.remove("hidden");
      emptyEl.innerHTML =
        '<div class="empty-icon" aria-hidden="true">' +
          '<svg width="24" height="24" viewBox="0 0 24 24" fill="none" stroke="currentColor" stroke-width="2" stroke-linecap="round" stroke-linejoin="round"><circle cx="12" cy="12" r="9"/><polygon points="16.24 7.76 14.12 14.12 7.76 16.24 9.88 9.88 16.24 7.76"/></svg>' +
        "</div>" +
        "<h3>Chưa có việc làm nào</h3>" +
        "<p>Bấm <strong>Tải việc làm ngay</strong> để lấy các vị trí tuyển dụng mới nhất từ các nguồn tự động đã cấu hình sẵn, hoặc thêm tin thủ công.</p>" +
        '<div class="empty-actions">' +
          '<button class="btn btn-primary" type="button" data-empty-action="refresh-jobs">Tải việc làm ngay</button>' +
          '<button class="btn" type="button" data-empty-action="add-job">+ Thêm việc làm</button>' +
          '<button class="btn" type="button" data-empty-action="open-sources">Nguồn tự động</button>' +
        "</div>";
      return;
    }

    if (items.length === 0) {
      container.innerHTML = "";
      emptyEl.classList.remove("hidden");
      emptyEl.innerHTML =
        "<h3>Không có việc làm khớp bộ lọc hiện tại</h3>" +
        "<p>Thử giảm điểm tối thiểu hoặc bấm <strong>Xóa bộ lọc</strong>.</p>";
      return;
    }

    emptyEl.classList.add("hidden");
    if (state.viewMode === "table") {
      renderJobsTable(container, items);
      return;
    }

    container.className = "jobs-grid";
    container.innerHTML = items.map(function (j) {
      var cm = countryMeta(j.country);
      var url = safeHttpUrl(j.url);
      var salaryText = j.salary ? (j.salary + (j.currency ? (" " + j.currency) : "")) : "";
      var stackHtml = j.stackMatched.map(function (s) {
        return '<span class="stack-chip">' + escapeHtml(s) + "</span>";
      }).join("");
      return (
        '<article class="job-card" data-job-id="' + escapeHtml(j.id) + '">' +
          '<div class="job-card-head">' +
            "<div>" +
              '<h3 class="job-title">' + escapeHtml(j.title) + "</h3>" +
              '<div class="job-company">' + escapeHtml(j.company) + (j.location ? (" &middot; " + escapeHtml(j.location)) : "") + "</div>" +
            "</div>" +
            '<span class="' + scoreClass(j.matchScore) + '">' + escapeHtml(j.matchScore) + "/10</span>" +
          "</div>" +
          '<div class="badges">' +
            (j.isNew ? '<span class="badge badge-new">Mới</span>' : "") +
            '<span class="badge badge-country">' + escapeHtml(cm.flag + " " + cm.code) + "</span>" +
            workModeBadgeHtml(j.workMode) +
            '<span class="badge badge-track">' + escapeHtml(TRACK_LABELS[j.track] || j.track) + "</span>" +
            healthBadgeHtml(j) +
            '<span class="badge">' + escapeHtml(j.visaSignal) + "</span>" +
            (salaryText ? '<span class="badge">' + escapeHtml(salaryText) + "</span>" : "") +
            '<span class="badge">' + escapeHtml(j.source) + "</span>" +
          "</div>" +
          (stackHtml ? '<div class="stack-list">' + stackHtml + "</div>" : "") +
          (j.whyFit ? '<p class="why-fit">' + escapeHtml(j.whyFit) + "</p>" : "") +
          '<div class="job-meta-line">' +
            "<span>Cập nhật: " + escapeHtml(j.verifiedDate || j.updatedAt || "N/A") + "</span>" +
            (j.lastCheckedAt ? "<span>Check link: " + escapeHtml(j.lastCheckedAt) + "</span>" : "") +
          "</div>" +
          '<input class="notes-input" type="text" data-job-note="' + escapeHtml(j.id) + '" value="' + escapeHtml(j.notes) + '" placeholder="Ghi chú cá nhân (recruiter, follow-up)...">' +
          '<div class="job-controls">' +
            '<select class="status-select" data-job-status="' + escapeHtml(j.id) + '" aria-label="Trạng thái pipeline">' + renderJobStatusOptions(j.status) + "</select>" +
            '<button class="btn btn-indigo btn-xs" type="button" data-action="draft-job" data-job-id="' + escapeHtml(j.id) + '">Thư mẫu</button>' +
            '<button class="btn btn-xs" type="button" data-action="check-job" data-job-id="' + escapeHtml(j.id) + '">Check Link</button>' +
            '<button class="btn btn-xs" type="button" data-action="edit-job" data-job-id="' + escapeHtml(j.id) + '">Sửa</button>' +
            '<button class="btn btn-danger btn-xs" type="button" data-action="delete-job" data-job-id="' + escapeHtml(j.id) + '">Xóa</button>' +
            (url ? '<a class="btn btn-primary btn-xs" href="' + escapeHtml(url) + '" target="_blank" rel="noopener noreferrer">Mở tin &#8599;</a>' : "") +
          "</div>" +
        "</article>"
      );
    }).join("");
  }

  function renderJobsTable(container, items) {
    container.className = "table-wrap";
    var rows = items.map(function (j) {
      var cm = countryMeta(j.country);
      var url = safeHttpUrl(j.url);
      return (
        '<tr data-job-id="' + escapeHtml(j.id) + '">' +
          "<td><strong>" + escapeHtml(j.title) + "</strong><br><small>" + escapeHtml(j.company) + "</small></td>" +
          "<td>" + escapeHtml(cm.flag + " " + cm.code) + (j.location ? ("<br><small>" + escapeHtml(j.location) + "</small>") : "") + "</td>" +
          "<td>" + workModeBadgeHtml(j.workMode) + "</td>" +
          "<td>" + escapeHtml(TRACK_LABELS[j.track] || j.track) + "</td>" +
          '<td><span class="' + scoreClass(j.matchScore) + '">' + escapeHtml(j.matchScore) + "</span></td>" +
          "<td>" + healthBadgeHtml(j) + "</td>" +
          '<td><select class="status-select" data-job-status="' + escapeHtml(j.id) + '" aria-label="Trạng thái">' + renderJobStatusOptions(j.status) + "</select></td>" +
          "<td>" +
            '<div class="toolbar-group">' +
              '<button class="btn btn-indigo btn-xs" type="button" data-action="draft-job" data-job-id="' + escapeHtml(j.id) + '">Thư</button>' +
              '<button class="btn btn-xs" type="button" data-action="check-job" data-job-id="' + escapeHtml(j.id) + '">Check</button>' +
              '<button class="btn btn-xs" type="button" data-action="edit-job" data-job-id="' + escapeHtml(j.id) + '">Sửa</button>' +
              '<button class="btn btn-danger btn-xs" type="button" data-action="delete-job" data-job-id="' + escapeHtml(j.id) + '">Xóa</button>' +
              (url ? '<a class="btn btn-primary btn-xs" href="' + escapeHtml(url) + '" target="_blank" rel="noopener noreferrer">&#8599;</a>' : "") +
            "</div>" +
          "</td>" +
        "</tr>"
      );
    }).join("");

    container.innerHTML =
      '<table class="jobs-table">' +
        "<thead><tr>" +
          "<th>Vị trí / Công ty</th><th>Quốc gia</th><th>Hình thức</th><th>Track</th><th>Điểm</th><th>Link</th><th>Pipeline</th><th>Thao tác</th>" +
        "</tr></thead>" +
        "<tbody>" + rows + "</tbody>" +
      "</table>";
  }

  function switchTab(tabName) {
    state.activeTab = tabName;
    document.querySelectorAll(".tab-btn").forEach(function (btn) {
      btn.classList.toggle("active", btn.getAttribute("data-tab") === tabName);
    });
    if (byId("workspaceTitle")) {
      byId("workspaceTitle").textContent = TAB_TITLES[tabName] || "Job Compass";
    }
    if (byId("viewJobs")) byId("viewJobs").classList.toggle("hidden", tabName !== "jobs");
    if (byId("viewKanban")) byId("viewKanban").classList.toggle("hidden", tabName !== "kanban");
    if (byId("viewKits")) byId("viewKits").classList.toggle("hidden", tabName !== "kits");
    if (byId("viewSources")) byId("viewSources").classList.toggle("hidden", tabName !== "sources");

    if (tabName === "kanban" && modules.kanban) modules.kanban.render();
    if (tabName === "kits" && modules.kits) modules.kits.render();
    if (tabName === "sources" && modules.sources) modules.sources.render();
  }

  function openJobModal(job) {
    var backdrop = byId("jobModalBackdrop");
    if (!backdrop) return;
    byId("jobFormError").classList.add("hidden");
    byId("jobModalTitle").textContent = job ? "Chỉnh sửa việc làm" : "Thêm việc làm mới";
    byId("jobFormId").value = job ? job.id : "";
    byId("jobTitle").value = job ? job.title : "";
    byId("jobCompany").value = job ? job.company : "";
    byId("jobCountry").value = job ? job.country : "REMOTE";
    byId("jobLocation").value = job ? job.location : "";
    byId("jobWorkMode").value = job ? job.workMode : "remote";
    byId("jobTrack").value = job ? job.track : "fullstack";
    byId("jobStatus").value = job ? job.status : "saved";
    byId("jobScore").value = job ? String(job.matchScore) : "8";
    byId("jobVisa").value = job ? job.visaSignal : "Check Visa";
    byId("jobSalary").value = job ? job.salary : "";
    byId("jobCurrency").value = job ? job.currency : "";
    byId("jobSource").value = job ? job.source : "manual";
    byId("jobUrl").value = job ? job.url : "";
    byId("jobStack").value = job ? job.stackMatched.join(", ") : "";
    byId("jobWhyFit").value = job ? job.whyFit : "";
    byId("jobNotes").value = job ? job.notes : "";
    backdrop.classList.remove("hidden");
  }

  function closeJobModal() {
    if (byId("jobModalBackdrop")) byId("jobModalBackdrop").classList.add("hidden");
  }

  function openDrawer(prefillJob) {
    var backdrop = byId("drawerBackdrop");
    if (!backdrop) return;
    if (prefillJob) {
      byId("drawerCompany").value = prefillJob.company || "";
      byId("drawerRole").value = prefillJob.title || "";
      byId("drawerLocation").value = prefillJob.location || countryMeta(prefillJob.country).label;
    }
    populateDrawerKits(prefillJob ? prefillJob.track : "");
    renderDrawerContent();
    backdrop.classList.remove("hidden");
    backdrop.setAttribute("aria-hidden", "false");
  }

  function closeDrawer() {
    var backdrop = byId("drawerBackdrop");
    if (!backdrop) return;
    backdrop.classList.add("hidden");
    backdrop.setAttribute("aria-hidden", "true");
  }

  function populateDrawerKits(preferredTrack) {
    var selectEl = byId("drawerKitSelect");
    if (!selectEl) return;
    var templates = state.kits.filter(function (k) { return k.kind !== "screening_qa"; });
    selectEl.innerHTML = "";
    if (templates.length === 0) {
      var opt = document.createElement("option");
      opt.value = "";
      opt.textContent = "Chưa có CV / Cover Letter trong Application Kit";
      selectEl.appendChild(opt);
      return;
    }
    var matchId = "";
    templates.forEach(function (k) {
      var opt = document.createElement("option");
      opt.value = k.id;
      opt.textContent = "[" + (k.market || "GLOBAL") + "] " + k.title;
      selectEl.appendChild(opt);
      if (!matchId && preferredTrack && String(k.track || "").toLowerCase() === preferredTrack) {
        matchId = k.id;
      }
    });
    if (matchId) selectEl.value = matchId;
  }

  function renderDrawerContent() {
    var selectEl = byId("drawerKitSelect");
    var titleEl = byId("drawerPreviewTitle");
    var bodyEl = byId("drawerPreviewBody");
    var screenEl = byId("drawerScreeningList");
    var vars = {
      company: byId("drawerCompany") ? byId("drawerCompany").value : "",
      role: byId("drawerRole") ? byId("drawerRole").value : "",
      location: byId("drawerLocation") ? byId("drawerLocation").value : "",
      manager: byId("drawerManager") ? byId("drawerManager").value : "",
      notice: state.kitVars.notice,
      salary: state.kitVars.salary
    };

    var selected = selectEl ? state.kits.find(function (k) { return String(k.id) === String(selectEl.value); }) : null;
    if (titleEl && bodyEl) {
      if (selected) {
        titleEl.textContent = selected.title;
        bodyEl.textContent = fillPlaceholders(selected.content, vars);
      } else {
        titleEl.textContent = "Chưa có tài liệu";
        bodyEl.textContent = "Hãy thêm CV hoặc Cover Letter trong tab Bộ hồ sơ ứng tuyển.";
      }
    }

    if (screenEl) {
      var qaItems = state.kits.filter(function (k) { return k.kind === "screening_qa"; });
      screenEl.innerHTML = qaItems.map(function (item) {
        var filled = fillPlaceholders(item.content, vars);
        return (
          '<div class="panel-card">' +
            '<div class="panel-head">' +
              "<h3>" + escapeHtml(item.title) + "</h3>" +
              '<button class="btn btn-primary btn-xs" type="button" data-drawer-copy-id="' + escapeHtml(item.id) + '">Sao chép</button>' +
            "</div>" +
            '<pre class="pack-pre">' + escapeHtml(filled) + "</pre>" +
          "</div>"
        );
      }).join("");
    }
  }

  var confirmResolve = null;
  function confirmAction(message, title) {
    var backdrop = byId("confirmBackdrop");
    if (!backdrop) return Promise.resolve(false);
    byId("confirmTitle").textContent = title || "Xác nhận";
    byId("confirmMessage").textContent = message;
    backdrop.classList.remove("hidden");
    return new Promise(function (resolve) {
      confirmResolve = resolve;
    });
  }

  function finishConfirm(result) {
    var backdrop = byId("confirmBackdrop");
    if (backdrop) backdrop.classList.add("hidden");
    if (confirmResolve) {
      var fn = confirmResolve;
      confirmResolve = null;
      fn(result);
    }
  }

  function formatClockTime(ts) {
    var d = new Date(ts || Date.now());
    var hh = String(d.getHours()).padStart(2, "0");
    var mm = String(d.getMinutes()).padStart(2, "0");
    return hh + ":" + mm;
  }

  function readLastAutoSyncMs() {
    try {
      return Number(localStorage.getItem(STORAGE_LAST_AUTO_SYNC)) || 0;
    } catch (_) {
      return 0;
    }
  }

  function writeLastAutoSyncMs(ts) {
    try {
      localStorage.setItem(STORAGE_LAST_AUTO_SYNC, String(ts));
    } catch (_) {}
  }

  function setRefreshUiState(busy, label) {
    var btn = byId("btnManualRefresh");
    if (btn) {
      btn.disabled = Boolean(busy);
      btn.classList.toggle("is-spinning", Boolean(busy));
    }
    var txt = byId("lastRefreshedText");
    if (txt && label) {
      txt.textContent = label;
    }
  }

  function refreshData() {
    return Promise.all([
      api.listJobs().then(function (p) { state.jobs = unwrapItems(p).map(normalizeJob); }),
      api.getStats().then(function (s) { state.stats = s; }).catch(function () { state.stats = null; }),
      api.listKits().then(function (p) { state.kits = unwrapItems(p); }),
      api.listSources().then(function (p) { state.sources = unwrapItems(p); })
    ]).then(function () {
      state.lastRefreshedAt = Date.now();
      refreshJobFilterOptions();
      renderAll();
    });
  }

  function runRefreshCycle(opts) {
    var options = opts || {};
    var forceSync = Boolean(options.forceSync);
    var silent = Boolean(options.silent);
    if (state.refreshing) return Promise.resolve();
    state.refreshing = true;
    setRefreshUiState(true, "Đang làm mới dữ liệu...");

    var prevJobCount = state.jobs.length;
    return refreshData()
      .then(function () {
        var now = Date.now();
        var hasEnabledSources = state.sources.some(function (s) { return Boolean(s && s.enabled); });
        var needSync = (state.jobs.length === 0 && hasEnabledSources)
          || (forceSync ? hasEnabledSources : shouldAutoSyncSources(state.sources, readLastAutoSyncMs(), now, AUTO_SYNC_COOLDOWN_MS));

        if (!needSync) {
          setRefreshUiState(false, "Cập nhật lúc " + formatClockTime(state.lastRefreshedAt));
          if (!silent) {
            showToast(forceSync && !hasEnabledSources
              ? "Chưa có nguồn tự động đang bật — vào mục Nguồn & Link Health để bật."
              : "Đã làm mới dữ liệu");
          }
          return null;
        }

        setRefreshUiState(true, "Đang đồng bộ nguồn ATS...");
        return api.syncAllSources()
          .then(function (syncPayload) {
            writeLastAutoSyncMs(Date.now());
            var results = (syncPayload && Array.isArray(syncPayload.results)) ? syncPayload.results : [];
            var okCount = 0;
            var totalAdded = 0;
            results.forEach(function (r) {
              if (r && r.status === "ok") okCount++;
              if (r && Number(r.added) > 0) totalAdded += Number(r.added);
            });
            return refreshData().then(function () {
              return { okCount: okCount, totalSources: results.length, totalAdded: totalAdded };
            });
          })
          .then(function (summary) {
            var added = summary ? Math.max(summary.totalAdded, state.jobs.length - prevJobCount) : (state.jobs.length - prevJobCount);
            setRefreshUiState(false, "Đã đồng bộ lúc " + formatClockTime(state.lastRefreshedAt));
            if (!silent) {
              if (added > 0) {
                showToast("Đã đồng bộ " + (summary ? summary.okCount : 0) + " nguồn — " + added + " việc làm mới");
              } else {
                showToast("Dữ liệu đã mới nhất (" + (summary ? summary.okCount : 0) + " nguồn, " + state.jobs.length + " việc làm)");
              }
            } else if (added > 0) {
              showToast("Tự động cập nhật +" + added + " việc làm mới");
            }
          })
          .catch(function (syncErr) {
            setRefreshUiState(false, "Cập nhật lúc " + formatClockTime(state.lastRefreshedAt) + " · lỗi đồng bộ nguồn");
            if (!silent) {
              showToast("Đồng bộ nguồn lỗi: " + (syncErr ? syncErr.message : "unknown"));
            }
          });
      })
      .catch(function (err) {
        setRefreshUiState(false, "Không thể làm mới dữ liệu");
        if (!silent) showToast("Làm mới thất bại: " + (err ? err.message : "unknown"));
      })
      .finally(function () {
        state.refreshing = false;
        var btn = byId("btnManualRefresh");
        if (btn) {
          btn.disabled = false;
          btn.classList.remove("is-spinning");
        }
      });
  }

  function renderAll() {
    renderJobs();
    if (modules.kanban) modules.kanban.render();
    if (modules.kits) modules.kits.render();
    if (modules.sources) modules.sources.render();
  }

  function bootstrapSession() {
    api.getHealth()
      .then(function (h) {
        state.health = h || { ok: true };
        renderHealthBadge(true, "API Online" + (h && h.version ? " · " + h.version : ""));
      })
      .catch(function () {
        renderHealthBadge(false, "API Offline");
      });

    return api.getAuthMe()
      .then(function (me) {
        var m = me || {};
        state.auth = {
          authenticated: Boolean(m.authenticated),
          authRequired: Boolean(m.authRequired),
          needsSetup: Boolean(m.needsSetup),
          email: String(m.email || (m.user && m.user.email) || "")
        };
        renderAuthGate();
        if (!state.auth.authRequired || state.auth.authenticated) {
          return runRefreshCycle({ forceSync: false, silent: true });
        }
        return null;
      })
      .catch(function (err) {
        if (err && err.status === 401) {
          var d = err.data || {};
          state.auth = {
            authenticated: false,
            authRequired: true,
            needsSetup: Boolean(d.needsSetup),
            email: ""
          };
          renderAuthGate();
          return;
        }
        showToast("Không tải được trạng thái đăng nhập: " + (err ? err.message : "unknown"));
      });
  }

  function handleStatusChange(jobId, nextStatus) {
    var trans = computeKanbanTransition(state.jobs, jobId, nextStatus);
    if (!trans.valid) return Promise.resolve();
    var snapshot = state.jobs.slice();
    state.jobs = trans.updatedJobs;
    renderAll();
    return api.patchJob(jobId, { status: trans.nextStatus })
      .then(function (res) {
        var item = unwrapItem(res);
        if (item && item.id) {
          var idx = state.jobs.findIndex(function (j) { return j.id === item.id; });
          if (idx >= 0) state.jobs[idx] = normalizeJob(item, idx);
        }
        return api.getStats().then(function (s) { state.stats = s; }).catch(function () {});
      })
      .then(function () {
        renderAll();
        showToast("Đã chuyển sang " + (STATUS_LABELS[trans.nextStatus] || trans.nextStatus));
      })
      .catch(function (err) {
        state.jobs = snapshot;
        renderAll();
        showToast("Lỗi cập nhật trạng thái: " + err.message);
      });
  }

  function bindGlobalEvents() {
    if (typeof document === "undefined") return;

    if (byId("btnThemeToggle")) {
      byId("btnThemeToggle").addEventListener("click", function () {
        var cur = document.documentElement.getAttribute("data-theme");
        applyTheme(cur === "dark" ? "light" : "dark");
      });
    }

    document.querySelectorAll(".tab-btn").forEach(function (btn) {
      btn.addEventListener("click", function () {
        switchTab(btn.getAttribute("data-tab"));
      });
    });

    if (byId("authForm")) {
      byId("authForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var email = byId("authEmail").value.trim();
        var password = byId("authPassword").value;
        var confirmPw = byId("authPasswordConfirm").value;
        var errEl = byId("authError");
        errEl.classList.add("hidden");

        if (!email || !password) {
          errEl.textContent = "Vui lòng nhập đầy đủ email và mật khẩu.";
          errEl.classList.remove("hidden");
          return;
        }
        if (state.auth.needsSetup && password !== confirmPw) {
          errEl.textContent = "Mật khẩu xác nhận không khớp.";
          errEl.classList.remove("hidden");
          return;
        }
        var fn = state.auth.needsSetup ? api.postAuthSetup : api.postAuthLogin;
        fn(email, password)
          .then(function () { return bootstrapSession(); })
          .catch(function (err) {
            errEl.textContent = err.message || "Xác thực thất bại.";
            errEl.classList.remove("hidden");
          });
      });
    }

    if (byId("btnLogout")) {
      byId("btnLogout").addEventListener("click", function () {
        api.postAuthLogout()
          .then(function () {
            state.jobs = [];
            state.kits = [];
            state.sources = [];
            return bootstrapSession();
          })
          .catch(function (err) { showToast("Lỗi đăng xuất: " + err.message); });
      });
    }

    ["filterSearch", "filterCountry", "filterWorkMode", "filterTrack", "filterStatus", "filterVisa", "filterHealth", "sortBy"].forEach(function (id) {
      var node = byId(id);
      if (node) {
        node.addEventListener("input", renderJobs);
        node.addEventListener("change", renderJobs);
      }
    });

    if (byId("filterScore")) {
      byId("filterScore").addEventListener("input", function () {
        var v = Number(byId("filterScore").value) || 0;
        byId("filterScoreVal").textContent = v > 0 ? (v + "/10") : "Tất cả";
        renderJobs();
      });
    }

    if (byId("btnResetFilters")) {
      byId("btnResetFilters").addEventListener("click", function () {
        resetAllJobFilters();
        renderJobs();
      });
    }

    if (byId("btnManualRefresh")) {
      byId("btnManualRefresh").addEventListener("click", function () {
        runRefreshCycle({ forceSync: true, silent: false });
      });
    }

    if (byId("btnToggleAdvancedFilters")) {
      byId("btnToggleAdvancedFilters").addEventListener("click", function () {
        var panel = byId("advancedFiltersPanel");
        var btn = byId("btnToggleAdvancedFilters");
        if (!panel || !btn) return;
        var willOpen = panel.classList.contains("hidden");
        panel.classList.toggle("hidden", !willOpen);
        btn.setAttribute("aria-expanded", willOpen ? "true" : "false");
      });
    }

    if (byId("quickFilterBar")) {
      byId("quickFilterBar").addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-quick-filter]");
        if (!btn) return;
        var key = btn.getAttribute("data-quick-filter");
        var searchVal = byId("filterSearch") ? byId("filterSearch").value : "";
        resetAllJobFilters();
        if (byId("filterSearch")) byId("filterSearch").value = searchVal;
        if (key === "remote" && byId("filterWorkMode")) byId("filterWorkMode").value = "remote";
        if (key === "high" && byId("filterScore")) {
          byId("filterScore").value = "8.5";
          if (byId("filterScoreVal")) byId("filterScoreVal").textContent = "8.5/10";
        }
        if (key === "shortlist" && byId("filterStatus")) byId("filterStatus").value = "shortlist";
        if (key === "applied" && byId("filterStatus")) byId("filterStatus").value = "applied";
        renderJobs();
      });
    }

    if (byId("kpiGrid")) {
      byId("kpiGrid").addEventListener("click", function (ev) {
        var card = ev.target.closest("[data-kpi-filter]");
        if (!card) return;
        var key = card.getAttribute("data-kpi-filter");
        var toggleOff = state.activeKpiFilter === key && key !== "all";
        resetAllJobFilters();
        if (!toggleOff) {
          if (key === "high" && byId("filterScore")) {
            byId("filterScore").value = "8.5";
            if (byId("filterScoreVal")) byId("filterScoreVal").textContent = "8.5/10";
          } else if (key === "shortlist" && byId("filterStatus")) {
            byId("filterStatus").value = "shortlist";
          } else if (key === "applied" && byId("filterStatus")) {
            byId("filterStatus").value = "applied";
          } else if (key === "interview" && byId("filterStatus")) {
            byId("filterStatus").value = "interview";
          } else if (key === "open" && byId("filterHealth")) {
            byId("filterHealth").value = "open";
          }
        }
        renderJobs();
      });
    }

    if (byId("jobsEmptyState")) {
      byId("jobsEmptyState").addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-empty-action]");
        if (!btn) return;
        var action = btn.getAttribute("data-empty-action");
        if (action === "refresh-jobs") {
          runRefreshCycle({ forceSync: true, silent: false });
        } else if (action === "add-job") openJobModal(null);
        else if (action === "import-jobs" && byId("importExportBackdrop")) {
          if (byId("importJobsError")) byId("importJobsError").classList.add("hidden");
          byId("importExportBackdrop").classList.remove("hidden");
        } else if (action === "open-sources") {
          switchTab("sources");
        }
      });
    }

    document.addEventListener("visibilitychange", function () {
      if (document.visibilityState !== "visible") return;
      if (state.auth.authRequired && !state.auth.authenticated) return;
      if (Date.now() - (state.lastRefreshedAt || 0) >= 60000) {
        runRefreshCycle({ forceSync: false, silent: true });
      }
    });

    [byId("btnViewCards"), byId("btnViewTable")].forEach(function (btn) {
      if (!btn) return;
      btn.addEventListener("click", function () {
        state.viewMode = btn.getAttribute("data-view-mode") || "cards";
        try { localStorage.setItem(STORAGE_VIEW_MODE, state.viewMode); } catch (_) {}
        byId("btnViewCards").classList.toggle("active", state.viewMode === "cards");
        byId("btnViewTable").classList.toggle("active", state.viewMode === "table");
        renderJobs();
      });
    });

    if (byId("btnAddJob")) {
      byId("btnAddJob").addEventListener("click", function () { openJobModal(null); });
    }
    if (byId("btnCloseJobModal")) byId("btnCloseJobModal").addEventListener("click", closeJobModal);
    if (byId("btnCancelJobModal")) byId("btnCancelJobModal").addEventListener("click", closeJobModal);

    if (byId("jobForm")) {
      byId("jobForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var id = byId("jobFormId").value.trim();
        var errEl = byId("jobFormError");
        errEl.classList.add("hidden");

        var title = byId("jobTitle").value.trim();
        var company = byId("jobCompany").value.trim();
        var country = byId("jobCountry").value.trim().toUpperCase();
        if (!title || !company || !country) {
          errEl.textContent = "Vui lòng nhập Chức danh, Công ty và Mã quốc gia.";
          errEl.classList.remove("hidden");
          return;
        }
        var payload = {
          title: title,
          company: company,
          country: country,
          location: byId("jobLocation").value.trim(),
          workMode: byId("jobWorkMode").value,
          track: byId("jobTrack").value,
          status: byId("jobStatus").value,
          matchScore: Math.round(normalizeScore(byId("jobScore").value)),
          visaSignal: byId("jobVisa").value.trim() || "Check Visa",
          salary: byId("jobSalary").value.trim(),
          currency: byId("jobCurrency").value.trim().toUpperCase(),
          source: byId("jobSource").value.trim() || "manual",
          url: byId("jobUrl").value.trim(),
          stackMatched: normalizeStack(byId("jobStack").value),
          whyFit: byId("jobWhyFit").value.trim(),
          notes: byId("jobNotes").value.trim()
        };
        var req = id ? api.patchJob(id, payload) : api.createJob(payload);
        req.then(function () {
          closeJobModal();
          showToast(id ? "Đã cập nhật việc làm" : "Đã thêm việc làm mới");
          return refreshData();
        }).catch(function (err) {
          errEl.textContent = err.message || "Lưu việc làm thất bại.";
          errEl.classList.remove("hidden");
        });
      });
    }

    var jobsContainer = byId("jobsContainer");
    if (jobsContainer) {
      jobsContainer.addEventListener("change", function (ev) {
        var selectEl = ev.target.closest("[data-job-status]");
        if (selectEl) {
          handleStatusChange(selectEl.getAttribute("data-job-status"), selectEl.value);
          return;
        }
        var noteEl = ev.target.closest("[data-job-note]");
        if (noteEl) {
          var id = noteEl.getAttribute("data-job-note");
          var targetJob = state.jobs.find(function (j) { return j.id === id; });
          if (targetJob) targetJob.notes = noteEl.value;
          api.patchJob(id, { notes: noteEl.value })
            .then(function () { showToast("Đã lưu ghi chú"); })
            .catch(function (err) { showToast("Lỗi lưu ghi chú: " + err.message); });
        }
      });

      jobsContainer.addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-action]");
        if (!btn) return;
        var action = btn.getAttribute("data-action");
        var jobId = btn.getAttribute("data-job-id");
        var job = state.jobs.find(function (j) { return j.id === jobId; });
        if (!job) return;

        if (action === "draft-job") {
          openDrawer(job);
        } else if (action === "edit-job") {
          openJobModal(job);
        } else if (action === "check-job") {
          btn.disabled = true;
          api.checkJobLink(jobId)
            .then(function () {
              showToast("Đã kiểm tra link tuyển dụng");
              return refreshData();
            })
            .catch(function (err) { showToast("Check link thất bại: " + err.message); })
            .finally(function () { btn.disabled = false; });
        } else if (action === "delete-job") {
          confirmAction("Xóa việc làm \"" + job.title + "\" tại " + job.company + "?", "Xóa việc làm")
            .then(function (ok) {
              if (!ok) return;
              return api.deleteJob(jobId).then(function () {
                showToast("Đã xóa việc làm");
                return refreshData();
              });
            })
            .catch(function (err) { showToast("Xóa thất bại: " + err.message); });
        }
      });
    }

    if (byId("btnCheckAllJobs")) {
      byId("btnCheckAllJobs").addEventListener("click", runCheckAllLinks);
    }

    if (byId("btnOpenImportExport")) {
      byId("btnOpenImportExport").addEventListener("click", function () {
        byId("importJobsError").classList.add("hidden");
        byId("importExportBackdrop").classList.remove("hidden");
      });
    }
    if (byId("btnCloseImportExport")) byId("btnCloseImportExport").addEventListener("click", function () { byId("importExportBackdrop").classList.add("hidden"); });
    if (byId("btnCancelImportExport")) byId("btnCancelImportExport").addEventListener("click", function () { byId("importExportBackdrop").classList.add("hidden"); });

    if (byId("btnExportJobsServer")) {
      byId("btnExportJobsServer").addEventListener("click", function () {
        api.exportJobs()
          .then(function (data) {
            var blob = new Blob([JSON.stringify(data, null, 2)], { type: "application/json" });
            var url = URL.createObjectURL(blob);
            var a = document.createElement("a");
            a.href = url;
            a.download = "job-compass-backup.json";
            a.click();
            URL.revokeObjectURL(url);
            showToast("Đã tải bản sao lưu JSON");
          })
          .catch(function (err) { showToast("Export thất bại: " + err.message); });
      });
    }

    if (byId("importJobsFile")) {
      byId("importJobsFile").addEventListener("change", function (ev) {
        var file = ev.target.files && ev.target.files[0];
        if (!file) return;
        var reader = new FileReader();
        reader.onload = function () {
          byId("importJobsRaw").value = String(reader.result || "");
        };
        reader.readAsText(file);
      });
    }

    if (byId("importJobsForm")) {
      byId("importJobsForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var errEl = byId("importJobsError");
        errEl.classList.add("hidden");
        try {
          var parsed = parseJobsImportInput(byId("importJobsRaw").value);
          var defaultCountry = byId("importDefaultCountry").value.trim().toUpperCase() || "GLOBAL";
          var payload = parsed.mode === "rawJs"
            ? { rawJs: parsed.rawJs, defaultCountry: defaultCountry }
            : {
                jobs: parsed.jobs,
                defaultCountry: defaultCountry,
                statuses: parsed.statuses || undefined,
                notes: parsed.notes || undefined
              };
          api.importJobs(payload)
            .then(function (res) {
              byId("importExportBackdrop").classList.add("hidden");
              byId("importJobsRaw").value = "";
              if (byId("importJobsFile")) byId("importJobsFile").value = "";
              var detail = "";
              if (res && res.inserted != null) {
                detail = " (+" + res.inserted + " mới, " + (res.updated || 0) + " cập nhật)";
              } else if (res && res.imported != null) {
                detail = " (" + res.imported + ")";
              }
              showToast("Đã nhập dữ liệu thành công" + detail);
              return refreshData();
            })
            .catch(function (err) {
              errEl.textContent = err.message || "Nhập dữ liệu thất bại.";
              errEl.classList.remove("hidden");
            });
        } catch (parseErr) {
          errEl.textContent = parseErr.message;
          errEl.classList.remove("hidden");
        }
      });
    }

    if (byId("btnOpenDrawer")) byId("btnOpenDrawer").addEventListener("click", function () { openDrawer(null); });
    if (byId("btnCloseDrawer")) byId("btnCloseDrawer").addEventListener("click", closeDrawer);
    if (byId("drawerBackdrop")) {
      byId("drawerBackdrop").addEventListener("click", function (ev) {
        if (ev.target === byId("drawerBackdrop")) closeDrawer();
      });
    }
    ["drawerKitSelect", "drawerCompany", "drawerRole", "drawerLocation", "drawerManager"].forEach(function (id) {
      var node = byId(id);
      if (node) {
        node.addEventListener("input", renderDrawerContent);
        node.addEventListener("change", renderDrawerContent);
      }
    });
    if (byId("btnCopyDrawerBody")) {
      byId("btnCopyDrawerBody").addEventListener("click", function () {
        copyText(byId("drawerPreviewBody").textContent);
      });
    }
    if (byId("drawerScreeningList")) {
      byId("drawerScreeningList").addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-drawer-copy-id]");
        if (!btn) return;
        var card = btn.closest(".panel-card");
        var pre = card ? card.querySelector("pre") : null;
        if (pre) copyText(pre.textContent);
      });
    }

    if (byId("btnCloseConfirm")) byId("btnCloseConfirm").addEventListener("click", function () { finishConfirm(false); });
    if (byId("btnCancelConfirm")) byId("btnCancelConfirm").addEventListener("click", function () { finishConfirm(false); });
    if (byId("btnAcceptConfirm")) byId("btnAcceptConfirm").addEventListener("click", function () { finishConfirm(true); });

    document.addEventListener("keydown", function (ev) {
      if (ev.key === "Escape") {
        closeDrawer();
        closeJobModal();
        if (byId("importExportBackdrop")) byId("importExportBackdrop").classList.add("hidden");
        if (byId("kitModalBackdrop")) byId("kitModalBackdrop").classList.add("hidden");
        if (byId("kitImportMdBackdrop")) byId("kitImportMdBackdrop").classList.add("hidden");
        if (byId("sourceModalBackdrop")) byId("sourceModalBackdrop").classList.add("hidden");
        finishConfirm(false);
      }
    });
  }

  function runCheckAllLinks() {
    var btns = [byId("btnCheckAllJobs"), byId("btnCheckAllLinksSourceTab")].filter(Boolean);
    btns.forEach(function (b) { b.disabled = true; });
    showToast("Đang kiểm tra trạng thái tất cả link...");
    return api.checkAllJobs()
      .then(function () {
        showToast("Đã kiểm tra xong toàn bộ link");
        return refreshData();
      })
      .catch(function (err) {
        showToast("Check all thất bại: " + err.message);
      })
      .finally(function () {
        btns.forEach(function (b) { b.disabled = false; });
      });
  }

  function init() {
    if (typeof document === "undefined") return;
    var savedTheme = "light";
    var savedView = "cards";
    try {
      savedTheme = localStorage.getItem(STORAGE_THEME) || "light";
      savedView = localStorage.getItem(STORAGE_VIEW_MODE) || "cards";
    } catch (_) {}
    state.viewMode = savedView === "table" ? "table" : "cards";
    if (byId("btnViewCards")) byId("btnViewCards").classList.toggle("active", state.viewMode === "cards");
    if (byId("btnViewTable")) byId("btnViewTable").classList.toggle("active", state.viewMode === "table");
    applyTheme(savedTheme);
    bindGlobalEvents();
    bootstrapSession();
  }

  global.JobCompass = {
    CONSTANTS: {
      STORAGE_THEME: STORAGE_THEME,
      STORAGE_VIEW_MODE: STORAGE_VIEW_MODE,
      KANBAN_STATUSES: KANBAN_STATUSES,
      ALL_STATUSES: ALL_STATUSES,
      STATUS_LABELS: STATUS_LABELS,
      WORK_MODE_LABELS: WORK_MODE_LABELS,
      TRACK_LABELS: TRACK_LABELS,
      HEALTH_LABELS: HEALTH_LABELS
    },
    state: state,
    utils: utils,
    api: api,
    byId: byId,
    showToast: showToast,
    copyText: copyText,
    confirmAction: confirmAction,
    refreshData: refreshData,
    renderAll: renderAll,
    handleStatusChange: handleStatusChange,
    runCheckAllLinks: runCheckAllLinks,
    openDrawer: openDrawer,
    registerModule: registerModule
  };

  if (typeof document !== "undefined" && !global.__JOB_COMPASS_SKIP_AUTO_INIT__) {
    if (document.readyState === "loading") {
      document.addEventListener("DOMContentLoaded", init);
    } else {
      init();
    }
  }
})(typeof window !== "undefined" ? window : globalThis);
