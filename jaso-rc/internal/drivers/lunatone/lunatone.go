// Package lunatone implementa dali.DaliBus contra la pasarela Lunatone DALI-2
// IoT, que expone el bus mediante una API REST/JSON sobre HTTP.
//
// ESQUELETO / EN CONSTRUCCIÓN. La estructura (cliente HTTP, contexto, timeouts,
// codificación/decodificación JSON, mapeo nivel-de-arco ↔ porcentaje) es real y
// definitiva, pero los PATHS y el FORMATO EXACTO del cuerpo JSON están marcados
// con "TODO(verificar)": deben confirmarse contra el OpenAPI/Swagger que la
// propia pasarela publica en su IP (típicamente http://<ip>/docs o /swagger).
// El diseño es agnóstico a esos paths: cuando se conozcan, solo cambian las
// constantes de ruta y las etiquetas de los structs de payload.
package lunatone

import (
	"bytes"
	"context"
	"encoding/json"
	"fmt"
	"net"
	"net/http"
	"strconv"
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
	// TODO(verificar): la API REST de Lunatone trabaja en porcentaje (0–100);
	// convertimos el nivel de arco DALI a porcentaje. Confirmar si el endpoint
	// admite además el valor de arco crudo (sería más fiel).
	body := controlRequest{Dimmable: &dimmable{Value: arcToPercent(level)}}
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
	// TODO(verificar): forma exacta del control de escena en la API.
	s := int(scene)
	return b.control(ctx, t, controlRequest{Scene: &s})
}

// QueryLevel devuelve el nivel de arco actual del destino.
func (b *Bus) QueryLevel(ctx context.Context, t dali.Target) (uint8, error) {
	if err := t.Validate(); err != nil {
		return 0, err
	}
	var st deviceState
	if err := b.doJSON(ctx, http.MethodGet, targetPath(t), nil, &st); err != nil {
		return 0, err
	}
	// TODO(verificar): campo de nivel en la respuesta. Asumimos porcentaje.
	return percentToArc(st.Dimmable.Value), nil
}

// QueryStatus devuelve un estado legible del destino.
func (b *Bus) QueryStatus(ctx context.Context, t dali.Target) (map[string]any, error) {
	if err := t.Validate(); err != nil {
		return nil, err
	}
	var st deviceState
	if err := b.doJSON(ctx, http.MethodGet, targetPath(t), nil, &st); err != nil {
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	}
	level := percentToArc(st.Dimmable.Value)
	return map[string]any{
		"reachable": true,
		"target":    t.String(),
		"level":     level,
		"power":     level > 0,
	}, nil
}

// Close no tiene nada que liberar (HTTP sin estado); cierra conexiones ociosas.
func (b *Bus) Close() error {
	b.http.CloseIdleConnections()
	return nil
}

// --- Plumbing HTTP ---

// control envía una petición de control (POST) al destino con el cuerpo dado.
func (b *Bus) control(ctx context.Context, t dali.Target, body controlRequest) error {
	// TODO(verificar): ¿el control va a POST <targetPath> o a un subrecurso
	// tipo <targetPath>/control? Ajustar aquí cuando se conozca el OpenAPI.
	return b.doJSON(ctx, http.MethodPost, targetPath(t)+"/control", body, nil)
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

// targetPath traduce un Target al recurso REST de la pasarela.
//
// TODO(verificar): nombres exactos de los recursos ("devices"/"device",
// "groups"/"group", broadcast) según el OpenAPI de la pasarela.
func targetPath(t dali.Target) string {
	switch t.Kind {
	case dali.KindShort:
		return "/devices/" + strconv.Itoa(int(t.Value))
	case dali.KindGroup:
		return "/groups/" + strconv.Itoa(int(t.Value))
	case dali.KindBroadcast:
		return "/broadcast"
	default:
		return "/"
	}
}

// --- Tipos de payload (provisionales) ---

// controlRequest es el cuerpo de una petición de control. TODO(verificar) la
// forma exacta contra el OpenAPI: aquí modelamos "fijar nivel atenuable" y
// "activar escena" como campos opcionales mutuamente excluyentes.
type controlRequest struct {
	Dimmable *dimmable `json:"dimmable,omitempty"`
	Scene    *int      `json:"scene,omitempty"`
}

type dimmable struct {
	Value int `json:"value"` // porcentaje 0–100
}

// deviceState es la parte de la respuesta de estado que nos interesa.
type deviceState struct {
	Dimmable struct {
		Value int `json:"value"` // porcentaje 0–100
	} `json:"dimmable"`
}

// --- Conversión nivel de arco (0–254) ↔ porcentaje (0–100) ---
//
// Mapeo lineal en porcentaje: la curva logarítmica real la aplica la pasarela.

func arcToPercent(level uint8) int {
	if level >= dali.LevelMax {
		return 100
	}
	return int(level) * 100 / int(dali.LevelMax)
}

func percentToArc(pct int) uint8 {
	switch {
	case pct <= 0:
		return 0
	case pct >= 100:
		return dali.LevelMax
	default:
		return uint8(pct * int(dali.LevelMax) / 100)
	}
}
