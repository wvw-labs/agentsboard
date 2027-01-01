// AgentsBoard Frontend: Theme, SortableJS Drag & Drop, Task-Dialog, Toast.
(function () {
  "use strict";

  // --- Minimal-i18n fuer JS-Strings: Sprache aus <html lang> lesen ---
  var STRINGS = {
    de: {
      errorPrefix: "Fehler ",
      moveFailed: "Verschieben fehlgeschlagen: ",
      networkErrorMove: "Netzwerkfehler beim Verschieben.",
      urlCopied: "URL kopiert: ",
      stepSaveFailed: "Schritt konnte nicht gespeichert werden.",
      networkErrorStep: "Netzwerkfehler beim Speichern des Schritts.",
      edit: "Bearbeiten",
      changeStatus: "Status wechseln",
      result: "Resultat",
    },
    en: {
      errorPrefix: "Error ",
      moveFailed: "Move failed: ",
      networkErrorMove: "Network error while moving.",
      urlCopied: "URL copied: ",
      stepSaveFailed: "Could not save the step.",
      networkErrorStep: "Network error while saving the step.",
      edit: "Edit",
      changeStatus: "Change status",
      result: "Result",
    },
  };
  function tr(key) {
    var lang = document.documentElement && document.documentElement.lang === "en" ? "en" : "de";
    return STRINGS[lang][key] || STRINGS.de[key];
  }
  window.tr = tr; // auch außerhalb des IIFE nutzbar (copyAgentURL & Co.)

  // --- Theme ---
  var root = document.documentElement;
  var toggle = document.getElementById("theme-toggle");
  function currentTheme() {
    var stored = null;
    try { stored = localStorage.getItem("ab-theme"); } catch (e) {}
    if (stored) return stored;
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  var themeIcon = document.getElementById("theme-icon");
  function setThemeIcon(theme) {
    if (themeIcon) themeIcon.textContent = theme === "dark" ? "☀️" : "🌙";
  }
  if (toggle) {
    setThemeIcon(currentTheme());
    toggle.addEventListener("click", function () {
      var next = currentTheme() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("ab-theme", next); } catch (e) {}
      setThemeIcon(next);
    });
  }

  // htmx-Fehler sichtbar machen: responseError wird sonst verschluckt.
  document.body.addEventListener("htmx:responseError", function (evt) {
    var xhr = (evt.detail && evt.detail.xhr) || {};
    var txt = (xhr.responseText || "").trim().split("\n")[0].slice(0, 200);
    showToast(tr("errorPrefix") + (xhr.status || "?") + (txt ? ": " + txt : ""));
  });

  // --- Subtask-Schritte: Klick zyklert den Status durch die fixen
  // Lane-Status ([-] Backlog, [ ] Offen, [+] In Arbeit, [~] Review, [x] Abgeschlossen).
  window.cycleSubtask = function (taskId, idx) {
    var pid = currentProjectId();
    fetch("/projects/" + pid + "/board-state")
      .then(function (r) { return r.json(); })
      .then(function (payload) {
        var t = null;
        payload.tasks.forEach(function (x) { if (x.id === taskId) t = x; });
        if (!t) return;
        var lines = t.description.split("\n");
        var li = idx + 1; // Zeile 1 = Titel
        if (li >= lines.length) return;
        var m = lines[li].match(/^- \[(.)\] (.*)$/);
        if (!m) return;
        var order = ["-", " ", "+", "~", "x"];
        var next = order[(order.indexOf(m[1]) + 1) % order.length];
        lines[li] = "- [" + next + "] " + m[2];
        var fd = new FormData();
        fd.set("description", lines.join("\n"));
        fd.set("result", t.result || "");
        fd.set("owner", t.owner || "");
        fd.set("label_id", t.label_id || "0");
        fd.set("module_id", t.module_id || "0");
        fd.set("priority_id", t.priority_id || "0");
        fd.set("lane_id", t.lane_id);
        if (t.due) fd.set("due_date", t.due);
        return fetch("/projects/" + pid + "/tasks/" + taskId, { method: "POST", body: fd });
      })
      .then(function (r) {
        if (r && !r.ok) showToast(tr("stepSaveFailed"));
      })
      .catch(function () { showToast(tr("networkErrorStep")); });
  };

  // --- Toast ---
  window.showToast = function (msg) {
    var t = document.getElementById("toast");
    if (!t) return;
    t.textContent = msg;
    t.classList.add("show");
    clearTimeout(window.__toastTimer);
    window.__toastTimer = setTimeout(function () { t.classList.remove("show"); }, 3000);
  };

  // --- Task-Dialog Helpers ---
  window.openTaskDialog = function (projectId, laneId, taskId) {
    var url;
    if (taskId) {
      url = "/projects/" + projectId + "/tasks/" + taskId + "/edit";
    } else {
      url = "/projects/" + projectId + "/tasks/new?lane=" + laneId;
    }
    var slot = document.getElementById("modal-slot");
    if (!slot) return;
    htmx.ajax("GET", url, { target: "#modal-slot", swap: "outerHTML" });
  };
  window.closeTaskDialog = function () {
    var d = document.getElementById("task-dialog");
    if (d) d.close();
    var slot = document.getElementById("modal-slot");
    if (slot) slot.innerHTML = "";
  };

  // --- Drag & Drop (SortableJS, Fallback für Touch) ---
  function initBoard() {
    var lists = document.querySelectorAll(".lane-list");
    if (!lists.length || typeof Sortable === "undefined") return;
    lists.forEach(function (list) {
      new Sortable(list, {
        group: "tasks",
        animation: 150,
        forceFallback: true,
        fallbackOnBody: true,
        swapThreshold: 0.35,
        ghostClass: "sortable-ghost",
        onEnd: function (evt) {
          var laneList = evt.to;
          var laneId = laneList.getAttribute("data-lane-id");
          var taskId = evt.item.getAttribute("data-task-id");
          var ids = [];
          laneList.querySelectorAll(".card").forEach(function (c) {
            ids.push(parseInt(c.getAttribute("data-task-id"), 10));
          });
          fetch("/projects/" + currentProjectId() + "/tasks/" + taskId + "/move", {
            method: "POST",
            headers: { "Content-Type": "application/json" },
            body: JSON.stringify({ task_id: parseInt(taskId, 10), lane_id: parseInt(laneId, 10), ids: ids })
          }).then(function (res) {
            if (!res.ok) {
              return res.text().then(function (msg) {
                showToast(tr("moveFailed") + msg.trim());
                location.reload();
              });
            }
          }).catch(function () {
            showToast(tr("networkErrorMove"));
            location.reload();
          });
        }
      });
    });
  }

  function currentProjectId() {
    var m = location.pathname.match(/\/projects\/(\d+)/);
    return m ? m[1] : "0";
  }

  // --- Live-Filter: Selects/Checkboxen sofort, Textsuche entprellt ---
  function initLiveFilters() {
    var form = document.getElementById("filter-form");
    if (!form || form.dataset.liveBound) return;
    form.dataset.liveBound = "1";
    var textTimer = null;
    form.addEventListener("change", function (e) {
      if (e.target && e.target.type === "search") return; // Text läuft über input
      form.submit();
    });
    form.addEventListener("input", function (e) {
      if (!e.target || e.target.type !== "search") return;
      clearTimeout(textTimer);
      textTimer = setTimeout(function () { form.submit(); }, 400);
    });
  }

  // --- Live-Refresh: Board sofort per SSE-Event, sonst alle 5s als Fallback.
  // Auf der Board-Ansicht: gezielte Updates pro Karte (JSON-Diff über
  // /board-state) — kein Vollreload, Scrollen und Drag & Drop bleiben
  // unberührt. Andere Ansichten (Dashboard, Settings): <main> swappen.
  var refreshing = false;
  function refreshBoard() {
    if (refreshing) return;
    if (document.querySelector("dialog[open]")) return; // Modal ist offen → nicht stören
    if (document.activeElement && /INPUT|TEXTAREA|SELECT/.test(document.activeElement.tagName)) return;
    refreshing = true;
    if (document.getElementById("board-live")) {
      refreshBoardCards()
        .catch(function () { /* nächste Runde */ })
        .finally(function () { refreshing = false; });
      return;
    }
    fetch(location.href, { headers: { "HX-Request": "true" } })
      .then(function (r) { return r.text(); })
      .then(function (html) {
        var doc = new DOMParser().parseFromString(html, "text/html");
        var freshMain = doc.querySelector("main");
        var curMain = document.querySelector("main");
        if (freshMain && curMain) {
          curMain.innerHTML = freshMain.innerHTML;
          initBoard();
          initLiveFilters();
        }
      })
      .catch(function () { /* nächste Runde */ })
      .finally(function () { refreshing = false; });
  }

  function escHtml(s) {
    return String(s == null ? "" : s).replace(/[&<>"']/g, function (c) {
      return { "&": "&amp;", "<": "&lt;", ">": "&gt;", '"': "&quot;", "'": "&#39;" }[c];
    });
  }

  // Signatur aller kartenrelevanten Felder — gleiche Signatur = nichts zu tun.
  function cardSig(t) {
    return JSON.stringify([
      t.key, t.lane_id, t.position, t.description, t.result, t.owner,
      t.label_id, t.label_name, t.label_color,
      t.priority_id, t.priority_name, t.priority_color,
      t.module_id, t.module_name, t.due, t.overdue,
    ]);
  }

  // Karte aus dem JSON-Stand neu bauen (gleiche Struktur wie board.html).
  function renderCardInner(card, t, pid) {
    var html = '<button class="card-edit" type="button" data-testid="task-edit-' + t.id +
      '" title="' + tr('edit') + '" onclick="openTaskDialog(' + pid + ', 0, ' + t.id +
      ')"><span class="btn-icon" aria-hidden="true">✏️</span></button>';
    html += '<div class="card-top"><span class="card-key">' + escHtml(t.key) + '</span>';
    if (t.label_id) {
      html += '<span class="badge" style="background: ' + escHtml(t.label_color) + '">' + escHtml(t.label_name) + '</span>';
    }
    if (t.priority_id) {
      html += '<span class="badge prio" style="border-color: ' + escHtml(t.priority_color) + '">' + escHtml(t.priority_name) + '</span>';
    }
    html += '</div>';
    var descLines = String(t.description || "").split("\n");
    html += '<p class="card-desc">' + escHtml(descLines[0]) + '</p>';
    var subs = [];
    for (var di = 1; di < descLines.length; di++) {
      var sm = descLines[di].match(/^- \[(.)\] (.*)$/);
      if (sm) subs.push({ marker: sm[1], text: sm[2], idx: di - 1 });
    }
    if (subs.length) {
      html += '<ul class="card-subs">';
      subs.forEach(function (s) {
        html += '<li><button type="button" class="sub-toggle" data-testid="task-sub-' + t.id + '-' + s.idx +
          '" onclick="cycleSubtask(' + t.id + ', ' + s.idx + ')" title="' + tr('changeStatus') + '">[' + escHtml(s.marker) + ']</button> ' +
          escHtml(s.text) + '</li>';
      });
      html += '</ul>';
    }
    html += '<div class="card-meta">';
    if (t.owner) {
      html += '<span class="owner" data-testid="task-owner-' + t.id + '">' + escHtml(t.owner) + '</span>';
    }
    if (t.result) {
      html += '<span class="result-indicator" title="' + tr('result') + '" data-testid="task-result-' + t.id + '">📄</span>';
    }
    if (t.module_id) {
      html += '<span class="module-tag">' + escHtml(t.module_name) + '</span>';
    }
    if (t.due) {
      html += '<span class="due ' + (t.overdue ? "overdue" : "") + '">' + escHtml(t.due) + '</span>';
    }
    html += '</div>';
    card.innerHTML = html;
    card.className = "card" + (t.overdue ? " card-overdue" : "");
    card.setAttribute("data-sig", cardSig(t));
  }

  // Vollswap der Board-Lanes (nur wenn Tasks dazugekommen sind, deren
  // server-gerendertes Markup der Client nicht nachbauen kann).
  function fullBoardSwap() {
    return fetch(location.href, { headers: { "HX-Request": "true" } })
      .then(function (r) { return r.text(); })
      .then(function (html) {
        var doc = new DOMParser().parseFromString(html, "text/html");
        var freshBoard = doc.getElementById("board-live");
        var curBoard = document.getElementById("board-live");
        if (freshBoard && curBoard) {
          curBoard.innerHTML = freshBoard.innerHTML;
          initBoard();
          initLiveFilters();
          reapplyLaneFocus();
        }
      });
  }

  function refreshBoardCards() {
    var pid = currentProjectId();
    return fetch("/projects/" + pid + "/board-state" + location.search)
      .then(function (r) {
        if (!r.ok) throw new Error("board-state " + r.status);
        return r.json();
      })
      .then(function (payload) {
        var board = document.getElementById("board-live");
        if (!board) return;
        var byId = {};
        payload.tasks.forEach(function (t) { byId[t.id] = t; });
        // Bestehende Karten: aktualisieren oder entfernen.
        Array.prototype.slice.call(board.querySelectorAll(".card")).forEach(function (card) {
          var id = parseInt(card.getAttribute("data-task-id"), 10);
          var t = byId[id];
          if (!t) {
            card.remove();
            return;
          }
          delete byId[id];
          if (card.getAttribute("data-sig") !== cardSig(t)) {
            renderCardInner(card, t, payload.project);
          }
        });
        // Neue Tasks: volles Board-Markup nachladen.
        if (Object.keys(byId).length > 0) return fullBoardSwap();
        // Lane-Zugehörigkeit und Reihenfolge nur bei Änderung angreifen.
        board.querySelectorAll(".lane-list").forEach(function (list) {
          var laneId = list.getAttribute("data-lane-id");
          var want = payload.tasks
            .filter(function (t) { return String(t.lane_id) === laneId; })
            .sort(function (a, b) { return a.position - b.position || a.id - b.id; });
          var cur = Array.prototype.slice.call(list.querySelectorAll(".card"))
            .map(function (c) { return c.getAttribute("data-task-id"); });
          var wantIds = want.map(function (t) { return String(t.id); });
          var same = cur.length === wantIds.length && cur.every(function (v, i) { return v === wantIds[i]; });
          if (!same) {
            want.forEach(function (t) {
              var card = board.querySelector('.card[data-task-id="' + t.id + '"]');
              if (card) list.appendChild(card);
            });
          }
        });
        // Lane-Zähler
        board.querySelectorAll(".lane").forEach(function (lane) {
          var span = lane.querySelector(".lane-count");
          var n = payload.lane_counts[lane.getAttribute("data-lane-id")];
          if (span && typeof n === "number" && span.textContent !== String(n)) {
            span.textContent = n;
          }
        });
      });
  }

  // --- Live-Updates via SSE (gleicher Port): Event → Board sofort neu laden ---
  function initLive() {
    if (!window.EventSource) return;
    try {
      var es = new EventSource("/events");
      es.onmessage = function () { refreshBoard(); };
      // bei Verbindungsverlust: EventSource reconnectet automatisch;
      // Intervall-Fallback bleibt für den Fall, dass SSE blockiert ist.
    } catch (e) { /* Fallback läuft über das Intervall */ }
  }

  document.addEventListener("DOMContentLoaded", function () {
    initBoard();
    initLiveFilters();
    initLive();
    if (document.getElementById("board-live")) setInterval(refreshBoard, 5000);
  });
})();
  // Lösch-Modal: Bestätigung erst bei exakt getipptem Projektnamen
  document.addEventListener('input', function (e) {
    var input = e.target;
    if (input && input.getAttribute('data-testid') === 'delete-project-name') {
      var confirm = document.getElementById('delete-project-confirm');
      if (confirm) confirm.disabled = input.value !== input.getAttribute('data-expected');
    }
  });

