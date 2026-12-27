(function (global) {
  "use strict";

  var app = global.JobCompass;
  if (!app) return;

  var utils = app.utils;
  var state = app.state;
  var COLUMNS = app.CONSTANTS.KANBAN_STATUSES;
  var LABELS = app.CONSTANTS.STATUS_LABELS;
  var draggingJobId = "";

  function syncCountryFilter() {
    var sel = app.byId("kanbanCountryFilter");
    if (!sel) return;
    var prev = sel.value;
    var countries = Array.from(new Set(state.jobs.map(function (j) { return j.country; }).filter(Boolean))).sort();
    sel.innerHTML = "";
    var all = document.createElement("option");
    all.value = "ALL";
    all.textContent = "Mọi quốc gia";
    sel.appendChild(all);
    countries.forEach(function (c) {
      var opt = document.createElement("option");
      var cm = utils.countryMeta(c);
      opt.value = c;
      opt.textContent = cm.flag + " " + cm.code;
      sel.appendChild(opt);
    });
    if (countries.indexOf(prev) >= 0) sel.value = prev;
  }

  function render() {
    var board = app.byId("kanbanBoard");
    if (!board) return;
    syncCountryFilter();

    var q = app.byId("kanbanSearch") ? app.byId("kanbanSearch").value.trim().toLowerCase() : "";
    var country = app.byId("kanbanCountryFilter") ? app.byId("kanbanCountryFilter").value : "ALL";

    var visibleJobs = state.jobs.filter(function (j) {
      if (j.status === "archived") return false;
      if (country !== "ALL" && j.country !== country) return false;
      if (q) {
        var hay = (j.title + " " + j.company + " " + j.country + " " + j.stackMatched.join(" ")).toLowerCase();
        if (hay.indexOf(q) < 0) return false;
      }
      return true;
    });

    board.innerHTML = COLUMNS.map(function (colStatus, colIdx) {
      var colJobs = visibleJobs.filter(function (j) { return j.status === colStatus; });
      var cardsHtml = colJobs.map(function (j) {
        var cm = utils.countryMeta(j.country);
        var prevStatus = colIdx > 0 ? COLUMNS[colIdx - 1] : "";
        var nextStatus = colIdx < COLUMNS.length - 1 ? COLUMNS[colIdx + 1] : "";
        var moveOpts = COLUMNS.map(function (st) {
          return '<option value="' + utils.escapeHtml(st) + '"' + (st === j.status ? " selected" : "") + ">" + utils.escapeHtml(LABELS[st] || st) + "</option>";
        }).join("");

        return (
          '<article class="kanban-card" draggable="true" data-kanban-id="' + utils.escapeHtml(j.id) + '">' +
            '<div class="kanban-card-title">' + utils.escapeHtml(j.title) + "</div>" +
            '<div class="kanban-card-sub">' + utils.escapeHtml(j.company) + " &middot; " + utils.escapeHtml(cm.flag + " " + cm.code) + "</div>" +
            '<div class="badges">' +
              '<span class="badge">' + utils.escapeHtml(j.matchScore) + "/10</span>" +
              '<span class="badge">' + utils.escapeHtml(j.workMode) + "</span>" +
              '<span class="badge">' + utils.escapeHtml(j.healthStatus) + "</span>" +
            "</div>" +
            '<div class="kanban-move-row">' +
              (prevStatus ? '<button class="btn btn-xs" type="button" data-kanban-jump="' + utils.escapeHtml(prevStatus) + '" data-job-id="' + utils.escapeHtml(j.id) + '" title="Lùi cột">&larr;</button>' : "") +
              '<select class="status-select" data-kanban-select="' + utils.escapeHtml(j.id) + '" aria-label="Chuyển cột">' + moveOpts + "</select>" +
              (nextStatus ? '<button class="btn btn-xs" type="button" data-kanban-jump="' + utils.escapeHtml(nextStatus) + '" data-job-id="' + utils.escapeHtml(j.id) + '" title="Tiến cột">&rarr;</button>' : "") +
            "</div>" +
          "</article>"
        );
      }).join("");

      return (
        '<div class="kanban-col" data-kanban-col="' + utils.escapeHtml(colStatus) + '">' +
          '<div class="kanban-col-head">' +
            '<span class="kanban-col-title">' + utils.escapeHtml(LABELS[colStatus] || colStatus) + "</span>" +
            '<span class="tab-count">' + colJobs.length + "</span>" +
          "</div>" +
          '<div class="kanban-cards">' + (cardsHtml || '<p class="panel-hint">Chưa có thẻ</p>') + "</div>" +
        "</div>"
      );
    }).join("");
  }

  function bindEvents() {
    if (typeof document === "undefined") return;
    var board = app.byId("kanbanBoard");
    if (!board) return;

    if (app.byId("kanbanSearch")) app.byId("kanbanSearch").addEventListener("input", render);
    if (app.byId("kanbanCountryFilter")) app.byId("kanbanCountryFilter").addEventListener("change", render);

    board.addEventListener("change", function (ev) {
      var sel = ev.target.closest("[data-kanban-select]");
      if (!sel) return;
      app.handleStatusChange(sel.getAttribute("data-kanban-select"), sel.value);
    });

    board.addEventListener("click", function (ev) {
      var btn = ev.target.closest("[data-kanban-jump]");
      if (!btn) return;
      app.handleStatusChange(btn.getAttribute("data-job-id"), btn.getAttribute("data-kanban-jump"));
    });

    board.addEventListener("dragstart", function (ev) {
      var card = ev.target.closest("[data-kanban-id]");
      if (!card) return;
      draggingJobId = card.getAttribute("data-kanban-id");
      card.classList.add("dragging");
      if (ev.dataTransfer) {
        ev.dataTransfer.effectAllowed = "move";
        ev.dataTransfer.setData("text/plain", draggingJobId);
      }
    });

    board.addEventListener("dragend", function (ev) {
      var card = ev.target.closest("[data-kanban-id]");
      if (card) card.classList.remove("dragging");
      draggingJobId = "";
      board.querySelectorAll(".kanban-col.drag-over").forEach(function (col) {
        col.classList.remove("drag-over");
      });
    });

    board.addEventListener("dragover", function (ev) {
      var col = ev.target.closest("[data-kanban-col]");
      if (!col) return;
      ev.preventDefault();
      col.classList.add("drag-over");
    });

    board.addEventListener("dragleave", function (ev) {
      var col = ev.target.closest("[data-kanban-col]");
      if (!col) return;
      if (!col.contains(ev.relatedTarget)) col.classList.remove("drag-over");
    });

    board.addEventListener("drop", function (ev) {
      var col = ev.target.closest("[data-kanban-col]");
      if (!col) return;
      ev.preventDefault();
      col.classList.remove("drag-over");
      var jobId = draggingJobId || (ev.dataTransfer ? ev.dataTransfer.getData("text/plain") : "");
      var nextStatus = col.getAttribute("data-kanban-col");
      if (jobId && nextStatus) {
        app.handleStatusChange(jobId, nextStatus);
      }
    });
  }

  bindEvents();
  app.registerModule("kanban", { render: render });
})(typeof window !== "undefined" ? window : globalThis);
