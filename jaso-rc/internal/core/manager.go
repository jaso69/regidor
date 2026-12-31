package core

import (
	"context"
	"sync"

	"jaso-rc/internal/config"
)

// Manager mantiene el registro de equipos vivo y permite recargarlo en caliente
// (tras editar la configuración) de forma segura frente a las peticiones HTTP
// concurrentes. La API y la UI trabajan contra el Manager, no contra el
// Registry directamente.
type Manager struct {
	mu      sync.RWMutex // protege reg, cfgs, gws y macros
	saveMu  sync.Mutex   // serializa ediciones (una escritura a la vez)
	reg     *Registry
	cfgs    []config.Device
	gws     []config.Gateway
	macros  []config.Macro
	devPath string // ruta de devices.yaml para persistir cambios
	gwPath  string // ruta de gateways.yaml para persistir cambios
	macPath string // ruta de macros.yaml para persistir cambios
}

// Paths agrupa dónde se persiste cada mitad de la configuración editable.
type Paths struct {
	Devices  string
	Gateways string
	Macros   string
}

// NewManager construye el registro inicial a partir de la configuración de
// pasarelas, equipos y macros.
func NewManager(ctx context.Context, paths Paths, gws []config.Gateway, cfgs []config.Device, macros []config.Macro) (*Manager, error) {
	reg, err := Build(ctx, gws, cfgs)
	if err != nil {
		return nil, err
	}
	// Las macros no tienen conexión que abrir, pero sí referencias que cumplir: se
	// validan contra los equipos ya construidos para no arrancar con un botón
	// «encender sala» que apunta a un equipo que ya no está.
	if err := config.ValidateMacrosAgainst(macros, cfgs); err != nil {
		reg.Close()
		return nil, err
	}
	return &Manager{
		reg: reg, cfgs: cfgs, gws: gws, macros: macros,
		devPath: paths.Devices, gwPath: paths.Gateways, macPath: paths.Macros,
	}, nil
}

// Macros devuelve una copia de las macros configuradas.
func (m *Manager) Macros() []config.Macro {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]config.Macro, len(m.macros))
	copy(out, m.macros)
	return out
}

// Macro devuelve una macro por id.
func (m *Manager) Macro(id string) (config.Macro, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	for _, mac := range m.macros {
		if mac.ID == id {
			return mac, true
		}
	}
	return config.Macro{}, false
}

// ApplyMacros valida las macros nuevas contra los equipos actuales, las persiste
// en macros.yaml y las publica. No reconstruye el registro: una macro no abre
// conexiones, solo referencia comandos de equipos que ya existen. Todo o nada.
func (m *Manager) ApplyMacros(macros []config.Macro) error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	if err := config.ValidateMacrosAgainst(macros, m.Configs()); err != nil {
		return err
	}
	if err := config.SaveMacros(m.macPath, macros); err != nil {
		return err
	}
	m.mu.Lock()
	m.macros = macros
	m.mu.Unlock()
	return nil
}

// Get devuelve un equipo por id.
func (m *Manager) Get(id string) (*Device, bool) {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.reg.Get(id)
}

// List devuelve los equipos actuales.
func (m *Manager) List() []*Device {
	m.mu.RLock()
	defer m.mu.RUnlock()
	return m.reg.List()
}

// Configs devuelve una copia de la configuración actual de equipos (para editar).
func (m *Manager) Configs() []config.Device {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]config.Device, len(m.cfgs))
	copy(out, m.cfgs)
	return out
}

// Gateways devuelve una copia de la configuración actual de pasarelas (para editar).
func (m *Manager) Gateways() []config.Gateway {
	m.mu.RLock()
	defer m.mu.RUnlock()
	out := make([]config.Gateway, len(m.gws))
	copy(out, m.gws)
	return out
}

