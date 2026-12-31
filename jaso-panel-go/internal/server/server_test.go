package server

import (
	"encoding/json"
	"io"
	"log/slog"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"

	"jaso-panel/internal/config"
)

func servidorDePrueba(t *testing.T) *Server {
	t.Helper()
	return New(
		config.Config{Host: "127.0.0.1", Port: 0},
		slog.New(slog.NewTextHandler(io.Discard, nil)),
	)
}

func TestHealthRespondeOK(t *testing.T) {
	ts := httptest.NewServer(servidorDePrueba(t).Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health falló: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusOK {
		t.Fatalf("status = %d, se esperaba 200", res.StatusCode)
	}
	if ct := res.Header.Get("Content-Type"); !strings.HasPrefix(ct, "application/json") {
		t.Errorf("Content-Type = %q, se esperaba JSON", ct)
	}
	if nosniff := res.Header.Get("X-Content-Type-Options"); nosniff != "nosniff" {
		t.Errorf("X-Content-Type-Options = %q, se esperaba nosniff", nosniff)
	}

	var cuerpo healthResponse
	if err := json.NewDecoder(res.Body).Decode(&cuerpo); err != nil {
		t.Fatalf("respuesta no es JSON válido: %v", err)
	}
	if !cuerpo.OK {
		t.Error("ok debería ser true")
	}
	if cuerpo.Service != "jaso-panel" {
		t.Errorf("service = %q, se esperaba jaso-panel", cuerpo.Service)
	}
	if cuerpo.Version != Version {
		t.Errorf("version = %q, se esperaba %q", cuerpo.Version, Version)
	}
	if cuerpo.UptimeSeconds < 0 {
		t.Errorf("uptimeSeconds = %d, no puede ser negativo", cuerpo.UptimeSeconds)
	}
}

func TestHealthNoRevelaConfiguracion(t *testing.T) {
	// La sonda es alcanzable sin autenticación: no puede filtrar rutas de datos
	// ni nada que ayude a un atacante de la LAN.
	ts := httptest.NewServer(servidorDePrueba(t).Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/health")
	if err != nil {
		t.Fatalf("GET /health falló: %v", err)
	}
	defer res.Body.Close()

	crudo, _ := io.ReadAll(res.Body)
	for _, filtracion := range []string{"dataDir", "secret", "dbPath", "127.0.0.1"} {
		if strings.Contains(string(crudo), filtracion) {
			t.Errorf("la respuesta de /health menciona %q: %s", filtracion, crudo)
		}
	}
}

func TestHealthSoloAdmiteGET(t *testing.T) {
	ts := httptest.NewServer(servidorDePrueba(t).Handler())
	defer ts.Close()

	res, err := http.Post(ts.URL+"/health", "application/json", nil)
	if err != nil {
		t.Fatalf("POST /health falló: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusMethodNotAllowed {
		t.Errorf("status = %d, se esperaba 405", res.StatusCode)
	}
}

func TestRutaDesconocidaEs404(t *testing.T) {
	ts := httptest.NewServer(servidorDePrueba(t).Handler())
	defer ts.Close()

	res, err := http.Get(ts.URL + "/api/no-existe")
	if err != nil {
		t.Fatalf("GET falló: %v", err)
	}
	defer res.Body.Close()

	if res.StatusCode != http.StatusNotFound {
		t.Errorf("status = %d, se esperaba 404", res.StatusCode)
	}
}
