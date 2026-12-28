// Copyright (c) 2026 Smart PSA GmbH
// SPDX-License-Identifier: MIT

package com.smartpsa.arguswacht

internal class AlarmNotice private constructor(
    val critical: Boolean,
    val title: String,
    val body: String,
    val delayMs: Long = 0,
) {
    companion object {
        fun deviceTest(critical: Boolean) = probe(critical, local = true)

        private fun probe(critical: Boolean, local: Boolean) = AlarmNotice(
            critical,
            if (critical) "TEST · Kritischer IT-Alarm" else "TEST · Normale Mitteilung",
            if (local) "Gerätetest. Kein echter Alarm." else "Probe der Zentrale. Kein echter Alarm.",
            if (local) 5_000L else 0L,
        )

        fun network(status: String) = when (status) {
            "test" -> probe(critical = false, local = false)
            "test_critical" -> probe(critical = true, local = false)
            "local" -> AlarmNotice(true, "Kritischer IT-Alarm", "Alarm der Zentrale. Details in ArgusWacht.")
            "local_notice" -> AlarmNotice(false, "IT-Hinweis", "Mitteilung der Zentrale. Details in ArgusWacht.")
            "rejected" -> AlarmNotice(true, "Kritischer IT-Alarm", "GroupAlarm hat den Alarm abgelehnt. Details in der App.")
            "unconfirmed" -> AlarmNotice(true, "Kritischer IT-Alarm", "Annahme durch GroupAlarm unbestätigt. Details in der App.")
            else -> throw IllegalArgumentException()
        }
    }
}
