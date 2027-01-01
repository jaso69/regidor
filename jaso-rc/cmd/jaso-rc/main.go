// Command jaso-rc arranca el sistema de control: carga la configuración,
// instancia los equipos y levanta la API HTTP.
package main

import (
	"context"
	"crypto/rand"
	"crypto/subtle"
	"crypto/tls"
	"encoding/base64"
	"errors"
	"flag"
	"fmt"
	"io"
	"log/slog"
	"net"
	"net/http"
	"os"
	"os/signal"
	"strings"
	"syscall"
	"time"

	"golang.org/x/term"

	"jaso-rc/internal/api"
	"jaso-rc/internal/catalog"
	"jaso-rc/internal/config"
	"jaso-rc/internal/core"
	"jaso-rc/internal/httpsec"
	"jaso-rc/internal/web"

	"regidor-idioma"

	// Registro de drivers disponibles (import por efecto init()).
	_ "jaso-rc/internal/drivers/camaras" // cámaras Canon (XC) y AVer (VISCA sobre IP)
	_ "jaso-rc/internal/drivers/casambi"
	_ "jaso-rc/internal/drivers/daliluces"
	_ "jaso-rc/internal/drivers/extron"
	_ "jaso-rc/internal/drivers/genericserial" // equipos por RS-232 (serie)
	_ "jaso-rc/internal/drivers/generictcp"
	_ "jaso-rc/internal/drivers/kramer"
	_ "jaso-rc/internal/drivers/lgsignage"
	_ "jaso-rc/internal/drivers/lunatone" // driver de pasarela DALI (Lunatone)
	_ "jaso-rc/internal/drivers/midasx32" // mesas de audio Midas M32 / Behringer X32 (OSC/UDP)
	_ "jaso-rc/internal/drivers/novastar"
	_ "jaso-rc/internal/drivers/philipssicp"
	_ "jaso-rc/internal/drivers/pjlink"
	_ "jaso-rc/internal/drivers/qsys"
	_ "jaso-rc/internal/drivers/samsungmdc" // displays profesionales Samsung (MDC)
	_ "jaso-rc/internal/drivers/tesira"
)

func main() {
	systemPath := flag.String("system", "configs/system.yaml", "ruta a system.yaml")
	devicesPath := flag.String("devices", "configs/devices.yaml", "ruta a devices.yaml")
	catalogPath := flag.String("catalog", "configs/catalog.yaml", "ruta a catalog.yaml (base de datos de productos)")
	catalogBase := flag.String("catalog-base", "", "ruta al catálogo que trae el programa: si no se ha cambiado, no va en las copias")
	gatewaysPath := flag.String("gateways", "configs/gateways.yaml", "ruta a gateways.yaml (pasarelas compartidas, p. ej. DALI)")
	macrosPath := flag.String("macros", "configs/macros.yaml", "ruta a macros.yaml (secuencias de comandos sobre varios equipos)")
	genToken := flag.String("gen-token", "", "genera un token de API con el nombre dado, imprime el bloque para system.yaml y sale")
	genPassword := flag.Bool("gen-password", false, "pide una contraseña de administrador, imprime su hash para system.yaml y sale")
	genCert := flag.String("gen-cert", "", "genera un certificado TLS autofirmado para los nombres/IPs dados (separados por comas) y sale")
	certOut := flag.String("cert-out", "configs/tls-cert.pem", "dónde escribir el certificado de -gen-cert")
	keyOut := flag.String("key-out", "configs/tls-key.pem", "dónde escribir la clave de -gen-cert")
	flag.VisitAll(func(f *flag.Flag) { f.Usage = idioma.Sistema(f.Usage) })
	flag.Parse()

	if *genToken != "" {
		if err := printNewToken(*genToken); err != nil {
			fmt.Fprintln(os.Stderr, idioma.Sistema("generando token:"), err)
			os.Exit(1)
		}
		return
	}
	if *genPassword {
		if err := printNewPassword(); err != nil {
			fmt.Fprintln(os.Stderr, idioma.Sistema("generando contraseña:"), err)
			os.Exit(1)
		}
		return
	}
	if *genCert != "" {
		if err := printNewCert(*genCert, *certOut, *keyOut); err != nil {
			fmt.Fprintln(os.Stderr, idioma.Sistema("generando certificado:"), err)
			os.Exit(1)
		}
		return
	}

	log := slog.New(slog.NewTextHandler(os.Stderr, nil))

	if err := run(*systemPath, *devicesPath, *catalogPath, *catalogBase, *gatewaysPath, *macrosPath, log); err != nil {
		log.Error("arranque fallido", "error", err)
		os.Exit(1)
	}
}

