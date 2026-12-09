async function request(path, body, signal) {
  const options = { signal };
  if (body !== undefined) {
    options.method = "POST";
    options.headers = { "Content-Type": "application/json" };
    options.body = JSON.stringify(body);
  }
  const response = await fetch(path, options);
  const data = await response.json().catch(() => null);
  if (!response.ok) {
    throw new Error(data?.error || `Request failed (${response.status})`);
  }
  return data;
}

export const listPorts = (signal) => request("/api/ports", undefined, signal);

export function socketDetails(row, signal) {
  const { port, protocol, bind, pid, started_at = 0 } = row;
  const params = new URLSearchParams({ details: "1", port, protocol, bind, pid, started_at });
  return request(`/api/ports?${params}`, undefined, signal);
}

export function terminate(row) {
  const { port, protocol, bind, pid, started_at } = row;
  return request("/api/kill", { port, protocol, bind, pid, started_at });
}

export const probe = (host, ports, signal) => request("/api/probe", { host, ports }, signal);
