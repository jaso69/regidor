package lunatone

import (
	"context"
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

// Lo que contesta GET /devices, con la forma del manual: el id no es la dirección.
const lista = `{"devices":[
 {"id":12,"name":"Pizarra","address":5,"line":0,"groups":[2],"features":{"switchable":{"status":true},"dimmable":{"status":50.0}}},
 {"id":13,"name":"Fondo","address":7,"groups":[2,3],"features":{"switchable":{"status":false},"dimmable":{"status":0.0}}},
 {"id":14,"name":"Rele","address":9,"groups":[],"features":{"switchable":{"status":true}}}]}`

func TestOrdenes(t *testing.T) {
	var pedido string
	b := newTestBus(t, func(w http.ResponseWriter, r *http.Request) {
		if r.Method == http.MethodGet && r.URL.Path == "/devices" {
			_, _ = io.WriteString(w, lista)
			return
		}
		cuerpo, _ := io.ReadAll(r.Body)
		pedido = r.Method + " " + r.URL.Path + " " + strings.TrimSpace(string(cuerpo))
		w.WriteHeader(http.StatusNoContent)
	})
	ctx := context.Background()
	for _, c := range []struct {
		f      func() error
		quiero string
	}{
		{func() error { return b.SetLevel(ctx, dali.ShortAddr(5), dali.LevelMax) }, `POST /device/12/control {"dimmable":100}`},
		{func() error { return b.SetLevel(ctx, dali.GroupAddr(2), 1) }, `POST /group/2/control {"dimmable":1}`},
		{func() error { return b.Off(ctx, dali.Broadcast()) }, `POST /broadcast/control {"dimmable":0}`},
		{func() error { return b.RecallScene(ctx, dali.GroupAddr(2), 0) }, `POST /group/2/control {"scene":0}`},
	} {
		if err := c.f(); err != nil || pedido != c.quiero {
			t.Errorf("%s (%v), quería %s", pedido, err, c.quiero)
		}
	}
	if err := b.Off(ctx, dali.ShortAddr(40)); err == nil {
		t.Error("una luminaria que la pasarela no tiene es un error")
	}
	for _, c := range []struct {
		t      dali.Target
		quiero uint8
	}{{dali.ShortAddr(5), 127}, {dali.ShortAddr(7), 0}, {dali.ShortAddr(9), 254}, {dali.GroupAddr(2), 127}, {dali.GroupAddr(3), 0}} {
		if n, err := b.QueryLevel(ctx, c.t); err != nil || n != c.quiero {
			t.Errorf("%s = %d (%v), quería %d", c.t, n, err, c.quiero)
		}
	}
	if _, err := b.QueryLevel(ctx, dali.GroupAddr(9)); err == nil {
		t.Error("un grupo sin luminarias no tiene nivel")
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
