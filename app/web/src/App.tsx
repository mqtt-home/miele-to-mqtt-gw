import type { CSSProperties, ReactNode } from 'react';
import {
  Bot, CircleAlert, CircleCheck, Clock, Cloud, CloudOff, Coffee, CookingPot, DoorOpen, Droplets, Flame, Info, KeyRound, ListChecks, LogIn,
  Microwave, Plug, Refrigerator, RotateCw, Shirt, Snowflake, Thermometer, Timer, Utensils, WashingMachine, Wind,
  Wine, Zap, type LucideIcon,
} from 'lucide-react';
import { useSSE } from '@/hooks/useSSE';
import { hasKey, LangSwitch, useI18n, type I18n, type Key } from '@/lib/i18n';
import type { Device, Status } from '@/types/status';

// The page of the bridge: the connection to the Miele cloud and one card per
// appliance. Everything comes from /api/events; the page sends nothing.
// Backend data is read defensively: one `null` where a list is expected would
// blank the whole page.

const tint = (c: string) => ({ ['--c' as string]: c }) as CSSProperties;

const ICONS: Record<number, LucideIcon> = {
  1: WashingMachine, 2: Shirt, 7: Utensils, 12: CookingPot, 13: Microwave, 14: Flame, 15: CookingPot, 16: Microwave,
  17: Coffee, 18: Wind, 19: Refrigerator, 20: Snowflake, 21: Refrigerator, 23: Bot, 24: WashingMachine, 25: CookingPot,
  27: Flame, 31: CookingPot, 32: Wine,
};

// What the status means for the eye: working, needs attention, or at rest.
const ACTIVE = ['RUNNING', 'PAUSE', 'RINSE_HOLD', 'PROGRAMMED_WAITING_TO_START', 'SUPERFREEZING', 'SUPERCOOLING', 'SUPERHEATING'];
const BAD = ['FAILURE', 'PROGRAMME_INTERRUPTED', 'SERVICE'];

function tone(d: Device): { chip: string; color: string } {
  if (d.signal_failure || BAD.includes(d.state)) return { chip: 'alert', color: 'var(--alert)' };
  if (d.state === 'RUNNING') return { chip: 'ok', color: 'var(--ok)' };
  if (d.state === 'END_PROGRAMMED') return { chip: 'info', color: 'var(--info)' };
  if (ACTIVE.includes(d.state)) return { chip: 'warn', color: 'var(--warn)' };
  return { chip: '', color: 'var(--idle)' };
}

function typeName(d: Device, t: I18n['t']): string {
  const key = `type.${d.type_id}`;
  if (hasKey(key)) return t(key);
  return d.type || t('type.unknown');
}

function stateName(d: Device, t: I18n['t']): string {
  const key = `state.${d.state}`;
  if (hasKey(key) && d.state !== 'UNKNOWN') return t(key);
  return d.status_text || t('state.UNKNOWN');
}

function TopBar({ isConnected, error, reconnect }: Pick<ReturnType<typeof useSSE>, 'isConnected' | 'error' | 'reconnect'>) {
  const i = useI18n();
  const { t } = i;
  return (
    <header className="top-bar">
      <div className="mx-auto flex max-w-3xl items-center gap-3 px-safe py-3">
        <span className="ico"><WashingMachine /></span>
        <div className="min-w-0 flex-1">
          <h1 className="app-tt">{t('title')}</h1>
          {isConnected ? (
            <div className="app-st"><span className="dot live" /><span>{t('conn.live')}</span></div>
          ) : (
            <button type="button" className="app-st" onClick={reconnect} title={t('conn.reconnect')}>
              <span className={error ? 'dot bad' : 'dot idle'} />
              <span className="truncate">{t(error ?? 'conn.connecting')}</span>
            </button>
          )}
        </div>
        <LangSwitch i18n={i} />
      </div>
    </header>
  );
}

function Fact({ icon: Icon, label, children }: { icon: LucideIcon; label: string; children: ReactNode }) {
  return (
    <div className="fact">
      <div className="k"><Icon />{label}</div>
      <div className="v">{children}</div>
    </div>
  );
}

function duration(minutes: number, t: I18n['t']): ReactNode {
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return (
    <>
      {h > 0 && <>{h}<small>{t('dev.h')}</small></>}
      {m}<small>{t('dev.min')}</small>
    </>
  );
}

function plainDuration(minutes: number, t: I18n['t']): string {
  const h = Math.floor(minutes / 60);
  const m = minutes % 60;
  return h > 0 ? `${h} ${t('dev.h')} ${m} ${t('dev.min')}` : `${m} ${t('dev.min')}`;
}

