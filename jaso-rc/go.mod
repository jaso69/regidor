module jaso-rc

go 1.25.0

require (
	go.bug.st/serial v1.7.1
	golang.org/x/crypto v0.54.0
	golang.org/x/term v0.45.0
	gopkg.in/yaml.v3 v3.0.1
)

require (
	golang.org/x/sys v0.47.0 // indirect
	regidor-idioma v0.0.0
)

replace regidor-idioma => ../idioma
