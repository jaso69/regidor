package camaras

import (
	"context"
	"crypto/md5"
	"encoding/hex"
	"fmt"
	"net"
	"net/http"
	"net/http/httptest"
	"net/url"
	"slices"
	"strconv"
	"strings"
	"sync"
	"testing"
	"time"

	"jaso-rc/internal/drivers"
)

var todos = map[string]string{"ptz_left": "pan left", "ptz_stop": "pt stop", "zoom_in": "zoom in", "zoom_stop": "zoom stop", "preset_3": "preset 3",
	"preset_3_save": "save 3", "power_on": "power on", "power_off": "power off", "tracking_on": "tracking on", "ptz_speed": "speed %v", "ptz_home": "home"}

type registro struct {
	sync.Mutex
	l []string
}

func (r *registro) apuntar(s string) { r.Lock(); r.l = append(r.l, s); r.Unlock() }
func (r *registro) sacar() []string  { r.Lock(); defer r.Unlock(); l := r.l; r.l = nil; return l }

func abrir(t *testing.T, cfg drivers.DeviceConfig) drivers.Conn {
	t.Helper()
	d, err := drivers.Get(cfg.Driver)
	if err != nil {
		t.Fatal(err)
	}
	cfg.Commands = todos
	c, err := d.Connect(context.Background(), cfg)
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = c.Close() })
	return c
}

func do(t *testing.T, c drivers.Conn, orden string) {
	t.Helper()
	if _, err := c.Do(context.Background(), orden, map[string]any{"value": 10}); err != nil {
		t.Fatalf("%s: %v", orden, err)
	}
}

// canonFalsa contesta como una CR-N; con clave, exige Digest.
func canonFalsa(t *testing.T, clave string) (drivers.DeviceConfig, *registro) {
	r := &registro{}
	suma := func(s string) string { h := md5.Sum([]byte(s)); return hex.EncodeToString(h[:]) }
	s := httptest.NewServer(http.HandlerFunc(func(w http.ResponseWriter, q *http.Request) {
		if clave != "" {
			p := leerReto(q.Header.Get("Authorization"))
			quiero := suma(suma("jose:Camera:"+clave) + ":abc:" + p["nc"] + ":" + p["cnonce"] + ":auth:" + suma("GET:"+q.URL.RequestURI()))
			if p["response"] != quiero {
				w.Header().Set("WWW-Authenticate", `Digest realm="Camera", nonce="abc", qop="auth", algorithm=MD5`)
				w.WriteHeader(401)
				return
			}
		}
		switch q.URL.Path {
		case raizXC + "info.cgi":
			fmt.Fprint(w, "s.hardware:=Canon CR-N300\r\nf.standby==idle\r\np:=3\r\np.1.name.utf8:=preset1\r\np.3.name.utf8:=Atril = mesa\r\n")
		case raizSeguimiento + "get_config.cgi":
			fmt.Fprint(w, `{"status_code":"G0_100","trackingEnable":"1"}`)
		default:
			r.apuntar(q.URL.RequestURI())
		}
	}))
	t.Cleanup(s.Close)
	u, _ := url.Parse(s.URL)
	puerto, _ := strconv.Atoi(u.Port())
	return drivers.DeviceConfig{ID: "cam", Driver: Canon, Host: u.Hostname(), Port: puerto, TimeoutMS: 500}, r
}

func TestCanon(t *testing.T) {
	cfg, r := canonFalsa(t, "s:1")
	cfg.Password = "jose:s:1"
	c := abrir(t, cfg)
	for _, o := range []string{"ptz_left", "ptz_stop", "ptz_speed", "ptz_left", "ptz_stop", "zoom_in", "zoom_stop", "ptz_home", "preset_3", "preset_3_save", "power_on", "power_off", "tracking_on"} {
		do(t, c, o)
	}
	quiero := []string{"pan=left&pan.speed.dir=215", "pan=stop&tilt=stop", "pan=left&pan.speed.dir=10000", "pan=stop&tilt=stop",
		"zoom=tele&zoom.speed.dir=127", "zoom=stop", "pan=0&tilt=0", "p=3", "p=3&name=Atril%20%3D%20mesa&all=enabled", "cmd=idle", "cmd=standby", "trackingEnable=1"}
	l := r.sacar()
	for i := range l {
		_, l[i], _ = strings.Cut(l[i], "?")
	}
	if !slices.Equal(l, quiero) {
		t.Errorf("pedido:\n%q\nquiero:\n%q", l, quiero)
	}
	nombres, err := drivers.PointNames(context.Background(), cfg)
	if err != nil || len(nombres) != 1 || nombres["preset_3"] != "Atril = mesa" {
		t.Errorf("nombres = %v, %v", nombres, err)
	}
	st, _ := c.Status(context.Background())
	if st["power"] != "on" || st["power_on"] != true || st["tracking_on"] != true || st["ptz_speed"] != 10.0 || st["preset_3"] != false {
		t.Errorf("siguiendo a alguien no está en el preset: %v", st)
	}
	do(t, c, "preset_3")
	if st, _ = c.Status(context.Background()); st["preset_3"] != true {
		t.Errorf("recién puesto el preset: %v", st)
	}
	cfg.Password = "jose:otra"
	if st, _ = abrir(t, cfg).Status(context.Background()); st["reachable"] != false || !strings.Contains(fmt.Sprint(st["error"]), "no acepta") {
		t.Errorf("clave mala: %v", st)
	}
	cfg.Password = ""
	if st, _ = abrir(t, cfg).Status(context.Background()); !strings.Contains(fmt.Sprint(st["error"]), "usuario:contraseña") {
		t.Errorf("sin clave: %v", st)
	}
}

