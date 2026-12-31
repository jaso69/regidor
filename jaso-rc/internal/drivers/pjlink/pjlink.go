// Package pjlink implementa un driver para proyectores que hablan PJLink
// (Class 1) sobre TCP, el estándar de la industria para control de proyectores.
//
// Cada conexión sigue el mismo guion: el proyector envía primero una línea de
// saludo indicando si requiere autenticación; si la requiere, el cliente
// antepone a cada comando un resumen MD5 de (semilla + contraseña). Los comandos
// tienen la forma "%1CCCC PARAM\r" y la respuesta "%1CCCC=VALOR\r".
//
// En la configuración, el valor de cada comando es el cuerpo PJLink a enviar
// (p. ej. "POWR 1" o "INPT 31"); el driver se encarga del marco "%1...\r", de la
// autenticación y de interpretar la respuesta. El estado (Status) se consulta
// con las órdenes estándar POWR/INPT/LAMP/ERST/NAME.
package pjlink

import (
	"bufio"
	"context"
	"crypto/md5"
	"encoding/hex"
	"errors"
	"fmt"
	"net"
	"strings"
	"time"

	"jaso-rc/internal/drivers"
)

// Name es el nombre bajo el que se registra el driver.
const Name = "pjlink"

// defaultPort es el puerto TCP estándar de PJLink.
const defaultPort = 4352

func init() {
	drivers.Register(Name, Driver{})
}

// Driver crea conexiones a proyectores PJLink.
type Driver struct{}

// Catalog publica los comandos PJLink Class 1 más habituales para que la UI los
// ofrezca como opciones. El valor es el cuerpo PJLink; el driver añade el marco.
// Los códigos de entrada (INPT) son: dígito de tipo (1=RGB, 2=vídeo, 3=digital,
// 4=almacenamiento, 5=red) + número; los de aquí son ejemplos comunes.
func (Driver) Catalog() []drivers.CommandSpec {
	return []drivers.CommandSpec{
		{Name: "power_on", Value: "POWR 1", Description: "Encender el proyector"},
		{Name: "power_off", Value: "POWR 0", Description: "Apagar el proyector"},
		{Name: "input_rgb1", Value: "INPT 11", Description: "Entrada RGB 1"},
		{Name: "input_rgb2", Value: "INPT 12", Description: "Entrada RGB 2"},
		{Name: "input_video1", Value: "INPT 21", Description: "Entrada vídeo 1"},
		{Name: "input_hdmi1", Value: "INPT 31", Description: "Entrada digital/HDMI 1"},
		{Name: "input_hdmi2", Value: "INPT 32", Description: "Entrada digital/HDMI 2"},
		{Name: "input_network", Value: "INPT 51", Description: "Entrada de red 1"},
		{Name: "mute_on", Value: "AVMT 31", Description: "Silenciar audio y vídeo"},
		{Name: "mute_off", Value: "AVMT 30", Description: "Quitar silencio de audio y vídeo"},
	}
}

// entradas son los códigos INPT, por el nombre con que se dan de alta.
var entradas = []drivers.Point{
	drivers.Input("input_hdmi1", "HDMI 1", "INPT 31"), drivers.Input("input_hdmi2", "HDMI 2", "INPT 32"),
	drivers.Input("input_hdmi3", "Digital 3", "INPT 33"), drivers.Input("input_hdmi4", "Digital 4", "INPT 34"),
	drivers.Input("input_hdmi5", "Digital 5", "INPT 35"), drivers.Input("input_hdmi6", "Digital 6", "INPT 36"),
	drivers.Input("input_rgb1", "VGA 1", "INPT 11"), drivers.Input("input_rgb2", "VGA 2", "INPT 12"), drivers.Input("input_rgb3", "VGA 3", "INPT 13"),
	drivers.Input("input_video1", "Vídeo 1", "INPT 21"), drivers.Input("input_video2", "Vídeo 2", "INPT 22"),
	drivers.Input("input_usb1", "USB 1", "INPT 41"), drivers.Input("input_usb2", "USB 2", "INPT 42"),
	drivers.Input("input_network1", "Red 1", "INPT 51"), drivers.Input("input_network2", "Red 2", "INPT 52"),
}

// Hint: los proyectores de ahora vienen con contraseña.
func (Driver) Hint() string {
	return "En el proyector tienen que estar activados PJLink y el control en reposo. Muchos traen contraseña de PJLink de fábrica: si la tiene, ponla aquí."
}

