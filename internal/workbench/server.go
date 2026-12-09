package workbench

import (
	"context"
	"embed"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"io/fs"
	"mime"
	"net"
	"net/http"
	"net/netip"
	"os"
	"strconv"
	"time"

	"portdesk/internal/inspect"
	"portdesk/internal/probe"
)

//go:embed assets/*
var content embed.FS

func Serve(ctx context.Context, out, errOut io.Writer, noOpen bool) error {
	listener, err := listen(ctx)
	if err != nil {
		return err
	}
	defer listener.Close()

	host := listener.Addr().String()
	url := "http://" + host
	server := &http.Server{
		Handler:           handler(host),
		ReadHeaderTimeout: 4 * time.Second,
		ReadTimeout:       10 * time.Second,
		IdleTimeout:       30 * time.Second,
		BaseContext:       func(net.Listener) context.Context { return ctx },
	}
	done := make(chan error, 1)
	go func() { done <- server.Serve(listener) }()
	fmt.Fprintf(out, "Port Desk running at %s\nKeep this window open while using the UI. Press Ctrl+C to stop.\n", url)
	if !noOpen {
		go func() {
			if err := openBrowser(ctx, url); err != nil && ctx.Err() == nil {
				fmt.Fprintf(errOut, "Open %s in your browser (%v)\n", url, err)
			}
		}()
	}

	select {
	case err := <-done:
		return err
	case <-ctx.Done():
		shutdown, cancel := context.WithTimeout(context.Background(), 3*time.Second)
		defer cancel()
		if err := server.Shutdown(shutdown); err != nil {
			_ = server.Close()
			return err
		}
		return nil
	}
}

func listen(ctx context.Context) (net.Listener, error) {
	config := net.ListenConfig{}
	for port := 4949; port <= 65535; port++ {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		listener, err := config.Listen(ctx, "tcp4", net.JoinHostPort("127.0.0.1", strconv.Itoa(port)))
		if err == nil {
			return listener, nil
		}
		if !addressBusy(err) {
			return nil, fmt.Errorf("start workbench: %w", err)
		}
	}
	return nil, errors.New("no loopback port available from 4949 through 65535")
}

func handler(host string) http.Handler {
	assets, err := fs.Sub(content, "assets")
	if err != nil {
		panic(err)
	}
	static := http.FileServerFS(assets)
	mux := http.NewServeMux()
	mux.HandleFunc("GET /{$}", func(w http.ResponseWriter, r *http.Request) {
		w.Header().Set("Content-Type", "text/html; charset=utf-8")
		http.ServeFileFS(w, r, assets, "index.html")
	})
	for name, contentType := range map[string]string{
		"style.css":    "text/css; charset=utf-8",
		"main.js":      "text/javascript; charset=utf-8",
		"api.js":       "text/javascript; charset=utf-8",
		"dom.js":       "text/javascript; charset=utf-8",
		"inventory.js": "text/javascript; charset=utf-8",
	} {
		mux.HandleFunc("GET /"+name, func(w http.ResponseWriter, r *http.Request) {
			w.Header().Set("Content-Type", contentType)
			static.ServeHTTP(w, r)
		})
	}
	mux.HandleFunc("GET /api/ports", getPorts)
	mux.HandleFunc("POST /api/kill", postKill)
	mux.HandleFunc("POST /api/probe", postProbe)
	guarded := http.NewCrossOriginProtection().Handler(mux)

	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		if r.Host != host {
			writeError(w, http.StatusForbidden, "use the workbench loopback address")
			return
		}
		w.Header().Set("Content-Security-Policy", "default-src 'self'; base-uri 'none'; form-action 'self'; frame-ancestors 'none'")
		w.Header().Set("X-Content-Type-Options", "nosniff")
		w.Header().Set("Cache-Control", "no-store")
		guarded.ServeHTTP(w, r)
	})
}

func getPorts(w http.ResponseWriter, r *http.Request) {
	if r.URL.Query().Get("details") == "1" {
		getSocketDetails(w, r)
		return
	}
	rows, err := inspect.Ports(r.Context(), inspect.Filter{IncludeExecutable: true})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, struct {
		Ports     []inspect.Port `json:"ports"`
		ProcessID int            `json:"process_id"`
	}{rows, os.Getpid()})
}

