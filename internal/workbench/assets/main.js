import { probe } from "./api.js";
import { byId, node, setError } from "./dom.js";
import "./inventory.js";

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
  const isCarbon = theme === "carbon";
  const label = isCarbon ? "Aluminum light" : "Carbon dark";
  const hint = isCarbon ? "Switch to Aluminum light theme" : "Switch to Carbon dark theme";
  document.documentElement.dataset.theme = theme;
  const themeBtn = byId("theme");
  const themeLabel = byId("theme-label");
  if (themeLabel) {
    themeLabel.textContent = label;
  } else {
    themeBtn.textContent = label;
  }
  themeBtn.setAttribute("aria-pressed", String(isCarbon));
  themeBtn.setAttribute("title", hint);
  themeBtn.setAttribute("aria-label", hint);
}

const probeForm = byId("probe-form");
const portInput = byId("ports");
const presetButtons = [...document.querySelectorAll("[data-ports]")];
const startProbe = byId("run");
const cancelProbe = byId("cancel-probe");
const probeEmpty = byId("probe-empty");
const probeError = byId("probe-error");
const probeMessage = byId("probe-message");
const probeSummary = byId("probe-summary");
const resultsScroll = byId("results-scroll");
const resultsTable = byId("results");
const resultMore = byId("result-more");
const failureReasons = { REFUSED: "Refused", TIMEOUT: "Timed out", UNREACHABLE: "Unreachable" };
let scan;
let resultRows = [];
let resultLimit = 100;

function selectPreset() {
  const ports = portInput.value.replace(/\s/g, "");
  for (const button of presetButtons) {
    button.setAttribute("aria-pressed", String(button.dataset.ports === ports));
  }
}

for (const button of presetButtons) {
  button.addEventListener("click", () => {
    portInput.value = button.dataset.ports;
    selectPreset();
  });
}
portInput.addEventListener("input", selectPreset);
selectPreset();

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
  resultMore.hidden = true;
  setError(probeError, "");

  try {
    resultRows = await probe(byId("host").value, portInput.value, scan.signal);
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
resultMore.addEventListener("click", () => {
  resultLimit += 100;
  renderResults();
});

function renderResults() {
  const max = resultRows.reduce((scale, result) => Math.max(scale, result.latency_ms), 0);
  const fragment = document.createDocumentFragment();
  for (const result of resultRows.slice(0, resultLimit)) {
    const open = result.status === "OPEN";
    const tr = node("tr");
    const status = node("td");
    status.append(node("span", open ? "OPEN" : "CLOSED", open ? "probe-status open" : "probe-status closed"));
    if (!open) status.append(node("span", failureReasons[result.status] || result.status, "probe-reason"));

    const latency = node("div", undefined, "latency numeric");
    if (open) latency.dataset.open = "";
    const track = node("div", undefined, "latency-track");
    track.setAttribute("aria-hidden", "true");
    const bar = node("i");
    bar.style.width = `${max ? result.latency_ms / max * 100 : 0}%`;
    bar.hidden = result.latency_ms === 0;
    track.append(bar);
    latency.append(node("span", `${result.latency_ms} ms`, "latency-value"), track);
    const cell = node("td");
    cell.append(latency);
    tr.append(node("td", result.port, "port-number numeric-column"), status, cell);
    fragment.append(tr);
  }
  resultsTable.replaceChildren(fragment);
  const open = resultRows.filter((result) => result.status === "OPEN").length;
  probeSummary.textContent = `${open} / ${resultRows.length} open`;
  resultsScroll.hidden = false;
  probeEmpty.hidden = true;
  resultMore.hidden = resultRows.length <= resultLimit;
}