// --- Sprache: Select speichert sofort und lädt neu ---
function switchLanguage(lang) {
  fetch("/settings", {
    method: "POST",
    headers: { "Content-Type": "application/x-www-form-urlencoded" },
    body: "section=language&name=" + encodeURIComponent(lang),
  }).then(function () { location.reload(); });
}

// --- Agent-URL in Clipboard kopieren ---
function copyAgentURL(name) {
  var url = location.origin + "/mcp?agent=" + encodeURIComponent(name);
  function done() { showToast(tr("urlCopied") + url); }
  if (navigator.clipboard && window.isSecureContext) {
    navigator.clipboard.writeText(url).then(done, fallback);
  } else {
    fallback();
  }
  function fallback() {
    var ta = document.createElement("textarea");
    ta.value = url;
    ta.style.position = "fixed";
    ta.style.opacity = "0";
    document.body.appendChild(ta);
    ta.select();
    try { document.execCommand("copy"); done(); } catch (e) { showToast(url); }
    document.body.removeChild(ta);
  }
}

// --- Owner-Löschen mit Reassign-Modal ---
function openOwnerDelete(scope, name) {
  var dlg = document.getElementById("owner-delete-dialog");
  if (!dlg) return;
  var odSection = document.getElementById("od-section");
  if (odSection) odSection.value = "owners";
  document.getElementById("od-name").value = name;
  var pidMatch = location.pathname.match(/projects\/(\d+)/);
  var odPid = document.getElementById("od-pid");
  if (odPid) odPid.value = scope === "project" && pidMatch ? pidMatch[1] : "";
  // hidden owner[]-Inputs aus den gecheckten Projekt-Owner-Checkboxen
  var form = document.getElementById("owner-delete-form");
  form.querySelectorAll('input[name="owner"]').forEach(function (el) { el.remove(); });
  if (scope === "project") {
    document.querySelectorAll('[data-testid^="project-agent-row-"]').forEach(function (row) {
      var chip = row.querySelector(".owner-chip");
      if (!chip) return;
      var hidden = document.createElement("input");
      hidden.type = "hidden";
      hidden.name = "owner";
      hidden.value = chip.textContent.trim();
      form.appendChild(hidden);
    });
    form.action = "/projects/" + (pidMatch ? pidMatch[1] : "") + "/settings";
  } else {
    form.action = "/settings";
  }
  var re = document.getElementById("od-reassign");
  re.innerHTML = "";
  var names = [];
  // Namen aus data-owner lesen — NICHT aus dem testid-Suffix, sonst wird
  // aus "qa-bot" das Ziel "bot".
  document.querySelectorAll('[data-testid^="project-agent-row-"], [data-testid^="global-owner-row-"]').forEach(function (li) {
    var n = li.getAttribute("data-owner");
    if (n && n !== name) names.push(n);
  });
  names.forEach(function (n) {
    var o = document.createElement("option");
    o.value = n; o.textContent = n;
    re.appendChild(o);
  });
  document.getElementById("od-hint").textContent = "Tasks von " + name + " werden auf den gewählten Agenten übertragen.";
  dlg.showModal();
}

