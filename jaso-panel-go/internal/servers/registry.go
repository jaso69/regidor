package servers

import (
	"context"
	"fmt"
	"sync"
	"time"

	"jaso-panel/internal/jasorc"
)

// deviceCacheTTL es cuánto se reutiliza la lista de equipos de una instancia.
//
// El integrador puede dar de alta un equipo sin reiniciar jaso-rc (§6.4), así que una
// lista cacheada para siempre acabaría mintiendo. Treinta segundos ahorran la petición
// en cada pulsación y son pocos para que un alta tarde en aparecer.
const deviceCacheTTL = 30 * time.Second

// Registry es el pool de clientes de jaso-rc —uno por instancia— y la caché de sus
// equipos. Es el único sitio del servidor donde se descifra un token.
type Registry struct {
	repo *Repo

	mu       sync.Mutex
	clientes map[string]*jasorc.Client
	cache    map[string]*entrada
}

type entrada struct {
	devices   []jasorc.DeviceView
	fetchedAt time.Time
	// enVuelo no es nil mientras hay una petición en curso: quien llegue se cuelga de
	// ella. Diez paneles pidiendo a la vez hacen UNA llamada, no diez.
	enVuelo chan struct{}
	err     error
}

// NewRegistry crea el registro sobre un repositorio.
func NewRegistry(repo *Repo) *Registry {
	return &Registry{
		repo:     repo,
		clientes: map[string]*jasorc.Client{},
		cache:    map[string]*entrada{},
	}
}

// Client devuelve el cliente de una instancia, creándolo la primera vez.
func (r *Registry) Client(serverID string) (*jasorc.Client, error) {
	r.mu.Lock()
	if cliente, ok := r.clientes[serverID]; ok {
		r.mu.Unlock()
		return cliente, nil
	}
	r.mu.Unlock()

	secrets, existe, err := r.repo.Secrets(serverID)
	if err != nil {
		return nil, err
	}
	if !existe {
		return nil, fmt.Errorf("servidor desconocido: %s", serverID)
	}
	vista, existe, err := r.repo.Get(serverID)
	if err != nil {
		return nil, err
	}
	if !existe {
		return nil, fmt.Errorf("servidor desconocido: %s", serverID)
	}

	cliente, err := jasorc.New(jasorc.Options{
		BaseURL:            vista.BaseURL,
		Token:              secrets.Token,
		CACert:             secrets.CACert,
		InsecureSkipVerify: secrets.Insecure,
	})
	if err != nil {
		return nil, err
	}

	r.mu.Lock()
	defer r.mu.Unlock()
	// Otra goroutine pudo crearlo mientras salíamos a la base de datos: se usa el suyo y
	// se cierra el nuestro, para no dejar conexiones vivas de más.
	if existente, ok := r.clientes[serverID]; ok {
		cliente.Close()
		return existente, nil
	}
	r.clientes[serverID] = cliente
	return cliente, nil
}

// Invalidate descarta el cliente y la caché de una instancia. Se llama tras editarla o
// borrarla: si no, seguiría hablando con el token viejo.
func (r *Registry) Invalidate(serverID string) {
	r.mu.Lock()
	cliente := r.clientes[serverID]
	delete(r.clientes, serverID)
	delete(r.cache, serverID)
	r.mu.Unlock()

	if cliente != nil {
		cliente.Close()
	}
}

// Devices devuelve los equipos de una instancia, con caché de 30 s y peticiones
// concurrentes aunadas en una sola.
func (r *Registry) Devices(ctx context.Context, serverID string, force bool) ([]jasorc.DeviceView, error) {
	r.mu.Lock()
	ent := r.cache[serverID]

	if ent != nil && ent.enVuelo != nil {
		espera := ent.enVuelo
		r.mu.Unlock()
		<-espera
		// Terminada la petición, el resultado (o el error) está en la caché.
		r.mu.Lock()
		defer r.mu.Unlock()
		final := r.cache[serverID]
		if final == nil {
			return nil, fmt.Errorf("no se pudieron leer los equipos de %s", serverID)
		}
		if final.err != nil {
			return nil, final.err
		}
		return final.devices, nil
	}

	if !force && ent != nil && time.Since(ent.fetchedAt) < deviceCacheTTL {
		devices := ent.devices
		r.mu.Unlock()
		return devices, nil
	}

	if ent == nil {
		ent = &entrada{}
		r.cache[serverID] = ent
	}
	ent.enVuelo = make(chan struct{})
	espera := ent.enVuelo
	previos, previosAt := ent.devices, ent.fetchedAt
	r.mu.Unlock()

	// Fuera del candado: esto sale a la red.
	devices, err := r.leerEquipos(ctx, serverID)

	r.mu.Lock()
	if err != nil {
		// Un fallo no debe dejar la entrada en vuelo para siempre. Si había datos
		// previos se conservan: mejor una lista de hace un minuto que una pantalla en
		// blanco. Quien esperaba recibe el error, no la lista vieja a medias.
		r.cache[serverID] = &entrada{devices: previos, fetchedAt: previosAt, err: err}
		r.mu.Unlock()
		close(espera)
		return nil, err
	}
	r.cache[serverID] = &entrada{devices: devices, fetchedAt: time.Now()}
	r.mu.Unlock()
	close(espera)
	return devices, nil
}

func (r *Registry) leerEquipos(ctx context.Context, serverID string) ([]jasorc.DeviceView, error) {
	cliente, err := r.Client(serverID)
	if err != nil {
		return nil, err
	}
	return cliente.ListDevices(ctx)
}

// Device busca un equipo concreto. El segundo valor es `false` si ya no existe: el
// layout que lo referencie está roto.
func (r *Registry) Device(ctx context.Context, serverID, deviceID string) (jasorc.DeviceView, bool, error) {
	devices, err := r.Devices(ctx, serverID, false)
	if err != nil {
		return jasorc.DeviceView{}, false, err
	}
	for _, d := range devices {
		if d.ID == deviceID {
			return d, true, nil
		}
	}
	return jasorc.DeviceView{}, false, nil
}

// CloseAll cierra todos los clientes (apagado del servidor).
func (r *Registry) CloseAll() {
	r.mu.Lock()
	clientes := r.clientes
	r.clientes = map[string]*jasorc.Client{}
	r.cache = map[string]*entrada{}
	r.mu.Unlock()

	for _, cliente := range clientes {
		cliente.Close()
	}
}
