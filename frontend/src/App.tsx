import { useEffect, useId, useRef, useState, type ReactNode, type FormEvent } from 'react';
import * as API from '../bindings/lutmanager/desktopservice';
import './style.css';
import ConverterArt from './ConverterArt';
import OutputControls, { type OutputState } from './OutputControls';
import { observedProfile, selectedProfile, deviceLUTLabel, uploadResultLabel, type LUT, type Profile } from './profile-view';

type Device = { alias: string; serial: string; model: string; device_name: string };
type Status = { device: Device; state: string; probe_status: string; checked_at: string; error?: string };
type Read = { captured_at: string; fields: { name: string; value: string; status: string }[]; outputs?: OutputState; outputs_error?: string };
type Page = 'devices' | 'library' | 'profiles' | 'settings';
type Modal = 'remember' | 'rename' | 'profile' | 'device' | 'diagnostics' | 'delete-profile' | 'trash-lut' | 'upload' | null;
type TrashEntry = { entry: { sha256: string; alias: string; source_name: string }; deleted_at: string; expires_at: string };
type UploadJob = { profile: string; simulation: boolean; running: boolean; progress: { state: string; percent: number }; result?: { state: string; mode: string; name_confirmed?: boolean }; error?: string };
type UploadPreview = { token: string; profile: string; alias: string; file: string; enabled: boolean };
type Snapshot = {
  discovery_error?: string; version: string; demo: boolean; auto: boolean; close_to_tray: boolean; config_path: string;
  startup: { available: boolean; enabled: boolean; error?: string }; view: { page: Page; sequence: number };
  devices: Device[]; states: Status[]; luts: LUT[]; trash: TrashEntry[]; profiles: Profile[]; reads: Record<string, Read>;
  uploads: Record<string, UploadJob>; upload_enabled: boolean;
  activity: { at: string; message: string; error: boolean }[];
};
const time = (value?: string) => value ? new Date(value).toLocaleTimeString('pl-PL') : '—';
const date = (value: string) => new Date(value).toLocaleDateString('pl-PL');
const daysLeft = (value: string) => Math.max(0, Math.ceil((new Date(value).getTime() - Date.now()) / 86400000));
function Icon({ name }: { name: string }) {
  const paths: Record<string, ReactNode> = {
    devices: <><rect x="3" y="5" width="18" height="12" rx="2"/><path d="M8 21h8M12 17v4M7 9h3M14 9h3M7 13h10"/></>,
    library: <><path d="m12 3 9 5-9 5-9-5 9-5ZM3 12l9 5 9-5M3 16l9 5 9-5"/></>,
    profiles: <><rect x="3" y="4" width="7" height="7" rx="1"/><rect x="14" y="4" width="7" height="7" rx="1"/><rect x="3" y="15" width="7" height="6" rx="1"/><path d="M14 18h7M17.5 14.5v7"/></>,
    settings: <><path d="M4 6h16M4 12h16M4 18h16"/><rect x="8" y="4" width="3" height="4"/><rect x="15" y="10" width="3" height="4"/><rect x="6" y="16" width="3" height="4"/></>,
    gear: <><path d="m9 3-.6 3-2.3 1L3.5 6l-2 3.5L4 11v2l-2.5 1.5 2 3.5 2.6-1 2.3 1L9 21h6l.6-3 2.3-1 2.6 1 2-3.5L20 13v-2l2.5-1.5-2-3.5-2.6 1-2.3-1L15 3Z"/><circle cx="12" cy="12" r="3"/></>,
    edit: <><path d="m15 4 5 5M4 20l5-1L21 7l-5-5L4 14Z"/></>,
    back: <path d="M20 12H4m6-6-6 6 6 6"/>,
    restore: <><path d="M4 4v6h6M4 10a8 8 0 1 1 1 9"/><path d="M12 7v5l3 2"/></>,
    trash: <><path d="M3 6h18M9 6V3h6v3M5 6l1 15h12l1-15M10 10v7M14 10v7"/></>,
    plus: <path d="M12 5v14M5 12h14"/>, refresh: <><path d="M20 7v5h-5M4 17v-5h5M6 7a7 7 0 0 1 12-1l2 2M4 16l2 2a7 7 0 0 0 12-1"/></>,
    import: <><path d="M12 3v12m-5-5 5 5 5-5M4 16v5h16v-5"/></>, arrow: <path d="M4 12h16m-6-6 6 6-6 6"/>,
    check: <path d="m5 12 4 4L19 6"/>, close: <path d="m6 6 12 12M6 18 18 6"/>, tray: <><path d="M4 5h16v11H4zM8 20h8M12 9v10m-3-3 3 3 3-3"/></>,
  };
  return <svg aria-hidden="true" viewBox="0 0 24 24" fill="none" stroke="currentColor" strokeWidth="1.6" strokeLinecap="round" strokeLinejoin="round">{paths[name] || paths.devices}</svg>;
}
function Badge({ state }: { state: string }) {
  return <span className={`badge ${state}`}><i/>{({ online: 'Online', offline: 'Offline', unknown: 'Niepotwierdzony', pending: 'Sprawdzanie' } as Record<string, string>)[state] || state}</span>;
}
function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return <div className="empty"><h2>{title}</h2>{children && <p>{children}</p>}{action}</div>;
}
function ErrorNotice({ text }: { text: string }) {
	const conflict = 'Zamknij Blackmagic Converters Setup, aby zmienić wyjścia LUT.';
	if (text.includes(conflict)) return <div className="error-notice" role="alert"><strong>{conflict}</strong></div>;
  return <div className="error-notice" role="alert"><strong>Nie udało się wykonać operacji.</strong><details><summary>Szczegóły błędu</summary><p>{text}</p></details></div>;
}

