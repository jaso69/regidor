package camaras

import (
	"context"
	"encoding/binary"
	"errors"
	"fmt"
	"math"
	"net"
	"strconv"
	"sync"
	"time"

	"jaso-rc/internal/drivers"
)

// Aver es VISCA sobre IP (UDP 52381), según los «Control Codes» de AVer: ocho bytes de cabecera —tipo, largo
// y número de orden— y la orden de VISCA de siempre.
const Aver = "aver-visca"

func init() {
	drivers.Register(Aver, driver{puerto: 52381, abrir: nuevaAver,
		nota: "En la página de la cámara tiene que estar activado VISCA over IP. Las TR530 y TR320 se pueden apagar por red, pero puede que no encender."})
}

func nuevaAver(cfg drivers.DeviceConfig, espera time.Duration) aparato {
	return &aver{dir: net.JoinHostPort(cfg.Host, strconv.Itoa(cfg.Port)), espera: espera}
}

type aver struct {
	dir    string
	espera time.Duration

	mu sync.Mutex
	nc net.Conn
	n  uint32
}

func (a *aver) Close() error {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.nc == nil {
		return nil
	}
	err := a.nc.Close()
	a.nc = nil
	return err
}

func (a *aver) ordenar(ctx context.Context, orden string, n int, vel float64) error {
	v := byte(math.Round(1 + (vel-1)*23/9)) // de 1 a 24
	z := byte(math.Round((vel - 1) * 7 / 9))
	mover := func(h, t byte) []byte { return []byte{0x06, 0x01, max(v, 1), max(v, 1), h, t} }
	var o []byte
	switch orden {
	case "tilt up":
		o = mover(3, 1)
	case "tilt down":
		o = mover(3, 2)
	case "pan left":
		o = mover(1, 3)
	case "pan right":
		o = mover(2, 3)
	case "pt stop":
		o = []byte{0x06, 0x01, 1, 1, 3, 3}
	case "zoom in":
		o = []byte{0x04, 0x07, 0x20 | z}
	case "zoom out":
		o = []byte{0x04, 0x07, 0x30 | z}
	case "zoom stop":
		o = []byte{0x04, 0x07, 0}
	case "home":
		o = []byte{0x06, 0x04}
	case "preset":
		o = []byte{0x04, 0x3f, 2, byte(n)}
	case "save":
		o = []byte{0x04, 0x3f, 1, byte(n)}
	case "power on":
		o = []byte{0x04, 0x00, 2}
	case "power off":
		o = []byte{0x04, 0x00, 3}
	case "focus":
		o = []byte{0x04, 0x18, 1}
	case "tracking on":
		o = []byte{0x04, 0x7d, 2}
	case "tracking off":
		o = []byte{0x04, 0x7d, 3}
	default:
		return fmt.Errorf("orden desconocida: %q", orden)
	}
	_, err := a.mandar(ctx, 0x00, append([]byte{0x81, 0x01}, o...))
	return err
}

func (a *aver) estado(ctx context.Context, seguimiento bool) (estado, error) {
	r, err := a.mandar(ctx, 0x10, []byte{0x81, 0x09, 0x04, 0x00})
	if err != nil {
		return estado{}, err
	}
	e := estado{encendida: len(r) == 0 || r[0] != 3}
	if !e.encendida {
		return e, nil
	}
	if r, err := a.mandar(ctx, 0x10, []byte{0x81, 0x09, 0x04, 0x3f}); err == nil && len(r) == 1 {
		e.preset = int(r[0])
	}
	if seguimiento {
		if r, err := a.mandar(ctx, 0x10, []byte{0x81, 0x09, 0x36, 0x69, 0x02}); err == nil && len(r) == 1 {
			si := r[0] == 1
			e.sigue = &si
		}
	}
	return e, nil
}

// mandar envía una orden (tipo 0x00) o una pregunta (0x10) y devuelve los datos de la respuesta. Es UDP: si
// no contesta se repite, que un «parar» perdido deja la cámara girando.
func (a *aver) mandar(ctx context.Context, tipo byte, visca []byte) ([]byte, error) {
	a.mu.Lock()
	defer a.mu.Unlock()
	if a.nc == nil {
		var err error
		if a.nc, err = (&net.Dialer{}).DialContext(ctx, "udp", a.dir); err != nil {
			return nil, fmt.Errorf("conectando con la cámara: %w", err)
		}
	}
	visca = append(visca, 0xff)
	a.n++
	p := make([]byte, 8, 8+len(visca))
	p[0], p[1] = 0x01, tipo
	binary.BigEndian.PutUint16(p[2:], uint16(len(visca)))
	binary.BigEndian.PutUint32(p[4:], a.n)
	p = append(p, visca...)

	const veces = 4
	var ultimo error
	b := make([]byte, 64)
	for range veces {
		if err := ctx.Err(); err != nil {
			return nil, err
		}
		_ = a.nc.SetDeadline(time.Now().Add(a.espera / veces))
		if _, err := a.nc.Write(p); err != nil {
			ultimo = err
			// Con el puerto cerrado, el error llega al momento: un respiro antes de repetir.
			time.Sleep(a.espera / veces / 4)
			continue
		}
		for {
			n, err := a.nc.Read(b)
			if err != nil {
				ultimo = err
				if !errors.Is(err, context.DeadlineExceeded) {
					var t net.Error
					if !errors.As(err, &t) || !t.Timeout() {
						time.Sleep(a.espera / veces / 4)
					}
				}
				break
			}
			// Solo vale la respuesta a esta orden: la de otra puede llegar tarde.
			if n < 11 || b[0] != 0x01 || b[1] != 0x11 || binary.BigEndian.Uint32(b[4:]) != a.n || b[n-1] != 0xff {
				continue
			}
			switch r := b[8 : n-1]; {
			case r[1]&0xf0 == 0x60:
				return nil, fmt.Errorf("la cámara lo rechaza (% x)", r)
			case r[1]&0xf0 == 0x50:
				return append([]byte{}, r[2:]...), nil
			case r[1]&0xf0 == 0x40 && tipo == 0x00:
				return nil, nil // recibida; no se espera a que termine de moverse
			}
		}
	}
	return nil, fmt.Errorf("la cámara no contesta: comprueba la dirección y que tiene activado VISCA over IP (%w)", ultimo)
}