function DeviceCard({ device: d }: { device: Device }) {
  const { t, num, ago } = useI18n();
  const Icon = ICONS[d.type_id] ?? Plug;
  const { chip, color } = tone(d);
  const kind = typeName(d, t);
  const title = d.name || kind;
  const sub = [d.name ? kind : '', d.tech_type].filter(Boolean).join(' · ');

  const remaining = Number(d.remaining_minutes) || 0;
  const elapsed = Number(d.elapsed_minutes) || 0;
  const active = ACTIVE.includes(d.state);
  const timed = active && remaining > 0;
  const progress = timed && elapsed > 0 ? Math.min(100, Math.round((elapsed / (elapsed + remaining)) * 100)) : null;

  // Appliances that are off still carry the phase of their last run.
  const phase = d.phase_text || (d.phase !== 'UNKNOWN' && d.phase !== 'OFF' && d.phase !== 'NOT_RUNNING' ? d.phase : '');
  const facts: ReactNode[] = [];
  if (active || d.state === 'PROGRAMMED' || d.state === 'END_PROGRAMMED') {
    if (d.program) facts.push(<Fact key="program" icon={ListChecks} label={t('dev.program')}>{d.program}</Fact>);
    if (phase) facts.push(<Fact key="phase" icon={RotateCw} label={t('dev.phase')}>{phase}</Fact>);
    if (elapsed > 0) facts.push(<Fact key="elapsed" icon={Clock} label={t('dev.elapsed')}><span className="num">{plainDuration(elapsed, t)}</span></Fact>);
    if (d.target_temperature != null) facts.push(<Fact key="temp" icon={Thermometer} label={t('dev.temperature')}><span className="num">{num(d.target_temperature)} °C</span></Fact>);
    if (d.spinning_speed != null) facts.push(<Fact key="spin" icon={RotateCw} label={t('dev.spin')}><span className="num">{num(d.spinning_speed)} {t('dev.rpm')}</span></Fact>);
    if (d.energy_kwh != null && d.energy_kwh > 0) facts.push(<Fact key="energy" icon={Zap} label={t('dev.energy')}><span className="num">{num(d.energy_kwh, 1)} kWh</span></Fact>);
    if (d.water_litres != null && d.water_litres > 0) facts.push(<Fact key="water" icon={Droplets} label={t('dev.water')}><span className="num">{num(d.water_litres)} l</span></Fact>);
  }

  const notes: ReactNode[] = [];
  if (d.signal_failure) notes.push(<div key="failure" className="note alert"><CircleAlert />{t('signal.failure')}</div>);
  if (d.signal_info) notes.push(<div key="info" className="note warn"><Info />{t('signal.info')}</div>);
  if (d.signal_door) notes.push(<div key="door" className="note"><DoorOpen />{t('signal.door')}</div>);

  const body = timed || facts.length > 0 || notes.length > 0;

  return (
    <section className="card">
      <div className="card-h">
        <span className="ico sm" style={tint(color)}><Icon /></span>
        <h3 className="min-w-0">
          <span className="block truncate">{title}</span>
          {sub && <span className="dev-sub block truncate">{sub}</span>}
        </h3>
        <span className="meta"><span className={`chip ${chip}`}>{stateName(d, t)}</span></span>
      </div>
      {body && (
        <div className="card-b space-y-4">
          {timed && (
            <div>
              <div className="run">
                <div>
                  <div className="lbl">{t('dev.remaining')}</div>
                  <div className="big">{duration(remaining, t)}</div>
                </div>
                {d.time_completed && <div className="end">{t('dev.done')}<b>{d.time_completed}</b></div>}
              </div>
              {progress !== null && <div className="meter" style={{ margin: '14px 0 0' }}><i style={{ width: `${progress}%` }} /></div>}
            </div>
          )}
          {facts.length > 0 && <div className="facts">{facts}</div>}
          {notes}
          <div className="dev-sub">{t('dev.updated')}: {ago(d.updated_at)}</div>
        </div>
      )}
    </section>
  );
}

// The outcome of a login that just came back from Miele (?login=ok|failed|expired).
const loginResult = new URLSearchParams(window.location.search).get('login');
if (loginResult) {
  // Keep it out of the address bar: a reload should not show it again.
  window.history.replaceState(null, '', window.location.pathname);
}

function LoginResult() {
  const { t } = useI18n();
  if (loginResult === 'ok') return <div className="note" style={tint('var(--ok)')}><CircleCheck />{t('login.ok')}</div>;
  if (loginResult === 'failed') return <div className="note alert"><CircleAlert />{t('login.failed')}</div>;
  if (loginResult === 'unavailable') return <div className="note warn"><Info />{t('login.unavailable')}</div>;
  if (loginResult === 'expired') return <div className="note warn"><Info />{t('login.expired')}</div>;
  return null;
}

// Miele's login server is down: nothing to do here but wait.
function UnavailableCard() {
  const { t } = useI18n();
  return (
    <section className="card">
      <div className="card-h">
        <span className="ico sm" style={tint('var(--warn)')}><CloudOff /></span>
        <h3>{t('unavailable.title')}</h3>
      </div>
      <div className="card-b">
        <p className="text-sm text-muted-foreground">{t('unavailable.body')}</p>
      </div>
    </section>
  );
}

