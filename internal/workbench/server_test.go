package workbench

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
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
