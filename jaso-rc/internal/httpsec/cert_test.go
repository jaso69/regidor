package httpsec

import (
	"crypto/tls"
	"crypto/x509"
	"encoding/pem"
	"net"
	"os"
	"path/filepath"
	"strings"
	"testing"
	"time"
)

// parseCert extrae el certificado del PEM.
func parseCert(t *testing.T, certPEM []byte) *x509.Certificate {
	t.Helper()
	block, _ := pem.Decode(certPEM)
	if block == nil {
		t.Fatal("el PEM no contiene un bloque")
	}
	c, err := x509.ParseCertificate(block.Bytes)
	if err != nil {
		t.Fatalf("parseando el certificado: %v", err)
	}
	return c
}

func TestGenerateSelfSigned(t *testing.T) {
	certPEM, keyPEM, err := GenerateSelfSigned([]string{"192.168.1.10", "jaso-rc.local"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}

	// El par debe encajar: si no, el servidor no arrancaría.
	if _, err := tls.X509KeyPair(certPEM, keyPEM); err != nil {
		t.Fatalf("el certificado y la clave no casan: %v", err)
	}

	c := parseCert(t, certPEM)
	if !c.IsCA || !c.BasicConstraintsValid {
		t.Error("debe poder importarse como autoridad de confianza en los paneles")
	}
	if c.NotAfter.Before(time.Now().Add(300 * 24 * time.Hour)) {
		t.Errorf("caduca demasiado pronto: %v", c.NotAfter)
	}
	if !c.NotBefore.Before(time.Now()) {
		t.Error("NotBefore debe tener margen hacia atrás por si el reloj del cliente va retrasado")
	}

	// Las IPs van en IPAddresses y los nombres en DNSNames: mezclarlos hace que el
	// navegador rechace el certificado al entrar por IP.
	if err := c.VerifyHostname("192.168.1.10"); err != nil {
		t.Errorf("no vale para la IP pedida: %v", err)
	}
	if err := c.VerifyHostname("jaso-rc.local"); err != nil {
		t.Errorf("no vale para el nombre pedido: %v", err)
	}
	if err := c.VerifyHostname("otro.example"); err == nil {
		t.Error("no debería valer para un nombre que no se pidió")
	}
}

// Siempre se puede entrar desde la propia máquina, se pida o no.
func TestGenerateSelfSignedIncluyeLocalhost(t *testing.T) {
	certPEM, _, err := GenerateSelfSigned([]string{"10.0.0.5"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	c := parseCert(t, certPEM)
	for _, h := range []string{"localhost", "127.0.0.1", "::1"} {
		if err := c.VerifyHostname(h); err != nil {
			t.Errorf("debería valer para %s: %v", h, err)
		}
	}
}

func TestGenerateSelfSignedNoRepiteNiSeAtragantaConVacios(t *testing.T) {
	certPEM, _, err := GenerateSelfSigned([]string{"localhost", "", "  ", "127.0.0.1", "localhost"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	c := parseCert(t, certPEM)
	if len(c.DNSNames) != 1 || c.DNSNames[0] != "localhost" {
		t.Errorf("DNSNames = %v, se esperaba solo localhost sin repetir", c.DNSNames)
	}
	if len(c.IPAddresses) != 2 { // 127.0.0.1 y ::1
		t.Errorf("IPAddresses = %v, se esperaban 2 sin repetir", c.IPAddresses)
	}
}

// Dos certificados no pueden compartir número de serie.
func TestGenerateSelfSignedSerieDistinta(t *testing.T) {
	a, _, _ := GenerateSelfSigned([]string{"localhost"})
	b, _, _ := GenerateSelfSigned([]string{"localhost"})
	if parseCert(t, a).SerialNumber.Cmp(parseCert(t, b).SerialNumber) == 0 {
		t.Error("dos certificados no deben compartir número de serie")
	}
}

func TestFingerprint(t *testing.T) {
	certPEM, _, err := GenerateSelfSigned([]string{"localhost"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	fp, err := Fingerprint(certPEM)
	if err != nil {
		t.Fatalf("Fingerprint: %v", err)
	}
	// 32 bytes en hexadecimal, en mayúsculas y separados por ':', como lo muestran
	// los navegadores.
	parts := strings.Split(fp, ":")
	if len(parts) != 32 {
		t.Fatalf("la huella tiene %d bytes, se esperaban 32: %q", len(parts), fp)
	}
	if fp != strings.ToUpper(fp) {
		t.Errorf("la huella debería ir en mayúsculas: %q", fp)
	}
	if _, err := Fingerprint([]byte("esto no es un PEM")); err == nil {
		t.Error("se esperaba error con algo que no es un certificado")
	}
}

func TestWriteCertPair(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "tls-cert.pem")
	keyPath := filepath.Join(dir, "tls-key.pem")

	certPEM, keyPEM, err := GenerateSelfSigned([]string{"localhost"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	if err := WriteCertPair(certPath, keyPath, certPEM, keyPEM); err != nil {
		t.Fatalf("WriteCertPair: %v", err)
	}

	// La clave privada no debe ser legible por nadie más: es lo que permite
	// suplantar al servidor.
	info, err := os.Stat(keyPath)
	if err != nil {
		t.Fatalf("stat: %v", err)
	}
	if perm := info.Mode().Perm(); perm != 0o600 {
		t.Errorf("permisos de la clave = %o, se esperaba 600", perm)
	}

	// Regenerar por accidente obligaría a re-aceptar el certificado en cada panel.
	if err := WriteCertPair(certPath, keyPath, certPEM, keyPEM); err == nil {
		t.Error("no debería sobrescribir un par existente")
	}
}

// Un certificado con solo una de las dos mitades escritas dejaría el sistema sin
// arrancar; comprobamos que la clave no se escribe si el certificado ya existe.
func TestWriteCertPairNoDejaAMedias(t *testing.T) {
	dir := t.TempDir()
	certPath := filepath.Join(dir, "cert.pem")
	keyPath := filepath.Join(dir, "key.pem")
	if err := os.WriteFile(certPath, []byte("previo"), 0o644); err != nil {
		t.Fatal(err)
	}
	if err := WriteCertPair(certPath, keyPath, []byte("c"), []byte("k")); err == nil {
		t.Fatal("se esperaba error: el certificado ya existía")
	}
	if _, err := os.Stat(keyPath); !os.IsNotExist(err) {
		t.Error("no debería haber escrito la clave")
	}
}

// El certificado generado debe servir de verdad un handshake TLS.
func TestCertificadoSirveUnHandshake(t *testing.T) {
	certPEM, keyPEM, err := GenerateSelfSigned([]string{"127.0.0.1"})
	if err != nil {
		t.Fatalf("GenerateSelfSigned: %v", err)
	}
	pair, err := tls.X509KeyPair(certPEM, keyPEM)
	if err != nil {
		t.Fatalf("X509KeyPair: %v", err)
	}

	ln, err := tls.Listen("tcp", "127.0.0.1:0", &tls.Config{
		Certificates: []tls.Certificate{pair},
		MinVersion:   tls.VersionTLS12,
	})
	if err != nil {
		t.Fatalf("Listen: %v", err)
	}
	defer ln.Close()
	go func() {
		if c, err := ln.Accept(); err == nil {
			c.(*tls.Conn).Handshake()
			c.Close()
		}
	}()

	// El cliente valida contra el propio certificado como raíz: es lo que hará un
	// panel donde se haya importado.
	roots := x509.NewCertPool()
	if !roots.AppendCertsFromPEM(certPEM) {
		t.Fatal("no se pudo usar el certificado como raíz")
	}
	_, port, _ := net.SplitHostPort(ln.Addr().String())
	conn, err := tls.Dial("tcp", "127.0.0.1:"+port, &tls.Config{RootCAs: roots, MinVersion: tls.VersionTLS12})
	if err != nil {
		t.Fatalf("el handshake falló validando contra el propio certificado: %v", err)
	}
	defer conn.Close()
	if v := conn.ConnectionState().Version; v < tls.VersionTLS12 {
		t.Errorf("versión de TLS negociada demasiado baja: %x", v)
	}
}