// --- Lane-Focus: eine Lane über die volle Breite, dann retour ---
function toggleLaneFocus(laneId) {
  var board = document.querySelector(".board");
  if (!board) return;
  var pid = (location.pathname.match(/projects\/(\d+)/) || [])[1] || "0";
  var key = "ab-lane-focus-" + pid;
  var current = sessionStorage.getItem(key);
  if (String(current) === String(laneId)) {
    sessionStorage.removeItem(key);
    applyLaneFocus(board, "");
  } else {
    sessionStorage.setItem(key, String(laneId));
    applyLaneFocus(board, laneId);
  }
}

var appliedFocus = null;
function applyLaneFocus(board, laneId) {
  var lanes = board.querySelectorAll(".lane");
  var want = laneId ? String(laneId) : "";
  if (appliedFocus === want) {
    // Zustand prüfen: schon korrekt? dann nichts tun (kein Flackern)
    var ok = true;
    lanes.forEach(function (l) {
      var focused = l.dataset.laneId === want;
      if (focused !== l.classList.contains("lane-focused")) ok = false;
      var dispWant = want === "" || focused;
      if ((l.style.display === "none") === dispWant) ok = false;
    });
    if (ok) return;
  }
  appliedFocus = want;
  if (!laneId) {
    lanes.forEach(function (l) { l.classList.remove("lane-focused"); l.style.display = ""; });
    return;
  }
  lanes.forEach(function (l) {
    if (l.dataset.laneId === String(laneId)) {
      l.classList.add("lane-focused");
      l.style.display = "";
    } else {
      l.style.display = "none";
    }
  });
}

