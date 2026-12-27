import { useMemo } from 'react'
import { createI18n, type I18n as BaseI18n, type Lang } from '@mqtt-home/ui/i18n'

// German and English, one tap apart; the choice is stored per browser under
// "home.lang". Without a stored choice the browser's language decides. Only
// the UI chrome is translated: programme and phase names are shown as the
// Miele cloud delivers them.
export { LANGS, LangSwitch, resolveText, type Lang, type Text } from '@mqtt-home/ui/i18n'

const dict = {
  de: {
    title: 'Miele',
    'conn.live': 'live',
    'conn.connecting': 'Verbindung wird aufgebaut …',
    'conn.error': 'Verbindung unterbrochen',
    'conn.closed': 'Verbindung vom Server beendet',
    'conn.parse': 'Antwort des Servers unlesbar',
    'conn.reconnect': 'Neu verbinden',
    waiting: 'Warte auf den Status …',
    'devices.none': 'Die Miele-Cloud hat noch keine Geräte gemeldet.',
    'login.title': 'Anmeldung bei Miele nötig',
    'login.body': 'Die Bridge hat keinen gültigen Zugang zur Miele-Cloud. Melde dich einmal bei Miele an. Nach dem Passwort folgt dort eine weitere Seite: Geräte auswählen und den Zugriff bestätigen – erst dann geht es hierher zurück. Danach erneuert die Bridge den Zugang selbst.',
    'login.button': 'Bei Miele anmelden',
    'expiring.title': 'Anmeldung bei Miele läuft ab',
    'expiring.body': 'Der Zugang zur Miele-Cloud endet an diesem Tag und lässt sich nicht automatisch verlängern. Melde dich vorher neu an, bis dahin läuft die Bridge normal weiter. Wähle dabei wieder die Geräte aus und bestätige den Zugriff.',
    'expiring.date': 'Gültig bis',
    'login.ok': 'Anmeldung erfolgreich. Die Geräte erscheinen gleich.',
    'login.failed': 'Die Anmeldung hat nicht geklappt. Details stehen im Log der Bridge.',
    'login.expired': 'Die Anmeldung ist abgelaufen oder wurde schon verwendet. Bitte noch einmal starten.',
    'login.unavailable': 'Der Anmeldeserver von Miele antwortet gerade nicht. Die Anmeldung konnte nicht abgeschlossen werden – bitte später noch einmal versuchen.',
    'unavailable.title': 'Miele ist gerade nicht erreichbar',
    'unavailable.body': 'Der Anmeldeserver von Miele antwortet nicht, deshalb kann die Bridge ihren Zugang nicht erneuern. Das liegt an Miele, eine neue Anmeldung hilft nicht. Die Bridge versucht es alle fünf Minuten erneut und verbindet sich von selbst wieder.',
    'cloud.title': 'Miele-Cloud',
    'cloud.connected': 'Verbunden',
    'cloud.degraded': 'Eingeschränkt',
    'cloud.disconnected': 'Getrennt',
    'cloud.unknown': 'Unbekannt',
    'cloud.degraded.hint': 'Die Live-Verbindung ist gestört, die Daten kommen per Abfrage.',
    'cloud.disconnected.hint': 'Keine Verbindung zur Miele-Cloud, die Werte sind veraltet.',
    'cloud.mode': 'Modus',
    'cloud.mode.sse': 'Live (SSE)',
    'cloud.mode.polling': 'Abfrage',
    'cloud.devices': 'Geräte',
    'cloud.updated': 'Letzte Meldung',
    'cloud.version': 'Version',
    'dev.remaining': 'Restzeit',
    'dev.done': 'Fertig um',
    'dev.elapsed': 'Läuft seit',
    'dev.program': 'Programm',
    'dev.phase': 'Phase',
    'dev.temperature': 'Temperatur',
    'dev.spin': 'Schleudern',
    'dev.energy': 'Energie',
    'dev.water': 'Wasser',
    'dev.updated': 'Stand',
    'dev.h': 'h',
    'dev.min': 'min',
    'dev.rpm': 'U/min',
    'signal.failure': 'Das Gerät meldet eine Störung.',
    'signal.info': 'Das Gerät hat einen Hinweis – bitte am Gerät nachsehen.',
    'signal.door': 'Tür offen',
    'type.1': 'Waschmaschine',
    'type.2': 'Trockner',
    'type.7': 'Geschirrspüler',
    'type.12': 'Backofen',
    'type.13': 'Backofen mit Mikrowelle',
    'type.14': 'Kochfeld',
    'type.15': 'Dampfgarer',
    'type.16': 'Mikrowelle',
    'type.17': 'Kaffeevollautomat',
    'type.18': 'Dunstabzugshaube',
    'type.19': 'Kühlschrank',
    'type.20': 'Gefrierschrank',
    'type.21': 'Kühl-Gefrier-Kombination',
    'type.23': 'Saugroboter',
    'type.24': 'Waschtrockner',
    'type.25': 'Geschirrwärmer',
    'type.27': 'Kochfeld',
    'type.31': 'Dampfbackofen',
    'type.32': 'Weinschrank',
    'type.unknown': 'Gerät',
    'state.OFF': 'Aus',
    'state.ON': 'Ein',
    'state.PROGRAMMED': 'Programm gewählt',
    'state.PROGRAMMED_WAITING_TO_START': 'Startvorwahl',
    'state.RUNNING': 'Läuft',
    'state.PAUSE': 'Pause',
    'state.END_PROGRAMMED': 'Fertig',
    'state.FAILURE': 'Störung',
    'state.PROGRAMME_INTERRUPTED': 'Unterbrochen',
    'state.IDLE': 'Bereit',
    'state.RINSE_HOLD': 'Spülstopp',
    'state.SERVICE': 'Service',
    'state.SUPERFREEZING': 'Superfrost',
    'state.SUPERCOOLING': 'Superkühlen',
    'state.SUPERHEATING': 'Superheizen',
    'state.RESERVED': 'Reserviert',
    'state.UNKNOWN': 'Unbekannt',
    'crash.title': 'Die Seite ist auf einen Fehler gestoßen',
    'crash.body': 'Die Bridge selbst läuft weiter – betroffen ist nur diese Seite. Der Rohstatus liegt unter',
    'crash.reload': 'Neu laden',
  },
  en: {
    title: 'Miele',
    'conn.live': 'live',
    'conn.connecting': 'Connecting …',
    'conn.error': 'Connection lost',
    'conn.closed': 'Connection closed by server',
    'conn.parse': 'Could not read the server data',
    'conn.reconnect': 'Reconnect',
    waiting: 'Waiting for status …',
    'devices.none': 'The Miele cloud has not reported any appliances yet.',
    'login.title': 'Login at Miele required',
    'login.body': 'The bridge has no valid access to the Miele cloud. Log in at Miele once. After the password another page follows there: select the appliances and confirm the access – only then does it bring you back here. After that the bridge renews the access on its own.',
    'login.button': 'Log in at Miele',
    'expiring.title': 'Login at Miele expires soon',
    'expiring.body': 'The access to the Miele cloud ends on this day and cannot be extended automatically. Log in again before then; the bridge keeps working in the meantime. Select the appliances and confirm the access again when you do.',
    'expiring.date': 'Valid until',
    'login.ok': 'Login successful. The appliances will appear in a moment.',
    'login.failed': 'The login did not work. The bridge log has the details.',
    'login.expired': 'The login expired or was already used. Please start again.',
    'login.unavailable': 'The login server of Miele does not answer at the moment. The login could not be completed – please try again later.',
    'unavailable.title': 'Miele is not available at the moment',
    'unavailable.body': 'The login server of Miele does not answer, so the bridge cannot renew its access. This is on Miele\'s side, logging in again does not help. The bridge tries again every five minutes and reconnects on its own.',
    'cloud.title': 'Miele cloud',
    'cloud.connected': 'Connected',
    'cloud.degraded': 'Degraded',
    'cloud.disconnected': 'Disconnected',
    'cloud.unknown': 'Unknown',
    'cloud.degraded.hint': 'The live connection is failing; data arrives by polling.',
    'cloud.disconnected.hint': 'No connection to the Miele cloud; the values are stale.',
    'cloud.mode': 'Mode',
    'cloud.mode.sse': 'Live (SSE)',
    'cloud.mode.polling': 'Polling',
    'cloud.devices': 'Appliances',
    'cloud.updated': 'Last message',
    'cloud.version': 'Version',
    'dev.remaining': 'Remaining',
    'dev.done': 'Done at',
    'dev.elapsed': 'Running for',
    'dev.program': 'Programme',
    'dev.phase': 'Phase',
    'dev.temperature': 'Temperature',
    'dev.spin': 'Spin',
    'dev.energy': 'Energy',
    'dev.water': 'Water',
    'dev.updated': 'As of',
    'dev.h': 'h',
    'dev.min': 'min',
    'dev.rpm': 'rpm',
    'signal.failure': 'The appliance reports a fault.',
    'signal.info': 'The appliance has a notice – please check it.',
    'signal.door': 'Door open',
    'type.1': 'Washing machine',
    'type.2': 'Tumble dryer',
    'type.7': 'Dishwasher',
    'type.12': 'Oven',
    'type.13': 'Oven with microwave',
    'type.14': 'Hob',
    'type.15': 'Steam oven',
    'type.16': 'Microwave',
    'type.17': 'Coffee machine',
    'type.18': 'Hood',
    'type.19': 'Fridge',
    'type.20': 'Freezer',
    'type.21': 'Fridge-freezer',
    'type.23': 'Robot vacuum',
    'type.24': 'Washer-dryer',
    'type.25': 'Warming drawer',
    'type.27': 'Hob',
    'type.31': 'Steam combination oven',
    'type.32': 'Wine unit',
    'type.unknown': 'Appliance',
    'state.OFF': 'Off',
    'state.ON': 'On',
    'state.PROGRAMMED': 'Programme selected',
    'state.PROGRAMMED_WAITING_TO_START': 'Delayed start',
    'state.RUNNING': 'Running',
    'state.PAUSE': 'Paused',
    'state.END_PROGRAMMED': 'Finished',
    'state.FAILURE': 'Fault',
    'state.PROGRAMME_INTERRUPTED': 'Interrupted',
    'state.IDLE': 'Ready',
    'state.RINSE_HOLD': 'Rinse hold',
    'state.SERVICE': 'Service',
    'state.SUPERFREEZING': 'Superfreezing',
    'state.SUPERCOOLING': 'Supercooling',
    'state.SUPERHEATING': 'Superheating',
    'state.RESERVED': 'Reserved',
    'state.UNKNOWN': 'Unknown',
    'crash.title': 'The page hit an error',
    'crash.body': 'The bridge itself keeps running – this is only the page. The raw status is at',
    'crash.reload': 'Reload',
  },
}