func run(systemPath, devicesPath, catalogPath, catalogBase, gatewaysPath, macrosPath string, log *slog.Logger) error {
	sysCfg, err := config.LoadSystem(systemPath)
	if err != nil {
		return err
	}
	// Aplica el nivel de log configurado (system.log_level). Hasta aquí el logger
	// de arranque va a nivel Info; a partir de ahora respeta la configuración.
	log = slog.New(slog.NewTextHandler(os.Stderr, &slog.HandlerOptions{Level: sysCfg.SlogLevel()}))
	devCfgs, err := config.LoadDevices(devicesPath)
	if err != nil {
		return err
	}
	gwCfgs, err := config.LoadGateways(gatewaysPath)
	if err != nil {
		return err
	}
	macroCfgs, err := config.LoadMacros(macrosPath)
	if err != nil {
		return err
	}
	cat, err := catalog.Load(catalogPath)
	if err != nil {
		return err
	}

	paths := core.Paths{Devices: devicesPath, Gateways: gatewaysPath, Macros: macrosPath}
	mgr, err := core.NewManager(context.Background(), paths, gwCfgs, devCfgs, macroCfgs)
	if err != nil {
		return err
	}
	defer mgr.Close()
	// El ejecutor de macros es único y compartido: la API y la UI disparan las
	// mismas escenas y ven el mismo estado de ejecución.
	runner := core.NewRunner(mgr, log)

	// Controles de acceso. Las redes permitidas y los tokens ya vienen validados
	// por config.ValidateSystem; aquí solo se traducen a su forma ejecutable.
	nets, err := httpsec.ParseCIDRs(sysCfg.HTTP.AllowCIDRs)
	if err != nil {
		return err
	}
	tokens := make([]httpsec.Token, 0, len(sysCfg.API.Tokens))
	for _, t := range sysCfg.API.Tokens {
		tokens = append(tokens, httpsec.Token{Name: t.Name, SHA256: t.SHA256, ReadOnly: t.ReadOnly, Admin: t.Admin})
	}
	auth, err := httpsec.NewAuthenticator(tokens, log)
	if err != nil {
		return err
	}
	if len(nets) == 0 && !loopback(sysCfg.HTTP.Listen) {
		log.Warn("system.http.allow_cidrs está vacío: se aceptan peticiones desde cualquier equipo que alcance el puerto")
	}
	if len(tokens) == 0 {
		log.Warn("system.api.tokens está vacío: la API rechazará todas las peticiones (genera uno con: jaso-rc -gen-token NOMBRE)")
	}
	uiAuth, err := httpsec.NewUIAuth(sysCfg.UI.PasswordHash, sysCfg.UI.SessionDuration(), log)
	if err != nil {
		return err
	}
	if !uiAuth.Enabled() && !sysCfg.UI.Integrated {
		log.Warn("system.ui.password_hash está vacío: la UI no pide contraseña (genérala con: jaso-rc -gen-password)")
	}

	// Router compartido: API bajo /api, sonda de salud en /health, UI de
	// administración bajo / y /ui.
	//
	// Cada mitad se monta en su propio mux envuelto en su control de acceso, de
	// forma que ninguna ruta pueda quedarse desprotegida por descuido: /api exige
	// token, /ui exige sesión. Nunca al revés (ver el comentario de httpsec).
	apiSrv := api.New(mgr, runner, log)
	apiMux := http.NewServeMux()
	apiSrv.Routes(apiMux)

	webSrv, err := web.New(mgr, runner, cat, sysCfg, uiAuth, log)
	if err != nil {
		return err
	}
	if catalogBase != "" {
		base, err := catalog.Load(catalogBase)
		if err != nil {
			return err
		}
		webSrv.WithBaseCatalog(base)
	}
	uiMux := http.NewServeMux()
	webSrv.Routes(uiMux)

	mux := http.NewServeMux()
	apiSrv.Public(mux)
	webSrv.Public(mux)
	mux.Handle("/api/", auth.Require(apiMux))
	if sysCfg.UI.Integrated {
		mux.Handle("/ui/", auth.RequireAdmin(uiMux))
	} else {
		mux.Handle("/ui/", uiAuth.Require(uiMux))
	}

	tlsCfg := sysCfg.HTTP.TLS
	if tlsCfg.Enabled() {
		// Fallo rápido y con un mensaje claro: si el par no se puede leer, más vale
		// no arrancar que arrancar sin cifrar.
		if err := readable(tlsCfg.CertFile, tlsCfg.KeyFile); err != nil {
			return err
		}
	} else if !loopback(sysCfg.HTTP.Listen) {
		log.Warn("system.http.tls no está configurado: el tráfico viaja en claro, incluidos los tokens y la cookie de sesión (genera un certificado con: jaso-rc -gen-cert)")
	}

	addr := sysCfg.HTTP.Listen + ":" + itoa(sysCfg.HTTP.Port)
	httpSrv := &http.Server{
		Addr: addr,
		// El log va por fuera de la lista blanca para que un origen rechazado deje
		// también su línea "http ... status=403": la traza de auditoría debe ver
		// los intentos, no solo los aciertos.
		Handler:           logRequests(log, httpsec.RestrictIPs(nets, log, idioma.Con(mux))),
		ReadHeaderTimeout: 5 * time.Second,
		// TLS 1.2 es el mínimo: por debajo solo hay suites que ya no se consideran
		// seguras. El resto de la configuración (curvas, suites, preferencia de
		// 1.3) la elige Go, que la mantiene al día mejor que nosotros.
		TLSConfig: &tls.Config{MinVersion: tls.VersionTLS12},
	}

	// Arranque en segundo plano para poder gestionar el apagado ordenado.
	errCh := make(chan error, 1)
	go func() {
		scheme := "http"
		if tlsCfg.Enabled() {
			scheme = "https"
		}
		log.Info("escuchando", "addr", addr, "scheme", scheme,
			"equipos", len(devCfgs), "pasarelas", len(gwCfgs), "macros", len(macroCfgs))

		// Con TLS no se abre ningún puerto en claro: o va todo cifrado, o nada. Un
		// panel mal configurado que hable HTTP fallará en vez de mandar su token a
		// la vista de cualquiera, que es lo que haría con una redirección.
		var err error
		if tlsCfg.Enabled() {
			err = httpSrv.ListenAndServeTLS(tlsCfg.CertFile, tlsCfg.KeyFile)
		} else {
			err = httpSrv.ListenAndServe()
		}
		if err != nil && err != http.ErrServerClosed {
			errCh <- err
		}
	}()

	// Espera señal de apagado o fallo del servidor.
	stop := make(chan os.Signal, 1)
	signal.Notify(stop, os.Interrupt, syscall.SIGTERM)
	select {
	case err := <-errCh:
		return err
	case <-stop:
		log.Info("apagando...")
		ctx, cancel := context.WithTimeout(context.Background(), 5*time.Second)
		defer cancel()
		return httpSrv.Shutdown(ctx)
	}
}

