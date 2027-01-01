// Comando jaso-panel: servidor del panel (editor + runtime) del aparato AV.
//
// Espejo de `apps/server/src/main.ts`. En el aparato conviven dos binarios Go:
// jaso-rc (control de equipos) y jaso-panel (paneles de las tablets). Ninguno
// necesita Node en ejecución: la UI React se sirve ya construida.
package main

import (
	"context"
	"crypto/rand"
	"encoding/base64"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"os"
	"os/signal"
	"strconv"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"jaso-panel/internal/api"
	"jaso-panel/internal/assets"
	"jaso-panel/internal/auth"
	"jaso-panel/internal/commands"
	"jaso-panel/internal/config"
	"jaso-panel/internal/layout"
	"jaso-panel/internal/layouts"
	"jaso-panel/internal/panels"
	"jaso-panel/internal/server"
	"jaso-panel/internal/servers"
	"jaso-panel/internal/status"
	"jaso-panel/internal/store"
	"jaso-panel/internal/web"

	"regidor-idioma"
)

// minPasswordLen es una dureza deliberada respecto al original: un aparato que se
// vende no puede quedarse con la contraseña «1» en el editor.
const minPasswordLen = 8

func main() {
	if err := run(); err != nil {
		fmt.Fprintf(os.Stderr, "jaso-panel: %v\n", err)
		os.Exit(1)
	}
}

func run() error {
	mostrarVersion := flag.Bool("version", false, "muestra la versión y sale")
	genSecreto := flag.Bool("gen-secret", false,
		"genera una clave nueva para JASO_PANEL_SECRET y sale")
	genPassword := flag.Bool("gen-password", false,
		"guarda la contraseña del editor y sale")
	host := flag.String("host", "", "dirección de escucha (env: JASO_PANEL_HOST)")
	puerto := flag.Int("port", 0, "puerto de escucha (env: JASO_PANEL_PORT)")
	dirDatos := flag.String("data-dir", "", "directorio de datos (env: JASO_PANEL_DATA_DIR)")
	editor := flag.Bool("editor", true,
		"sirve el editor y su API; -editor=false deja solo el runtime (env: JASO_PANEL_EDITOR)")
	flag.VisitAll(func(f *flag.Flag) { f.Usage = idioma.Sistema(f.Usage) })
	flag.Parse()

	if *mostrarVersion {
		fmt.Printf("jaso-panel %s\n", server.Version)
		return nil
	}

	// `-gen-secret` va ANTES de cargar la configuración a propósito: Load exige el
	// propio secreto que venimos a generar.
	if *genSecreto {
		return generarSecreto()
	}

	// Los flags se aplican SOBRE el entorno y se carga la configuración una sola
	// vez: así `config.Load` sigue siendo el único sitio donde vive la semántica y
	// los valores por defecto, en vez de tener dos caminos que se desincronicen.
	editorPuesto := false
	flag.Visit(func(f *flag.Flag) {
		if f.Name == "editor" {
			editorPuesto = true
		}
	})
	aplicarFlags(*host, *puerto, *dirDatos, *editor, editorPuesto)

	cfg, err := config.FromOS()
	if err != nil {
		return err
	}
	log := nuevoLogger(config.LogLevel(os.Getenv))

	almacen, err := store.Open(cfg.DBPath)
	if err != nil {
		return err
	}
	defer func() { _ = almacen.Close() }()

	if *genPassword {
		return asignarPassword(almacen, log)
	}

	if _, hay, err := almacen.Setting(store.AdminPasswordHash); err != nil {
		return err
	} else if !hay && cfg.LocalToken == "" {
		log.Warn("sin contraseña de administrador: el editor no aceptará ningún login")
		log.Warn("configúrala con: jaso-panel -gen-password")
	}

	ctx, parar := signal.NotifyContext(context.Background(), os.Interrupt, syscall.SIGTERM)
	defer parar()

	// Todas las piezas del panel, montadas aquí y compartidas por la API.
	servidores := servers.NewRepo(almacen.DB(), cfg.Secret)
	if cfg.ControlURL != nil {
		if err := servidores.AsegurarPropio(cfg.ControlURL.String(), cfg.ControlToken, time.Now().UnixMilli()); err != nil {
			return err
		}
	}
	registro := servers.NewRegistry(servidores)
	motor := status.NewEngine(status.NewRegistrySource(registro), status.Options{
		Interval: cfg.StatusPollInterval,
	})
	// Lo que se ve en las tablets cambia en cuanto se manda algo, no en el siguiente ciclo.
	cerrojo := commands.NewDeviceLock()
	cerrojo.OnBusyChange(func(ref layout.Ref, ocupado bool) {
		if !ocupado {
			motor.Refresh(status.Ref{ServerID: ref.ServerID, DeviceID: ref.DeviceID})
		}
	})
	repositorioLayouts := layouts.NewRepo(almacen)

	repositorioAssets, err := assets.NewRepo(almacen, cfg.DataDir)
	if err != nil {
		return err
	}

	app := api.Nuevo(api.Deps{
		Config:   cfg,
		Store:    almacen,
		Servers:  servidores,
		Registry: registro,
		Layouts:  repositorioLayouts,
		Panels:   panels.NewRepo(almacen),
		Assets:   repositorioAssets,
		Lock:     cerrojo,
		Status:   motor,
		Log:      log,
	})
	defer app.Cerrar()

	// La interfaz va DENTRO del binario. Si el build embebido estuviera incompleto,
	// esto falla al arrancar y no en la tablet del cliente, donde nadie mira los logs.
	interfaz, err := web.Nuevo(cfg.SinEditor)
	if err != nil {
		return err
	}
	log.Info("interfaz embebida lista", "ficheros", len(interfaz.Ficheros()), "editor", !cfg.SinEditor)
	if cfg.SinEditor {
		log.Info("editor apagado: solo se sirve el runtime de las tablets y su API")
	}

	return server.NuevoConHandler(cfg, log, server.Componer(app.Handler(), interfaz)).Run(ctx)
}

