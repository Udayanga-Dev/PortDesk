# Port Desk

Port Desk inventories listening TCP and bound UDP sockets, identifies their owning processes, and measures TCP connect latency. The CLI and local browser workbench ship in one Go binary.

## Install

Download the binary for your platform from the repository's GitHub Releases page. Check its hash against the matching entry in `SHA256SUMS.txt`.

| Platform | Release asset |
| --- | --- |
| Windows x64 | `portdesk-windows-amd64.exe` |
| macOS Apple Silicon | `portdesk-darwin-arm64` |
| macOS Intel | `portdesk-darwin-amd64` |
| Linux x64 | `portdesk-linux-amd64` |

On macOS or Linux, rename the file to `portdesk`, run `chmod +x portdesk`, and move it to a directory on your PATH. On Windows, rename the file to `portdesk.exe` and run `.\portdesk.exe` or place it on your PATH.

Use `shasum -a 256 <file>` on macOS, `sha256sum <file>` on Linux, or `Get-FileHash <file> -Algorithm SHA256` in PowerShell.

## CLI

```sh
portdesk
portdesk ls --json --port 3000
portdesk ls --filter node
portdesk kill 3000
portdesk kill --port 3000 --force
portdesk kill --pid 24680
portdesk probe 127.0.0.1 --ports 80,443,3000-3010
portdesk watch
portdesk version
portdesk ui --no-open
```

- `ls` matches `--filter` against process names case-insensitively. Memory is resident set size. The `EXPOSED` badge marks non-loopback binds, including wildcard addresses. Firewall policy still controls remote reachability.
- `kill` tries a bare number as a port first and as a PID if no listener exists. Use `--port` or `--pid` to specify the target explicitly. Shared ports require an explicit PID. The command shows the process name and executable path when available and defaults to cancellation. `--force` or `-f` skips confirmation. PIDs 4 and below and the running Port Desk process are protected.
- `probe` defaults to ports 80 and 443. It accepts hostnames and IPv4 or IPv6 addresses. Results report `OPEN`, `REFUSED`, `TIMEOUT`, or `UNREACHABLE`, with elapsed time in milliseconds.
- `watch` polls once per second and shows observed openings and closures. Press Ctrl+C to exit.
- `version` shows the version, Git revision, build target, and license.

Process visibility depends on OS permissions. macOS may limit socket inspection to processes owned by the current user. The Windows UDP owner table reports local binds and owning PIDs. Termination sends `SIGTERM` on macOS and Linux and uses `TerminateProcess` on Windows.

## Local workbench

Run `portdesk` with no arguments, double-click `portdesk.exe` on Windows, or run `portdesk ui` to start the server and open the default browser. It listens on `127.0.0.1:4949` and uses the next available port when needed. Keep the console open while using the workbench. Press Ctrl+C or close the console to stop it. Use `portdesk ui --no-open` to start the server and open the printed address yourself.

The workbench refreshes the inventory every two seconds. Select **Live** to pause or resume polling. **Dev Only** shows recognized developer tools and apps running outside system directories. Combine it with the TCP or UDP filter and press `/` to focus search. **Copy JSON** exports the filtered inventory. Expand a row to see its socket addresses, executable path, and command line when available. Copy the port or PID, or open or copy the localhost URL for TCP sockets. Press Esc to clear the search or close the inspector. Process termination requires inline confirmation.

The probe panel includes **Dev** (3000, 5173, 8080), **DB** (3306, 5432, 6379), and **Web** (80, 443) presets and accepts the same host and port syntax as the CLI. Its latency bars share a scale for each run, and closed ports show the failure reason. The HTML, CSS, and JavaScript are embedded in the binary.

| Method and route | Request | Result |
| --- | --- | --- |
| `GET /api/ports` | — | `{ports, process_id}`, with `executable_path` on each row when available |
| `GET /api/ports?details=1` | Query parameters `port`, `protocol`, `bind`, `pid`, and `started_at` from a socket row. Use 0 for an unavailable start time. | Local address and any available peer address, executable path, and command line |
| `POST /api/kill` | `{port, protocol, bind, pid, started_at}` from a socket row | `{pid}` when termination is requested |
| `POST /api/probe` | `{host, ports}`, where `ports` is a range string | Array of `{port, status, latency_ms}` |

POST requests use `application/json`. The server checks the loopback Host and rejects cross-origin mutations. Termination checks the live socket owner and its process start time.

## Architecture

```text
portdesk CLI                      Browser
     |                                |
     |                         loopback HTTP + JSON
     |                                |
     |                    workbench (net/http + go:embed)
     |                                |
     +----------------+---------------+
                      |
                +-----+------+
                |            |
             inspect       probe
                |            |
                |        TCP dial workers
                |
       +--------+-----------------+
       |                          |
  gopsutil process          socket inventory
                            |-- Linux / Windows: gopsutil net
                            +-- macOS: libproc via purego
```

## Build and test

Use Go 1.26 or later. The first source build downloads the Go modules.

```sh
export CGO_ENABLED=0
go mod tidy
go test ./...
go build -o portdesk .
go install .
```

On Windows PowerShell:

```powershell
$env:CGO_ENABLED = '0'
go mod tidy
go test ./...
go build -o portdesk.exe .
go install .
```

A push of a `v*` tag runs tests on Windows, macOS, and Linux. The release job builds the four standalone binaries with `-s -w`, stamps version and revision metadata, verifies checksums, and uploads the assets to GitHub Releases.

Port Desk is licensed under [MIT](LICENSE). Binary distributions include dependency notices in `LICENSES.txt`.
