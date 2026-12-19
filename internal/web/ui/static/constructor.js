/* Фильтр по персонажам для списка отрядов конструктора.
   Тот же принцип, что в «Базовой линии» и «Боевой карточке»: клик по чипу
   включает персонажа, второй клик исключает, третий сбрасывает. */

(function () {
  "use strict";

  var root = document.querySelector("[data-constructor]");
  if (!root) return;

  var dataNode = document.getElementById("constructor-chars-data");
  var panel = document.getElementById("constructor-filters");
  var form = document.getElementById("constructor-form");
  var select = document.getElementById("constructor-team");
  var counter = document.getElementById("constructor-count");
  var empty = document.getElementById("constructor-empty");
  var result = document.getElementById("constructor-result");
  if (!dataNode || !panel || !form || !select) return;

  var chars;
  try {
    chars = JSON.parse(dataNode.textContent);
  } catch (err) {
    return;
  }
  if (!Array.isArray(chars) || !chars.length) return;

  var options = Array.prototype.slice.call(select.options);
  var total = options.length;
  var counts = new Map();
  chars.forEach(function (c) { counts.set(c.name, c.count); });

  var state = { inc: new Set(), exc: new Set() };
  var chipEls = new Map();

  /* ---------- URL и скрытые поля ---------- */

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

  function filterParams() {
    var params = new URLSearchParams();
    Array.from(state.inc).sort().forEach(function (name) { params.append("inc", name); });
    Array.from(state.exc).sort().forEach(function (name) { params.append("exc", name); });
    return params;
  }

  function writeURL() {
    var params = filterParams();
    var current = select.options[select.selectedIndex];
    if (current && !current.disabled) params.set("team", select.value);
    var query = params.toString();
    history.replaceState(null, "", location.pathname + (query ? "?" + query : "") + location.hash);
  }

  function syncFields() {
    Array.prototype.forEach.call(form.querySelectorAll('input[data-filter="1"]'), function (el) {
      el.remove();
    });
    Array.from(state.inc).sort().forEach(function (name) {
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = "inc";
      input.value = name;
      input.dataset.filter = "1";
      form.appendChild(input);
    });
    Array.from(state.exc).sort().forEach(function (name) {
      var input = document.createElement("input");
      input.type = "hidden";
      input.name = "exc";
      input.value = name;
      input.dataset.filter = "1";
      form.appendChild(input);
    });
  }

  /* ---------- слова ---------- */

  function plural(n, one, few, many) {
    if (n % 10 === 1 && n % 100 !== 11) return one;
    if (n % 10 >= 2 && n % 10 <= 4 && !(n % 100 >= 12 && n % 100 <= 14)) return few;
    return many;
  }

  /* ---------- панель ---------- */

  var head = document.createElement("div");
  head.className = "filter-head";

  var title = document.createElement("b");
  title.textContent = "Персонажи в отряде";

  var hint = document.createElement("span");
  hint.className = "filter-hint";
  hint.textContent = "клик: включить → исключить → сброс";

  var actions = document.createElement("span");
  actions.className = "filter-actions";

  var reset = document.createElement("button");
  reset.type = "button";
  reset.className = "btn ghost sm";
  reset.textContent = "Сбросить";

  var shown = document.createElement("span");
  shown.className = "filter-count";
  shown.setAttribute("aria-live", "polite");

  actions.appendChild(reset);
  actions.appendChild(shown);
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

  function matches(option) {
    var set = new Set((option.dataset.chars || "").split("|").filter(Boolean));
    var inc = Array.from(state.inc);
    var exc = Array.from(state.exc);
    return inc.every(function (name) { return set.has(name); }) &&
      !exc.some(function (name) { return set.has(name); });
  }

  function setCount(text) {
    shown.textContent = text;
    if (counter) counter.textContent = text;
  }

  function apply() {
    var visible = [];
    options.forEach(function (option) {
      var ok = matches(option);
      option.hidden = !ok;
      option.disabled = !ok;
      if (ok) visible.push(option);
    });

    syncFields();
    var active = Array.from(state.inc).length + Array.from(state.exc).length;

    if (!visible.length) {
      form.hidden = true;
      select.disabled = true;
      if (result) result.hidden = true;
      if (empty) empty.hidden = false;
      setCount("0 из " + total);
      writeURL();
      return;
    }

    form.hidden = false;
    select.disabled = false;
    if (empty) empty.hidden = true;
    if (result) result.hidden = false;

    var current = select.options[select.selectedIndex];
    if (!current || current.disabled) {
      // Новый отряд — перезагружаем страницу: old_team в форме заставит
      // сервер игнорировать старые значения c_/w_/a_/p_ от прежнего отряда.
      select.value = visible[0].value;
      form.submit();
      return;
    }

    setCount(active
      ? "Показано " + visible.length + " из " + total
      : "Все " + total + " " + plural(total, "отряд", "отряда", "отрядов"));
    writeURL();
  }

  function resetAll() {
    state.inc.clear();
    state.exc.clear();
    paint();
    apply();
  }

  reset.addEventListener("click", resetAll);

  window.addEventListener("popstate", function () {
    readURL();
    paint();
    apply();
  });

  /* ---------- запуск ---------- */

  readURL();
  paint();
  apply();
})();
