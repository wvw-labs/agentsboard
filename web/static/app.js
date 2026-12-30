// AgentsBoard Frontend: Theme, SortableJS Drag & Drop, Task-Dialog, Toast.
(function () {
  "use strict";

  // --- Theme ---
  var root = document.documentElement;
  var toggle = document.getElementById("theme-toggle");
  function currentTheme() {
    var stored = null;
    try { stored = localStorage.getItem("ab-theme"); } catch (e) {}
    if (stored) return stored;
    return window.matchMedia("(prefers-color-scheme: dark)").matches ? "dark" : "light";
  }
  if (toggle) {
    toggle.addEventListener("click", function () {
      var next = currentTheme() === "dark" ? "light" : "dark";
      root.setAttribute("data-theme", next);
      try { localStorage.setItem("ab-theme", next); } catch (e) {}
    });
  }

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
                showToast("Verschieben fehlgeschlagen: " + msg.trim());
                location.reload();
              });
            }
          }).catch(function () {
            showToast("Netzwerkfehler beim Verschieben.");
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

  document.addEventListener("DOMContentLoaded", initBoard);
})();
  // Lösch-Modal: Bestätigung erst bei exakt getipptem Projektnamen
  document.addEventListener('input', function (e) {
    var input = e.target;
    if (input && input.getAttribute('data-testid') === 'delete-project-name') {
      var confirm = document.getElementById('delete-project-confirm');
      if (confirm) confirm.disabled = input.value !== input.getAttribute('data-expected');
    }
  });
