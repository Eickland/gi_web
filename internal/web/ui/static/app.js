/* Фильтр по персонажам и список отрядов одного ДД.
   Работает как надстройка: без JS страница показывает все отряды. */

(function () {
  "use strict";

  var catalog = document.querySelector("[data-catalog]");
  if (!catalog) return;

  var dataNode = document.getElementById("chars-data");
  var panel = document.getElementById("filters");
  var empty = document.getElementById("empty");
  if (!dataNode || !panel) return;

  var chars;
  try {
    chars = JSON.parse(dataNode.textContent);
  } catch (err) {
    return;
  }
  if (!Array.isArray(chars)) return;

  var rows = Array.prototype.slice.call(catalog.querySelectorAll("tr[data-chars]"));
  var dds = Array.prototype.slice.call(catalog.querySelectorAll("[data-dd]"));
  var counts = new Map();
  chars.forEach(function (c) { counts.set(c.name, c.count); });

  var state = { inc: new Set(), exc: new Set() };
  var chipEls = new Map();

  /* ---------- URL ---------- */

  function readURL() {
    var params = new URLSearchParams(location.search);
    state.inc = new Set();
    state.exc = new Set();
    params.getAll("inc").forEach(function (name) {
      if (counts.has(name)) state.inc.add(name);
    });
    params.getAll("exc").forEach(function (name) {
      if (counts.has(name)) state.exc.add(name);
    });
  }

  function writeURL() {
    var params = new URLSearchParams();
    Array.from(state.inc).sort().forEach(function (name) { params.append("inc", name); });
    Array.from(state.exc).sort().forEach(function (name) { params.append("exc", name); });
    var q = params.toString();
    history.replaceState(null, "", location.pathname + (q ? "?" + q : "") + location.hash);
  }

  /* ---------- слова ---------- */

  function plural(n, one, few, many) {
    if (n % 10 === 1 && n % 100 !== 11) return one;
    if (n % 10 >= 2 && n % 10 <= 4 && !(n % 100 >= 12 && n % 100 <= 14)) return few;
    return many;
  }

  /* ---------- панель фильтра ---------- */

  var head = document.createElement("div");
  head.className = "filter-head";

  var title = document.createElement("b");
  title.textContent = "Персонажи";

  var hint = document.createElement("span");
  hint.className = "filter-hint";
  hint.textContent = "клик: включить → исключить → сброс";

  var actions = document.createElement("span");
  actions.className = "filter-actions";

  var reset = document.createElement("button");
  reset.type = "button";
  reset.className = "btn ghost sm";
  reset.textContent = "Сбросить";

  var counter = document.createElement("span");
  counter.className = "filter-count";
  counter.setAttribute("aria-live", "polite");

  actions.appendChild(reset);
  actions.appendChild(counter);
  head.appendChild(title);
  head.appendChild(hint);
  head.appendChild(actions);
  panel.appendChild(head);

  var chips = document.createElement("div");
  chips.className = "chips";
  chips.setAttribute("role", "group");
  chips.setAttribute("aria-label", "Персонажи в отряде");
  panel.appendChild(chips);

  chars.forEach(function (c) {
    var button = document.createElement("button");
    button.type = "button";
    button.className = "chip";
    button.dataset.char = c.name;
    button.setAttribute("aria-pressed", "false");

    var name = document.createElement("span");
    name.className = "name";
    name.textContent = c.name;

    var n = document.createElement("span");
    n.className = "n";
    n.textContent = String(c.count);

    button.appendChild(name);
    button.appendChild(n);
    button.addEventListener("click", function () { cycle(c.name); });
    chips.appendChild(button);
    chipEls.set(c.name, button);
  });

  panel.hidden = false;

  function stateOf(name) {
    if (state.inc.has(name)) return "inc";
    if (state.exc.has(name)) return "exc";
    return "";
  }

  function cycle(name) {
    var current = stateOf(name);
    state.inc.delete(name);
    state.exc.delete(name);
    if (current === "") {
      state.inc.add(name);
    } else if (current === "inc") {
      state.exc.add(name);
    }
    paint();
    apply();
    writeURL();
  }

  function paint() {
    chipEls.forEach(function (el, name) {
      var s = stateOf(name);
      el.dataset.state = s;
      el.setAttribute("aria-pressed", s ? "true" : "false");
      var label = name + " (" + counts.get(name) + " " +
        plural(counts.get(name), "отряд", "отряда", "отрядов") + ")";
      if (s === "inc") {
        label += ", включён";
        el.title = "Включён: отряд должен содержать " + name + ". Нажмите, чтобы исключить.";
      } else if (s === "exc") {
        label += ", исключён";
        el.title = "Исключён: отряд без " + name + ". Нажмите, чтобы сбросить.";
      } else {
        el.title = "Нажмите, чтобы оставить только отряды с " + name + ".";
      }
      el.setAttribute("aria-label", label);
    });
  }

  function apply() {
    var inc = Array.from(state.inc);
    var exc = Array.from(state.exc);
    var total = rows.length;
    var shown = 0;
    var visibleByDD = new Map();

    rows.forEach(function (row) {
      var set = new Set(row.dataset.chars.split("|"));
      var ok = inc.every(function (ch) { return set.has(ch); }) &&
        !exc.some(function (ch) { return set.has(ch); });
      row.hidden = !ok;
      if (ok) {
        shown++;
        var dd = row.closest("[data-dd]");
        visibleByDD.set(dd, (visibleByDD.get(dd) || 0) + 1);
      }
    });

    dds.forEach(function (dd) {
      var n = visibleByDD.get(dd) || 0;
      dd.hidden = n === 0;
      var label = dd.querySelector(".dd-count");
      if (!label) return;
      if (inc.length || exc.length) {
        label.textContent = n + " из " + dd.dataset.total;
      } else {
        label.textContent = label.dataset.totalLabel;
      }
    });

    if (inc.length || exc.length) {
      counter.textContent = "Показано " + shown + " из " + total;
    } else {
      counter.textContent = "Все " + total + " " + plural(total, "отряд", "отряда", "отрядов");
    }

    if (empty) empty.hidden = shown !== 0;
  }

  function resetAll() {
    state.inc.clear();
    state.exc.clear();
    paint();
    apply();
    writeURL();
  }

  reset.addEventListener("click", resetAll);
  var emptyReset = document.getElementById("empty-reset");
  if (emptyReset) emptyReset.addEventListener("click", resetAll);

  window.addEventListener("popstate", function () {
    readURL();
    paint();
    apply();
  });

  /* ---------- диалог одного ДД ---------- */

  var dialog = document.getElementById("dd-dialog");
  var dialogTitle = document.getElementById("dd-dialog-title");
  var dialogBody = document.getElementById("dd-dialog-body");
  var dialogClose = document.getElementById("dd-dialog-close");

  function openDD(dd) {
    if (!dialog || !dialogBody) return;
    var table = dd.querySelector("table.teams");
    if (!table) return;
    var clone = table.cloneNode(true);
    Array.prototype.forEach.call(clone.querySelectorAll("tr[hidden]"), function (tr) {
      tr.remove();
    });
    var heading = dd.querySelector("h2");
    if (dialogTitle && heading) dialogTitle.textContent = heading.textContent + " · отряды";
    dialogBody.replaceChildren(clone);
    dialog.showModal();
    document.documentElement.classList.add("dialog-open");
  }

  Array.prototype.forEach.call(catalog.querySelectorAll("[data-dd-open]"), function (button) {
    button.addEventListener("click", function () {
      var dd = button.closest("[data-dd]");
      if (dd) openDD(dd);
    });
  });

  if (dialog) {
    dialog.addEventListener("click", function (event) {
      if (event.target === dialog) dialog.close();
    });
    dialog.addEventListener("close", function () {
      document.documentElement.classList.remove("dialog-open");
    });
    if (dialogClose) dialogClose.addEventListener("click", function () { dialog.close(); });
  }

  /* ---------- запуск ---------- */

  readURL();
  paint();
  apply();
  writeURL();
})();
