#!/usr/bin/env bash
# Los paquetes de una versión: el .deb (StudioAV-OS y Ubuntu) y el .rpm (Fedora), con la aplicación de las tablets dentro. Siempre salen juntos.
set -euo pipefail
cd "$(dirname "$0")"
./deb.sh
./rpm.sh