func getSocketDetails(w http.ResponseWriter, r *http.Request) {
	query := r.URL.Query()
	port, portErr := strconv.ParseUint(query.Get("port"), 10, 16)
	pid, pidErr := strconv.ParseInt(query.Get("pid"), 10, 32)
	startedAt, startErr := strconv.ParseInt(query.Get("started_at"), 10, 64)
	bind, bindErr := netip.ParseAddr(query.Get("bind"))
	protocol := query.Get("protocol")
	if portErr != nil || port == 0 || pidErr != nil || pid < 0 || startErr != nil || startedAt < 0 ||
		bindErr != nil || (protocol != "TCP" && protocol != "UDP") {
		writeError(w, http.StatusBadRequest, "provide the port, protocol, bind address, PID, and start time from the socket row")
		return
	}
	details, err := inspect.Details(r.Context(), inspect.Port{
		Number: uint16(port), Protocol: protocol, Bind: bind.String(), PID: int32(pid), StartedAt: startedAt,
	})
	switch {
	case err == nil:
		writeJSON(w, http.StatusOK, details)
	case errors.Is(err, inspect.ErrNoListener), errors.Is(err, inspect.ErrStale):
		writeError(w, http.StatusConflict, "the selected socket changed; select a current row")
	default:
		writeError(w, http.StatusInternalServerError, err.Error())
	}
}

func postKill(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Port      uint16 `json:"port"`
		Protocol  string `json:"protocol"`
		Bind      string `json:"bind"`
		PID       int32  `json:"pid"`
		StartedAt int64  `json:"started_at"`
	}
	if !readJSON(w, r, &request) {
		return
	}
	if request.PID <= 4 || int(request.PID) == os.Getpid() {
		writeError(w, http.StatusForbidden, "protected process")
		return
	}
	if request.Port == 0 || request.StartedAt <= 0 || request.Bind == "" ||
		(request.Protocol != "TCP" && request.Protocol != "UDP") {
		writeError(w, http.StatusBadRequest, "provide the port, protocol, bind address, PID, and start time from the socket row")
		return
	}
	rows, err := inspect.Ports(r.Context(), inspect.Filter{Port: request.Port})
	if err != nil {
		writeError(w, http.StatusInternalServerError, err.Error())
		return
	}
	for _, row := range rows {
		if row.PID != request.PID || row.StartedAt != request.StartedAt ||
			row.Protocol != request.Protocol || row.Bind != request.Bind {
			continue
		}
		err := inspect.Terminate(r.Context(), inspect.Target{PID: row.PID, StartedAt: row.StartedAt})
		switch {
		case err == nil:
			writeJSON(w, http.StatusOK, struct {
				PID int32 `json:"pid"`
			}{row.PID})
		case errors.Is(err, inspect.ErrProtected), errors.Is(err, os.ErrPermission):
			writeError(w, http.StatusForbidden, err.Error())
		case errors.Is(err, inspect.ErrStale):
			writeError(w, http.StatusConflict, err.Error())
		default:
			writeError(w, http.StatusInternalServerError, err.Error())
		}
		return
	}
	writeError(w, http.StatusConflict, "the selected socket changed; refresh and try again")
}

func postProbe(w http.ResponseWriter, r *http.Request) {
	var request struct {
		Host  string `json:"host"`
		Ports string `json:"ports"`
	}
	if !readJSON(w, r, &request) {
		return
	}
	results, err := probe.Scan(r.Context(), request.Host, request.Ports)
	if err != nil {
		writeError(w, http.StatusBadRequest, err.Error())
		return
	}
	writeJSON(w, http.StatusOK, results)
}

func readJSON(w http.ResponseWriter, r *http.Request, value any) bool {
	contentType, _, err := mime.ParseMediaType(r.Header.Get("Content-Type"))
	if err != nil || contentType != "application/json" {
		writeError(w, http.StatusUnsupportedMediaType, "use application/json")
		return false
	}
	decoder := json.NewDecoder(http.MaxBytesReader(w, r.Body, 4096))
	decoder.DisallowUnknownFields()
	if err := decoder.Decode(value); err != nil {
		writeError(w, http.StatusBadRequest, "invalid JSON request")
		return false
	}
	if err := decoder.Decode(new(any)); !errors.Is(err, io.EOF) {
		writeError(w, http.StatusBadRequest, "send one JSON object")
		return false
	}
	return true
}

func writeError(w http.ResponseWriter, status int, message string) {
	writeJSON(w, status, map[string]string{"error": message})
}

func writeJSON(w http.ResponseWriter, status int, value any) {
	w.Header().Set("Content-Type", "application/json")
	w.WriteHeader(status)
	_ = json.NewEncoder(w).Encode(value)
}