// Apply valida el nuevo conjunto de equipos, lo persiste en devices.yaml y
// reconstruye el registro. Si algo falla en la validación o construcción, no se
// toca ni el fichero ni el registro actual (todo o nada). Serializa ediciones.
func (m *Manager) Apply(ctx context.Context, cfgs []config.Device) error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	// 1) Construye el nuevo registro: valida config y que cada driver acepte su
	//    equipo, antes de tocar nada persistente. Las pasarelas no se editan por
	//    esta vía (esta fase), pero se reusan para resolver las cargas.
	newReg, err := Build(ctx, m.gws, cfgs)
	if err != nil {
		return err
	}
	// 2) Las macros vigentes deben seguir siendo válidas con estos equipos: borrar
	//    o renombrar el comando de un equipo que una macro usa se rechaza aquí, en
	//    vez de dejar la macro rota hasta que alguien pulse el botón en la sala.
	if err := config.ValidateMacrosAgainst(m.Macros(), cfgs); err != nil {
		newReg.Close()
		return err
	}
	// 3) Persiste a disco (también valida). Si falla, descarta el nuevo registro.
	if err := config.SaveDevices(m.devPath, cfgs); err != nil {
		newReg.Close()
		return err
	}
	// 3) Cambia el registro en caliente y cierra el anterior.
	m.mu.Lock()
	old := m.reg
	m.reg = newReg
	m.cfgs = cfgs
	m.mu.Unlock()
	old.Close()
	return nil
}

// ApplyGateways valida el nuevo conjunto de pasarelas junto con los equipos
// actuales (una carga DALI no puede quedar huérfana), lo persiste en
// gateways.yaml y reconstruye el registro. Todo o nada. Serializa ediciones.
func (m *Manager) ApplyGateways(ctx context.Context, gws []config.Gateway) error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	// Reconstruye con las pasarelas nuevas y los equipos actuales: Build valida
	// el conjunto (incluido que ninguna carga referencie una pasarela que se va).
	newReg, err := Build(ctx, gws, m.cfgs)
	if err != nil {
		return err
	}
	if err := config.SaveGateways(m.gwPath, gws); err != nil {
		newReg.Close()
		return err
	}
	m.mu.Lock()
	old := m.reg
	m.reg = newReg
	m.gws = gws
	m.mu.Unlock()
	old.Close()
	return nil
}

// Replace sustituye de una vez pasarelas, equipos y macros, y reconstruye el
// registro. Todo o nada. Es la operación que necesitan restaurar una copia de
// seguridad y el reset: Apply, ApplyGateways y ApplyMacros no sirven porque cada
// una valida su parte contra las otras ya vigentes, así que aplicadas por
// separado fallan (los equipos de la copia referencian pasarelas que aún no
// existen, las pasarelas de la copia dejan huérfanas a las cargas actuales, y las
// macros vigentes apuntan a equipos que la copia no trae).
func (m *Manager) Replace(ctx context.Context, gws []config.Gateway, cfgs []config.Device, macros []config.Macro) error {
	m.saveMu.Lock()
	defer m.saveMu.Unlock()

	// 1) Valida y construye el conjunto completo antes de tocar nada persistente.
	newReg, err := Build(ctx, gws, cfgs)
	if err != nil {
		return err
	}
	if err := config.ValidateMacrosAgainst(macros, cfgs); err != nil {
		newReg.Close()
		return err
	}
	// 2) Persiste. Las pasarelas primero: si falla la escritura de los equipos,
	//    en disco quedan pasarelas de más (inofensivas) y nunca cargas huérfanas,
	//    que serían una configuración que ya no arranca.
	if err := config.SaveGateways(m.gwPath, gws); err != nil {
		newReg.Close()
		return err
	}
	if err := config.SaveDevices(m.devPath, cfgs); err != nil {
		newReg.Close()
		return err
	}
	// Las macros van al final: son las que dependen de todo lo demás, así que si
	// su escritura falla, en disco queda una configuración que arranca (equipos y
	// pasarelas sanos) con las macros anteriores, no una que no arranca.
	if err := config.SaveMacros(m.macPath, macros); err != nil {
		newReg.Close()
		return err
	}
	// 3) Cambia el registro en caliente y cierra el anterior.
	m.mu.Lock()
	old := m.reg
	m.reg, m.gws, m.cfgs, m.macros = newReg, gws, cfgs, macros
	m.mu.Unlock()
	old.Close()
	return nil
}

// Close libera el registro actual.
func (m *Manager) Close() {
	m.mu.Lock()
	defer m.mu.Unlock()
	m.reg.Close()
}