// generarSecreto imprime una clave nueva (32 bytes en base64) para
// JASO_PANEL_SECRET. No escribe nada: el primer arranque del aparato decide dónde
// guardarla.
func generarSecreto() error {
	crudo := make([]byte, 32)
	if _, err := rand.Read(crudo); err != nil {
		return fmt.Errorf("no se pudo generar el secreto: %w", err)
	}
	fmt.Println(base64.StdEncoding.EncodeToString(crudo))
	fmt.Fprintln(os.Stderr, "Guárdala en JASO_PANEL_SECRET (p. ej. /etc/jaso-panel/env, 0600).")
	fmt.Fprintln(os.Stderr, "No la cambies después: los tokens de jaso-rc ya guardados dejarían de descifrarse.")
	return nil
}

// asignarPassword guarda el hash de la contraseña del editor.
//
// Tres caminos, como el original: `JASO_PANEL_ADMIN_PASSWORD` para el primer arranque
// automático del aparato, la entrada estándar cuando no hay terminal (un instalador que
// hace `printf '%s' "$clave" | jaso-panel -gen-password`) y el teclado sin eco cuando sí
// lo hay, para que no quede en el historial ni en la lista de procesos.
func asignarPassword(almacen *store.Store, log *slog.Logger) error {
	password := os.Getenv("JASO_PANEL_ADMIN_PASSWORD")
	if password == "" {
		if !term.IsTerminal(int(os.Stdin.Fd())) {
			crudo, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
			if err != nil {
				return fmt.Errorf("no se pudo leer la contraseña de la entrada estándar: %w", err)
			}
			password = strings.TrimRight(string(crudo), "\r\n")
		} else {
			fmt.Fprint(os.Stderr, idioma.Sistema("Contraseña del editor: "))
			crudo, err := term.ReadPassword(int(os.Stdin.Fd()))
			fmt.Fprintln(os.Stderr)
			if err != nil {
				return fmt.Errorf("no se pudo leer la contraseña: %w", err)
			}
			password = string(crudo)
		}
	}

	if len([]rune(password)) < minPasswordLen {
		return fmt.Errorf("la contraseña debe tener al menos %d caracteres", minPasswordLen)
	}
	hash, err := auth.HashPassword(password)
	if err != nil {
		return err
	}
	if err := almacen.SetSetting(store.AdminPasswordHash, hash); err != nil {
		return err
	}
	log.Info("contraseña del editor guardada")
	return nil
}

func aplicarFlags(host string, puerto int, dirDatos string, editor bool, editorPuesto bool) {
	if host != "" {
		_ = os.Setenv("JASO_PANEL_HOST", host)
	}
	if puerto != 0 {
		_ = os.Setenv("JASO_PANEL_PORT", strconv.Itoa(puerto))
	}
	if dirDatos != "" {
		_ = os.Setenv("JASO_PANEL_DATA_DIR", dirDatos)
	}
	// Solo si se escribió el flag: `-editor` tiene valor por defecto (`true`), y
	// aplicarlo siempre pisaría un `JASO_PANEL_EDITOR=false` del fichero de entorno.
	if editorPuesto {
		_ = os.Setenv("JASO_PANEL_EDITOR", strconv.FormatBool(editor))
	}
}

// nuevoLogger traduce el nivel del entorno a slog. Un nivel desconocido no debe
// impedir arrancar: se cae a info.
func nuevoLogger(nivel string) *slog.Logger {
	var lvl slog.Level
	switch nivel {
	case "debug":
		lvl = slog.LevelDebug
	case "warn", "warning":
		lvl = slog.LevelWarn
	case "error":
		lvl = slog.LevelError
	default:
		lvl = slog.LevelInfo
	}
	return slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: lvl}))
}