// averFalsa contesta como dicen sus Control Codes. Pierde la primera copia de cada orden de parar.
func averFalsa(t *testing.T) (drivers.DeviceConfig, *registro) {
	pc, err := net.ListenPacket("udp", "127.0.0.1:0")
	if err != nil {
		t.Fatal(err)
	}
	t.Cleanup(func() { _ = pc.Close() })
	r := &registro{}
	go func() {
		b, perdida := make([]byte, 64), uint32(0)
		for {
			n, de, err := pc.ReadFrom(b)
			if err != nil {
				return
			}
			seq := uint32(b[4])<<24 | uint32(b[5])<<16 | uint32(b[6])<<8 | uint32(b[7])
			orden := hex.EncodeToString(b[8:n])
			if strings.HasSuffix(orden, "0303ff") && perdida != seq {
				perdida = seq
				continue
			}
			resp := map[string]string{"81090400ff": "905002ff", "8109043fff": "905003ff", "8109366902ff": "905001ff"}[orden]
			if b[1] == 0 {
				r.apuntar(fmt.Sprintf("%x %s", b[:4], orden))
				resp = "9041ff"
			}
			v, _ := hex.DecodeString(resp)
			_, _ = pc.WriteTo(append([]byte{1, 0x11, 0, byte(len(v)), b[4], b[5], b[6], b[7]}, v...), de)
			if b[1] == 0 { // y al acabar, la de terminada
				_, _ = pc.WriteTo(append([]byte{1, 0x11, 0, 3, b[4], b[5], b[6], b[7]}, 0x90, 0x51, 0xff), de)
			}
		}
	}()
	return drivers.DeviceConfig{ID: "cam", Driver: Aver, Host: "127.0.0.1", Port: pc.LocalAddr().(*net.UDPAddr).Port, TimeoutMS: 400}, r
}

func TestAver(t *testing.T) {
	cfg, r := averFalsa(t)
	c := abrir(t, cfg)
	for _, o := range []string{"ptz_left", "ptz_stop", "zoom_in", "zoom_stop", "ptz_home", "preset_3", "preset_3_save", "power_on", "tracking_on"} {
		do(t, c, o)
	}
	quiero := []string{"01000009 810106010b0b0103ff", "01000009 81010601010103" + "03ff", "01000006 8101040723ff", "01000006 8101040700ff", "01000005 81010604ff",
		"01000007 8101043f0203ff", "01000007 8101043f0103ff", "01000006 8101040002ff", "01000006 8101047d02ff"}
	if l := r.sacar(); !slices.Equal(l, quiero) {
		t.Errorf("pedido:\n%q\nquiero:\n%q", l, quiero)
	}
	do(t, c, "preset_3")
	st, _ := c.Status(context.Background())
	if st["power_on"] != true || st["tracking_on"] != true || st["preset_3"] != true || st["ptz_speed"] != 5.0 {
		t.Errorf("estado = %v", st)
	}
	cfg.Port = 9
	if st, _ = abrir(t, cfg).Status(context.Background()); st["reachable"] != false {
		t.Errorf("apagada: %v", st)
	}
}

func TestSiNadieLaParaSeParaSola(t *testing.T) {
	limite = 60 * time.Millisecond
	t.Cleanup(func() { limite = 15 * time.Second })
	cfg, r := averFalsa(t)
	c := abrir(t, cfg)
	do(t, c, "ptz_left")
	time.Sleep(400 * time.Millisecond)
	if l := r.sacar(); len(l) != 2 || !strings.HasSuffix(l[1], "0303ff") {
		t.Errorf("tiene que pararse: %q", l)
	}
	do(t, c, "ptz_left")
	do(t, c, "ptz_stop")
	time.Sleep(200 * time.Millisecond)
	if l := r.sacar(); len(l) != 2 {
		t.Errorf("parada a mano, no se repite: %q", l)
	}
	// Quien lo pidió se ha ido: parar se manda igual.
	do(t, c, "zoom_in")
	ctx, irse := context.WithCancel(context.Background())
	irse()
	if _, err := c.Do(ctx, "zoom_stop", nil); err != nil {
		t.Errorf("parar: %v", err)
	}
}

func TestNoEntiende(t *testing.T) {
	d, _ := drivers.Get(Aver)
	for _, v := range []string{"preset 0", "preset 95", "save 65", "pan arriba", ""} {
		if _, err := d.Connect(context.Background(), drivers.DeviceConfig{Host: "h", Commands: map[string]string{"x": v}}); err == nil {
			t.Errorf("%q tenía que fallar", v)
		}
	}
}