// loopback indica si solo se escucha dentro de la propia máquina: ahí no hay red que cifrar.
func loopback(listen string) bool {
	ip := net.ParseIP(listen)
	return listen == "localhost" || (ip != nil && ip.IsLoopback())
}

// statusRecorder envuelve un ResponseWriter para capturar el código de estado
// (necesario porque http.ResponseWriter no lo expone tras escribirlo).
type statusRecorder struct {
	http.ResponseWriter
	status int
}

func (r *statusRecorder) WriteHeader(code int) {
	r.status = code
	r.ResponseWriter.WriteHeader(code)
}

// logRequests registra cada petición HTTP (método, ruta, estado, duración) a
// nivel Info: traza de auditoría de la API y la UI. El nivel de detalle lo fija
// system.log_level.
func logRequests(log *slog.Logger, next http.Handler) http.Handler {
	return http.HandlerFunc(func(w http.ResponseWriter, r *http.Request) {
		start := time.Now()
		rec := &statusRecorder{ResponseWriter: w, status: http.StatusOK}
		next.ServeHTTP(rec, r)
		log.Info("http",
			"method", r.Method,
			"path", r.URL.Path,
			"status", rec.status,
			"dur_ms", time.Since(start).Milliseconds(),
			"remote", r.RemoteAddr,
		)
	})
}

// printNewToken genera un token de API aleatorio y lo imprime junto al bloque
// YAML que hay que pegar en system.yaml. El token en claro se muestra una sola
// vez, aquí: en la configuración solo queda su SHA-256, así que no hay forma de
// recuperarlo después. Si se pierde, se genera otro y se sustituye la entrada.
func printNewToken(name string) error {
	buf := make([]byte, 32)
	if _, err := rand.Read(buf); err != nil {
		return err
	}
	tok := base64.RawURLEncoding.EncodeToString(buf)
	fmt.Printf(idioma.Sistema("Token para %q (cópialo ahora, no se puede recuperar):\n\n  %s\n\n"), name, tok)
	fmt.Print(idioma.Sistema("Añádelo a system.yaml bajo system.api.tokens:\n\n"))
	fmt.Printf("  - name: %q\n    sha256: %q\n", name, httpsec.Sum(tok))
	fmt.Print(idioma.Sistema("    # readonly: true   # descomenta si solo debe consultar, no ejecutar comandos\n\n"))
	fmt.Print(idioma.Sistema("Uso desde un cliente:\n"))
	fmt.Printf(idioma.Sistema("  curl -H 'Authorization: Bearer %s' http://HOST:PUERTO/api/devices\n"), tok)
	fmt.Printf(idioma.Sistema("  o, en paneles que solo abren una URL:  http://HOST:PUERTO/api/devices?token=%s\n"), tok)
	return nil
}

