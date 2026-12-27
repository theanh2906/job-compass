(function (global) {
  "use strict";

  var app = global.JobCompass;
  if (!app) return;

  var utils = app.utils;
  var state = app.state;
  var api = app.api;
  var rawPreviewIds = {};

  var KIND_LABELS = {
    cv: "CV / Resume",
    cover_letter: "Cover Letter",
    screening_qa: "Screening Q&A"
  };

  function syncFilters() {
    var marketEl = app.byId("kitFilterMarket");
    var trackEl = app.byId("kitFilterTrack");
    if (marketEl) {
      var prevM = marketEl.value;
      var markets = Array.from(new Set(state.kits.map(function (k) { return String(k.market || "GLOBAL").toUpperCase(); }))).sort();
      marketEl.innerHTML = '<option value="ALL">Tất cả thị trường</option>' + markets.map(function (m) {
        return '<option value="' + utils.escapeHtml(m) + '">' + utils.escapeHtml(m) + "</option>";
      }).join("");
      if (markets.indexOf(prevM) >= 0) marketEl.value = prevM;
    }
    if (trackEl) {
      var prevT = trackEl.value;
      var tracks = Array.from(new Set(state.kits.map(function (k) { return String(k.track || "general").toLowerCase(); }))).sort();
      trackEl.innerHTML = '<option value="ALL">Tất cả Track</option>' + tracks.map(function (t) {
        return '<option value="' + utils.escapeHtml(t) + '">' + utils.escapeHtml(t) + "</option>";
      }).join("");
      if (tracks.indexOf(prevT) >= 0) trackEl.value = prevT;
    }
  }

  function currentVars() {
    state.kitVars = {
      company: app.byId("kitVarCompany") ? app.byId("kitVarCompany").value : "",
      role: app.byId("kitVarRole") ? app.byId("kitVarRole").value : "",
      location: app.byId("kitVarLocation") ? app.byId("kitVarLocation").value : "",
      manager: app.byId("kitVarManager") ? app.byId("kitVarManager").value : "",
      notice: app.byId("kitVarNotice") ? app.byId("kitVarNotice").value : "",
      salary: app.byId("kitVarSalary") ? app.byId("kitVarSalary").value : ""
    };
    return state.kitVars;
  }

  function render() {
    var container = app.byId("kitsContainer");
    var emptyEl = app.byId("kitsEmptyState");
    if (!container || !emptyEl) return;

    syncFilters();
    var vars = currentVars();
    var q = app.byId("kitFilterSearch") ? app.byId("kitFilterSearch").value.trim().toLowerCase() : "";
    var kind = app.byId("kitFilterKind") ? app.byId("kitFilterKind").value : "ALL";
    var market = app.byId("kitFilterMarket") ? app.byId("kitFilterMarket").value : "ALL";
    var track = app.byId("kitFilterTrack") ? app.byId("kitFilterTrack").value : "ALL";

    var filtered = state.kits.filter(function (k) {
      var kMarket = String(k.market || "GLOBAL").toUpperCase();
      var kTrack = String(k.track || "general").toLowerCase();
      if (kind !== "ALL" && k.kind !== kind) return false;
      if (market !== "ALL" && kMarket !== market) return false;
      if (track !== "ALL" && kTrack !== track) return false;
      if (q) {
        var tags = Array.isArray(k.tags) ? k.tags.join(" ") : String(k.tags || "");
        var hay = (k.title + " " + (k.subtitle || "") + " " + kMarket + " " + kTrack + " " + tags + " " + k.content).toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });

    if (state.kits.length === 0) {
      container.innerHTML = "";
      emptyEl.classList.remove("hidden");
      emptyEl.innerHTML =
        "<h3>Chưa có tài liệu Application Kit nào</h3>" +
        "<p>Bấm <strong>+ Thêm tài liệu</strong> hoặc <strong>Nhập Markdown (.md)</strong> để quản lý CV, Cover Letter và Screening Q&amp;A theo từng thị trường.</p>";
      return;
    }

    if (filtered.length === 0) {
      container.innerHTML = "";
      emptyEl.classList.remove("hidden");
      emptyEl.innerHTML = "<h3>Không có tài liệu khớp bộ lọc</h3><p>Thử đổi loại tài liệu, thị trường hoặc từ khóa tìm kiếm.</p>";
      return;
    }

    emptyEl.classList.add("hidden");
    var groups = {};
    filtered.forEach(function (item) {
      var gKey = String(item.market || "GLOBAL").toUpperCase() + " · " + String(item.track || "general").toLowerCase();
      if (!groups[gKey]) groups[gKey] = [];
      groups[gKey].push(item);
    });

    container.innerHTML = Object.keys(groups).sort().map(function (groupKey) {
      var items = groups[groupKey].slice().sort(function (a, b) {
        return Number(Boolean(b.isPinned)) - Number(Boolean(a.isPinned));
      });
      var cardsHtml = items.map(function (item) {
        var isRaw = Boolean(rawPreviewIds[item.id]);
        var bodyText = isRaw ? String(item.content || "") : utils.fillPlaceholders(item.content, vars);
        var tags = Array.isArray(item.tags) ? item.tags : utils.normalizeStack(item.tags);
        return (
          '<article class="kit-card' + (item.isPinned ? " pinned" : "") + '" data-kit-id="' + utils.escapeHtml(item.id) + '">' +
            '<div class="panel-head">' +
              "<div>" +
                "<h3>" + (item.isPinned ? "&#128204; " : "") + utils.escapeHtml(item.title) + "</h3>" +
                (item.subtitle ? '<p class="panel-hint">' + utils.escapeHtml(item.subtitle) + "</p>" : "") +
              "</div>" +
              '<div class="badges">' +
                '<span class="badge badge-track">' + escapeKind(item.kind) + "</span>" +
                '<span class="badge badge-country">' + utils.escapeHtml(String(item.market || "GLOBAL").toUpperCase()) + "</span>" +
              "</div>" +
            "</div>" +
            (tags.length ? '<div class="stack-list">' + tags.map(function (t) { return '<span class="stack-chip">' + utils.escapeHtml(t) + "</span>"; }).join("") + "</div>" : "") +
            '<pre class="pack-pre">' + utils.escapeHtml(bodyText) + "</pre>" +
            '<div class="toolbar-group">' +
              '<button class="btn btn-primary btn-xs" type="button" data-kit-action="copy" data-kit-id="' + utils.escapeHtml(item.id) + '">Sao chép</button>' +
              '<button class="btn btn-xs" type="button" data-kit-action="toggle-raw" data-kit-id="' + utils.escapeHtml(item.id) + '">' + (isRaw ? "Xem đã điền biến" : "Xem mẫu gốc") + "</button>" +
              '<button class="btn btn-xs" type="button" data-kit-action="pin" data-kit-id="' + utils.escapeHtml(item.id) + '">' + (item.isPinned ? "Bỏ ghim" : "Ghim") + "</button>" +
              '<button class="btn btn-xs" type="button" data-kit-action="edit" data-kit-id="' + utils.escapeHtml(item.id) + '">Sửa</button>' +
              '<button class="btn btn-danger btn-xs" type="button" data-kit-action="delete" data-kit-id="' + utils.escapeHtml(item.id) + '">Xóa</button>' +
            "</div>" +
          "</article>"
        );
      }).join("");

      return (
        '<div class="kit-group">' +
          '<h3 class="kit-group-title">' + utils.escapeHtml(groupKey) + ' <span class="tab-count">' + items.length + "</span></h3>" +
          '<div class="kit-grid">' + cardsHtml + "</div>" +
        "</div>"
      );
    }).join("");
  }

  function escapeKind(kind) {
    return utils.escapeHtml(KIND_LABELS[kind] || kind || "other");
  }

  function openKitModal(kit) {
    var backdrop = app.byId("kitModalBackdrop");
    if (!backdrop) return;
    app.byId("kitFormError").classList.add("hidden");
    app.byId("kitModalTitle").textContent = kit ? "Chỉnh sửa tài liệu" : "Thêm tài liệu Application Kit";
    app.byId("kitFormId").value = kit ? kit.id : "";
    app.byId("kitKind").value = kit ? (kit.kind || "cover_letter") : "cover_letter";
    app.byId("kitMarket").value = kit ? (kit.market || "GLOBAL") : "GLOBAL";
    app.byId("kitTrack").value = kit ? (kit.track || "") : "fullstack";
    app.byId("kitTags").value = kit ? (Array.isArray(kit.tags) ? kit.tags.join(", ") : (kit.tags || "")) : "";
    app.byId("kitTitle").value = kit ? (kit.title || "") : "";
    app.byId("kitSubtitle").value = kit ? (kit.subtitle || "") : "";
    app.byId("kitPinned").checked = Boolean(kit && kit.isPinned);
    app.byId("kitContent").value = kit ? (kit.content || "") : "";
    backdrop.classList.remove("hidden");
  }

  function closeKitModal() {
    if (app.byId("kitModalBackdrop")) app.byId("kitModalBackdrop").classList.add("hidden");
  }

  function updateMdPreview() {
    var previewEl = app.byId("kitMdPreview");
    if (!previewEl) return;
    var text = app.byId("kitMdText") ? app.byId("kitMdText").value : "";
    var sections = utils.parseMarkdownKits(text, {
      kind: app.byId("kitMdKind") ? app.byId("kitMdKind").value : "cover_letter",
      market: app.byId("kitMdMarket") ? app.byId("kitMdMarket").value : "GLOBAL",
      track: app.byId("kitMdTrack") ? app.byId("kitMdTrack").value : ""
    });
    previewEl.textContent = sections.length
      ? ("Phát hiện " + sections.length + " mục sẽ nhập: " + sections.map(function (s) { return s.title; }).join(" | "))
      : "Chưa có mục Markdown hợp lệ.";
  }

  function bindEvents() {
    if (typeof document === "undefined") return;

    ["kitVarCompany", "kitVarRole", "kitVarLocation", "kitVarManager", "kitVarNotice", "kitVarSalary",
     "kitFilterSearch", "kitFilterKind", "kitFilterMarket", "kitFilterTrack"].forEach(function (id) {
      var node = app.byId(id);
      if (node) {
        node.addEventListener("input", render);
        node.addEventListener("change", render);
      }
    });

    if (app.byId("btnClearKitVars")) {
      app.byId("btnClearKitVars").addEventListener("click", function () {
        ["kitVarCompany", "kitVarRole", "kitVarLocation", "kitVarManager", "kitVarNotice", "kitVarSalary"].forEach(function (id) {
          if (app.byId(id)) app.byId(id).value = "";
        });
        render();
      });
    }

    if (app.byId("btnAddKit")) app.byId("btnAddKit").addEventListener("click", function () { openKitModal(null); });
    if (app.byId("btnCloseKitModal")) app.byId("btnCloseKitModal").addEventListener("click", closeKitModal);
    if (app.byId("btnCancelKitModal")) app.byId("btnCancelKitModal").addEventListener("click", closeKitModal);

    if (app.byId("kitForm")) {
      app.byId("kitForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var errEl = app.byId("kitFormError");
        errEl.classList.add("hidden");
        var id = app.byId("kitFormId").value.trim();
        var title = app.byId("kitTitle").value.trim();
        var market = app.byId("kitMarket").value.trim().toUpperCase();
        var content = app.byId("kitContent").value.trim();
        if (!title || !market || !content) {
          errEl.textContent = "Vui lòng nhập Thị trường, Tiêu đề và Nội dung.";
          errEl.classList.remove("hidden");
          return;
        }
        var payload = {
          kind: app.byId("kitKind").value,
          market: market,
          track: app.byId("kitTrack").value.trim(),
          title: title,
          subtitle: app.byId("kitSubtitle").value.trim(),
          content: content,
          tags: utils.normalizeStack(app.byId("kitTags").value),
          isPinned: app.byId("kitPinned").checked
        };
        var req = id ? api.patchKit(id, payload) : api.createKit(payload);
        req.then(function () {
          closeKitModal();
          app.showToast(id ? "Đã cập nhật tài liệu" : "Đã thêm tài liệu mới");
          return app.refreshData();
        }).catch(function (err) {
          errEl.textContent = err.message || "Lưu tài liệu thất bại.";
          errEl.classList.remove("hidden");
        });
      });
    }

    if (app.byId("btnImportKitMd")) {
      app.byId("btnImportKitMd").addEventListener("click", function () {
        app.byId("kitMdError").classList.add("hidden");
        updateMdPreview();
        app.byId("kitImportMdBackdrop").classList.remove("hidden");
      });
    }
    if (app.byId("btnCloseKitImportMd")) app.byId("btnCloseKitImportMd").addEventListener("click", function () { app.byId("kitImportMdBackdrop").classList.add("hidden"); });
    if (app.byId("btnCancelKitImportMd")) app.byId("btnCancelKitImportMd").addEventListener("click", function () { app.byId("kitImportMdBackdrop").classList.add("hidden"); });

    if (app.byId("kitMdFile")) {
      app.byId("kitMdFile").addEventListener("change", function (ev) {
        var file = ev.target.files && ev.target.files[0];
        if (!file) return;
        var reader = new FileReader();
        reader.onload = function () {
          app.byId("kitMdText").value = String(reader.result || "");
          updateMdPreview();
        };
        reader.readAsText(file);
      });
    }
    ["kitMdText", "kitMdKind", "kitMdMarket", "kitMdTrack"].forEach(function (id) {
      var node = app.byId(id);
      if (node) node.addEventListener("input", updateMdPreview);
    });

    if (app.byId("kitImportMdForm")) {
      app.byId("kitImportMdForm").addEventListener("submit", function (ev) {
        ev.preventDefault();
        var errEl = app.byId("kitMdError");
        errEl.classList.add("hidden");
        var markdown = app.byId("kitMdText").value.trim();
        var market = app.byId("kitMdMarket").value.trim().toUpperCase();
        if (!markdown || !market) {
          errEl.textContent = "Vui lòng nhập Thị trường và nội dung Markdown.";
          errEl.classList.remove("hidden");
          return;
        }
        api.importKitsMarkdown({
          kind: app.byId("kitMdKind").value,
          market: market,
          track: app.byId("kitMdTrack").value.trim(),
          markdown: markdown
        }).then(function () {
          app.byId("kitImportMdBackdrop").classList.add("hidden");
          app.byId("kitMdText").value = "";
          if (app.byId("kitMdFile")) app.byId("kitMdFile").value = "";
          app.showToast("Đã nhập tài liệu Markdown");
          return app.refreshData();
        }).catch(function (err) {
          errEl.textContent = err.message || "Nhập Markdown thất bại.";
          errEl.classList.remove("hidden");
        });
      });
    }

    var container = app.byId("kitsContainer");
    if (container) {
      container.addEventListener("click", function (ev) {
        var btn = ev.target.closest("[data-kit-action]");
        if (!btn) return;
        var action = btn.getAttribute("data-kit-action");
        var id = btn.getAttribute("data-kit-id");
        var kit = state.kits.find(function (k) { return String(k.id) === String(id); });
        if (!kit) return;

        if (action === "copy") {
          app.copyText(utils.fillPlaceholders(kit.content, currentVars()));
        } else if (action === "toggle-raw") {
          rawPreviewIds[id] = !rawPreviewIds[id];
          render();
        } else if (action === "pin") {
          api.patchKit(id, { isPinned: !kit.isPinned })
            .then(function () { return app.refreshData(); })
            .catch(function (err) { app.showToast("Lỗi ghim tài liệu: " + err.message); });
        } else if (action === "edit") {
          openKitModal(kit);
        } else if (action === "delete") {
          app.confirmAction("Xóa tài liệu \"" + kit.title + "\"?", "Xóa tài liệu")
            .then(function (ok) {
              if (!ok) return;
              return api.deleteKit(id).then(function () {
                app.showToast("Đã xóa tài liệu");
                return app.refreshData();
              });
            })
            .catch(function (err) { app.showToast("Xóa thất bại: " + err.message); });
        }
      });
    }
  }

  bindEvents();
  app.registerModule("kits", { render: render });
})(typeof window !== "undefined" ? window : globalThis);
