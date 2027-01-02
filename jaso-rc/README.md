# jaso-rc

Sistema de control de equipos AV/red (sustituto propio de AMX / Crestron),
**dirigido por configuración**. Escrito en **Go**, sin dependencias de runtime:
compila a un binario único. Destino: **Ubuntu Server LTS**.

La idea central: **das de alta un equipo (desde la UI o desde el YAML) y su
control queda publicado automáticamente** como endpoints HTTP, con recarga en
caliente y sin recompilar. Eso sustituye al «programar la instalación» de
AMX/Crestron.

Es la parte de [Regidor](../README.md) que habla con los equipos.

---

## Qué incluye hoy

- **Configuración YAML validada** (`system.yaml`, `devices.yaml`, `gateways.yaml`,
  `macros.yaml`, `catalog.yaml`) con *fail-fast* al arrancar y **secretos por
  variable de entorno**.
- **Macros**: secuencias sobre varios equipos («encender sala») que un panel
  dispara con **un solo endpoint**, ejecutadas en segundo plano.
- **Drivers**: PJLink, Philips SICP, Samsung MDC, LG, NovaStar VX, Extron SIS, Kramer, Midas M32 /
  Behringer X32 (OSC), Biamp Tesira, Q-SYS, Casambi (Lithernet), DALI (Lunatone), TCP crudo y RS-232.
- **API HTTP** con endpoints generados a partir de los equipos configurados,
  protegida por **token** (con `readonly` opcional) y **lista blanca de redes**.
- **Login de la UI** con contraseña bcrypt, cookie de sesión y freno a la fuerza bruta.
- **HTTPS** servido por el propio binario, con generador de certificado autofirmado.
- **UI de administración web** (HTMX + plantillas Go, todo empotrado con `go:embed`,
  sin Node ni CDN) en el mismo puerto que la API: equipos, pasarelas, catálogo de
  productos, endpoints y sistema.
- **CRUD completo con recarga en caliente**: crear/editar/borrar equipos y pasarelas
  persiste en los YAML y reconstruye el registro sin reiniciar, todo-o-nada.
- **Catálogo de productos** (tipo → marca → modelo) para alta guiada: al elegir el
  modelo se deduce el driver y se prerellenan puerto, transporte y comandos.
