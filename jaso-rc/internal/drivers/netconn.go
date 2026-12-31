package drivers

import (
	"bufio"
	"context"
	"fmt"
	"net"
	"sync"
	"time"
)

// Persistent gestiona una conexión de red reutilizable a un equipo, con
// reconexión automática y acceso serializado. Está pensada para los drivers
// cuyos equipos mantienen el socket abierto entre comandos (matrices de vídeo,
// DSP, procesadores de control…), a diferencia de protocolos como PJLink o SICP
// que cierran tras cada respuesta y usan conexión efímera.
//
// El socket se abre de forma perezosa (en el primer intercambio) y, si un
// intercambio falla por I/O, se descarta y se reintenta una vez con una conexión
// nueva. Es seguro para uso concurrente: cada intercambio se ejecuta bajo un
// mutex, de modo que nunca se solapan dos comandos sobre el mismo socket.
type Persistent struct {
	network string // "tcp"
	addr    string
	timeout time.Duration

	// Hello, si está, hace lo que toque al abrir —contraseña, negociación— en vez de solo tragarse el
	// saludo del equipo.
	Hello func(nc net.Conn, br *bufio.Reader) error

	mu sync.Mutex // serializa los intercambios y protege nc/br
	nc net.Conn
	br *bufio.Reader
}

// NewPersistent crea el gestor sin abrir todavía el socket (dial perezoso). Un
// timeout <= 0 se sustituye por 2s.
func NewPersistent(network, addr string, timeout time.Duration) *Persistent {
	if timeout <= 0 {
		timeout = 2 * time.Second
	}
	return &Persistent{network: network, addr: addr, timeout: timeout}
}

// Exchange ejecuta fn con la conexión viva. Si el socket no está abierto lo abre;
// si fn devuelve error (típicamente un fallo de I/O sobre un socket caído),
// descarta la conexión y reintenta una vez con una nueva (reconexión
// automática). fn recibe el net.Conn y un *bufio.Reader asociado y NO debe
// cerrar la conexión: el ciclo de vida lo gestiona Persistent.
//
// Si ni siquiera se consigue conectar, devuelve el error de conexión sin
// reintentar (no tiene sentido reintentar un dial que acaba de fallar aquí).
func (p *Persistent) Exchange(ctx context.Context, fn func(nc net.Conn, br *bufio.Reader) error) error {
	p.mu.Lock()
	defer p.mu.Unlock()

	var lastErr error
	for attempt := 0; attempt < 2; attempt++ {
		nc, br, err := p.ensure(ctx)
		if err != nil {
			return err
		}
		if err := fn(nc, br); err != nil {
			// El intercambio falló: el socket puede estar roto. Lo descartamos y,
			// si aún queda intento, reconectamos.
			p.reset()
			lastErr = err
			continue
		}
		return nil
	}
	return lastErr
}

// Timeout es lo que se espera por cada intercambio.
func (p *Persistent) Timeout() time.Duration { return p.timeout }

// ensure devuelve la conexión abriéndola si hace falta. Al abrirla descarta el
// saludo inicial del equipo, si lo hay (ver drainGreeting).
func (p *Persistent) ensure(ctx context.Context) (net.Conn, *bufio.Reader, error) {
	if p.nc != nil {
		return p.nc, p.br, nil
	}
	d := net.Dialer{Timeout: p.timeout}
	nc, err := d.DialContext(ctx, p.network, p.addr)
	if err != nil {
		return nil, nil, fmt.Errorf("conectando a %s: %w", p.addr, err)
	}
	br := bufio.NewReader(nc)
	if p.Hello != nil {
		if err := p.Hello(nc, br); err != nil {
			_ = nc.Close()
			return nil, nil, err
		}
		_ = nc.SetDeadline(time.Time{})
	} else {
		drainGreeting(nc, br)
	}
	p.nc = nc
	p.br = br
	return p.nc, p.br, nil
}

// greetingWindow es lo que se espera al conectar por si el equipo saluda. Es un
// compromiso: lo bastante amplio para que quepa el banner de un equipo en LAN y
// lo bastante corto para no penalizar al que no dice nada. Solo se paga una vez
// por sesión (al abrir el socket), no por comando.
const greetingWindow = 300 * time.Millisecond

// drainGreeting descarta lo que el equipo envíe por iniciativa propia nada más
// aceptar la conexión, antes de que nadie escriba un comando.
//
// Algunos protocolos ASCII sobre Telnet saludan al conectar (Biamp Tesira manda
// "Welcome to the Tesira Text Protocol Server..."). Ese texto se queda en el
// buffer de recepción y, sin descartarlo, sería lo que devolviera la lectura del
// primer comando: el comando se envía y se ejecuta, pero su respuesta real se
// confunde con el saludo. Consumirlo aquí deja el socket en un estado limpio.
//
// Es seguro para los equipos que no saludan: si no llega nada, la lectura vence
// y se sigue igual. Por eso no hace falta configurarlo por equipo. Los errores se
// ignoran a propósito: si el socket está roto, lo detecta y lo reintenta el
// Exchange que viene a continuación, que es quien sabe reconectar.
func drainGreeting(nc net.Conn, br *bufio.Reader) {
	_ = nc.SetReadDeadline(time.Now().Add(greetingWindow))
	// El plazo es absoluto, así que el bucle no puede durar más que la ventana
	// aunque el equipo mande un flujo continuo.
	buf := make([]byte, 512)
	for {
		if _, err := br.Read(buf); err != nil {
			break
		}
	}
	// Quita el plazo: a partir de aquí manda el que fije cada intercambio.
	_ = nc.SetReadDeadline(time.Time{})
}

// reset cierra y olvida el socket actual (se reabrirá en el próximo intercambio).
func (p *Persistent) reset() {
	if p.nc != nil {
		_ = p.nc.Close()
		p.nc = nil
		p.br = nil
	}
}

// Close cierra el socket si está abierto. Es idempotente y seguro de llamar
// aunque nunca se haya conectado.
func (p *Persistent) Close() error {
	p.mu.Lock()
	defer p.mu.Unlock()
	if p.nc == nil {
		return nil
	}
	err := p.nc.Close()
	p.nc = nil
	p.br = nil
	return err
}
