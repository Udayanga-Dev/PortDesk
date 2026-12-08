import { listPorts, probe, terminate } from "./api.js";

const byId = (id) => document.getElementById(id);
const sockets = byId("sockets");
const search = byId("search");
const filters = [...document.querySelectorAll("[data-filter]")];
const live = byId("live");
const inventoryError = byId("inventory-error");
const refreshPeriod = 2000;
let allRows = [];
let workbenchPID;
let selectedFilter = "all";
let lastSnapshot;
let refreshInFlight = false;
let pendingKill = "";
let killing = false;

byId("address").textContent = location.host;

let theme = "aluminum";
try {
  if (localStorage.getItem("portdesk-theme") === "carbon") theme = "carbon";
} catch {
  // The toggle still works when storage is disabled.
}
renderTheme();

byId("theme").addEventListener("click", () => {
  theme = theme === "carbon" ? "aluminum" : "carbon";
  renderTheme();
  try {
    localStorage.setItem("portdesk-theme", theme);
  } catch {
    // Keep the current theme for the lifetime of this tab.
  }
});

function renderTheme() {
  document.documentElement.dataset.theme = theme;
  byId("theme").setAttribute("aria-pressed", String(theme === "carbon"));
  byId("theme-label").textContent = theme === "carbon" ? "Aluminum light" : "Carbon dark";
}

function node(tag, text, className) {
  const item = document.createElement(tag);
  if (text !== undefined) item.textContent = text;
  if (className) item.className = className;
  return item;
}

function memory(bytes) {
  return bytes ? `${(bytes / 1048576).toFixed(1)} MiB` : "—";
}

function identity(row) {
  return [row.port, row.protocol, row.bind, row.pid, row.started_at].join("|");
}

function setLive(state, label) {
  if (live.dataset.state !== state) {
    live.dataset.state = state;
    live.lastElementChild.textContent = label;
  }
}

function setError(element, message) {
  element.textContent = message;
  element.hidden = !message;
}

async function refresh() {
  if (refreshInFlight) return;
  refreshInFlight = true;
  try {
    const { ports, process_id } = await listPorts();
    const snapshot = JSON.stringify(ports);
    const changed = snapshot !== lastSnapshot;
    lastSnapshot = snapshot;
    allRows = ports;
    workbenchPID = process_id;
    setLive("live", "Live");
    const count = ports.filter((row) => row.exposed).length;
    byId("total").textContent = ports.length;
    byId("local").textContent = ports.length - count;
    byId("exposed").textContent = count;
    byId("sampled").textContent = `Updated ${new Date().toLocaleTimeString()}`;
    if (changed) renderSockets();
  } catch (error) {
    setLive("offline", "Refresh failed");
    if (lastSnapshot === undefined) {
      byId("socket-empty").textContent = error.message || "Socket inventory unavailable.";
    }
  } finally {
    refreshInFlight = false;
  }
}

function matches(row, query) {
  if (selectedFilter === "exposed" && !row.exposed) return false;
  if (selectedFilter === "local" && row.exposed) return false;
  const scope = row.exposed ? "exposed" : "local";
  return [row.port, row.protocol, row.bind, row.process, row.pid, scope]
    .some((value) => String(value ?? "").toLowerCase().includes(query));
}

function renderSockets() {
  const previousFocus = sockets.contains(document.activeElement)
    ? document.activeElement.dataset.focus
    : undefined;
  const query = search.value.trim().toLowerCase();
  const visibleRows = allRows.filter((row) => matches(row, query));
  const fragment = document.createDocumentFragment();
  for (const row of visibleRows) {
    const id = identity(row);
    fragment.append(socketRow(row, id));
    if (pendingKill === id) fragment.append(confirmation(row, id));
  }
  sockets.replaceChildren(fragment);

  const empty = byId("socket-empty");
  empty.hidden = visibleRows.length > 0;
  empty.textContent = allRows.length ? "No sockets match these filters." : "No listening sockets found.";
  byId("shown").textContent = `${visibleRows.length} of ${allRows.length} sockets`;
  if (previousFocus) focusAction(previousFocus);
}

function focusAction(key) {
  const button = [...sockets.querySelectorAll("[data-focus]")].find((item) => item.dataset.focus === key);
  button?.focus({ preventScroll: true });
}

function socketRow(row, id) {
  const tr = node("tr");
  const bind = node("td", row.bind, "socket-meta");
  const name = node("td", row.process || "—");
  bind.title = row.bind;
  name.title = row.process;
  const badge = node("span", row.exposed ? "EXPOSED" : "LOCAL", row.exposed ? "scope exposed" : "scope");
  const scope = node("td");
  scope.append(badge);

  const action = node("td");
  if (row.pid > 4 && row.pid !== workbenchPID && row.started_at) {
    const button = node("button", "Kill", "terminate");
    button.type = "button";
    button.dataset.focus = `kill-${id}`;
    button.disabled = killing;
    button.setAttribute("aria-label", `Terminate ${row.process || "process"} (PID ${row.pid}, port ${row.port})`);
    button.setAttribute("aria-expanded", String(pendingKill === id));
    button.addEventListener("click", () => {
      setError(inventoryError, "");
      pendingKill = pendingKill === id ? "" : id;
      renderSockets();
      focusAction(pendingKill ? `confirm-${id}` : `kill-${id}`);
    });
    action.append(button);
  } else {
    const unavailable = node("span", "—", "action-na");
    unavailable.title = row.pid <= 4 || row.pid === workbenchPID ? "Process protected or unavailable" : "Process identity unavailable";
    action.append(unavailable);
  }
  tr.append(
    node("td", row.port, "port-number"), node("td", row.protocol, "socket-meta"), bind, scope,
    node("td", row.pid > 0 ? row.pid : "—", "socket-meta"), name,
    node("td", memory(row.memory_bytes), "socket-meta"), action,
  );
  return tr;
}

