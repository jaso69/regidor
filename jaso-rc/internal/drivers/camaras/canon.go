package camaras

import (
	"bufio"
	"context"
	"crypto/md5"
	"crypto/rand"
	"encoding/hex"
	"encoding/json"
	"fmt"
	"io"
	"math"
	"net"
	"net/http"
	"net/url"
	"regexp"
	"strconv"
	"strings"
	"sync"
	"time"

	"jaso-rc/internal/drivers"
)

// Canon es el protocolo XC, por HTTP: lo hablan las CR-N y la CR-X300, y las Cinema EOS y XF con red. La
// CR-X500 no.
const Canon = "canon-xc"

func init() {
	drivers.Register(Canon, canonDriver{driver{puerto: 80, abrir: nuevaCanon,
		nota: "Si la cámara pide usuario, escríbelo en la contraseña así: usuario:contraseña. Para no necesitarlo, en su página permite a los invitados (Guest User) el control de la cámara. Seguir a la persona necesita la aplicación Auto Tracking de Canon."}})
}

type canonDriver struct{ driver }

// PointNames lee los presets que tienen nombre puesto en la cámara.
func (d canonDriver) PointNames(ctx context.Context, cfg drivers.DeviceConfig) (map[string]string, error) {
	a := d.aparato(cfg)
	defer a.Close()
	info, err := a.(*canon).info(ctx)
	if err != nil {
		return nil, err
	}
	r := map[string]string{}
	for n := 1; n <= maxPresets; n++ {
		nombre := strings.TrimSpace(info[fmt.Sprintf("p.%d.name.utf8", n)])
		if nombre != "" && !deFabrica.MatchString(nombre) {
			r[fmt.Sprintf("preset_%d", n)] = nombre
		}
	}
	return r, nil
}

var deFabrica = regexp.MustCompile(`(?i)^(preset)?\s*\d+$`)

const (
	raizXC          = "/-wvhttp-01-/"
	raizSeguimiento = "/cgi-addon/Auto_Tracking_RA-AT001/app_ctrl/"
)

func nuevaCanon(cfg drivers.DeviceConfig, espera time.Duration) aparato {
	usuario, clave, hay := strings.Cut(cfg.Password, ":")
	if !hay {
		usuario, clave = "", ""
	}
	return &canon{base: "http://" + net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), usuario: usuario, clave: clave,
		http: &http.Client{Timeout: espera, Transport: &http.Transport{MaxIdleConnsPerHost: 2, IdleConnTimeout: 30 * time.Second}}}
}

type canon struct {
	base, usuario, clave string
	http                 *http.Client

	mu   sync.Mutex
	reto map[string]string // lo que pidió la cámara al identificarse; vale para varias veces
	nc   int
}

func (c *canon) Close() error {
	c.http.CloseIdleConnections()
	return nil
}

func (c *canon) ordenar(ctx context.Context, orden string, n int, vel float64) error {
	// De 0,1 a 100 grados por segundo, en pasos que se notan parecido.
	pt := strconv.Itoa(int(math.Round(10 * math.Pow(1000, (vel-1)/9))))
	z := strconv.Itoa(int(math.Round(vel * 12.7)))
	ruta := ""
	switch orden {
	case "pan left", "pan right", "tilt up", "tilt down":
		eje, hacia, _ := strings.Cut(orden, " ")
		ruta = "control.cgi?" + eje + "=" + hacia + "&" + eje + ".speed.dir=" + pt
	case "pt stop":
		ruta = "control.cgi?pan=stop&tilt=stop"
	case "zoom in":
		ruta = "control.cgi?zoom=tele&zoom.speed.dir=" + z
	case "zoom out":
		ruta = "control.cgi?zoom=wide&zoom.speed.dir=" + z
	case "zoom stop":
		ruta = "control.cgi?zoom=stop"
	case "home":
		ruta = "control.cgi?pan=0&tilt=0"
	case "preset":
		ruta = fmt.Sprintf("control.cgi?p=%d", n)
	case "save":
		// Al guardar hay que mandar el nombre: el que tenga.
		info, err := c.info(ctx)
		if err != nil {
			return err
		}
		nombre := info[fmt.Sprintf("p.%d.name.utf8", n)]
		if nombre == "" {
			nombre = fmt.Sprintf("preset%d", n)
		}
		ruta = fmt.Sprintf("preset/set?p=%d&name=%s&all=enabled", n, strings.ReplaceAll(url.QueryEscape(nombre), "+", "%20"))
	case "power on":
		ruta = "standby.cgi?cmd=idle"
	case "power off":
		ruta = "standby.cgi?cmd=standby"
	case "focus":
		ruta = "control.cgi?c.1.focus.action=one_shot"
	case "tracking on":
		return c.seguir(ctx, "1")
	case "tracking off":
		return c.seguir(ctx, "0")
	default:
		return fmt.Errorf("orden desconocida: %q", orden)
	}
	_, err := c.pedir(ctx, raizXC+ruta)
	return err
}

func (c *canon) seguir(ctx context.Context, v string) error {
	if _, err := c.pedir(ctx, raizSeguimiento+"update_config.cgi?trackingEnable="+v); err != nil {
		return fmt.Errorf("el seguimiento necesita la aplicación Auto Tracking en marcha en la cámara: %w", err)
	}
	return nil
}