// Nach SSE-Refresh: Lane-Focus wieder anwenden
function reapplyLaneFocus() {
  var board = document.querySelector(".board");
  if (!board) return;
  var pid = (location.pathname.match(/projects\/(\d+)/) || [])[1] || "0";
  var f = sessionStorage.getItem("ab-lane-focus-" + pid);
  if (f) applyLaneFocus(board, f);
}
if (typeof window !== "undefined") {
  document.addEventListener("DOMContentLoaded", reapplyLaneFocus);
  window.addEventListener("hx-afterSwap", reapplyLaneFocus);
  setInterval(reapplyLaneFocus, 5000);
}

// --- Filter-Bar: search-clear ---
document.addEventListener("DOMContentLoaded", function () {
  var clear = document.querySelector('[data-testid="filter-text-clear"]');
  var input = document.querySelector('[data-testid="filter-text"]');
  if (clear && input) {
    clear.addEventListener("click", function () {
      input.value = "";
      input.dispatchEvent(new Event("input", { bubbles: true }));
    });
  }
});

// Dateiname im Label anzeigen, sobald gewählt
document.addEventListener("change", function (e) {
  if (e.target && e.target.id === "project-import-file") {
    var label = document.getElementById("project-import-label");
    if (label && e.target.files && e.target.files.length) {
      label.textContent = e.target.files[0].name;
    }
  }
});