- **Copia de seguridad, restauración y reset** del montaje desde la página Sistema.
- **Conexiones persistentes** con reconexión automática (opt-in por equipo).
- **Despliegue con systemd**: unidad endurecida, instalador idempotente y usuario
  de sistema propio (ver [Despliegue](#despliegue-systemd)).

---

## Requisitos

- **Go >= 1.25** (Ubuntu: `sudo apt install golang-go`; Fedora: `sudo dnf install golang`).
- Dependencias: `gopkg.in/yaml.v3` y `go.bug.st/serial` (se descargan con `go mod tidy`).

## Compilar y ejecutar

```bash
go mod tidy           # descarga dependencias la primera vez
go build ./...        # compila todo
go test ./...         # tests unitarios
go run ./cmd/jaso-rc  # arranca con los YAML de configs/
```

Abre <http://localhost:8080> para la UI de administración (o `https://` si has
configurado `system.http.tls`; ver [Seguridad](#seguridad)).

Rutas de configuración alternativas (todas opcionales):

```bash
go run ./cmd/jaso-rc \
  -system   configs/system.yaml \
  -devices  configs/devices.yaml \
  -gateways configs/gateways.yaml \
  -macros   configs/macros.yaml \
  -catalog  configs/catalog.yaml
```

---

## Configuración

Cuatro ficheros, con responsabilidades separadas. Los tres últimos se editan
desde la UI (escritura atómica); `system.yaml` se edita a mano.

### `system.yaml` — nuestro propio sistema

```yaml
system:
  http:
    listen: "0.0.0.0"
    port: 8080
    allow_cidrs:                 # redes que pueden llegar (API y UI). Vacío = sin restricción
      - "192.168.1.0/24"
      - "127.0.0.1/32"
    tls:                         # con esto, solo HTTPS; sin esto, todo en claro
      cert_file: "configs/tls-cert.pem"
      key_file: "configs/tls-key.pem"
  api:
    tokens:                      # credenciales de /api; genéralas con -gen-token
      - name: "panel-sala-1"
        sha256: "2875739c…"
      - name: "cartelera"
        sha256: "ca06d421…"
        readonly: true           # consulta estado, pero no ejecuta comandos
  ui:
    password_hash: "$2a$12$…"    # contraseña de administrador; genérala con -gen-password
    session_ttl: "12h"           # lo que dura la sesión desde el login
    # integrated: true           # la UI va dentro de jaso-panel: pide un token con 'admin: true', no contraseña
  log_level: "info"              # debug | info | warn | error
```

Se valida al arrancar: puerto en rango, nivel de log conocido, redes en notación
CIDR, tokens con nombre único y SHA-256 de 64 caracteres, duración de sesión
positiva, y `cert_file`/`key_file` presentes los dos o ninguno y legibles. Si no,
`exit 1` con un mensaje claro: más vale no arrancar que arrancar sin cifrar.

Ver [Seguridad](#seguridad) para qué protege cada cosa.

### `devices.yaml` — equipos a controlar

Cada equipo es una instancia de un driver. El **valor de cada comando es lo que
entiende el driver** (la cadena cruda para `generic-tcp`, el cuerpo PJLink para
`pjlink`, hex SICP para `philips-sicp`, una dirección OSC para `midas-x32`, un
verbo DALI para `dali-load`); el **nombre** es el que se publica como endpoint.

```yaml
devices:
  # Equipo de red
  - id: proyector-sala1
    driver: pjlink
    network:
      host: 192.168.1.50
      port: 4352
      transport: tcp          # tcp | udp | serial
      timeout_ms: 2000
      password: "${PROY_PW}"  # entrecomillado si va en un mapa en línea
      persistent: false       # true = mantiene el socket vivo y reconecta
    commands:
      power_on: "POWR 1"
      power_off: "POWR 0"
      input_hdmi1: "INPT 31"

  # Equipo por RS-232
  - id: matriz
    driver: generic-serial
    network:
      transport: serial
      serial_port: /dev/ttyUSB0
      baud: 9600
      data_bits: 8
      parity: none            # none | even | odd
      stop_bits: 1
    commands:
      route_1_3: "SW 01,03\r"

  # Carga DALI: no habla protocolo, direcciona sobre una pasarela
  - id: luz-sala1
    driver: dali-load
    gateway: dali-planta1
    dali: { address: 5 }      # o { group: 2 } o { broadcast: true }
    commands: { on: "max", off: "off", dim: "level", fiesta: "scene 4" }
```

### `gateways.yaml` — pasarelas compartidas (DALI)

Una pasarela es **un solo acceso a un bus entero** con muchos elementos
direccionables. Va en su propio fichero para que la edición de equipos no la pise.

```yaml
gateways:
  - id: dali-planta1
    driver: lunatone-dali2
    network: { host: 192.168.1.80, port: 80 }
```

Cada carga DALI del bus se da de alta como un equipo normal que **referencia** la
pasarela, así que sale en la UI y publica sus endpoints como cualquier otro equipo.
Borrar una pasarela en uso se rechaza (dejaría cargas huérfanas).

### `macros.yaml` — escenas de sala

Una macro es una **secuencia de comandos sobre varios equipos** que se dispara con
una sola llamada: el botón «encender sala» de un panel no encadena cinco peticiones,
hace una. La escena vive aquí, no duplicada en cada frontend.

```yaml
macros:
  - id: encender-sala
    name: Encender sala
    on_error: continue        # o "abort": cortar en el primer fallo
    steps:
      - { device: proyector, command: power_on }
      - { wait_ms: 3000 }                        # el proyector tarda en arrancar
      - { device: pantalla,  command: down }
      - { device: audio,     command: main_mute_off }
      - { device: luz-sala1, command: dim, params: { value: "128" } }
```

Cada paso es **o un comando** (`device` + `command`, con `params` opcionales) **o una
espera** (`wait_ms`), nunca las dos cosas. `on_error` decide qué pasa si un equipo
falla: `continue` (por defecto) ejecuta el resto de la escena y marca la ejecución
como fallida —que el proyector no conteste no es motivo para dejar la pantalla
subida y el audio en mute—, y `abort` corta ahí.

Se administran desde `/ui/macros` (con botón de ejecutar y estado en vivo) y
recargan en caliente. Las referencias se validan al guardar: una macro no puede
apuntar a un equipo o comando que no existe, y **borrar un equipo que una macro usa
se rechaza**, para que no aparezca un botón roto en mitad de un acto.

**Se ejecutan en segundo plano.** Dispararla responde `202` al instante con el id de
la ejecución (una escena con esperas dura segundos, y el botón que la pulsa no debe
quedarse colgado); el estado se consulta aparte:

```bash
curl -X POST -H "Authorization: Bearer $TOKEN" \
  http://HOST:PUERTO/api/macros/encender-sala/run
# → 202 {"run": {"id": "...", "status": "running"}, "status_url": "/api/macros/encender-sala/status"}

curl -H "Authorization: Bearer $TOKEN" http://HOST:PUERTO/api/macros/encender-sala/status
# → {"run": {"status": "ok", "steps": [ ... paso a paso, con el error de cada uno ... ]}}
```

Disparar una macro que ya está corriendo devuelve `409` con la ejecución en curso,
en vez de solapar dos secuencias sobre los mismos equipos.

### `catalog.yaml` — base de datos de productos

Árbol **tipo → marca → modelo**. Cada modelo fija el driver y unos valores por
defecto (puerto, transporte, comandos) que prerellenan el alta de equipos: el
integrador solo pone la IP. Se administra desde `/ui/catalog` y recarga en caliente.

### Secretos

`network.password` admite `${VAR}`, resuelto **en el último momento** desde el
entorno, al construir el driver. En disco y en memoria vive el literal `"${VAR}"`,
así que **nunca se filtra a `devices.yaml` ni a las copias de seguridad**.

```bash
PROY_PW=micontraseña go run ./cmd/jaso-rc
```

---

## Drivers

| Driver | Transporte | Qué es el valor del comando |
|--------|-----------|-----------------------------|
| `generic-tcp` | TCP / UDP | La cadena cruda a enviar (`"PWR ON\r"`) |
| `generic-serial` | RS-232 | La cadena cruda a enviar |
| `pjlink` | TCP (4352) | Cuerpo PJLink (`POWR 1`); el driver monta el marco y hace la auth MD5 |
| `philips-sicp` | TCP (5000) | Cuerpo SICP en hex (`18 02`); el driver monta marco y checksum XOR |
| `midas-x32` | OSC/UDP (10023) | Dirección OSC + argumentos tipados (`/main/st/mix/fader f:%v`) |
| `lg-signage` | TCP (9761) | Orden y dato en hex: `ka 01`, `kf %v` (0–100) |
| `novastar-vx` | TCP (5200) | `brightness %v`, `mode normal\|freeze\|black`, `input <capa> <conector>`, `preset <n>` |
| `extron-sis` | TCP (23) | SIS: `3*1!` lleva la entrada 3 a la salida 1 |
| `kramer-matriz` | TCP (5000) | `route <entrada> <salida>`, `preset <n>`, `save <n>` (graba el preset) o una orden `#…\r` del Protocolo 3000 |
| `biamp-tesira` | TCP (23) | `fader "Bloque" <canal> <mín> <máx>`, `mute "Bloque" <canal> on\|off`, `preset <n>`, `save <n>` (lo graba) o TTP |
| `qsys-core` | TCP (1710) | `fader "Componente" "gain" <mín> <máx>`, `mute … on\|off`, `set … <valor>` o JSON-RPC |
| `casambi-lithernet` | UDP (10009) | `all`, `group <n>`, `unit <n>` o `scene <n>`, y `level`, `on` u `off` |
| `dali-lunatone` | HTTP (80) | `all`, `group <n>` o `light <n>`, y un verbo de `dali-load`: la línea entera en un equipo |
| `dali-load` | vía pasarela | Verbo DALI: `off`, `max`, `level [n]`, `scene <n>`, `save <n>` (graba la escena) |
| `lunatone-dali2` | HTTP | *(driver de pasarela, no de equipo)* |

En `midas-x32` el hueco `%v` y en `dali-load` el verbo `level` toman el parámetro
`value` de la petición en tiempo de ejecución, para faders y niveles regulables.

Un comando `X_save` graba lo que carga `X`. En una cámara viaja en el campo `hold` del control y va
puesto en el mando; en lo demás, en `save`, y se activa botón a botón en el diseñador.

Añadir un equipo nuevo = escribir un driver que implemente `drivers.Driver`/`Conn`
(ver `internal/drivers/driver.go`) y registrarlo en su `init()`.

---

## API HTTP

Todo equipo dado de alta queda expuesto aquí automáticamente. Cualquier web, panel
táctil u otro software puede llamarla.

| Método | Ruta | Token | Descripción |
|--------|------|-------|-------------|
| GET | `/health` | no | Comprobación de vida |
| GET | `/api/devices` | sí | Lista de equipos configurados |
| GET | `/api/devices/{id}` | sí | Detalle de un equipo |
| GET | `/api/devices/{id}/status` | sí | Estado en vivo (alcanzabilidad, power, input…) |
| POST | `/api/devices/{id}/commands/{cmd}` | sí, no `readonly` | Ejecuta un comando (parámetros en JSON) |
| GET | `/api/devices/{id}/commands/{cmd}` | sí, no `readonly` | Ejecuta un comando (parámetros en query) |
| GET | `/api/serial-ports` | sí | Puertos serie disponibles en la máquina |

Ejecutar un comando admite **GET y POST** a propósito: POST para uso programático,
GET para integraciones simples (un enlace o botón que solo abre una URL).

```bash
TOK=...   # el que imprimió -gen-token

curl -H "Authorization: Bearer $TOK" localhost:8080/api/devices
curl -H "Authorization: Bearer $TOK" -X POST localhost:8080/api/devices/proyector-sala1/commands/power_on

# Paneles que solo saben abrir una URL y no pueden poner cabeceras:
curl "localhost:8080/api/devices/midas/commands/main_fader?value=0.5&token=$TOK"
```

Cada equipo trae también `controls`: los comandos que tienen sentido en un mando, ordenados, con su nombre para una
persona y su tipo (`button`, o `slider` con `min`, `max` y `step`). Fuera quedan las consultas, los restablecer y los que
piden un valor de rango desconocido (`internal/controls`).

El `{cmd}` es el **nombre lógico** configurado (`power_on`, `on`, `dim`…), no el
protocolo interno; el driver lo traduce.

---

## Seguridad

Dos clientes distintos, dos mecanismos que **no se mezclan**:

- **Paneles e integraciones** llaman a `/api` con un **token**. No pueden iniciar
  sesión, así que llevan una credencial fija.
- **Personas** usan `/ui` desde un navegador, con **contraseña y cookie de sesión**.

`/api` **nunca** acepta la cookie de sesión, y no es un descuido. Como un comando se
puede ejecutar por `GET`, si la cookie bastase para autenticar, cualquier página que
visitara un administrador podría apagar un equipo con un simple
`<img src="http://host:8080/api/devices/x/commands/power_off">`: el navegador
adjuntaría la cookie sola. Con token no ocurre, porque una página ajena no lo conoce.
La simetría también se cumple: el token no abre la UI.

**Capas, de fuera hacia dentro:**

1. **Red.** `system.http.allow_cidrs` restringe desde qué redes se aceptan peticiones,
   tanto en la API como en la UI. Un origen fuera de la lista recibe `403` antes de
   llegar a ningún handler. Vacío = sin restricción, y el sistema avisa al arrancar.
   En producción, pon también `listen` en la IP concreta de la LAN, no en `0.0.0.0`.
2. **Token**, para `/api`. Cada panel lleva el suyo, con nombre propio, para poder
   revocar uno sin tocar los demás. En `system.yaml` solo se guarda el **SHA-256**:
   quien lea el fichero no obtiene acceso. Un token `readonly` consulta estado pero no
   ejecuta comandos. El nombre del token queda en el log de auditoría de cada comando.
3. **Sesión**, para `/ui`. Contraseña de administrador guardada como hash **bcrypt**,
   cookie `HttpOnly` + `SameSite=Lax` (que es lo que corta el CSRF de formularios) y
   `Secure` en cuanto haya HTTPS. La sesión caduca a las 12 h por reloj, no por uso.
   Cerrar sesión la invalida **en el servidor**, no solo borra la cookie.
4. **TLS**, para todo. Con `system.http.tls` configurado el binario sirve HTTPS y **no
   abre ningún puerto en claro**: un panel mal configurado falla en vez de mandar su
   token a la vista de cualquiera, que es lo que pasaría con una redirección desde
   HTTP. Mínimo TLS 1.2. El TLS lo termina el propio binario, así que `allow_cidrs` y
   el freno del login siguen viendo la IP real del cliente.

```bash
jaso-rc -gen-token "panel-sala-1"              # imprime el token y el bloque YAML
jaso-rc -gen-password                          # pide la contraseña, imprime su hash
jaso-rc -gen-cert "192.168.1.10,jaso-rc.local" # certificado autofirmado + su huella
```

El token en claro se muestra **una sola vez**; si se pierde, genera otro y sustituye
la entrada. La contraseña se teclea sin eco, para que no quede en el historial del
shell ni en la lista de procesos. La clave TLS se escribe con permisos `0600`, y
`-gen-cert` **se niega a sobrescribir** un par existente: regenerarlo por accidente
obligaría a re-aceptar el certificado en todos los paneles.

### El certificado autofirmado

`-gen-cert` acepta nombres e IPs separados por comas (siempre añade `localhost`,
`127.0.0.1` y `::1`), dura dos años y se marca como CA para que pueda **importarse
como autoridad de confianza** en los equipos de la instalación. Si no lo importas,
el navegador avisará la primera vez y habrá que aceptarlo: compara la huella SHA-256
que imprime el comando con la que muestra el navegador. Es lo normal en una
instalación AV cerrada, donde ninguna CA pública emite para una IP privada.

No se envía `Strict-Transport-Security` a propósito: con un certificado autofirmado,
HSTS impediría aceptar el aviso del navegador y te dejaría fuera de tu propia UI.

### Comportamiento por defecto

Sin tokens configurados la API **rechaza todas las peticiones** (401): se cierra, no se
queda abierta. La UI, en cambio, **queda abierta** si no hay `password_hash`, porque lo
contrario dejaría fuera a quien actualiza el binario antes de fijar la contraseña, sin
forma de entrar a configurarla. Sin `tls`, se sirve en claro. Los tres casos avisan al
arrancar; conviene mirar el log la primera vez.

Los intentos de login fallidos frenan a la IP con espera creciente (1 s, 2 s, 4 s…
hasta un techo de 5 min). Insistir durante el bloqueo lo alarga: no basta con esperar
el mínimo entre intentos.

### Si algún día pones un proxy inverso delante

`allow_cidrs` y el freno por IP leen `RemoteAddr`, que pasaría a ser siempre la del
proxy, y dejarían de filtrar nada. Habría que enseñar a `httpsec` a leer
`X-Forwarded-For` solo de proxies de confianza (el punto de extensión está marcado en
`httpsec.remoteIP`). Terminar el TLS en el propio binario evita ese problema entero.

---

## UI de administración

Servida por el propio binario, en el mismo puerto que la API. Si `system.ui.password_hash`
está configurado, pide contraseña en `/login` y todo `/ui/**` exige sesión; `/static/**`
y `/login` quedan abiertos. Ver [Seguridad](#seguridad).

| Ruta | Qué hace |
|------|----------|
| `/ui/devices` | Lista con estado en vivo, detalle, ejecutar comandos, CRUD |
| `/ui/macros` | Macros (secuencias sobre varios equipos): ejecutar y ver la última ejecución |
| `/ui/gateways` | CRUD de pasarelas DALI |
| `/ui/catalog` | CRUD del catálogo de productos (tipo → marca → modelo) |
| `/ui/endpoints` | Todas las rutas HTTP autogeneradas, con ejemplos de `curl` |
| `/ui/system` | Config del sistema, drivers instalados, copia/restauración/reset |

En el formulario de equipos, el **selector de Driver es el único control que
organiza la pantalla**: cada driver declara su tipo (red / serie / DALI) y el
formulario muestra los campos que correspondan.

### Botones de fila

En las tablas con acciones (`/ui/macros`, `/ui/gateways`) los botones van en una celda
`td.actions`: en una sola línea, alineados a la derecha y todos del mismo alto. La
columna se ajusta a su contenido (`width: 1%`) a propósito — los fragmentos que HTMX
trae después (el estado de la última ejecución, por ejemplo) cambian de ancho, y así ese
ancho lo absorben las columnas de datos en lugar de mover los botones.

Al añadir una tabla nueva, reutiliza `td.actions` y **no pongas `display: flex` en el
propio `<td>`**: lo saca de la tabla y las columnas se solapan.

### Copia de seguridad y reset

Desde `/ui/system`:

- **Descargar copia**: un único YAML con pasarelas + equipos + catálogo (todo lo
  administrable desde la UI). `system.yaml` queda fuera a propósito: describe la
  máquina, no el montaje.
- **Restaurar copia**: se valida la copia **entera antes de aplicar nada**, así que
  una copia corrupta se rechaza sin tocar registro ni ficheros.
- **Reset**: borra equipos y pasarelas; el catálogo de productos se conserva.

---

## Probar sin equipo real

**Equipo TCP genérico** — un `nc` escuchando en el puerto de `devices.yaml`:

```bash
nc -l 9000                       # terminal 1: finge el equipo
go run ./cmd/jaso-rc             # terminal 2
curl -X POST localhost:8080/api/devices/equipo-demo/commands/power_on
# Verás "PWR ON" llegar a la terminal del nc.
```

**Equipo serie** — un par de PTYs con `socat`:

```bash
socat -d -d pty,raw,echo=0 pty,raw,echo=0
# usa uno de los /dev/pts/N que imprime como serial_port
```

**Pasarela DALI** — cualquier handler HTTP que loguee las llamadas sirve como
Lunatone simulada.

---

## Despliegue (systemd)

```bash
sudo ./deploy/install.sh 192.168.1.10,jaso-rc.local
```

Compila, crea el usuario de sistema `jaso-rc`, instala el binario y la unidad,
siembra la configuración y genera el certificado TLS para esa IP y ese nombre.
Después, deja la seguridad configurada y arranca:

```bash
sudo jaso-rc -gen-password           # pega el hash en /etc/jaso-rc/system.yaml
sudo jaso-rc -gen-token "panel-sala-1"
# y ajusta allow_cidrs a la LAN real
sudo systemctl enable --now jaso-rc
journalctl -u jaso-rc -f
```

### Dónde queda cada cosa

| Ruta | Qué hay | Quién escribe |
|------|---------|---------------|
| `/usr/local/bin/jaso-rc` | El binario | la instalación |
| `/etc/jaso-rc/system.yaml` | Escucha, puerto, tokens, contraseña, TLS | tú, a mano |
| `/etc/jaso-rc/tls-{cert,key}.pem` | Certificado y clave (`0600`) | `-gen-cert` |
| `/etc/jaso-rc/env` | Secretos `${VAR}` de los equipos (opcional, `0600`) | tú, a mano |
| `/var/lib/jaso-rc/*.yaml` | Equipos, pasarelas, macros, catálogo | **la UI**, en caliente |

La separación no es capricho: la aplicación **reescribe** `devices.yaml`,
`gateways.yaml`, `macros.yaml` y `catalog.yaml` cada vez que das de alta un equipo desde la web,
mientras que `system.yaml` no lo toca nunca. Por eso la unidad monta el sistema en
solo lectura (`ProtectSystem=strict`) y abre una única excepción, el directorio de
estado. Es la misma línea que ya separa el código: `system.yaml` expande `${VAR}` al
cargar precisamente porque nunca se reescribe.

### Actualizar

Volver a lanzar `install.sh` y reiniciar. Es idempotente: **no pisa** la
configuración, ni los equipos dados de alta, ni el certificado.

```bash
sudo ./deploy/install.sh && sudo systemctl restart jaso-rc
```

El apagado es ordenado, así que las conexiones persistentes a los equipos se cierran
bien antes de reiniciar.

### Detalles que suelen morder

**Puertos serie.** El usuario del servicio va en el grupo `dialout`
(`SupplementaryGroups=dialout`); sin eso, `generic-serial` falla con «permiso
denegado». Y `PrivateDevices=yes` **no** se activa, porque ocultaría `/dev/ttyUSB*`.

**El puerto 443.** Funciona sin ser root gracias a `AmbientCapabilities=CAP_NET_BIND_SERVICE`,
y `CapabilityBoundingSet` impide que el proceso adquiera ninguna otra.

**El reloj.** El certificado tiene `NotBefore` y las sesiones caducan por reloj. Una
máquina sin hora al arrancar rechazaría su propio certificado; por eso la unidad
espera a `time-sync.target` y el instalador avisa si no hay sincronización.

**Usuario fijo, no `DynamicUser`.** La clave TLS es `0600` y tiene dueño; con un UID
distinto en cada arranque dejaría de ser legible al siguiente reinicio.

**`RestrictAddressFamilies` incluye `AF_NETLINK`.** Parece más seguro quitarlo, pero
el runtime de Go lo usa para enumerar interfaces de red y romperlo da errores
difíciles de diagnosticar.

**Desinstalar.** `sudo ./deploy/uninstall.sh` quita servicio y binario y conserva la
configuración; con `--purge` borra también `/etc/jaso-rc` y `/var/lib/jaso-rc`, lo que
obliga a re-aceptar el certificado en todos los paneles.

---

## Estructura del proyecto

```
jaso-rc/
├── cmd/jaso-rc/       # main: arranque, flags, logging, apagado ordenado
├── configs/           # YAML de desarrollo (en producción: /etc y /var/lib)
├── deploy/            # unidad systemd, instalador y plantilla de system.yaml
├── documents/         # documentación de protocolos
└── internal/
    ├── api/           # servidor HTTP JSON y endpoints generados
    ├── backup/        # copia de seguridad: Bundle / Marshal / Parse
    ├── catalog/       # base de datos de productos
    ├── config/        # parseo y validación de YAML
    ├── core/          # Registry + Manager (recarga en caliente, todo-o-nada)
    ├── drivers/       # driver.go (interfaces) + un paquete por driver
    ├── httpsec/       # redes permitidas, token de la API, sesión de la UI y TLS
    └── web/           # UI de administración (plantillas y assets empotrados)
```

---

## Sin comprobar

Los drivers de NovaStar, Extron, Kramer, Tesira, Q-SYS, LG, Casambi y DALI están escritos con el protocolo que publica cada
fabricante y probados contra equipos simulados, no con los de verdad. Antes de usarlos en una sala hay que confirmarlos allí.