function confirmation(row, id) {
  const tr = node("tr", undefined, "confirmation");
  const cell = node("td");
  cell.colSpan = 8;
  const actions = node("div", undefined, "confirm-inner");
  const confirm = node("button", killing ? "Terminating…" : "Confirm kill", "terminate danger");
  const cancel = node("button", "Cancel", "terminate");
  for (const button of [confirm, cancel]) {
    button.type = "button";
    button.disabled = killing;
  }
  confirm.dataset.focus = `confirm-${id}`;
  cancel.dataset.focus = `cancel-${id}`;
  confirm.addEventListener("click", async () => {
    killing = true;
    renderSockets();
    try {
      await terminate(row);
      pendingKill = "";
      await refresh();
    } catch (error) {
      setError(inventoryError, error.message);
    } finally {
      killing = false;
      renderSockets();
      focusAction(`kill-${id}`);
    }
  });
  cancel.addEventListener("click", () => {
    pendingKill = "";
    renderSockets();
    focusAction(`kill-${id}`);
  });
  actions.append(node("span", `Terminate ${row.process || "process"} (PID ${row.pid})?`), confirm, cancel);
  cell.append(actions);
  tr.append(cell);
  return tr;
}

search.addEventListener("input", renderSockets);
for (const button of filters) {
  button.addEventListener("click", () => {
    selectedFilter = button.dataset.filter;
    for (const filter of filters) filter.setAttribute("aria-pressed", String(filter === button));
    renderSockets();
  });
}

const probeForm = byId("probe-form");
const startProbe = byId("run");
const cancelProbe = byId("cancel-probe");
const probeEmpty = byId("probe-empty");
const probeError = byId("probe-error");
const probeMessage = byId("probe-message");
const probeSummary = byId("probe-summary");
const resultsScroll = byId("results-scroll");
const resultsTable = byId("results");
let scan;
let resultRows = [];
let resultLimit = 100;

probeForm.addEventListener("submit", async (event) => {
  event.preventDefault();
  if (scan) return;
  scan = new AbortController();
  startProbe.disabled = true;
  cancelProbe.hidden = false;
  probeSummary.textContent = "";
  probeEmpty.hidden = false;
  probeEmpty.dataset.running = "";
  probeMessage.textContent = "Probing endpoints…";
  resultsScroll.hidden = true;
  byId("result-more").hidden = true;
  setError(probeError, "");

  try {
    resultRows = await probe(byId("host").value, byId("ports").value, scan.signal);
    resultLimit = 100;
    renderResults();
    resultsScroll.scrollTop = 0;
  } catch (error) {
    if (error.name === "AbortError") {
      probeMessage.textContent = "Probe cancelled.";
    } else {
      probeEmpty.hidden = true;
      setError(probeError, error.message);
    }
  } finally {
    scan = undefined;
    startProbe.disabled = false;
    cancelProbe.hidden = true;
    delete probeEmpty.dataset.running;
  }
});

cancelProbe.addEventListener("click", () => scan?.abort());
byId("result-more").addEventListener("click", () => {
  resultLimit += 100;
  renderResults();
});

function renderResults() {
  const max = resultRows.reduce((scale, result) => Math.max(scale, result.latency_ms), 0.01);
  const fragment = document.createDocumentFragment();
  for (const result of resultRows.slice(0, resultLimit)) {
    const tr = node("tr");
    const latency = node("div", undefined, "latency");
    const status = node("td", result.status);
    if (result.status === "OPEN") {
      status.dataset.open = "";
      latency.dataset.open = "";
    }
    const track = node("div", undefined, "latency-track");
    track.setAttribute("aria-hidden", "true");
    const bar = node("i");
    bar.style.width = `${result.latency_ms / max * 100}%`;
    track.append(bar);
    latency.append(node("span", `${result.latency_ms.toFixed(2)} ms`), track);
    const cell = node("td");
    cell.append(latency);
    tr.append(node("td", result.port), status, cell);
    fragment.append(tr);
  }
  resultsTable.replaceChildren(fragment);
  const open = resultRows.filter((result) => result.status === "OPEN").length;
  probeSummary.textContent = `${open} / ${resultRows.length} open`;
  resultsScroll.hidden = false;
  probeEmpty.hidden = true;
  byId("result-more").hidden = resultRows.length <= resultLimit;
}

void refresh();
setInterval(refresh, refreshPeriod);