// readable comprueba que los ficheros existan y se puedan leer.
func readable(paths ...string) error {
	for _, p := range paths {
		f, err := os.Open(p)
		if err != nil {
			return fmt.Errorf("system.http.tls: %w", err)
		}
		f.Close()
	}
	return nil
}

// printNewCert genera un par certificado/clave autofirmado para los nombres e IPs
// dados (separados por comas) y lo escribe en disco. Imprime la huella para poder
// comprobarla en el navegador al aceptar el aviso.
func printNewCert(hosts, certPath, keyPath string) error {
	list := strings.Split(hosts, ",")
	certPEM, keyPEM, err := httpsec.GenerateSelfSigned(list)
	if err != nil {
		return err
	}
	if err := httpsec.WriteCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		return err
	}
	fp, err := httpsec.Fingerprint(certPEM)
	if err != nil {
		return err
	}
	fmt.Printf(idioma.Sistema("Certificado autofirmado escrito:\n\n  %s\n  %s  (permisos 0600)\n\n"), certPath, keyPath)
	fmt.Printf(idioma.Sistema("Huella SHA-256 (compárala en el navegador al aceptar el aviso):\n\n  %s\n\n"), fp)
	fmt.Print(idioma.Sistema("Añade esto a system.yaml bajo system.http:\n\n"))
	fmt.Printf("    tls:\n      cert_file: %q\n      key_file: %q\n\n", certPath, keyPath)
	fmt.Print(idioma.Sistema("A partir de ahí el binario sirve HTTPS y no abre ningún puerto en claro:\n"))
	fmt.Print(idioma.Sistema("actualiza los paneles y los enlaces a https://\n"))
	return nil
}

// printNewPassword pide la contraseña de administrador dos veces y escribe su hash
// bcrypt. Se lee de la terminal sin eco, en vez de recibirla por argumento, para que
// no quede en el historial del shell ni en la lista de procesos.
func printNewPassword() error {
	fd := int(os.Stdin.Fd())

	// Sin terminal se lee de la entrada estándar, como hace el CLI del panel: así un
	// instalador desatendido (la imagen del aparato, por ejemplo) puede fijar la
	// contraseña sin nadie delante. Con terminal se pide dos veces, que es lo que
	// evita quedarse con una errata.
	var pw string
	if term.IsTerminal(fd) {
		fmt.Fprint(os.Stderr, idioma.Sistema("Contraseña de administrador: "))
		primera, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		fmt.Fprint(os.Stderr, idioma.Sistema("Repítela: "))
		segunda, err := term.ReadPassword(fd)
		fmt.Fprintln(os.Stderr)
		if err != nil {
			return err
		}
		if subtle.ConstantTimeCompare(primera, segunda) != 1 {
			return errors.New(idioma.Sistema("las contraseñas no coinciden"))
		}
		pw = string(primera)
	} else {
		crudo, err := io.ReadAll(io.LimitReader(os.Stdin, 4096))
		if err != nil {
			return fmt.Errorf("no se pudo leer la contraseña de la entrada estándar: %w", err)
		}
		pw = strings.TrimRight(string(crudo), "\r\n")
	}

	if len(pw) < 8 {
		return errors.New(idioma.Sistema("usa al menos 8 caracteres"))
	}

	hash, err := httpsec.HashPassword(pw)
	if err != nil {
		return err
	}
	fmt.Print(idioma.Sistema("\nAñade esto a system.yaml bajo system.ui:\n\n"))
	fmt.Printf("  ui:\n    password_hash: %q\n", hash)
	fmt.Print(idioma.Sistema("    # session_ttl: \"12h\"   # opcional; lo que dura la sesión desde el login\n"))
	return nil
}

// itoa evita importar strconv solo para esto.
func itoa(n int) string {
	if n == 0 {
		return "0"
	}
	var b [20]byte
	i := len(b)
	for n > 0 {
		i--
		b[i] = byte('0' + n%10)
		n /= 10
	}
	return string(b[i:])
}
