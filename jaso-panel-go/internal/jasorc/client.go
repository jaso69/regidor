package jasorc

import (
	"bytes"
	"context"
	"crypto/tls"
	"crypto/x509"
	"encoding/json"
	"errors"
	"fmt"
	"io"
	"net/http"
	"net/url"
	"strings"
	"time"
)

// Timeouts del backend: `status` 5 s, comando 10 s (§4.4, §4.5). Los nuestros van por
// encima para que el que corte sea jaso-rc (con su mensaje) y no nosotros.
const (
	statusTimeout  = 7 * time.Second
	commandTimeout = 12 * time.Second
	defaultTimeout = 5 * time.Second
	// Tope de lectura de una respuesta: un servidor hostil no debe poder llenar la
	// memoria del aparato con un cuerpo enorme.
	maxBodyBytes = 8 << 20
)

// ProbeCommand es un nombre de comando que no existe en ningún equipo. Sirve para
// averiguar si un token es `readonly` sin encender ni apagar nada: jaso-rc comprueba
// el permiso antes de mirar si el comando está configurado, así que un token de solo
// lectura recibe 403 y uno completo recibe 502 («comando no configurado»). Ninguno de
// los dos toca el equipo.
const ProbeCommand = "__jaso_panel_probe__"

// TokenCapability es lo que puede hacer el token configurado.
type TokenCapability string

// Valores de TokenCapability.
const (
	CapabilityFull     TokenCapability = "full"
	CapabilityReadonly TokenCapability = "readonly"
	CapabilityUnknown  TokenCapability = "unknown"
)

// Options configura el cliente.
type Options struct {
	BaseURL string
	Token   string
	// CACert es el PEM de la CA, para el certificado autofirmado que genera
	// `jaso-rc -gen-cert`.
	CACert string
	// InsecureSkipVerify acepta cualquier certificado. Explícito y visible en la UI;
	// nunca por defecto.
	InsecureSkipVerify bool
}

// Client habla con una instalación de jaso-rc.
type Client struct {
	baseURL string
	token   string
	http    *http.Client
}

// Health es la respuesta de /health.
type Health struct {
	Status string `json:"status"`
}

// New construye el cliente. La URL se normaliza sin barras finales.
func New(opts Options) (*Client, error) {
	transporte := &http.Transport{Proxy: http.ProxyFromEnvironment}

	if strings.HasPrefix(opts.BaseURL, "https:") {
		config := &tls.Config{MinVersion: tls.VersionTLS12}
		switch {
		case opts.InsecureSkipVerify:
			config.InsecureSkipVerify = true
		case opts.CACert != "":
			pozo := x509.NewCertPool()
			if !pozo.AppendCertsFromPEM([]byte(opts.CACert)) {
				return nil, errors.New("el certificado de la CA no es un PEM válido")
			}
			config.RootCAs = pozo
		}
		transporte.TLSClientConfig = config
	}

	return &Client{
		baseURL: strings.TrimRight(opts.BaseURL, "/"),
		token:   opts.Token,
		http: &http.Client{
			Transport: transporte,
			// Una redirección desde una URL que teclea un administrador es un vector
			// de SSRF, y jaso-rc no redirige nunca: un 3xx es una anomalía, no un
			// salto que seguir.
			CheckRedirect: func(*http.Request, []*http.Request) error {
				return http.ErrUseLastResponse
			},
		},
	}, nil
}

// Close libera las conexiones ociosas.
func (c *Client) Close() { c.http.CloseIdleConnections() }

// Health consulta el único endpoint abierto, pero `allow_cidrs` también lo corta (§4.1).
func (c *Client) Health(ctx context.Context) (Health, error) {
	var salud Health
	err := c.pedir(ctx, http.MethodGet, "/health", nil, defaultTimeout, &salud)
	return salud, err
}

// ListDevices devuelve los equipos dados de alta y, detrás, las macros de la sala como uno más.
func (c *Client) ListDevices(ctx context.Context) ([]DeviceView, error) {
	var cuerpo struct {
		Devices []DeviceView `json:"devices"`
	}
	if err := c.pedir(ctx, http.MethodGet, "/api/devices", nil, defaultTimeout, &cuerpo); err != nil {
		return nil, err
	}
	// El original hace `body.devices ?? []`: una respuesta sin la clave es una lista
	// vacía, no un fallo.
	if cuerpo.Devices == nil {
		cuerpo.Devices = []DeviceView{}
	}
	macros, err := c.macros(ctx)
	if err != nil {
		return nil, err
	}
	if macros != nil {
		cuerpo.Devices = append(cuerpo.Devices, *macros)
	}
	return cuerpo.Devices, nil
}

// GetDevice devuelve un equipo concreto.
func (c *Client) GetDevice(ctx context.Context, id string) (DeviceView, error) {
	var equipo DeviceView
	err := c.pedir(ctx, http.MethodGet, "/api/devices/"+url.PathEscape(id), nil, defaultTimeout, &equipo)
	return equipo, err
}