function LoginCard() {
  const { t } = useI18n();
  return (
    <section className="card">
      <div className="card-h">
        <span className="ico sm" style={tint('var(--warn)')}><KeyRound /></span>
        <h3>{t('login.title')}</h3>
      </div>
      <div className="card-b space-y-4">
        <p className="text-sm text-muted-foreground">{t('login.body')}</p>
        {/* _top: inside a dashboard's iframe the Miele login would be blocked. */}
        <a className="btn primary" href="/oauth/login" target="_top"><LogIn />{t('login.button')}</a>
      </div>
    </section>
  );
}

// The login still works but ends soon: a new one replaces it without a gap.
function ExpiringCard({ expiresAt }: { expiresAt: string }) {
  const { t, locale } = useI18n();
  const date = new Date(expiresAt).toLocaleDateString(locale, { dateStyle: 'long' });
  return (
    <section className="card">
      <div className="card-h">
        <span className="ico sm" style={tint('var(--warn)')}><KeyRound /></span>
        <h3>{t('expiring.title')}</h3>
      </div>
      <div className="card-b space-y-4">
        <div className="facts"><Fact icon={Clock} label={t('expiring.date')}>{date}</Fact></div>
        <p className="text-sm text-muted-foreground">{t('expiring.body')}</p>
        <a className="btn primary" href="/oauth/login" target="_top"><LogIn />{t('login.button')}</a>
      </div>
    </section>
  );
}

function CloudCard({ status, count }: { status: Status; count: number }) {
  const { t, ago, when } = useI18n();
  const cloud = ['connected', 'degraded', 'disconnected'].includes(status.cloud) ? status.cloud : 'unknown';
  const chip = cloud === 'connected' ? 'ok' : cloud === 'degraded' ? 'warn' : cloud === 'disconnected' ? 'alert' : '';
  const color = cloud === 'connected' ? 'var(--ok)' : cloud === 'degraded' ? 'var(--warn)' : cloud === 'disconnected' ? 'var(--alert)' : 'var(--idle)';
  const hint: Key | null = cloud === 'degraded' ? 'cloud.degraded.hint' : cloud === 'disconnected' ? 'cloud.disconnected.hint' : null;
  const mode = status.mode === 'sse' ? t('cloud.mode.sse') : t('cloud.mode.polling');
  const Icon = cloud === 'disconnected' ? CloudOff : Cloud;

  return (
    <section className="card">
      <div className="card-h">
        <span className="ico sm" style={tint(color)}><Icon /></span>
        <h3>{t('cloud.title')}</h3>
        <span className="meta"><span className={`chip ${chip}`}>{t(`cloud.${cloud}` as Key)}</span></span>
      </div>
      <div className="card-b space-y-4">
        {hint && <div className={`note ${cloud === 'disconnected' ? 'alert' : 'warn'}`}><Info />{t(hint)}</div>}
        <div className="facts">
          <Fact icon={Timer} label={t('cloud.mode')}>{mode}</Fact>
          <Fact icon={Plug} label={t('cloud.devices')}><span className="num">{count}</span></Fact>
          <Fact icon={Clock} label={t('cloud.updated')}>
            <span className="num" title={when(status.updated_at)}>{status.updated_at ? ago(status.updated_at) : '–'}</span>
          </Fact>
          {status.version && <Fact icon={Info} label={t('cloud.version')}><span className="mono">{status.version}</span></Fact>}
        </div>
      </div>
    </section>
  );
}

export function App() {
  const { status, isConnected, error, reconnect } = useSSE();
  const { t } = useI18n();
  const devices: Device[] = Array.isArray(status?.devices) ? status.devices : [];

  return (
    <div className="min-h-screen">
      <TopBar isConnected={isConnected} error={error} reconnect={reconnect} />
      <main className="mx-auto max-w-3xl space-y-5 px-safe pt-5"
            style={{ paddingBottom: 'calc(2.5rem + env(safe-area-inset-bottom))' }}>
        {status === null ? (
          <div className="text-muted-foreground">{t('waiting')}</div>
        ) : (
          <>
            <LoginResult />
            {status.miele_unavailable === true
              ? <UnavailableCard />
              : status.login_required === true
                ? <LoginCard />
                : status.login_expires_soon === true && status.login_expires_at && <ExpiringCard expiresAt={status.login_expires_at} />}
            {devices.map((d) => <DeviceCard key={d.id} device={d} />)}
            {devices.length === 0 && status.login_required !== true && <div className="text-muted-foreground">{t('devices.none')}</div>}
            <CloudCard status={status} count={devices.length} />
          </>
        )}
      </main>
    </div>
  );
}
