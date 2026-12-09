import { listPorts, socketDetails, terminate } from "./api.js";
import { byId, node, setError } from "./dom.js";

const sockets = byId("sockets");
const search = byId("search");
const scopeGroup = byId("scopes");
const scopes = [...scopeGroup.querySelectorAll("[data-filter]")];
const protocols = [...document.querySelectorAll("[data-protocol]")];
const live = byId("live");
const inventoryError = byId("inventory-error");
const copyJSON = byId("copy-json");
const socketEmpty = byId("socket-empty");
const sampled = byId("sampled");
const feedback = byId("inventory-feedback");
const refreshPeriod = 2000;
const developerProcesses = new Set([
  "node", "nodejs", "java", "javaw", "dotnet", "rust", "rustc", "rustup", "cargo", "bun", "deno",
  "postgres", "postgresql", "mysql", "mysqld", "mariadb", "mariadbd", "redis",
  "nginx", "vite", "next", "httpd", "apache", "apache2", "caddy", "iisexpress", "w3wp", "uvicorn", "gunicorn", "docker",
]);
const versionedRuntime = /^(?:(?:go|php|ruby)(?:\d+(?:\.\d+)*)?|python(?:\d+(?:\.\d+)*)?w?)$/;
const windowsSystemPath = /^(?:[a-z]:)?\/(?:windows|winnt|systemroot|program files(?: \(x86\))?\/(?:windows defender|windows nt|common files\/microsoft shared)|programdata\/microsoft\/windows defender)(?:\/|$)/;
const unixSystemPath = /^\/(?:bin|sbin|usr|lib\d*|libexec|etc|run|system|library\/apple)(?:\/|$)/;
let allRows = [];
let entries = new Map();
let rowSequence = 0;
let workbenchPID;
let scope = "all";
let protocol = "";
let paused = false;
let poll;
let expanded;
let pendingKill;
let killing = false;
let feedbackTimer;

function memory(bytes) {
  return bytes ? `${(bytes / 1048576).toFixed(1)} MiB` : "—";
}

function identity(row) {
  return [row.port, row.protocol, row.bind, row.pid, row.started_at].join("|");
}

function setLive(state, label) {
  live.dataset.state = state;
  live.lastElementChild.textContent = label;
  const action = state === "paused" ? "Resume auto-refresh" : "Pause auto-refresh";
  live.setAttribute("aria-label", `${label}. ${action}`);
  live.title = action;
}

function summarize() {
  const processes = new Map();
  let exposed = 0;
  for (const row of allRows) {
    if (row.exposed) exposed++;
    if (row.pid > 0 && row.memory_bytes) processes.set(row.pid, row.memory_bytes);
  }
  const rss = [...processes.values()].reduce((sum, bytes) => sum + bytes, 0);
  byId("total").textContent = allRows.length;
  byId("local").textContent = allRows.length - exposed;
  byId("exposed").textContent = exposed;
  byId("total-memory").textContent = memory(rss);
}

async function refresh() {
  if (paused || poll) return;
  const request = new AbortController();
  poll = request;
  try {
    const { ports, process_id } = await listPorts(request.signal);
    if (request !== poll) return;
    allRows = ports;
    workbenchPID = process_id;
    setLive("live", "Live");
    summarize();
    sampled.textContent = `Updated ${new Date().toLocaleTimeString()}`;
    copyJSON.disabled = false;
    renderSockets();
  } catch (error) {
    if (request !== poll) return;
    setLive("offline", "Refresh failed");
    if (workbenchPID === undefined) {
      socketEmpty.textContent = error.message || "Socket inventory unavailable.";
    }
  } finally {
    if (request === poll) poll = undefined;
  }
}

function filteredRows() {
  const query = search.value.trim().toLowerCase();
  return allRows.filter((row) => {
    if (scope === "dev" && !isDeveloperSocket(row)) return false;
    if ((scope === "local" && row.exposed) || (scope === "exposed" && !row.exposed)) return false;
    if (protocol && row.protocol !== protocol) return false;
    const exposure = row.exposed ? "exposed" : "local";
    return [row.port, row.protocol, row.bind, row.process, row.pid, exposure, row.executable_path]
      .some((value) => String(value ?? "").toLowerCase().includes(query));
  });
}

