package httpsec

import (
	"crypto/ecdsa"
	"crypto/elliptic"
	"crypto/rand"
	"crypto/sha256"
	"crypto/x509"
	"crypto/x509/pkix"
	"encoding/hex"
	"encoding/pem"
	"fmt"
	"math/big"
	"net"
	"os"
	"strings"
	"time"
)

// certValidity es lo que dura un certificado recién generado. Dos años: lo bastante
// para no renovar cada temporada, y por debajo del límite de 825 días que algunos
// navegadores aplican a certificados largos.
const certValidity = 2 * 365 * 24 * time.Hour

// GenerateSelfSigned crea un certificado autofirmado y su clave, en PEM, para los
// nombres y direcciones dados. Siempre se añaden localhost, 127.0.0.1 y ::1, que es
// como se prueba la máquina desde ella misma.
//
// El certificado se marca como CA para que pueda **importarse como autoridad de
// confianza** en los equipos de la instalación (es lo que evita el aviso del
// navegador en cada visita). Sin importarlo hay que aceptar el aviso a mano: es lo
// normal en una instalación AV cerrada, donde no hay una CA pública que emita para
// una IP privada.
func GenerateSelfSigned(hosts []string) (certPEM, keyPEM []byte, err error) {
	key, err := ecdsa.GenerateKey(elliptic.P256(), rand.Reader)
	if err != nil {
		return nil, nil, fmt.Errorf("generando la clave: %w", err)
	}

	// El número de serie debe ser imprevisible y único; 128 bits aleatorios sobran.
	serialMax := new(big.Int).Lsh(big.NewInt(1), 128)
	serial, err := rand.Int(rand.Reader, serialMax)
	if err != nil {
		return nil, nil, fmt.Errorf("generando el número de serie: %w", err)
	}

	now := time.Now()
	tmpl := x509.Certificate{
		SerialNumber: serial,
		Subject:      pkix.Name{Organization: []string{"jaso-rc"}, CommonName: "jaso-rc"},
		// Un minuto de margen hacia atrás: si el reloj del cliente va algo
		// retrasado, el certificado no parece emitido en el futuro.
		NotBefore:             now.Add(-time.Minute),
		NotAfter:              now.Add(certValidity),
		KeyUsage:              x509.KeyUsageDigitalSignature | x509.KeyUsageCertSign,
		ExtKeyUsage:           []x509.ExtKeyUsage{x509.ExtKeyUsageServerAuth},
		BasicConstraintsValid: true,
		IsCA:                  true,
	}
	for _, h := range dedupHosts(hosts) {
		if ip := net.ParseIP(h); ip != nil {
			tmpl.IPAddresses = append(tmpl.IPAddresses, ip)
		} else {
			tmpl.DNSNames = append(tmpl.DNSNames, h)
		}
	}

	der, err := x509.CreateCertificate(rand.Reader, &tmpl, &tmpl, &key.PublicKey, key)
	if err != nil {
		return nil, nil, fmt.Errorf("creando el certificado: %w", err)
	}
	keyDER, err := x509.MarshalECPrivateKey(key)
	if err != nil {
		return nil, nil, fmt.Errorf("serializando la clave: %w", err)
	}
	certPEM = pem.EncodeToMemory(&pem.Block{Type: "CERTIFICATE", Bytes: der})
	keyPEM = pem.EncodeToMemory(&pem.Block{Type: "EC PRIVATE KEY", Bytes: keyDER})
	return certPEM, keyPEM, nil
}

// dedupHosts normaliza la lista de nombres y le añade los locales, sin repetir.
func dedupHosts(hosts []string) []string {
	seen := map[string]bool{}
	out := []string{}
	add := func(h string) {
		h = strings.TrimSpace(h)
		if h == "" || seen[h] {
			return
		}
		seen[h] = true
		out = append(out, h)
	}
	for _, h := range hosts {
		add(h)
	}
	for _, h := range []string{"localhost", "127.0.0.1", "::1"} {
		add(h)
	}
	return out
}

// Fingerprint devuelve la huella SHA-256 del certificado en el formato de dos
// dígitos separados por dos puntos que muestran los navegadores, para poder
// comprobar a ojo que se está aceptando el certificado correcto.
func Fingerprint(certPEM []byte) (string, error) {
	block, _ := pem.Decode(certPEM)
	if block == nil || block.Type != "CERTIFICATE" {
		return "", fmt.Errorf("no es un certificado PEM")
	}
	sum := sha256.Sum256(block.Bytes)
	hexs := hex.EncodeToString(sum[:])
	parts := make([]string, 0, len(hexs)/2)
	for i := 0; i < len(hexs); i += 2 {
		parts = append(parts, strings.ToUpper(hexs[i:i+2]))
	}
	return strings.Join(parts, ":"), nil
}

// WriteCertPair escribe el par en disco sin pisar nada. La clave va con permisos
// 0600: es el secreto que permite suplantar al servidor, y en la máquina de
// despliegue el binario no corre necesariamente como el único usuario.
//
// Se niega a sobrescribir: regenerar por accidente el certificado de una instalación
// en marcha obligaría a re-aceptarlo en todos los paneles.
func WriteCertPair(certPath, keyPath string, certPEM, keyPEM []byte) error {
	for _, p := range []string{certPath, keyPath} {
		if _, err := os.Stat(p); err == nil {
			return fmt.Errorf("%s ya existe: bórralo a mano si de verdad quieres regenerarlo", p)
		}
	}
	if err := os.WriteFile(certPath, certPEM, 0o644); err != nil {
		return fmt.Errorf("escribiendo %s: %w", certPath, err)
	}
	if err := os.WriteFile(keyPath, keyPEM, 0o600); err != nil {
		return fmt.Errorf("escribiendo %s: %w", keyPath, err)
	}
	return nil
}
