(function (global) {
  "use strict";

  var app = global.JobCompass;
  if (!app) return;

  var utils = app.utils;
  var state = app.state;
  var api = app.api;

  function render() {
    var container = app.byId("sourcesContainer");
    var emptyEl = app.byId("sourcesEmptyState");
    if (!container || !emptyEl) return;

    if (state.sources.length === 0) {
      container.innerHTML = "";
      emptyEl.classList.remove("hidden");
      emptyEl.innerHTML =
        "<h3>Chưa có nguồn Auto-Scraper nào</h3>" +
        "<p>Bấm <strong>+ Thêm nguồn</strong> để kết nối board Ashby, Greenhouse, Lever, SmartRecruiters, Remotive hoặc JSON feed.</p>";
      return;
    }

    emptyEl.classList.add("hidden");
    container.innerHTML = state.sources.map(function (s) {
      var cm = utils.countryMeta(s.country);
      var kws = utils.normalizeStack(s.keywords);
      var statusCls = s.enabled ? "badge-health-open" : "badge-health-unverified";
      return (
        '<article class="source-card" data-source-id="' + utils.escapeHtml(s.id) + '">' +
          '<div class="panel-head">' +
            "<div>" +
              "<h3>" + utils.escapeHtml(s.name) + "</h3>" +
              '<p class="panel-hint">Token/URL: <code>' + utils.escapeHtml(s.boardToken) + "</code></p>" +
            "</div>" +
            '<span class="badge ' + statusCls + '">' + (s.enabled ? "Đang bật" : "Tạm tắt") + "</span>" +
          "</div>" +
          '<div class="badges">' +
            '<span class="badge badge-track">' + utils.escapeHtml(s.provider) + "</span>" +
            '<span class="badge badge-country">' + utils.escapeHtml(cm.flag + " " + cm.code) + "</span>" +
            '<span class="badge">' + utils.escapeHtml(s.defaultTrack || "fullstack") + "</span>" +
            (s.defaultVisa ? '<span class="badge">' + utils.escapeHtml(s.defaultVisa) + "</span>" : "") +
          "</div>" +
          (kws.length ? '<div class="stack-list">' + kws.map(function (k) { return '<span class="stack-chip">' + utils.escapeHtml(k) + "</span>"; }).join("") + "</div>" : "") +
          '<div class="job-meta-line">' +
            "<span>Lần chạy cuối: " + utils.escapeHtml(s.lastRunAt || "Chưa chạy") + "</span>" +
            "<span>Trạng thái: " + utils.escapeHtml(s.lastStatus || "N/A") + (s.lastAddedCount != null ? (" (+" + s.lastAddedCount + ")") : "") + "</span>" +
          "</div>" +
          '<div class="toolbar-group">' +
            '<button class="btn btn-primary btn-xs" type="button" data-source-action="sync" data-source-id="' + utils.escapeHtml(s.id) + '">Sync Now</button>' +
            '<button class="btn btn-xs" type="button" data-source-action="toggle" data-source-id="' + utils.escapeHtml(s.id) + '">' + (s.enabled ? "Tắt" : "Bật") + "</button>" +
            '<button class="btn btn-xs" type="button" data-source-action="edit" data-source-id="' + utils.escapeHtml(s.id) + '">Sửa</button>' +
            '<button class="btn btn-danger btn-xs" type="button" data-source-action="delete" data-source-id="' + utils.escapeHtml(s.id) + '">Xóa</button>' +
          "</div>" +
        "</article>"
      );
    }).join("");
  }

  function openSourceModal(src) {
    var backdrop = app.byId("sourceModalBackdrop");
    if (!backdrop) return;
    app.byId("sourceFormError").classList.add("hidden");
    app.byId("sourceModalTitle").textContent = src ? "Chỉnh sửa nguồn Scraper" : "Thêm nguồn Auto-Scraper";
    app.byId("sourceFormId").value = src ? src.id : "";
    app.byId("sourceName").value = src ? (src.name || "") : "";
    app.byId("sourceProvider").value = src ? (src.provider || "ashby") : "ashby";
    app.byId("sourceBoardToken").value = src ? (src.boardToken || "") : "";
    app.byId("sourceCountry").value = src ? (src.country || "REMOTE") : "REMOTE";
    app.byId("sourceTrack").value = src ? (src.defaultTrack || "fullstack") : "fullstack";
    app.byId("sourceVisa").value = src ? (src.defaultVisa || "") : "Check Visa";
    app.byId("sourceKeywords").value = src ? utils.normalizeStack(src.keywords).join(", ") : "";
    app.byId("sourceEnabled").checked = src ? Boolean(src.enabled) : true;
    backdrop.classList.remove("hidden");
  }

  function closeSourceModal() {
    if (app.byId("sourceModalBackdrop")) app.byId("sourceModalBackdrop").classList.add("hidden");
  }

  function bindEvents() {
    if (typeof document === "undefined") return;

    if (app.byId("btnAddSource")) app.byId("btnAddSource").addEventListener("click", function () { openSourceModal(null); });
    if (app.byId("btnCloseSourceModal")) app.byId("btnCloseSourceModal").addEventListener("click", closeSourceModal);
    if (app.byId("btnCancelSourceModal")) app.byId("btnCancelSourceModal").addEventListener("click", closeSourceModal);

    if (app.byId("btnSyncAllSources")) {
      app.byId("btnSyncAllSources").addEventListener("click", function () {
        var btn = app.byId("btnSyncAllSources");
        btn.disabled = true;
        app.showToast("Đang đồng bộ tất cả nguồn...");
        api.syncAllSources()
          .then(function () {
            app.showToast("Đã đồng bộ tất cả nguồn");
            return app.refreshData();
          })
          .catch(function (err) { app.showToast("Đồng bộ thất bại: " + err.message); })
          .finally(function () { btn.disabled = false; });
      });
    }

    if (app.byId("btnCheckAllLinksSourceTab")) {
      app.byId("btnCheckAllLinksSourceTab").addEventListener("click", app.runCheckAllLinks);
    }

    if (app.byId("sourceForm")) {
      app.byId("sourceForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var errEl = app.byId("sourceFormError");
        errEl.classList.add("hidden");
        var id = app.byId("sourceFormId").value.trim();
        var name = app.byId("sourceName").value.trim();
        var boardToken = app.byId("sourceBoardToken").value.trim();
        if (!name || !boardToken) {
          errEl.textContent = "Vui lòng nhập Tên hiển thị và Board Token / URL.";
          errEl.classList.remove("hidden");
          return;
        }
        var payload = {
          name: name,
          provider: app.byId("sourceProvider").value,
          boardToken: boardToken,
          country: app.byId("sourceCountry").value.trim().toUpperCase() || "REMOTE",
          defaultTrack: app.byId("sourceTrack").value,
          defaultVisa: app.byId("sourceVisa").value.trim() || "Check Visa",
          keywords: utils.normalizeStack(app.byId("sourceKeywords").value),
          enabled: app.byId("sourceEnabled").checked
        };
        var req = id ? api.patchSource(id, payload) : api.createSource(payload);
        req.then(function () {
          closeSourceModal();
          app.showToast(id ? "Đã cập nhật nguồn" : "Đã thêm nguồn mới");
          return app.refreshData();
        }).catch(function (err) {
          errEl.textContent = err.message || "Lưu nguồn thất bại.";
          errEl.classList.remove("hidden");
        });
      });
    }

    var container = app.byId("sourcesContainer");
    if (container) {
      container.addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-source-action]");
        if (!btn) return;
        var action = btn.getAttribute("data-source-action");
        var id = btn.getAttribute("data-source-id");
        var src = state.sources.find(function (s) { return String(s.id) === String(id); });
        if (!src) return;

        if (action === "sync") {
          btn.disabled = true;
          api.syncSource(id)
            .then(function () {
              app.showToast("Đã đồng bộ " + src.name);
              return app.refreshData();
            })
            .catch(function (err) { app.showToast("Sync lỗi: " + err.message); })
            .finally(function () { btn.disabled = false; });
        } else if (action === "toggle") {
          api.patchSource(id, { enabled: !src.enabled })
            .then(function () { return app.refreshData(); })
            .catch(function (err) { app.showToast("Cập nhật thất bại: " + err.message); });
        } else if (action === "edit") {
          openSourceModal(src);
        } else if (action === "delete") {
          app.confirmAction("Xóa nguồn \"" + src.name + "\"?", "Xóa nguồn Scraper")
            .then(function (ok) {
              if (!ok) return;
              return api.deleteSource(id).then(function () {
                app.showToast("Đã xóa nguồn");
                return app.refreshData();
              });
            })
            .catch(function (err) { app.showToast("Xóa thất bại: " + err.message); });
        }
      });
    }
  }

  bindEvents();
  app.registerModule("sources", { render: render });
})(typeof window !== "undefined" ? window : globalThis);