// GetStatus lee el estado EN VIVO del equipo (jaso-rc lo consulta al equipo físico).
//
// Ojo con la trampa del §4.4: la mayoría de drivers devuelven 200 con
// `reachable:false` cuando el equipo está caído. Mirar solo el código HTTP hace creer
// que el proyector está encendido.
func (c *Client) GetStatus(ctx context.Context, id string) (DeviceStatus, error) {
	var cuerpo struct {
		ID     string       `json:"id"`
		Status DeviceStatus `json:"status"`
	}
	if id == MacrosID {
		// No tienen estado: están si contesta el control de los equipos.
		if _, err := c.Health(ctx); err != nil {
			return nil, err
		}
		return DeviceStatus{"reachable": true}, nil
	}
	ruta := "/api/devices/" + url.PathEscape(id) + "/status"
	if err := c.pedir(ctx, http.MethodGet, ruta, nil, statusTimeout, &cuerpo); err != nil {
		return nil, err
	}
	if cuerpo.Status == nil {
		return DeviceStatus{}, nil
	}
	return cuerpo.Status, nil
}

// RunCommand ejecuta un comando. Siempre por POST: en GET todos los parámetros
// llegarían al driver como strings (`"200"` en vez de `200`) y los drivers que
// esperan un número fallarían (§4.5).
func (c *Client) RunCommand(ctx context.Context, id, command string, params CommandParams) (CommandResult, error) {
	if id == MacrosID {
		return c.runMacro(ctx, command)
	}
	var cuerpo struct {
		ID      string        `json:"id"`
		Command string        `json:"command"`
		Result  CommandResult `json:"result"`
	}
	ruta := "/api/devices/" + url.PathEscape(id) + "/commands/" + url.PathEscape(command)

	var envio any
	if params != nil {
		envio = params
	}
	if err := c.pedir(ctx, http.MethodPost, ruta, envio, commandTimeout, &cuerpo); err != nil {
		return nil, err
	}
	if cuerpo.Result == nil {
		return CommandResult{}, nil
	}
	return cuerpo.Result, nil
}

// ProbeTokenCapability averigua si el token puede ejecutar comandos, sin ejecutar
// ninguno.
//
// Necesita al menos un equipo dado de alta: el sondeo va contra un comando inexistente
// de un equipo existente. Si la instalación está vacía devuelve `unknown`, y entonces
// la capacidad se descubre sola al primer 403 de un comando real.
func (c *Client) ProbeTokenCapability(ctx context.Context, deviceID string) (TokenCapability, error) {
	_, err := c.RunCommand(ctx, deviceID, ProbeCommand, nil)
	if err == nil {
		return CapabilityFull, nil // no debería ocurrir: el comando no existe
	}

	var fallo *Error
	if !errors.As(err, &fallo) {
		return CapabilityUnknown, err
	}
	switch fallo.Kind {
	case KindReadonly:
		return CapabilityReadonly, nil
	case KindDeviceError:
		return CapabilityFull, nil
	default:
		return CapabilityUnknown, err
	}
}

// pedir hace la petición y deserializa la respuesta en `destino`.
func (c *Client) pedir(ctx context.Context, method, path string, body any, timeout time.Duration, destino any) error {
	texto, status, err := c.crudo(ctx, method, path, body, timeout)
	if err != nil {
		return err
	}
	if err := json.Unmarshal(texto, destino); err != nil {
		return &Error{Kind: KindServerError, Status: status, Detail: "JSON ilegible", cause: err}
	}
	return nil
}

// crudo hace la petición y devuelve el cuerpo tal cual más el código de estado.
func (c *Client) crudo(ctx context.Context, method, path string, body any, timeout time.Duration) ([]byte, int, error) {
	var lector io.Reader
	cabeceras := http.Header{}
	cabeceras.Set("Authorization", "Bearer "+c.token)

	if body != nil {
		datos, err := json.Marshal(body)
		if err != nil {
			return nil, 0, &Error{
				Kind:   KindBadRequest,
				Detail: fmt.Sprintf("no se pudo serializar el cuerpo: %v", err),
				cause:  err,
			}
		}
		lector = bytes.NewReader(datos)
		cabeceras.Set("Content-Type", "application/json")
	}

	ctx, cancelar := context.WithTimeout(ctx, timeout)
	defer cancelar()

	peticion, err := http.NewRequestWithContext(ctx, method, c.baseURL+path, lector)
	if err != nil {
		return nil, 0, &Error{Kind: KindServerError, Detail: err.Error(), cause: err}
	}
	peticion.Header = cabeceras

	respuesta, err := c.http.Do(peticion)
	if err != nil {
		return nil, 0, nuevoError(KindUnreachable, err)
	}
	defer func() { _ = respuesta.Body.Close() }()

	cuerpo, err := io.ReadAll(io.LimitReader(respuesta.Body, maxBodyBytes))
	if err != nil {
		return nil, respuesta.StatusCode, nuevoError(KindUnreachable, err)
	}
	contenido := respuesta.Header.Get("Content-Type")

	if respuesta.StatusCode < 200 || respuesta.StatusCode >= 300 {
		return nil, respuesta.StatusCode,
			ErrorFromResponse(respuesta.StatusCode, contenido, string(cuerpo))
	}

	if !strings.Contains(contenido, "json") {
		return nil, respuesta.StatusCode, &Error{
			Kind:   KindServerError,
			Status: respuesta.StatusCode,
			Detail: fmt.Sprintf("se esperaba JSON y llegó %q", contenido),
		}
	}
	return cuerpo, respuesta.StatusCode, nil
}
