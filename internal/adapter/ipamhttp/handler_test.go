package ipamhttp

import (
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"github.com/waiwaidongci/network-address-planning-service/internal/application/ipamservice"
	"github.com/waiwaidongci/network-address-planning-service/internal/infrastructure/ipammemory"
)

func TestConsoleAndHealthRoutes(t *testing.T) {
	routes := New(ipamservice.New(ipammemory.New())).Routes()

	health := httptest.NewRecorder()
	routes.ServeHTTP(health, httptest.NewRequest(http.MethodGet, "/healthz", nil))
	if health.Code != http.StatusOK || !strings.Contains(health.Body.String(), `"status":"ok"`) {
		t.Fatalf("health response = %d %s", health.Code, health.Body.String())
	}

	console := httptest.NewRecorder()
	routes.ServeHTTP(console, httptest.NewRequest(http.MethodGet, "/console/", nil))
	if console.Code != http.StatusOK || !strings.Contains(console.Body.String(), "Network Address Planning") {
		t.Fatalf("console response = %d %s", console.Code, console.Body.String())
	}
}
