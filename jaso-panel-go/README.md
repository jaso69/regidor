# jaso-panel-go

El servidor de los paneles de [Regidor](../README.md): el editor, el mando de las tablets y su API. La interfaz sale de
[`frontend-rc/apps/web`](../frontend-rc) y viaja dentro del binario, en `internal/web/dist`.

`frontend-rc/apps/server` es el mismo servidor en TypeScript y sirve de especificación: un cambio en la API se hace en los
dos, con los mismos tests. `tools/paridad.sh` compara sus respuestas.

Para regenerar la interfaz:

```sh
cd ../frontend-rc && npm ci && npm run build -w @jaso-panel/shared
cd apps/web && npx vite build --outDir ../../../jaso-panel-go/internal/web/dist --emptyOutDir
```

## Configuración (mismos nombres que el TS)
| Variable | Por defecto | Qué hace |
|---|---|---|
| `JASO_PANEL_SECRET` | — (**obligatoria**) | 32 bytes en base64; cifra los tokens de jaso-rc en reposo. Sin ella no arranca |
| `JASO_PANEL_HOST` | `127.0.0.1` | Dirección de escucha |
| `JASO_PANEL_PORT` | `8090` | Puerto |
| `JASO_PANEL_DATA_DIR` | `./data` | SQLite, assets y sesiones (se crea con permisos 0700) |
| `JASO_PANEL_SESSION_TTL_HOURS` | `12` | Caducidad absoluta de la sesión del editor |
| `JASO_PANEL_SECURE_COOKIES` | `false` | Marca la cookie como `Secure` (actívalo tras TLS) |
| `JASO_PANEL_POLL_SECONDS` | `5` | Ciclo de sondeo por equipo vigilado. **Suelo: 5 s**, que es el timeout de `status` de jaso-rc |
| `JASO_PANEL_EDITOR` | `true` | `false` deja el aparato en modo solo-runtime: sin interfaz de editor ni rutas de administración |
| `JASO_PANEL_APP` | — | La aplicación de Android que se da a las tablets en `/regidor.apk` (`scripts/apk.sh`). Sin ella no se ofrece |
| `JASO_PANEL_LOG_LEVEL` | `info` | `debug` · `info` · `warn` · `error` |
| `JASO_PANEL_CONTROL_URL` y `JASO_PANEL_CONTROL_TOKEN` | — | El jaso-rc del mismo equipo: se da de alta solo y su interfaz se sirve en `/ui/`, con la sesión del editor. El token, con `admin: true`, y jaso-rc con `ui.integrated: true` |
| `JASO_PANEL_LOCAL_TOKEN` | — | Con él, `POST /api/auth/pase` da un pase de un solo uso para entrar sin contraseña por `/entrar?pase=…` (el icono de Regidor) |

Solo en este servidor, y no en el de referencia en TypeScript: lo de esas tres variables, `GET /api/system` y
`PUT /api/auth/password` (`internal/api/local.go`).

También acepta `-host`, `-port`, `-data-dir`, `-editor` y `-version` como flags; se aplican
sobre el entorno (la semántica sigue viviendo en un solo sitio).

## Compilar y ejecutar

```sh
go build ./...
go test ./...
go vet ./...

# El binario del aparato (lleva la interfaz dentro)
go build -o bin/jaso-panel ./cmd/jaso-panel

# Genera un secreto y arranca
JASO_PANEL_SECRET="$(head -c 32 /dev/urandom | base64)" \
JASO_PANEL_DATA_DIR=./data \
  go run ./cmd/jaso-panel

curl -s localhost:8090/health
```

Para comprobar que este servidor sigue respondiendo **igual** que el TypeScript original
(necesita `frontend-rc` al lado, con sus `node_modules`):

```sh
tools/paridad.sh    # 62 peticiones contra los dos servidores, comparando respuestas
tools/ui.sh         # la interfaz en un navegador de verdad (necesita Firefox)
```

## Despliegue en el aparato

```sh
sudo deploy/install.sh --password 'la-del-editor'
```

`deploy/install.sh` es idempotente: reinstalarlo actualiza el binario y la unidad sin
tocar el secreto ni los datos. La unidad (`deploy/jaso-panel.service`) sigue el mismo
patrón que la de `jaso-rc` (`ProtectSystem=strict`, `StateDirectory`, `UMask=0077`,
usuario de sistema propio, `SystemCallFilter=@system-service`), con las diferencias
explicadas dentro del fichero.