// Points son las funciones y las entradas del proyector.
func (Driver) Points() []drivers.PointGroup {
	return []drivers.PointGroup{
		{ID: "f", Label: "Funciones", Fixed: []drivers.Point{
			drivers.Func("power", "Encender y apagar", "power_on", "POWR 1", "power_off", "POWR 0"),
			drivers.Func("mute", "Tapar imagen y sonido", "mute_on", "AVMT 31", "mute_off", "AVMT 30"),
			drivers.Func("mute_video", "Tapar solo la imagen", "mute_video_on", "AVMT 11", "mute_video_off", "AVMT 10"),
			drivers.Func("mute_audio", "Silenciar solo el sonido", "mute_audio_on", "AVMT 21", "mute_audio_off", "AVMT 20"),
		}},
		{ID: "input", Label: "Entradas", Fixed: entradas, Auto: true},
	}
}

// Reports: si está encendido y qué entrada tiene.
func (Driver) Reports(v string) bool {
	return v == "POWR 1" || strings.HasPrefix(v, "INPT ") && !strings.Contains(v, "?")
}

// PointNames pregunta qué entradas tiene el proyector y, en los de clase 2, cómo se llaman.
func (d Driver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	x, err := d.Connect(ctx, cfg)
	if err != nil {
		return nil, err
	}
	c := x.(*conn)
	r, err := c.exchange(ctx, "INST ?")
	if err != nil {
		return nil, err
	}
	nombres, clase2 := map[string]string{}, true
	for _, codigo := range strings.Fields(r) {
		for _, p := range entradas {
			if p.Commands[p.ID] != "INPT "+codigo {
				continue
			}
			nombres[p.ID] = ""
			if clase2 {
				n, err := c.exchange(ctx, "%2INNM ?"+codigo)
				clase2 = err == nil
				nombres[p.ID] = strings.TrimSpace(n)
			}
		}
	}
	return nombres, nil
}

// Connect valida la configuración y prepara una Conn. No abre socket todavía:
// PJLink usa una conexión efímera por comando (el proyector suele cerrarla tras
// responder), así que cada Do/Status abre y cierra la suya.
func (Driver) Connect(_ context.Context, cfg drivers.DeviceConfig) (drivers.Conn, error) {
	if cfg.Transport != "" && cfg.Transport != "tcp" {
		return nil, fmt.Errorf("pjlink solo soporta transport tcp, recibido %q", cfg.Transport)
	}
	if cfg.Host == "" {
		return nil, errors.New("pjlink requiere host")
	}
	port := cfg.Port
	if port == 0 {
		port = defaultPort
	}
	timeout := time.Duration(cfg.TimeoutMS) * time.Millisecond
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &conn{
		cfg:      cfg,
		addr:     net.JoinHostPort(cfg.Host, fmt.Sprint(port)),
		password: cfg.Password,
		timeout:  timeout,
	}, nil
}

// conn representa un proyector PJLink concreto.
type conn struct {
	cfg      drivers.DeviceConfig
	addr     string
	password string
	timeout  time.Duration
}

// Do busca el comando configurado y lo ejecuta contra el proyector, devolviendo
// el valor que responde (p. ej. "OK" al encender).
func (c *conn) Do(ctx context.Context, command string, _ map[string]any) (drivers.Result, error) {
	body, ok := c.cfg.Commands[command]
	if !ok {
		return drivers.Result{}, fmt.Errorf("comando %q no configurado para el equipo %q", command, c.cfg.ID)
	}
	val, err := c.exchange(ctx, body)
	if err != nil {
		return drivers.Result{}, err
	}
	return drivers.Result{Raw: val}, nil
}

// Status consulta los parámetros estándar del proyector y los devuelve
// decodificados. Los campos que el proyector no soporte se omiten sin fallar.
func (c *conn) Status(ctx context.Context) (map[string]any, error) {
	status := map[string]any{}

	if v, err := c.exchange(ctx, "POWR ?"); err != nil {
		// Si ni siquiera responde a POWR, lo tratamos como inalcanzable.
		return map[string]any{"reachable": false, "error": err.Error()}, nil
	} else {
		status["reachable"] = true
		status["power"] = decodePower(v)
	}
	// El resto son best-effort: un fallo puntual no invalida el estado global.
	if v, err := c.exchange(ctx, "INPT ?"); err == nil {
		status["input"] = v
	}
	if v, err := c.exchange(ctx, "LAMP ?"); err == nil {
		status["lamp"] = v
	}
	if v, err := c.exchange(ctx, "ERST ?"); err == nil {
		status["errors"] = decodeErrors(v)
	}
	if v, err := c.exchange(ctx, "NAME ?"); err == nil {
		status["name"] = v
	}
	drivers.Active(status, c.cfg.Commands, func(v string) (bool, bool) {
		if v == "POWR 1" {
			return true, status["power"] == "on" || status["power"] == "warmup"
		}
		codigo, es := strings.CutPrefix(v, "INPT ")
		return es && status["input"] != nil && codigo != "?", status["input"] == codigo
	})
	return status, nil
}

// Close no hace nada: no mantenemos socket persistente.
func (c *conn) Close() error { return nil }