function FileName({ name, path }: { name: string; path?: string }) {
  const id = useId();
  const [dismissed, setDismissed] = useState(false);
  return <span className="file-name" tabIndex={0} aria-describedby={path && !dismissed ? id : undefined}
    onMouseEnter={() => setDismissed(false)} onFocus={() => setDismissed(false)}
    onKeyDown={e => { if (e.key === 'Escape') { e.stopPropagation(); setDismissed(true); } }}>
    {name}{path && !dismissed && <span className="path-tooltip" role="tooltip" id={id}>{path}</span>}
  </span>;
}

export default function App() {
  const [data, setData] = useState<Snapshot | null>(null), [page, setPage] = useState<Page>('devices');
  const [editing, setEditing] = useState<Profile | null>(null);
  const [libraryTab, setLibraryTab] = useState<'profiles' | 'files' | 'trash'>('profiles');
  const [diagnosticTab, setDiagnosticTab] = useState<'connection' | 'files' | 'app' | 'history'>('connection');
  const [diagnosticParent, setDiagnosticParent] = useState<Modal>(null);
  const [trashTarget, setTrashTarget] = useState<LUT | null>(null);
  const [choices, setChoices] = useState<Record<string, string>>({});
  const [uploadPreview, setUploadPreview] = useState<UploadPreview | null>(null);
  const [selected, setSelected] = useState(''), [busy, setBusy] = useState('');
  const [notice, setNotice] = useState<{ text: string; error: boolean } | null>(null);
  const [connectionError, setConnectionError] = useState(''), [modal, setModal] = useState<Modal>(null), [query, setQuery] = useState('');
  const [name, setName] = useState(''), [serial, setSerial] = useState(''), [deviceAlias, setDeviceAlias] = useState(''), [lutID, setLutID] = useState(''), [label, setLabel] = useState('SDR');
  const dialog = useRef<HTMLDialogElement>(null);
  const operation = useRef(false);
  useEffect(() => {
    if (data?.view?.sequence && ['devices', 'library', 'profiles', 'settings'].includes(data.view.page)) setPage(data.view.page);
  }, [data?.view?.sequence]);
  const reload = async () => { const fresh: Snapshot = JSON.parse(await API.Snapshot()); setData(fresh); setConnectionError(''); };
  useEffect(() => {
    let alive = true; let timer: ReturnType<typeof setTimeout>;
    const poll = async () => {
      try { const fresh = JSON.parse(await API.Snapshot()); if (alive) { setData(fresh); setConnectionError(''); } }
      catch (e) { if (alive) setConnectionError(String(e)); }
      finally { if (alive) timer = setTimeout(poll, 1500); }
    };
    void poll(); return () => { alive = false; clearTimeout(timer); };
  }, []);
  useEffect(() => { if (modal) dialog.current?.showModal(); else dialog.current?.close(); }, [modal]);
  useEffect(() => {
    if (!notice || notice.error) return;
    const timer = setTimeout(() => setNotice(null), 5000); return () => clearTimeout(timer);
  }, [notice]);
  const act = async (title: string, fn: () => Promise<unknown>, success?: string) => {
    if (operation.current) return;
    operation.current = true; setBusy(title); setNotice(null);
    try { await fn(); await reload(); if (success) setNotice({ text: success, error: false }); }
    catch (e) { setNotice({ text: String(e), error: true }); }
    finally { operation.current = false; setBusy(''); }
  };
  const go = (next: Page) => { setPage(next); setNotice(null); };
  const device = data?.devices.find(d => d.serial === selected) || data?.devices[0];
  const statusOf = (d: Device) => {
    const s = data?.states.find(s => s.device.serial === d.serial);
    if (connectionError) return 'unknown';
    if (!s) return 'pending';
    if (data?.auto && Date.now() - new Date(s.checked_at).getTime() > 45000) return 'unknown';
    return s.state;
  };
  const currentStatus = data?.states.find(s => s.device.serial === device?.serial);
  const read = device ? data?.reads[device.serial] : undefined;
  const field = (key: string) => read?.fields.find(f => f.name === key)?.value || 'Nie odczytano';
  const openRemember = () => { setNotice(null); setName(''); setSerial(''); setModal('remember'); };
  const openProfile = (lut?: LUT, target?: Device) => {
    setEditing(null); setNotice(null); setName(lut?.alias || ''); setLabel('SDR'); setDeviceAlias(target?.alias || device?.alias || data?.devices[0]?.alias || '');
    setLutID(lut?.sha256 || data?.luts[0]?.sha256 || ''); setModal('profile');
  };
  const editProfile = (p: Profile) => {
    setEditing(p); setName(p.profile.name); setLabel(p.profile.label); setLutID(p.profile.lut_sha256); setDeviceAlias(p.device.alias); setNotice(null); setModal('profile');
  };
  const replaceLUT = () => act('Importowanie…', async () => {
    const result = await API.ImportLUT('');
    if (result) { const entry = JSON.parse(result).entry; setLutID(entry.sha256); if (!editing && !name.trim()) setName(entry.alias.slice(0,96)); }
  });
  const openDiagnostics = (parent: Modal) => { setDiagnosticParent(parent); setDiagnosticTab('connection'); setNotice(null); setModal('diagnostics'); };
  const closeModal = () => {
    if (modal === 'upload' && uploadPreview) { void API.DiscardProfileUpload(uploadPreview.token).catch(() => {}); setUploadPreview(null); }
    setNotice(null); setModal(modal === 'diagnostics' ? diagnosticParent : null);
  };
  const openUpload = (profile: string, target: Device) => act('Sprawdzanie pliku i konwertera…', async () => {
    const preview: UploadPreview = JSON.parse(await API.PrepareProfileUpload(profile, target.serial));
    setUploadPreview(preview); setModal('upload');
  });
  const submit = (e: FormEvent) => {
    e.preventDefault(); const kind = modal;
    void act('Zapisywanie…', async () => {
      if (kind === 'remember') await API.RememberDevice(serial.trim(), name.trim());
      if (kind === 'rename' && device) await API.RenameDevice(device.alias, name.trim());
      if (kind === 'profile') {
        if (editing) {
          await API.UpdateProfile(editing.profile.name, editing.profile.updated_at, name.trim(), label, deviceAlias, lutID);
          setChoices(old => Object.fromEntries(Object.entries(old).map(([serial, choice]) => [serial, choice === editing.profile.name ? name.trim() : choice])));
        } else await API.CreateProfile(name.trim(), label, deviceAlias, lutID);
      }
      setModal(null); if (kind === 'remember') await API.Refresh();
    }, 'Zapisano.');
  };
  const libraryView = page === 'library' || page === 'profiles';
  const visibleProfiles = data?.profiles.filter(p => (p.profile.name+' '+p.device.alias).toLowerCase().includes(query.toLowerCase())) || [];
  const usableProfiles = data?.profiles.filter(p => data.luts.some(l => l.sha256 === p.profile.lut_sha256)) || [];

  return <div className="app-shell">
    <header className="appbar">
      <div className="brand"><span className="brand-mark" aria-hidden="true"><i/><i/><i/></span><span>LUT Manager</span></div>
      <nav className="main-nav" aria-label="Nawigacja główna">
        <button className={page === 'devices' ? 'active' : ''} aria-current={page === 'devices' ? 'page' : undefined} onClick={() => go('devices')}>Konwertery</button>
        <button className={libraryView ? 'active' : ''} aria-current={libraryView ? 'page' : undefined} onClick={() => go('library')}>Biblioteka</button>
      </nav>
      <div className="appbar-end">{data?.demo && <span className="demo-label" title="Symulowane urządzenia, bez komunikacji USB">DEMO · bez USB</span>}
        <button className={`icon-button ${page === 'settings' ? 'active' : ''}`} aria-label="Ustawienia" title="Ustawienia" onClick={() => go('settings')}><Icon name="settings"/></button>
      </div>
    </header>
    <main className={page === 'settings' ? 'settings-main' : ''}>
      {connectionError && <ErrorNotice text={`Nie można odświeżyć danych. ${connectionError}`}/>}
      {notice?.error && !modal && <ErrorNotice text={notice.text}/>}
      {busy && <div className="progress" role="status"><span/>{busy}</div>}
      {!data && !connectionError && <p className="loading">Otwieranie…</p>}
      {data && <>
        {page === 'devices' && <>
          <div className="page-heading compact-heading"><h1>Konwertery</h1><button className="quiet-button" disabled={!!busy || Object.values(data.uploads || {}).some(j => j.running)} onClick={() => void act('Odczytywanie…', () => API.RefreshReadings())}><Icon name="refresh"/>Odśwież</button></div>
          {!data.devices.length ? <Empty title="Podłącz konwerter przez USB"/> : <div className="converter-list">{data.devices.map(d => {
            const state = statusOf(d);
            const deviceRead = data.reads[d.serial];
            const filename = state === 'online' ? deviceRead?.fields.find(f => f.name === 'LutName' && (f.status === 'read_from_device' || (data.demo && f.status === 'demo')))?.value : undefined;
            const observed = observedProfile(data.luts, data.profiles, d.serial, filename);
            const choice = selectedProfile(choices, d.serial, usableProfiles, observed.id);
            const job = data.uploads?.[d.serial];
            const uncertain = job?.result?.state === 'unverified';
            const choiceLUT = usableProfiles.find(p => p.profile.name === choice)?.profile.lut_sha256;
            return <section className="converter-row" aria-label={d.alias} key={d.serial}>
              <ConverterArt/>
              <div className="converter-info">
                <div className="converter-heading"><h2>{d.alias}</h2><Badge state={state}/></div>
                <div className="observed-profile"><span className="caption">Na konwerterze</span><FileName name={state === 'offline' ? 'Odłączony' : deviceLUTLabel(observed.name, job, data.demo)} path={job?.running || uncertain ? undefined : filename}/><button className="icon-button" aria-label={`Odczytaj LUT: ${d.alias}`} title="Odczytaj LUT" disabled={!!busy || state !== 'online' || !!job?.running} onClick={() => void act('Odczytywanie…', () => API.ReadDevice(d.serial))}><Icon name="refresh"/></button></div>
                <div className="profile-choice">
                  <label><span className="caption">Profil do wgrania</span><select aria-label={`Profil: ${d.alias}`} value={choice} disabled={!usableProfiles.length || !!job?.running} onChange={e => setChoices(old => ({...old, [d.serial]:e.target.value}))}>
                    <option value="">Wybierz profil…</option>{usableProfiles.map(p => <option key={p.profile.name} value={p.profile.name}>{p.profile.name}</option>)}
                  </select></label>
                  {!data.demo && <button className="primary upload-button" disabled={!!busy || !choice || state !== 'online' || !!job?.running} aria-label={`Wgraj profil ${choice}: ${d.alias}`} onClick={() => void openUpload(choice, d)}>Wgraj</button>}
                  <button className="icon-button" aria-label={`Dodaj profil: ${d.alias}`} title="Dodaj profil" disabled={!!busy} onClick={() => { setSelected(d.serial); openProfile(undefined, d); }}><Icon name="plus"/></button>
                </div>
                {!data.demo && !job?.running && choice && choiceLUT !== observed.id && <span className="draft-profile">Wybrany profil nie został wgrany</span>}
                {!data.demo && <div className="simulation-control upload-control">
                  {job?.running ? <><div className="simulation-progress"><span>{({queued:'Oczekiwanie…',opening:'Otwieranie…',checking:'Sprawdzanie…',uploading:'Wgrywanie…',naming:'Zapisywanie nazwy…',verifying:'Odczyt po zapisie…'} as Record<string,string>)[job.progress.state] || 'Odczyt po zapisie…'}</span><div role="progressbar" aria-label={`Postęp wgrywania: ${d.alias}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={job.progress.percent}><i style={{width:`${job.progress.percent}%`}}/></div></div><button className="quiet-button" onClick={() => void API.CancelProfileUpload(d.serial)}>Przerwij</button></> : job && (job.profile === choice || uncertain) && <span className={`upload-result ${job.result?.state !== 'name_confirmed' || job.error ? 'failed' : ''}`} role="status">{uploadResultLabel(job)}</span>}
                </div>}
                {data.demo && <div className="simulation-control">
                  {job?.running ? <><div className="simulation-progress"><span>{({ queued:'Oczekiwanie…', opening:'Otwieranie…', checking:'Sprawdzanie…', uploading:'Symulacja wgrywania…', naming:'Zapisywanie nazwy…', verifying:'Sprawdzanie nazwy…' } as Record<string,string>)[job.progress.state] || 'Kończenie…'}</span><div role="progressbar" aria-label={`Postęp symulacji: ${d.alias}`} aria-valuemin={0} aria-valuemax={100} aria-valuenow={job.progress.percent}><i style={{width:`${job.progress.percent}%`}}/></div></div><button className="quiet-button" disabled={!!busy} onClick={() => void act('Anulowanie…', () => API.CancelSimulation(d.serial))}>Anuluj</button></> : <><button disabled={!!busy || !choice || state !== 'online'} onClick={() => void act('Uruchamianie symulacji…', () => API.StartSimulation(choice, d.serial))}>Symuluj wgranie</button>{job && <span className={`simulation-result ${job.error ? 'failed' : ''}`} role="status">{job.result?.state === 'name_confirmed' ? 'Symulacja zakończona' : job.result?.state === 'unverified' ? 'Przerwano · stan niezweryfikowany' : job.result?.state === 'cancelled' ? 'Symulacja anulowana' : 'Błąd symulacji'}</span>}</>}
                </div>}
				<OutputControls alias={d.alias} state={state === 'online' ? deviceRead?.outputs : undefined} disabled={!!busy || state !== 'online' || !!job?.running} onChange={(output, enabled) => void act('Zapisywanie wyjścia…', () => API.SetOutputLUT(d.serial, output, enabled))}/>
              </div>
              <button className="icon-button device-settings" aria-label={`Ustawienia: ${d.alias}`} title="Ustawienia konwertera" onClick={() => { setSelected(d.serial); setName(d.alias); setNotice(null); setModal('device'); }}><Icon name="gear"/></button>
            </section>;
          })}</div>}
        </>}
        {libraryView && <>
          <div className="page-heading"><h1>Biblioteka</h1><button className="primary" disabled={!!busy} onClick={() => openProfile()}><Icon name="plus"/>Dodaj profil</button></div>
          <nav className="subnav" aria-label="Widok biblioteki">{([['profiles','Profile',data.profiles.length],['files','Pliki LUT',data.luts.length],['trash','Kosz',data.trash?.length || 0]] as const).map(([tab,title,count]) => <button key={tab} className={libraryTab === tab ? 'active' : ''} aria-current={libraryTab === tab ? 'page' : undefined} onClick={() => { setLibraryTab(tab); setNotice(null); }}>{title}<span>{count}</span></button>)}</nav>
          {libraryTab === 'profiles' && <>
          {data.profiles.length > 1 && <input className="search" aria-label="Szukaj profilu" placeholder="Szukaj profilu…" value={query} onChange={e => setQuery(e.target.value)}/>}
          {!data.profiles.length ? <Empty title="Dodaj swój pierwszy profil"/> : <div className="lut-list">{visibleProfiles.map(p => {
            const lut = data.luts.find(l => l.sha256 === p.profile.lut_sha256);
            return <article className="lut-row" key={p.profile.name}>
              <div className="lut-content"><h2><FileName name={p.profile.name} path={lut?.cube_path}/></h2>{!lut && <span className="file-unavailable">{data.trash?.some(t => t.entry.sha256 === p.profile.lut_sha256) ? 'LUT w koszu' : 'Brak pliku LUT'} · <button className="inline-action" onClick={() => editProfile(p)}>Zmień LUT</button></span>}</div>
              <span className="profile-format">{p.profile.label}</span>
              <button className="icon-button" aria-label={`Edytuj profil: ${p.profile.name}`} title="Edytuj profil" disabled={!!busy} onClick={() => editProfile(p)}><Icon name="edit"/></button>
              <button className="icon-button" aria-label={`Usuń profil: ${p.profile.name}`} title="Usuń profil" disabled={!!busy} onClick={() => { setEditing(p); setNotice(null); setModal('delete-profile'); }}><Icon name="trash"/></button>
            </article>;
          })}{!visibleProfiles.length && <p className="no-results">Brak wyników.</p>}</div>}</>}
          {libraryTab === 'files' && (!data.luts.length ? <Empty title="Brak plików LUT"/> : <div className="lut-list">{data.luts.map(l => <article className="lut-row" key={l.sha256}><div className="lut-content"><h2><FileName name={l.source_name} path={l.cube_path}/></h2></div><button className="icon-button" title="Utwórz profil" aria-label={`Utwórz profil: ${l.source_name}`} onClick={() => openProfile(l)}><Icon name="plus"/></button><button className="icon-button" title="Przenieś do kosza" aria-label={`Przenieś do kosza: ${l.source_name}`} disabled={!!busy} onClick={() => { setTrashTarget(l); setNotice(null); setModal('trash-lut'); }}><Icon name="trash"/></button></article>)}</div>)}
          {libraryTab === 'trash' && <><p className="section-note">LUT-y możesz przywrócić przez 30 dni. Później są usuwane na stałe.</p>{!data.trash?.length ? <Empty title="Kosz jest pusty"/> : <div className="lut-list">{data.trash.map(t => <article className="lut-row" key={t.entry.sha256}><div className="lut-content"><h2>{t.entry.source_name}</h2><p className="hint">Usunięty {date(t.deleted_at)} · przywróć do {date(t.expires_at)}</p></div><span className="retention">{daysLeft(t.expires_at)} dni</span><button disabled={!!busy || daysLeft(t.expires_at) === 0} onClick={() => void act('Przywracanie…', () => API.RestoreLUT(t.entry.sha256), 'Przywrócono LUT.')}><Icon name="restore"/>Przywróć</button></article>)}</div>}</>}
        </>}
        {page === 'settings' && <>
          <div className="page-heading"><h1>Ustawienia</h1></div>
          <section className="settings-group" aria-labelledby="behavior-title"><h2 id="behavior-title">Działanie aplikacji</h2><div className="preferences">
            <label className="setting-row"><span>Automatycznie odświeżaj status</span><input type="checkbox" checked={data.auto} disabled={!!busy} onChange={e => void act('Zapisywanie…', () => API.SetAuto(e.target.checked))}/></label>
            <label className="setting-row"><span>Po zamknięciu ukryj w zasobniku</span><input type="checkbox" checked={data.close_to_tray} disabled={!!busy} onChange={e => void act('Zapisywanie…', () => API.SetCloseToTray(e.target.checked))}/></label>
            <label className="setting-row"><span>Uruchamiaj z Windows<small>W tle, po zalogowaniu.</small></span><input type="checkbox" checked={data.startup.enabled} disabled={!!busy || !data.startup.available || !!data.startup.error} onChange={e => void act('Zapisywanie…', () => API.SetAutostart(e.target.checked))}/></label>
            {!data.startup.available && <p className="hint">Autostart dostępny poza demo, w standardowej konfiguracji.</p>}
            {data.startup.error && <ErrorNotice text={data.startup.error}/>}
          </div></section>
          <section className="settings-group"><h2>Narzędzia</h2><div className="settings-card"><button className="settings-link" onClick={() => openDiagnostics(null)}><span>Diagnostyka<small>Połączenie, pliki i historia czynności</small></span><Icon name="arrow"/></button>
          <button className="settings-link" disabled={!!busy || data.demo} onClick={openRemember}><span>Dodaj konwerter ręcznie<small>Wybór po numerze seryjnym</small></span><Icon name="plus"/></button></div></section>
          <button className="quiet-button hide-action" onClick={() => void act('Ukrywanie…', () => API.HideWindow())}><Icon name="tray"/>Ukryj w zasobniku</button>
        </>}
      </>}
    </main>
    {notice && !notice.error && !modal && <div className="toast" role="status"><Icon name="check"/>{notice.text}<button className="icon-button" aria-label="Zamknij komunikat" onClick={() => setNotice(null)}><Icon name="close"/></button></div>}
    <dialog className={modal === 'diagnostics' ? 'diagnostic-dialog' : modal === 'device' ? 'device-dialog' : ''} ref={dialog} aria-labelledby="dialog-title" onCancel={e => { e.preventDefault(); if (!busy) closeModal(); }} onClose={() => { if (!busy) setModal(null); }}>
      {modal === 'upload' && uploadPreview ? <>
        <div className="modal-heading"><h2 id="dialog-title">Wgraj profil</h2><button className="icon-button" aria-label="Zamknij" disabled={!!busy} onClick={closeModal}><Icon name="close"/></button></div>
        <dl className="data-rows upload-preview"><div><dt>Profil</dt><dd>{uploadPreview.profile}</dd></div><div><dt>Konwerter</dt><dd>{uploadPreview.alias}</dd></div><div><dt>Plik</dt><dd>{uploadPreview.file}</dd></div></dl>
        <p className="hint upload-warning">Zastąpi obecny LUT na tym konwerterze.</p>
        {!uploadPreview.enabled && <p className="upload-warning">Zapis jest jeszcze zablokowany w tej kompilacji.</p>}
        {notice?.error && <ErrorNotice text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={closeModal}>Anuluj</button><button className="primary" disabled={!!busy || !uploadPreview.enabled} onClick={() => void act('Rozpoczynanie wgrywania…', async () => { await API.ConfirmProfileUpload(uploadPreview.token, true); setUploadPreview(null); setModal(null); })}>Wgraj na konwerter</button></div>
      </> : modal === 'trash-lut' && trashTarget ? <>
        <div className="modal-heading"><h2 id="dialog-title">Przenieś LUT do kosza</h2><button className="icon-button" aria-label="Zamknij" disabled={!!busy} onClick={closeModal}><Icon name="close"/></button></div>
        <p className="delete-message">{trashTarget.source_name}</p><p className="hint">Możesz go przywrócić przez 30 dni.</p>
        {data?.profiles.some(p => p.profile.lut_sha256 === trashTarget.sha256) && <p className="action-warning">Powiązane profile będą wymagały przywrócenia pliku lub wybrania innego LUT-a.</p>}
        {notice?.error && <ErrorNotice text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={closeModal}>Anuluj</button><button className="danger-button" disabled={!!busy} onClick={() => void act('Przenoszenie…', async () => { await API.TrashLUT(trashTarget.sha256); setModal(null); setTrashTarget(null); }, 'LUT przeniesiony do kosza.')}>Przenieś do kosza</button></div>
      </> : modal === 'delete-profile' && editing ? <>
        <div className="modal-heading"><h2 id="dialog-title">Usuń profil</h2><button className="icon-button" aria-label="Zamknij" disabled={!!busy} onClick={() => setModal(null)}><Icon name="close"/></button></div>
        <p className="delete-message">Usunąć „{editing.profile.name}”?</p><p className="hint">Plik LUT pozostanie w bibliotece.</p>
        {notice?.error && <ErrorNotice text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={() => setModal(null)}>Anuluj</button><button className="danger-button" disabled={!!busy} onClick={() => void act('Usuwanie…', async () => { await API.DeleteProfile(editing.profile.name, editing.profile.updated_at); setChoices(old => Object.fromEntries(Object.entries(old).filter(([, name]) => name !== editing.profile.name))); setModal(null); })}>Usuń profil</button></div>
      </> : modal === 'device' || modal === 'diagnostics' ? <>
        <div className="modal-heading"><div>{modal === 'diagnostics' && <button className="back-link" onClick={closeModal}><Icon name="back"/>{diagnosticParent === 'device' ? 'Ustawienia konwertera' : 'Ustawienia'}</button>}<h2 id="dialog-title">{modal === 'device' ? 'Ustawienia konwertera' : 'Diagnostyka'}</h2></div><button type="button" className="icon-button" aria-label="Zamknij" onClick={() => setModal(null)}><Icon name="close"/></button></div>
        {modal === 'device' && device && <>
          <div className="device-summary"><ConverterArt/><div><strong>{device.device_name || device.alias}</strong><Badge state={statusOf(device)}/><span className="hint">Firmware {field('ReleaseVersion')}</span></div></div>
          <section className="settings-group"><h3>Nazwa w aplikacji</h3><form className="alias-form" onSubmit={e => { e.preventDefault(); void act('Zapisywanie…', () => API.RenameDevice(device.alias, name.trim()), 'Zapisano nazwę.'); }}><label className="sr-only" htmlFor="device-alias">Nazwa konwertera</label><input id="device-alias" required maxLength={80} value={name} onChange={e => setName(e.target.value)}/><button disabled={!!busy || !name.trim() || name.trim() === device.alias}>Zapisz</button></form></section>
          <section className="settings-group"><h3>Wsparcie</h3><div className="settings-card"><button className="settings-link" onClick={() => openDiagnostics('device')}><span>Diagnostyka<small>Połączenie USB, odczyty i historia</small></span><Icon name="arrow"/></button></div></section>
        </>}
        {modal === 'diagnostics' && data && <div className="diagnostic-layout">
          <nav className="diagnostic-nav" aria-label="Działy diagnostyki">{([['connection','Połączenie','devices'],['files','Pliki profili','library'],['app','Aplikacja','settings'],['history','Historia','restore']] as const).map(([tab,title,icon]) => <button key={tab} className={diagnosticTab === tab ? 'active' : ''} aria-current={diagnosticTab === tab ? 'page' : undefined} onClick={() => { setDiagnosticTab(tab); setNotice(null); }}><Icon name={icon}/>{title}</button>)}</nav>
          <div className="diagnostic-panel">
          {diagnosticTab === 'connection' && <><h3>Połączenie USB</h3>{device ? <>
            {data.devices.length > 1 ? <label className="diagnostic-picker">Konwerter<select value={device.serial} onChange={e => setSelected(e.target.value)}>{data.devices.map(d => <option key={d.serial} value={d.serial}>{d.alias}</option>)}</select></label> : <p className="panel-subtitle">{device.alias}</p>}
            <div className="connection-state"><Badge state={statusOf(device)}/><button className="quiet-button" disabled={!!busy} onClick={() => void act('Odświeżanie…', () => API.Refresh())}><Icon name="refresh"/>Odśwież</button></div>
            <dl className="data-rows"><div><dt>Serial USB</dt><dd><code>{device.serial}</code></dd></div><div><dt>Sprawdzono</dt><dd>{time(currentStatus?.checked_at)}</dd></div><div><dt>Nazwa urządzenia</dt><dd>{field('DeviceName')}</dd></div><div><dt>Firmware</dt><dd>{field('ReleaseVersion')}</dd></div></dl>
            {currentStatus?.error && <ErrorNotice text={currentStatus.error}/>}
            <div className="panel-section"><div className="section-heading"><h4>Odczyt z urządzenia</h4><button disabled={!!busy || statusOf(device) !== 'online'} onClick={() => void act('Odczytywanie…', () => API.ReadDevice(device.serial))}>Odczytaj</button></div><dl className="data-rows"><div><dt>Nazwa LUT-a</dt><dd>{field('LutName')}</dd></div><div><dt>Odczytano</dt><dd>{time(read?.captured_at)}</dd></div></dl><p className="hint">Nazwa LUT-a nie potwierdza zawartości ani obrazu.</p></div>
          </> : <p className="hint">Brak zapamiętanych konwerterów.</p>}{data.discovery_error && <ErrorNotice text={data.discovery_error}/>}</>}
          {diagnosticTab === 'files' && <><h3>Pliki profili</h3><p className="panel-subtitle">Sprawdź lokalne pliki LUT.</p><div className="diagnostic-files">{data.profiles.map(p => <div className="check-row" key={p.profile.name}><span>{p.profile.name}</span><button disabled={!!busy} onClick={() => void act('Sprawdzanie…', () => API.CheckProfile(p.profile.name), 'Plik jest poprawny.')}><Icon name="check"/>Sprawdź</button></div>)}{!data.profiles.length && <p className="hint">Nie dodano profili.</p>}</div></>}
          {diagnosticTab === 'app' && <><h3>Aplikacja</h3><p className="panel-subtitle">Wersja i lokalizacja danych</p><dl className="data-rows"><div><dt>Wersja</dt><dd>{data.version}</dd></div><div className="stacked"><dt>Konfiguracja</dt><dd><code>{data.config_path}</code></dd></div></dl></>}
          {diagnosticTab === 'history' && <><h3>Historia czynności</h3><p className="panel-subtitle">Bieżąca sesja aplikacji</p>{data.activity.length ? <ol className="activity-list">{data.activity.map((a, i) => <li key={i} className={a.error ? 'activity-error' : ''}><time>{time(a.at)}</time><span>{a.message}</span></li>)}</ol> : <p className="hint">Brak czynności.</p>}</>}
          </div>
        </div>}
        {notice && <div className="dialog-notice" role="status">{notice.error ? <ErrorNotice text={notice.text}/> : notice.text}</div>}
      </> : <form onSubmit={submit}><div className="modal-heading"><h2 id="dialog-title">{modal === 'remember' ? 'Dodaj konwerter' : modal === 'rename' ? 'Zmień alias' : editing ? 'Edytuj profil' : 'Dodaj profil'}</h2><button type="button" className="icon-button" aria-label="Zamknij formularz" disabled={!!busy} onClick={() => setModal(null)}><Icon name="close"/></button></div>
        <p className="hint">{modal === 'remember' ? 'Podłącz USB. Nazwę możemy odczytać z urządzenia.' : modal === 'rename' ? 'Nazwa widoczna tylko w tej aplikacji.' : ''}</p>
        <label>{modal === 'profile' ? 'Nazwa profilu' : 'Alias'}<input autoFocus value={name} maxLength={96} required={modal !== 'remember'} placeholder={modal === 'profile' ? 'np. LG OLED · Rec.709 / HDR PQ' : modal === 'remember' ? 'Oryginalna nazwa urządzenia' : ''} onChange={e => setName(e.target.value)}/></label>
        {modal === 'remember' && <details className="advanced-form"><summary>Wybór po serialu</summary><label>Serial USB<input value={serial} onChange={e => setSerial(e.target.value)} placeholder="Gdy podłączonych jest kilka urządzeń"/></label></details>}
        {modal === 'profile' && <><div className="form-grid"><label>Konwerter<select required value={deviceAlias} onChange={e => setDeviceAlias(e.target.value)}>{!data?.devices.length && <option value="">Podłącz konwerter…</option>}{data?.devices.map(d => <option key={d.serial} value={d.alias}>{d.alias}</option>)}</select></label><label>Etykieta<select value={label} onChange={e => setLabel(e.target.value)}><option>SDR</option><option>HDR</option></select></label></div><div className="profile-file-field"><label>Plik LUT{data?.luts.length ? <select required value={lutID} onChange={e => setLutID(e.target.value)}>{!data.luts.some(l => l.sha256 === lutID) && <option value="">Wybierz plik…</option>}{data.luts.map(l => <option key={l.sha256} value={l.sha256}>{l.source_name}</option>)}</select> : <span className="file-empty">Nie wybrano pliku</span>}</label><button className={data?.luts.length ? 'quiet-button file-import' : 'file-import choose-file'} type="button" disabled={!!busy} onClick={() => void replaceLUT()}><Icon name="import"/>{data?.luts.length ? 'Wybierz inny plik…' : 'Wybierz plik LUT…'}</button></div></>}
        {notice?.error && <ErrorNotice text={notice.text}/>}
        <div className="modal-actions"><button type="button" disabled={!!busy} onClick={() => setModal(null)}>Anuluj</button><button className="primary" disabled={!!busy || (modal === 'profile' && (!data?.luts.some(l => l.sha256 === lutID) || !deviceAlias))} type="submit">{busy || (modal === 'remember' ? 'Odczytaj i dodaj' : editing ? 'Zapisz zmiany' : modal === 'profile' ? 'Dodaj profil' : 'Zapisz')}</button></div>
      </form>}
    </dialog>
  </div>;
}
