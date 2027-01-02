// Package lunatone implementa dali.DaliBus contra la pasarela Lunatone DALI-2
// IoT, que expone el bus mediante una API REST/JSON sobre HTTP.
//
// Según la «DALI-2 IoT API Documentation» de Lunatone (2022-04-06): POST /broadcast/control,
// /group/{n}/control y /device/{id}/control con {"dimmable": 0–100} o {"scene": 0–15}. Las luminarias
// se piden con GET /devices, y su id no es la dirección DALI.
package lunatone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"math"
	"net"
	"net/http"
	"slices"
	"strconv"
	"sync"
	"time"

	"jaso-rc/internal/drivers/dali"
)

// Name es el nombre bajo el que se conocerá esta familia de pasarela.
const Name = "lunatone-dali2"

// defaultPort es el puerto HTTP por defecto de la pasarela.
const defaultPort = 80

func init() {
	dali.Register(Name, driver{})
}

// driver es el GatewayDriver que abre un Bus Lunatone.
type driver struct{}

func (driver) Open(cfg dali.GatewayConfig) (dali.DaliBus, error) {
	if cfg.Host == "" {
		return nil, fmt.Errorf("%s requiere host", Name)
	}
	return New(cfg.Host, cfg.Port, time.Duration(cfg.TimeoutMS)*time.Millisecond), nil
}

// Bus habla con una pasarela Lunatone DALI-2 IoT concreta. Es seguro para uso
// concurrente: net/http serializa por conexión y reutiliza el pool del cliente.
type Bus struct {
	baseURL string
	http    *http.Client

	mu     sync.Mutex
	luces  []dali.Light
	ids    map[int]int // dirección DALI → id de la pasarela
	leidas time.Time
}

var _ dali.DaliBus = (*Bus)(nil)

// New crea el cliente de la pasarela. No abre ninguna conexión todavía (HTTP es
// sin estado; cada comando es una petición independiente).
func New(host string, port int, timeout time.Duration) *Bus {
	if port == 0 {
		port = defaultPort
	}
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &Bus{
		baseURL: "http://" + net.JoinHostPort(host, strconv.Itoa(port)),
		http:    &http.Client{Timeout: timeout},
	}
}

// --- Implementación de dali.DaliBus ---

// SetLevel fija el nivel de arco (0–254) del destino.
func (b *Bus) SetLevel(ctx context.Context, t dali.Target, level uint8) error {
	if err := t.Validate(); err != nil {
		return err
	}
	pct := arcToPercent(level)
	body := controlRequest{Dimmable: &pct}
	return b.control(ctx, t, body)
}

// Off apaga el destino.
func (b *Bus) Off(ctx context.Context, t dali.Target) error {
	return b.SetLevel(ctx, t, dali.LevelOff)
}

// RecallScene activa una escena (0–15) en el destino.
func (b *Bus) RecallScene(ctx context.Context, t dali.Target, scene uint8) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if scene > 15 {
		return fmt.Errorf("escena fuera de rango (0-15): %d", scene)
	}
	s := int(scene)
	return b.control(ctx, t, controlRequest{Scene: &s})
}

// SaveScene guarda el nivel que tiene ahora cada luz del destino como su escena (0–15).
func (b *Bus) SaveScene(ctx context.Context, t dali.Target, scene uint8) error {
	if err := t.Validate(); err != nil {
		return err
	}
	if scene > 15 {
		return fmt.Errorf("escena fuera de rango (0-15): %d", scene)
	}
	s := int(scene)
	return b.control(ctx, t, controlRequest{SaveToScene: &s})
}

// Lights devuelve las luminarias registradas en la pasarela. Se guardan un momento: el estado de un mando
// las pide una vez por cada luz.
func (b *Bus) Lights(ctx context.Context) ([]dali.Light, error) {
	l, _, err := b.lista(ctx, time.Second)
	return l, err
}

func (b *Bus) lista(ctx context.Context, vale time.Duration) ([]dali.Light, map[int]int, error) {
	b.mu.Lock()
	defer b.mu.Unlock()
	if b.luces != nil && time.Since(b.leidas) < vale {
		return b.luces, b.ids, nil
	}
	var r struct {
		Devices []struct {
			ID       int
			Name     string
			Address  *int
			Groups   []int
			Features struct {
				Dimmable   *struct{ Status float64 }
				Switchable *struct{ Status bool }
			}
		}
	}
	if err := b.doJSON(ctx, http.MethodGet, "/devices", nil, &r); err != nil {
		return nil, nil, err
	}
	b.luces, b.ids, b.leidas = []dali.Light{}, map[int]int{}, time.Now()
	for _, d := range r.Devices {
		if d.Address == nil {
			return nil, nil, fmt.Errorf("la pasarela no dice las direcciones: hay que actualizarla a la versión 1.2 o posterior")
		}
		l := dali.Light{Address: *d.Address, Name: d.Name, Groups: d.Groups}
		switch {
		case d.Features.Dimmable != nil:
			l.Level = percentToArc(d.Features.Dimmable.Status)
		case d.Features.Switchable != nil && d.Features.Switchable.Status:
			l.Level = dali.LevelMax
		}
		b.luces, b.ids[l.Address] = append(b.luces, l), d.ID
	}
	return b.luces, b.ids, nil
}