function isDeveloperSocket(row) {
  const path = (row.executable_path ?? "").toLowerCase().replaceAll("\\", "/").replace(/^\/\/[?.]\//, "");
  const basename = path.slice(path.lastIndexOf("/") + 1);
  for (const process of [row.process, basename]) {
    const name = (process ?? "").toLowerCase().replace(/\.exe$/, "").split(/[-_\s]/, 1)[0];
    if (developerProcesses.has(name) || versionedRuntime.test(name) || name.startsWith("com.docker.")) return true;
  }
  if (!path || windowsSystemPath.test(path)) return false;
  if (/^(?:[a-z]:\/|\/\/)/.test(path)) return true;
  return path.startsWith("/usr/local/") || (path.startsWith("/") && !unixSystemPath.test(path));
}

function renderSockets() {
  const focused = document.activeElement;
  const rows = filteredRows();
  const nextEntries = new Map();
  const ordered = [];
  for (const row of rows) {
    const key = identity(row);
    const entry = entries.get(key) ?? createSocketRow(row, key);
    updateSocketRow(entry, row);
    nextEntries.set(key, entry);
    ordered.push(entry.element);
    if (entry.drawer) ordered.push(entry.drawer.element);
    if (entry === pendingKill) {
      const confirm = entry.confirmation ??= createConfirmation(entry);
      confirm.submit.disabled = killing;
      confirm.cancel.disabled = killing;
      confirm.submit.textContent = killing ? "Terminating…" : "Confirm kill";
      ordered.push(confirm.element);
    }
  }

  if (expanded && !nextEntries.has(expanded.key)) closeDrawer(expanded);
  if (pendingKill && !nextEntries.has(pendingKill.key)) pendingKill = undefined;
  entries = nextEntries;
  syncRows(ordered);
  if (document.activeElement !== focused && sockets.contains(focused)) {
    focused.focus({ preventScroll: true });
  }

  socketEmpty.hidden = rows.length > 0;
  if (workbenchPID !== undefined) {
    socketEmpty.textContent = allRows.length ? "No sockets match these filters." : "No listening sockets found.";
    byId("shown").textContent = `${rows.length} of ${allRows.length} sockets`;
  }
}

function syncRows(ordered) {
  // Reuse live rows so refreshes preserve focus and in-progress drawers.
  let next = sockets.firstElementChild;
  for (const row of ordered) {
    if (row === next) next = next.nextElementSibling;
    else sockets.insertBefore(row, next);
  }
  while (next) {
    const extra = next;
    next = extra.nextElementSibling;
    extra.remove();
  }
}

function createSocketRow(row, key) {
  const element = node("tr", undefined, "socket-row");
  const drawerID = `socket-drawer-${++rowSequence}`;
  const toggle = node("button", row.port, "row-toggle port-number");
  toggle.type = "button";
  toggle.setAttribute("aria-label", `Inspect ${row.protocol} port ${row.port}, PID ${row.pid || "unknown"}`);
  toggle.setAttribute("aria-expanded", "false");
  const port = node("td", undefined, "port-column");
  port.append(toggle);

  const bind = node("td", row.bind, "socket-meta");
  bind.title = row.bind;
  const scopeCell = node("td");
  scopeCell.append(node("span", row.exposed ? "EXPOSED" : "LOCAL", row.exposed ? "scope exposed" : "scope"));
  const name = node("td", undefined, "process-name");
  const rss = node("td", undefined, "socket-meta numeric numeric-column");
  const action = node("td", undefined, "socket-action");
  const entry = { key, drawerID, row, element, toggle, name, rss };
  if (row.pid > 4 && row.pid !== workbenchPID && row.started_at) {
    const button = node("button", "Kill", "control terminate");
    button.type = "button";
    button.setAttribute("aria-label", `Terminate ${row.process || "process"} (PID ${row.pid}, port ${row.port})`);
    button.setAttribute("aria-expanded", "false");
    button.addEventListener("click", () => {
      setError(inventoryError, "");
      pendingKill = pendingKill === entry ? undefined : entry;
      renderSockets();
      (pendingKill ? entry.confirmation.submit : button).focus();
    });
    action.append(button);
    entry.kill = button;
  } else {
    const unavailable = node("span", "—", "action-na");
    unavailable.title = row.pid <= 4 || row.pid === workbenchPID ? "Process protected or unavailable" : "Process identity unavailable";
    action.append(unavailable);
  }

  toggle.addEventListener("click", () => toggleDrawer(entry));
  element.addEventListener("click", (event) => {
    if (event.target.closest("button, a") || window.getSelection()?.toString()) return;
    toggleDrawer(entry);
    toggle.focus({ preventScroll: true });
  });
  element.append(port, node("td", row.protocol, "socket-meta"), bind, scopeCell,
    node("td", row.pid > 0 ? row.pid : "—", "socket-meta numeric numeric-column"), name, rss, action);
  return entry;
}

function updateSocketRow(entry, row) {
  if (entry.name.textContent !== (row.process || "—")) {
    entry.name.textContent = row.process || "—";
    entry.name.title = row.process;
  }
  const resident = memory(row.memory_bytes);
  if (entry.rss.textContent !== resident) entry.rss.textContent = resident;
  if (entry.kill) {
    entry.kill.disabled = killing;
    entry.kill.setAttribute("aria-expanded", String(pendingKill === entry));
  }
  entry.row = row;
}

function toggleDrawer(entry) {
  const close = expanded === entry;
  if (expanded) closeDrawer(expanded);
  if (close) return;

  const drawer = entry.drawer ??= createDrawer(entry);
  expanded = entry;
  renderSockets();
  drawer.element.dataset.open = "true";
  drawer.body.inert = false;
  drawer.body.setAttribute("aria-hidden", "false");
  entry.toggle.setAttribute("aria-controls", entry.drawerID);
  entry.toggle.setAttribute("aria-expanded", "true");
  entry.element.dataset.expanded = "true";
  void loadDetails(entry, drawer);
}

function closeDrawer(entry) {
  const drawer = entry.drawer;
  drawer.request?.abort();
  drawer.request = undefined;
  drawer.element.dataset.open = "false";
  drawer.body.inert = true;
  drawer.body.setAttribute("aria-hidden", "true");
  entry.toggle.setAttribute("aria-expanded", "false");
  delete entry.element.dataset.expanded;
  expanded = undefined;
}

function createDrawer(entry) {
  const { row } = entry;
  const element = node("tr", undefined, "drawer-row");
  const cell = node("td");
  cell.colSpan = 8;
  const frame = node("div", undefined, "drawer-frame");
  const body = node("div", undefined, "drawer-body");
  body.id = entry.drawerID;
  body.inert = true;
  body.setAttribute("aria-hidden", "true");
  const content = node("div", undefined, "drawer-content");
  const fields = node("dl", undefined, "drawer-fields");
  const drawer = { element, body, error: node("p", undefined, "detail-error") };
  for (const [key, label] of [
    ["local", "Local address"], ["remote", "Remote address"],
    ["executable", "Executable path"], ["command", "Command line arguments"],
  ]) {
    const group = node("div", undefined, key === "executable" || key === "command" ? "drawer-line" : "");
    const value = node("dd", "—", "mono");
    group.append(node("dt", label), value);
    fields.append(group);
    drawer[key] = value;
  }
  drawer.error.hidden = true;
  drawer.error.setAttribute("role", "status");

  const actions = node("div", undefined, "drawer-actions");
  const copyPID = node("button", "Copy PID", "control");
  copyPID.type = "button";
  copyPID.disabled = row.pid <= 0;
  bindCopy(copyPID, () => String(row.pid), "PID copied");
  const copyPort = node("button", "Copy port", "control");
  copyPort.type = "button";
  bindCopy(copyPort, () => String(row.port), "Port copied");
  if (row.protocol === "TCP") {
    const target = `http://localhost:${row.port}`;
    const link = node("a", `Open ${target} ↗`, "control");
    link.href = target;
    link.target = "_blank";
    link.rel = "noopener noreferrer";
    const copyURL = node("button", "Copy URL", "control");
    copyURL.type = "button";
    bindCopy(copyURL, () => target, "URL copied");
    actions.append(link, copyURL);
  }
  actions.append(copyPID, copyPort);

  content.append(fields, drawer.error, actions);
  body.append(content);
  frame.append(body);
  cell.append(frame);
  element.append(cell);
  return drawer;
}

async function loadDetails(entry, drawer) {
  const request = new AbortController();
  drawer.request = request;
  const { row } = entry;
  const local = row.bind.includes(":") ? `[${row.bind}]` : row.bind;
  drawer.local.textContent = `${local}:${row.port}`;
  drawer.remote.textContent = "—";
  drawer.executable.textContent = row.executable_path || "Loading…";
  drawer.command.textContent = "Loading…";
  setError(drawer.error, "");
  try {
    const details = await socketDetails(row, request.signal);
    if (drawer.request !== request) return;
    drawer.local.textContent = details.local_address;
    drawer.remote.textContent = details.remote_address || (details.peer_unknown ? "Unavailable on this platform" : "No connected peer");
    drawer.executable.textContent = details.executable_path || row.executable_path || "Unavailable";
    drawer.command.textContent = details.command_line || "Unavailable";
  } catch (error) {
    if (drawer.request !== request) return;
    drawer.executable.textContent = row.executable_path || "Unavailable";
    drawer.command.textContent = "Unavailable";
    setError(drawer.error, error.message);
  } finally {
    if (drawer.request === request) drawer.request = undefined;
  }
}

function createConfirmation(entry) {
  const element = node("tr", undefined, "confirmation");
  const cell = node("td");
  cell.colSpan = 8;
  const actions = node("div", undefined, "confirm-inner");
  const submit = node("button", "Confirm kill", "control terminate danger");
  const cancel = node("button", "Cancel", "control terminate");
  submit.type = cancel.type = "button";
  submit.addEventListener("click", async () => {
    killing = true;
    renderSockets();
    try {
      await terminate(entry.row);
      pendingKill = undefined;
      announce("Termination requested");
      void refresh();
    } catch (error) {
      setError(inventoryError, error.message);
    } finally {
      killing = false;
      renderSockets();
      (pendingKill === entry ? submit : entry.kill).focus({ preventScroll: true });
    }
  });
  cancel.addEventListener("click", () => {
    pendingKill = undefined;
    renderSockets();
    entry.kill.focus({ preventScroll: true });
  });
  actions.append(node("span", `Terminate ${entry.row.process || "process"} (PID ${entry.row.pid})?`), submit, cancel);
  cell.append(actions);
  element.append(cell);
  return { element, submit, cancel };
}

function announce(message) {
  clearTimeout(feedbackTimer);
  feedback.textContent = message;
  feedbackTimer = setTimeout(() => { feedback.textContent = ""; }, 3200);
}

function bindCopy(button, value, message) {
  button.classList.add("copy-action");
  const copied = node("span", "✓ Copied", "copied-label");
  copied.setAttribute("aria-hidden", "true");
  button.replaceChildren(node("span", button.textContent), copied);
  let timer;
  button.addEventListener("click", async () => {
    try {
      await navigator.clipboard.writeText(value());
      announce(message);
      clearTimeout(timer);
      button.dataset.copied = "";
      timer = setTimeout(() => { delete button.dataset.copied; }, 1500);
    } catch {
      announce("Clipboard unavailable");
    }
  });
}

live.addEventListener("click", () => {
  paused = !paused;
  if (paused) {
    const previous = poll;
    poll = undefined;
    previous?.abort();
    setLive("paused", "Paused");
    sampled.textContent = "Auto-refresh paused";
  } else {
    setLive("connecting", "Refreshing");
    void refresh();
  }
});

bindCopy(copyJSON, () => JSON.stringify(filteredRows(), null, 2), "Filtered JSON copied");
search.addEventListener("input", renderSockets);
document.addEventListener("keydown", (event) => {
  if (event.defaultPrevented || event.isComposing || event.ctrlKey || event.metaKey || event.altKey) return;
  const editing = event.target instanceof Element && event.target.closest("input, textarea, select, [contenteditable]");
  if (event.key === "/" && !editing) {
    event.preventDefault();
    search.focus();
  } else if (event.key === "Escape" && (!editing || event.target === search)) {
    if (expanded && (event.target !== search || !search.value)) {
      event.preventDefault();
      if (expanded.drawer.body.contains(document.activeElement)) expanded.toggle.focus({ preventScroll: true });
      closeDrawer(expanded);
    } else if (search.value) {
      event.preventDefault();
      search.value = "";
      renderSockets();
    }
  }
});

function positionScopeIndicator() {
  const active = scopes.find((button) => button.dataset.filter === scope);
  scopeGroup.style.setProperty("--active-left", `${active.offsetLeft}px`);
  scopeGroup.style.setProperty("--active-width", `${active.offsetWidth}px`);
}

for (const button of scopes) {
  button.addEventListener("click", () => {
    scope = button.dataset.filter;
    for (const filter of scopes) filter.setAttribute("aria-pressed", String(filter === button));
    positionScopeIndicator();
    renderSockets();
  });
}
positionScopeIndicator();
new ResizeObserver(positionScopeIndicator).observe(scopeGroup);
for (const button of protocols) {
  button.addEventListener("click", () => {
    protocol = protocol === button.dataset.protocol ? "" : button.dataset.protocol;
    for (const filter of protocols) filter.setAttribute("aria-pressed", String(filter.dataset.protocol === protocol));
    renderSockets();
  });
}

void refresh();
setInterval(refresh, refreshPeriod);
