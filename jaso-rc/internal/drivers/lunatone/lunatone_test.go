package lunatone

import (
	"context"
	"encoding/json"
	"io"
	"net/http"
	"net/http/httptest"
	"strings"
	"testing"
	"time"

	"jaso-rc/internal/drivers/dali"
)

// newTestBus arranca un servidor HTTP de prueba y devuelve un Bus apuntando a él
// junto con el propio servidor (que registra la última petición recibida).
func newTestBus(t *testing.T, h http.HandlerFunc) *Bus {
	t.Helper()
	srv := httptest.NewServer(h)
	t.Cleanup(srv.Close)
	b := New("", 0, time.Second)
	b.baseURL = srv.URL // apuntar el cliente al servidor de prueba
	return b
}

func TestSetLevelIssuesControlPost(t *testing.T) {
	var gotPath, gotMethod, gotBody string
	b := newTestBus(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath, gotMethod = r.URL.Path, r.Method
		body, _ := io.ReadAll(r.Body)
		gotBody = string(body)
		w.WriteHeader(http.StatusOK)
	})

	if err := b.SetLevel(context.Background(), dali.ShortAddr(5), dali.LevelMax); err != nil {
		t.Fatalf("SetLevel: %v", err)
	}
	if gotMethod != http.MethodPost {
		t.Errorf("método = %s, quería POST", gotMethod)
	}
	if gotPath != "/devices/5/control" {
		t.Errorf("path = %s, quería /devices/5/control", gotPath)
	}
	if !strings.Contains(gotBody, `"value":100`) {
		t.Errorf("cuerpo = %s, quería porcentaje 100", gotBody)
	}
}

func TestGroupAndBroadcastPaths(t *testing.T) {
	var gotPath string
	b := newTestBus(t, func(w http.ResponseWriter, r *http.Request) {
		gotPath = r.URL.Path
		w.WriteHeader(http.StatusOK)
	})

	_ = b.RecallScene(context.Background(), dali.GroupAddr(2), 4)
	if gotPath != "/groups/2/control" {
		t.Errorf("grupo path = %s, quería /groups/2/control", gotPath)
	}
	_ = b.Off(context.Background(), dali.Broadcast())
	if gotPath != "/broadcast/control" {
		t.Errorf("broadcast path = %s, quería /broadcast/control", gotPath)
	}
}

func TestQueryLevelParsesResponse(t *testing.T) {
	b := newTestBus(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method != http.MethodGet || r.URL.Path != "/devices/7" {
			t.Errorf("query inesperada: %s %s", r.Method, r.URL.Path)
		}
		_ = json.NewEncoder(w).Encode(deviceState{Dimmable: struct {
			Value int `json:"value"`
		}{Value: 50}})
	})

	lvl, err := b.QueryLevel(context.Background(), dali.ShortAddr(7))
	if err != nil {
		t.Fatalf("QueryLevel: %v", err)
	}
	// 50% ≈ 127 en arco (0–254).
	if lvl != 127 {
		t.Errorf("nivel = %d, quería ~127", lvl)
	}
}

func TestQueryStatusUnreachable(t *testing.T) {
	b := newTestBus(t, func(w http.ResponseWriter, r *http.Request) {
		w.WriteHeader(http.StatusInternalServerError)
	})
	st, err := b.QueryStatus(context.Background(), dali.ShortAddr(1))
	if err != nil {
		t.Fatalf("QueryStatus no debería propagar error: %v", err)
	}
	if st["reachable"] != false {
		t.Errorf("esperaba reachable=false, got %v", st["reachable"])
	}
}

func TestArcPercentRoundTrip(t *testing.T) {
	if p := arcToPercent(dali.LevelMax); p != 100 {
		t.Errorf("arcToPercent(254) = %d, quería 100", p)
	}
	if p := arcToPercent(0); p != 0 {
		t.Errorf("arcToPercent(0) = %d, quería 0", p)
	}
	if a := percentToArc(100); a != dali.LevelMax {
		t.Errorf("percentToArc(100) = %d, quería 254", a)
	}
}
