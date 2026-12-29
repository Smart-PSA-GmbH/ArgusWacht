// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package spectrum

import (
	"runtime"

	"feuerwache.local/monitor/internal/meshstick"
)

func scanHint(fault meshstick.Fault) string {
	return receiverHint(fault, runtime.GOOS)
}

func receiverHint(fault meshstick.Fault, platform string) string {
	if platform == "windows" && (fault == meshstick.DriverMissing || fault == meshstick.Unsupported) {
		return "Für 1a86:5512 ist ein registrierter WinUSB-Treiber oder eine bestehende libusb-Systeminstallation mit kompatiblem Treiber erforderlich. ArgusWacht ändert keine Treiber."
	}
	const setup = " Bei einer Linux-Dienstinstallation einmalig ./install.sh --enable-meshstick ausführen."
	switch fault {
	case meshstick.BusHidden:
		const hidden = "Der USB-Bus ist für ArgusWacht nicht sichtbar."
		if platform == "linux" {
			return hidden + setup
		}
		return hidden
	case meshstick.AccessDenied:
		if platform == "linux" {
			return "USB-Zugriff verweigert." + setup
		}
		return "USB-Zugriff verweigert. Zugriffsrechte für den Empfänger prüfen."
	case meshstick.PortBusy:
		return "USB-Anschluss belegt. Prüfen, ob ein anderes Programm den Empfänger verwendet."
	case meshstick.Disconnected:
		return "Empfänger getrennt. USB-Verbindung und gewählten Anschluss prüfen."
	case meshstick.Timeout:
		return "Zeitüberschreitung bei der Messung. USB-Verbindung und Stromversorgung prüfen."
	case meshstick.RadioFault:
		return "Der Funkchip antwortet nicht wie erwartet. Empfänger und Kompatibilität mit dem SX1262 prüfen."
	case meshstick.DriverMissing:
		return "libusb 1.0 fehlt oder ist inkompatibel. Installation prüfen und ArgusWacht anschließend neu starten."
	case meshstick.Unsupported:
		return "USB-Empfang wird von dieser Programmversion oder dem Treiber nicht unterstützt."
	default:
		return "Messung unterbrochen. Zugriff, Funkchip und Belegung durch andere Programme prüfen."
	}
}