export type Key = keyof (typeof dict)['de']

/** Whether `key` is in the dictionary, for texts looked up by a value from the backend. */
export function hasKey(key: string): key is Key {
  return key in dict.de
}

// This bridge is used outside German-speaking homes too: without a stored
// choice, anything but a German browser starts in English.
const browserLang: Lang = typeof navigator !== 'undefined' && navigator.language?.toLowerCase().startsWith('de') ? 'de' : 'en'

const base = createI18n(dict, { defaultLang: browserLang })
export const I18nProvider = base.I18nProvider

export interface I18n extends BaseI18n<Key> {
  /** Weekday, date and 24h time: "Sa., 18.10., 11:49". */
  when: (iso: string | null | undefined) => string
}

const dtf = new Map<string, Intl.DateTimeFormat>()

export function useI18n(): I18n {
  const i = base.useI18n()
  return useMemo(() => {
    let f = dtf.get(i.locale)
    if (!f) {
      f = new Intl.DateTimeFormat(i.locale, {
        weekday: 'short', day: '2-digit', month: '2-digit', hour: '2-digit', minute: '2-digit', hourCycle: 'h23',
      })
      dtf.set(i.locale, f)
    }
    const fmt = f
    const when = (iso: string | null | undefined) => {
      if (!iso) return '–'
      const d = new Date(iso)
      return Number.isNaN(d.getTime()) ? '–' : fmt.format(d)
    }
    return { ...i, when }
  }, [i])
}
