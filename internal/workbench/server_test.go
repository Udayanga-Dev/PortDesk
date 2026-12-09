package workbench

import (
	"encoding/json"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"os"
	"strconv"
	"strings"
	"testing"

	"portdesk/internal/inspect"
)

func TestWorkbenchRequestGuards(t *testing.T) {
	const host = "127.0.0.1:4949"
	workbench := handler(host)
	cases := []struct {
		name, method, path, address, origin, contentType, body string
		want                                                   int
	}{
		{"embedded page", "GET", "/", host, "", "", "", http.StatusOK},
		{"unknown API route", "GET", "/api/unknown", host, "", "", "", http.StatusNotFound},
		{"foreign host", "GET", "/api/ports", "example.test", "", "", "", http.StatusForbidden},
		{"foreign origin", "POST", "/api/kill", host, "http://example.test", "application/json", "{}", http.StatusForbidden},
		{"protected PID", "POST", "/api/kill", host, "http://" + host, "application/json", `{"pid":4}`, http.StatusForbidden},
		{"form POST", "POST", "/api/kill", host, "", "text/plain", "{}", http.StatusUnsupportedMediaType},
		{"trailing JSON", "POST", "/api/probe", host, "", "application/json", "{}{}", http.StatusBadRequest},
	}
	for _, tc := range cases {
		t.Run(tc.name, func(t *testing.T) {
			request := httptest.NewRequest(tc.method, "http://"+tc.address+tc.path, strings.NewReader(tc.body))
			request.Header.Set("Origin", tc.origin)
			request.Header.Set("Content-Type", tc.contentType)
			response := httptest.NewRecorder()
			workbench.ServeHTTP(response, request)
			if response.Code != tc.want {
				t.Fatalf("got HTTP %d, want %d: %s", response.Code, tc.want, response.Body)
			}
		})
	}
}

func TestSocketDetailsForCurrentListener(t *testing.T) {
	listener, err := net.Listen("tcp4", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	defer listener.Close()

	port := listener.Addr().(*net.TCPAddr).Port
	const host = "127.0.0.1:4949"
	workbench := handler(host)
	get := func(path string) *httptest.ResponseRecorder {
		response := httptest.NewRecorder()
		workbench.ServeHTTP(response, httptest.NewRequest(http.MethodGet, "http://"+host+path, nil))
		return response
	}

	inventory := get("/api/ports")
	var snap struct {
		Ports []inspect.Port `json:"ports"`
	}
	if inventory.Code != http.StatusOK {
		t.Fatalf("inventory returned HTTP %d: %s", inventory.Code, inventory.Body)
	}
	if err := json.Unmarshal(inventory.Body.Bytes(), &snap); err != nil {
		t.Fatal(err)
	}
	var selected inspect.Port
	for _, row := range snap.Ports {
		if int(row.Number) == port && row.Protocol == "TCP" && int(row.PID) == os.Getpid() {
			selected = row
			break
		}
	}
	if selected.StartedAt <= 0 {
		t.Fatal("inventory is missing process identity for the test listener")
	}
	if selected.ExecutablePath == "" {
		t.Fatal("inventory is missing the executable path for the test listener")
	}
	if strings.Contains(inventory.Body.String(), "command_line") {
		t.Fatal("the regular inventory exposed command-line telemetry")
	}

	query := url.Values{
		"details":    {"1"},
		"port":       {strconv.Itoa(port)},
		"protocol":   {selected.Protocol},
		"bind":       {selected.Bind},
		"pid":        {strconv.FormatInt(int64(selected.PID), 10)},
		"started_at": {strconv.FormatInt(selected.StartedAt, 10)},
	}
	response := get("/api/ports?" + query.Encode())
	var details inspect.SocketDetails
	if response.Code != http.StatusOK {
		t.Fatalf("details returned HTTP %d: %s", response.Code, response.Body)
	}
	if err := json.Unmarshal(response.Body.Bytes(), &details); err != nil {
		t.Fatal(err)
	}
	if details.LocalAddress != listener.Addr().String() || details.RemoteAddress != "" ||
		details.ExecutablePath != selected.ExecutablePath || details.CommandLine == "" {
		t.Fatalf("incorrect detail for test listener: %+v", details)
	}

	query.Set("started_at", "1")
	if response := get("/api/ports?" + query.Encode()); response.Code != http.StatusConflict {
		t.Fatalf("stale process returned HTTP %d, want 409", response.Code)
	}
}
