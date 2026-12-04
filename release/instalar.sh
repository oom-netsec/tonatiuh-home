#!/bin/sh
# Instala Tonatiuh en este equipo desde el paquete donde está este guion. Primero dice el plan y pide confirmación.
# Uso: sudo ./instalar.sh [--plan] [--si] [más opciones: ./tonatiuh instalar --ayuda]
exec sh "$(dirname "$0")/tonatiuh" instalar "$@"
