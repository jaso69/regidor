// Package backup serializa y restaura la configuración editable del sistema
// (pasarelas, equipos, macros y catálogo de productos) en un único fichero YAML,
// para copias de seguridad y para clonar una instalación en otra máquina.
package backup

import (
	"fmt"
	"time"

	"gopkg.in/yaml.v3"

	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
)

// Version es la versión del formato del fichero de copia. Se sube cuando un
// cambio de formato rompa la lectura de copias anteriores.
const Version = 1

// Bundle es el contenido de una copia: todo lo que la UI puede editar.
// system.yaml queda fuera a propósito, porque describe *esta* instalación
// (dirección de escucha, puerto, nivel de log) y no el montaje AV: restaurarlo
// en otra máquina la dejaría escuchando donde no debe.
type Bundle struct {
	Version   int              `yaml:"version"`
	CreatedAt time.Time        `yaml:"created_at"`
	Gateways  []config.Gateway `yaml:"gateways"`
	Devices   []config.Device  `yaml:"devices"`
	Macros    []config.Macro   `yaml:"macros"`
	// Catalog falta si es el que trae el programa: una copia vieja no puede quitar los productos nuevos.
	Catalog []catalog.Category `yaml:"catalog,omitempty"`
}

// Marshal serializa una copia con una cabecera que la identifica al abrirla.
func Marshal(b Bundle) ([]byte, error) {
	out, err := yaml.Marshal(b)
	if err != nil {
		return nil, fmt.Errorf("serializando la copia: %w", err)
	}
	header := []byte("# Copia de seguridad de jaso-rc: pasarelas, equipos, macros y catálogo.\n" +
		"# Restaurable desde la UI (Sistema → Restaurar copia).\n")
	return append(header, out...), nil
}

// Parse lee una copia y la valida por completo antes de que nadie la aplique:
// versión conocida, referencias cruzadas equipo↔pasarela (ValidateBundle) y
// coherencia del catálogo. Así una copia corrupta se rechaza sin haber tocado
// ni el registro en vivo ni los ficheros de configuración.
func Parse(raw []byte) (Bundle, error) {
	var b Bundle
	if err := yaml.Unmarshal(raw, &b); err != nil {
		return Bundle{}, fmt.Errorf("el fichero no es una copia de jaso-rc: %w", err)
	}
	if b.Version != Version {
		return Bundle{}, fmt.Errorf("versión de copia no soportada: %d (esperada %d)", b.Version, Version)
	}
	if err := config.ValidateBundle(b.Gateways, b.Devices); err != nil {
		return Bundle{}, err
	}
	// Las macros de la copia deben cuadrar con los equipos de la copia: una copia
	// que traiga una macro apuntando a un equipo que no incluye se rechaza entera.
	// Una copia antigua, sin macros, es válida: se restaura sin ellas.
	if err := config.ValidateMacrosAgainst(b.Macros, b.Devices); err != nil {
		return Bundle{}, err
	}
	if err := catalog.Validate(b.Catalog); err != nil {
		return Bundle{}, err
	}
	return b, nil
}

// Filename propone el nombre del fichero de descarga, con marca de tiempo para
// que varias copias no se pisen en la carpeta de descargas.
func Filename(t time.Time) string {
	return "regidor-copia-" + t.Format("20060102-150405") + ".yaml"
}