// QueryLevel devuelve el nivel del destino; en un grupo o en todas, el de la que más luce.
func (b *Bus) QueryLevel(ctx context.Context, t dali.Target) (uint8, error) {
	if err := t.Validate(); err != nil {
		return 0, err
	}
	luces, err := b.Lights(ctx)
	if err != nil {
		return 0, err
	}
	nivel, hay := uint8(0), false
	for _, l := range luces {
		if t.Kind == dali.KindShort && l.Address != int(t.Value) || t.Kind == dali.KindGroup && !slices.Contains(l.Groups, int(t.Value)) {
			continue
		}
		nivel, hay = max(nivel, l.Level), true
	}
	if !hay {
		return 0, fmt.Errorf("la pasarela no tiene ninguna luminaria en %s", t)
	}
	return nivel, nil
}

// QueryStatus devuelve un estado legible del destino.
func (b *Bus) QueryStatus(ctx context.Context, t dali.Target) (map[string]any, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	level, err := b.QueryLevel(ctx, t)
	if err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	return map[string]any{"reachable": true, "target": t.String(), "level": level, "power": level > 0}, nil
}

// Close no tiene nada que liberar (HTTP sin estado); cierra conexiones ociosas.
func (b *Bus) Close() error {
	b.http.CloseIdleConnections()
	return nil
}

// --- Plumbing HTTP ---

// control manda una orden al destino.
func (b *Bus) control(ctx context.Context, t dali.Target, body controlRequest) error {
	ruta := "/broadcast"
	switch t.Kind {
	case dali.KindGroup:
		ruta = "/group/" + strconv.Itoa(int(t.Value))
	case dali.KindShort:
		_, ids, err := b.lista(ctx, time.Minute)
		if err != nil {
			return err
		}
		id, ok := ids[int(t.Value)]
		if !ok {
			return fmt.Errorf("la pasarela no tiene la luminaria %d: búscala («scan») en su página", t.Value)
		}
		ruta = "/device/" + strconv.Itoa(id)
	}
	err := b.doJSON(ctx, http.MethodPost, ruta+"/control", body, nil)
	b.mu.Lock()
	b.leidas = time.Now().Add(-time.Second) // lo que se sabía del nivel ya no vale; los ids, sí
	b.mu.Unlock()
	return err
}

// doJSON ejecuta una petición HTTP con cuerpo JSON opcional y decodifica la
// respuesta JSON en out (si out != nil). Trata cualquier 2xx como éxito.
func (b *Bus) doJSON(ctx context.Context, method, path string, in, out any) error {
	var buf *bytes.Reader
	if in != nil {
		raw, err := json.Marshal(in)
		if err != nil {
			return fmt.Errorf("serializando petición: %w", err)
		}
		buf = bytes.NewReader(raw)
	} else {
		buf = bytes.NewReader(nil)
	}

	req, err := http.NewRequestWithContext(ctx, method, b.baseURL+path, buf)
	if err != nil {
		return fmt.Errorf("construyendo petición: %w", err)
	}
	if in != nil {
		req.Header.Set("Content-Type", "application/json")
	}
	req.Header.Set("Accept", "application/json")

	resp, err := b.http.Do(req)
	if err != nil {
		return fmt.Errorf("%s %s: %w", method, path, err)
	}
	defer resp.Body.Close()

	if resp.StatusCode < 200 || resp.StatusCode >= 300 {
		return fmt.Errorf("%s %s: la pasarela respondió %s", method, path, resp.Status)
	}
	if out != nil {
		if err := json.NewDecoder(resp.Body).Decode(out); err != nil {
			return fmt.Errorf("decodificando respuesta de %s: %w", path, err)
		}
	}
	return nil
}

// controlRequest es el ControlData de la API: lo que no va no se toca.
type controlRequest struct {
	Dimmable *int `json:"dimmable,omitempty"` // tanto por ciento
	Scene    *int `json:"scene,omitempty"`
	// SaveToScene es «Storing a Scene Level», en el apartado 3.1.5 de su API.
	SaveToScene *int `json:"saveToScene,omitempty"`
}

// --- Conversión nivel de arco (0–254) ↔ porcentaje (0–100) ---
//
// Mapeo lineal en porcentaje: la curva logarítmica real la aplica la pasarela.

func arcToPercent(level uint8) int {
	if level == 0 {
		return 0
	}
	return max(1, (int(level)*100+127)/int(dali.LevelMax)) // al mínimo sigue encendida
}

func percentToArc(pct float64) uint8 {
	return uint8(math.Round(max(0, min(100, pct)) * float64(dali.LevelMax) / 100))
}