// exchange abre una conexión, completa el saludo/autenticación, envía un comando
// ("POWR 1", "INPT ?", …) y devuelve el valor de la respuesta ya validado.
func (c *conn) exchange(ctx context.Context, body string) (string, error) {
	d := net.Dialer{Timeout: c.timeout}
	nc, err := d.DialContext(ctx, "tcp", c.addr)
	if err != nil {
		return "", fmt.Errorf("conectando a %s: %w", c.addr, err)
	}
	defer nc.Close()

	if dl, ok := ctx.Deadline(); ok {
		_ = nc.SetDeadline(dl)
	} else {
		_ = nc.SetDeadline(time.Now().Add(c.timeout))
	}

	br := bufio.NewReader(nc)
	prefix, err := c.handshake(br)
	if err != nil {
		return "", err
	}

	if !strings.HasPrefix(body, "%") {
		body = "%1" + body // clase 1, que la entienden todos
	}
	line := prefix + body + "\r"
	if _, err := nc.Write([]byte(line)); err != nil {
		return "", fmt.Errorf("enviando comando: %w", err)
	}

	resp, err := readLine(br)
	if err != nil {
		return "", fmt.Errorf("leyendo respuesta: %w", err)
	}
	return parseResponse(resp)
}

// handshake lee la línea de saludo del proyector y devuelve el prefijo de
// autenticación (resumen MD5) que hay que anteponer a los comandos, o "" si el
// proyector no requiere autenticación.
func (c *conn) handshake(br *bufio.Reader) (string, error) {
	greeting, err := readLine(br)
	if err != nil {
		return "", fmt.Errorf("leyendo saludo PJLink: %w", err)
	}
	// Formato: "PJLINK 0" (sin auth) o "PJLINK 1 <semilla-8-hex>" (con auth).
	fields := strings.Fields(greeting)
	if len(fields) < 2 || fields[0] != "PJLINK" {
		return "", fmt.Errorf("saludo PJLink inesperado: %q", greeting)
	}
	switch fields[1] {
	case "0":
		return "", nil
	case "1":
		if len(fields) < 3 {
			return "", fmt.Errorf("saludo PJLink con auth sin semilla: %q", greeting)
		}
		if c.password == "" {
			return "", errors.New("el proyector requiere contraseña PJLink y no hay ninguna configurada")
		}
		sum := md5.Sum([]byte(fields[2] + c.password))
		return hex.EncodeToString(sum[:]), nil
	default:
		return "", fmt.Errorf("saludo PJLink inesperado: %q", greeting)
	}
}

// parseResponse valida una respuesta "%1CCCC=VALOR" y devuelve el VALOR, o un
// error legible si el proyector devolvió un código de error.
func parseResponse(resp string) (string, error) {
	// Autenticación rechazada: "PJLINK ERRA".
	if strings.HasPrefix(resp, "PJLINK ERRA") {
		return "", errors.New("autenticación PJLink rechazada (contraseña incorrecta)")
	}
	eq := strings.IndexByte(resp, '=')
	if eq < 0 {
		return "", fmt.Errorf("respuesta PJLink inesperada: %q", resp)
	}
	value := resp[eq+1:]
	switch value {
	case "ERR1":
		return "", errors.New("PJLink ERR1: comando no soportado")
	case "ERR2":
		return "", errors.New("PJLink ERR2: parámetro fuera de rango")
	case "ERR3":
		return "", errors.New("PJLink ERR3: equipo ocupado, no disponible ahora")
	case "ERR4":
		return "", errors.New("PJLink ERR4: fallo del proyector")
	}
	return value, nil
}

// decodePower traduce el valor de POWR a una etiqueta legible.
func decodePower(v string) string {
	switch v {
	case "0":
		return "off"
	case "1":
		return "on"
	case "2":
		return "cooling"
	case "3":
		return "warmup"
	default:
		return v
	}
}

// decodeErrors traduce los 6 dígitos de ERST (ventilador, lámpara, temperatura,
// cubierta, filtro, otros) a un mapa por subsistema. 0=ok, 1=aviso, 2=error.
func decodeErrors(v string) map[string]string {
	names := []string{"fan", "lamp", "temperature", "cover", "filter", "other"}
	if len(v) != len(names) {
		return map[string]string{"raw": v}
	}
	levels := map[byte]string{'0': "ok", '1': "warning", '2': "error"}
	out := make(map[string]string, len(names))
	for i, name := range names {
		lvl, ok := levels[v[i]]
		if !ok {
			lvl = string(v[i])
		}
		out[name] = lvl
	}
	return out
}

// readLine lee hasta el terminador CR (0x0D) de PJLink y devuelve la línea sin
// el terminador ni posibles LF o espacios sobrantes.
func readLine(br *bufio.Reader) (string, error) {
	s, err := br.ReadString('\r')
	if err != nil {
		return "", err
	}
	return strings.TrimRight(s, "\r\n"), nil
}