func (c *canon) estado(ctx context.Context, seguimiento bool) (estado, error) {
	info, err := c.info(ctx)
	if err != nil {
		return estado{}, err
	}
	e := estado{encendida: info["f.standby"] != "standby"}
	e.preset, _ = strconv.Atoi(info["p"])
	if seguimiento && e.encendida {
		if r, err := c.pedir(ctx, raizSeguimiento+"get_config.cgi?keys=trackingEnable"); err == nil {
			var v map[string]any
			if json.Unmarshal([]byte(r), &v) == nil && v["trackingEnable"] != nil {
				si := fmt.Sprint(v["trackingEnable"]) == "1"
				e.sigue = &si
			}
		}
	}
	return e, nil
}

// info lee todo lo que cuenta la cámara: «nombre:=valor», o «nombre==valor» si no ha cambiado.
func (c *canon) info(ctx context.Context) (map[string]string, error) {
	r, err := c.pedir(ctx, raizXC+"info.cgi")
	if err != nil {
		return nil, err
	}
	m := map[string]string{}
	for s := bufio.NewScanner(strings.NewReader(r)); s.Scan(); {
		n, v, ok := strings.Cut(strings.TrimSpace(s.Text()), "=")
		if ok {
			m[strings.TrimSuffix(n, ":")] = strings.TrimPrefix(v, "=")
		}
	}
	if len(m) == 0 {
		return nil, fmt.Errorf("lo que hay en esa dirección no es una cámara Canon con protocolo XC")
	}
	return m, nil
}

func (c *canon) pedir(ctx context.Context, ruta string) (string, error) {
	for intento := 0; ; intento++ {
		req, err := http.NewRequestWithContext(ctx, http.MethodGet, c.base+ruta, nil)
		if err != nil {
			return "", err
		}
		if a := c.credencial(ruta); a != "" {
			req.Header.Set("Authorization", a)
		}
		resp, err := c.http.Do(req)
		if err != nil {
			return "", fmt.Errorf("la cámara no contesta: %w", err)
		}
		cuerpo, err := io.ReadAll(io.LimitReader(resp.Body, 1<<20))
		_ = resp.Body.Close()
		if err != nil {
			return "", fmt.Errorf("leyendo la respuesta: %w", err)
		}
		switch {
		case resp.StatusCode == http.StatusUnauthorized && c.usuario != "" && intento == 0:
			c.mu.Lock()
			c.reto, c.nc = leerReto(resp.Header.Get("WWW-Authenticate")), 0
			c.mu.Unlock()
			continue
		case resp.StatusCode == http.StatusUnauthorized && c.usuario == "":
			return "", fmt.Errorf("la cámara pide usuario: escríbelo en su contraseña como usuario:contraseña")
		case resp.StatusCode == http.StatusUnauthorized:
			return "", fmt.Errorf("la cámara no acepta ese usuario o esa contraseña")
		case resp.StatusCode == http.StatusForbidden:
			return "", fmt.Errorf("la cámara no deja manejarla con ese usuario")
		case resp.StatusCode < 200 || resp.StatusCode > 299:
			return "", fmt.Errorf("la cámara lo rechaza (%s)", resp.Status)
		}
		return string(cuerpo), nil
	}
}

var parReto = regexp.MustCompile(`(\w+)=(?:"([^"]*)"|([^,\s]+))`)

func leerReto(h string) map[string]string {
	tipo, _, _ := strings.Cut(h, " ")
	m := map[string]string{"tipo": strings.ToLower(tipo)}
	for _, p := range parReto.FindAllStringSubmatch(h, -1) {
		m[strings.ToLower(p[1])] = p[2] + p[3]
	}
	return m
}

// credencial contesta a lo que pide la cámara (Digest, o Basic). Vacía si no ha pedido nada.
func (c *canon) credencial(ruta string) string {
	c.mu.Lock()
	defer c.mu.Unlock()
	if c.reto == nil || c.usuario == "" {
		return ""
	}
	if c.reto["tipo"] != "digest" {
		r := http.Request{Header: http.Header{}}
		r.SetBasicAuth(c.usuario, c.clave)
		return r.Header.Get("Authorization")
	}
	c.nc++
	suma := func(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	azar := make([]byte, 8)
	_, _ = rand.Read(azar)
	nc, cnonce := fmt.Sprintf("%08x", c.nc), hex.EncodeToString(azar)
	uno, dos := suma(c.usuario+":"+c.reto["realm"]+":"+c.clave), suma("GET:"+ruta)
	h := fmt.Sprintf(`Digest username="%s", realm="%s", nonce="%s", uri="%s"`, c.usuario, c.reto["realm"], c.reto["nonce"], ruta)
	if strings.Contains(c.reto["qop"], "auth") {
		h += fmt.Sprintf(`, qop=auth, nc=%s, cnonce="%s", response="%s"`, nc, cnonce, suma(uno+":"+c.reto["nonce"]+":"+nc+":"+cnonce+":auth:"+dos))
	} else {
		h += fmt.Sprintf(`, response="%s"`, suma(uno+":"+c.reto["nonce"]+":"+dos))
	}
	if o := c.reto["opaque"]; o != "" {
		h += fmt.Sprintf(`, opaque="%s"`, o)
	}
	return h
}
