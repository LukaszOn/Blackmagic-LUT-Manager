import { useEffect, useId, useRef, useState, type ReactNode, type FormEvent } from 'react';
import { createTranslator, type Language, type Translate } from './messages';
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
  discovery_error?: string; language: Language; version: string; demo: boolean; auto: boolean; close_to_tray: boolean; config_path: string;
  startup: { available: boolean; enabled: boolean; error?: string }; view: { page: Page; sequence: number };
  devices: Device[]; states: Status[]; luts: LUT[]; trash: TrashEntry[]; profiles: Profile[]; reads: Record<string, Read>;
  uploads: Record<string, UploadJob>; upload_enabled: boolean;
  activity: { at: string; message: string; error: boolean }[];
};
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
function Badge({ state, t }: { state: string; t: Translate }) {
  return <span className={`badge ${state}`}><i/>{({ online: t("Online"), offline: t("Offline"), unknown: t("Unconfirmed"), pending: t("Checking") } as Record<string, string>)[state] || state}</span>;
}
function Empty({ title, children, action }: { title: string; children?: ReactNode; action?: ReactNode }) {
  return <div className="empty"><h2>{title}</h2>{children && <p>{children}</p>}{action}</div>;
}
function ErrorNotice({ text, t }: { text: string; t: Translate }) {
	const conflict = "Close Blackmagic Converters Setup before changing LUT outputs.";
	if (text.includes(conflict)) return <div className="error-notice" role="alert"><strong>{t(conflict)}</strong></div>;
  return <div className="error-notice" role="alert"><strong>{t("The operation failed.")}</strong><details><summary>{t("Error details")}</summary><p>{text}</p></details></div>;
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
  const language = data?.language ?? 'en';
  const t = createTranslator(language);
  const locale = language === 'pl' ? 'pl-PL' : 'en';
  const time = (value?: string) => value ? new Date(value).toLocaleTimeString(locale) : '—';
  const date = (value: string) => new Date(value).toLocaleDateString(locale);
  const days = new Intl.NumberFormat(locale, {style: 'unit', unit: 'day', unitDisplay: 'long'});
  useEffect(() => { document.documentElement.lang = language; }, [language]);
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
  const field = (key: string) => read?.fields.find(f => f.name === key)?.value || t("Not read");
  const openRemember = () => { setNotice(null); setName(''); setSerial(''); setModal('remember'); };
  const openProfile = (lut?: LUT, target?: Device) => {
    setEditing(null); setNotice(null); setName(lut?.alias || ''); setLabel('SDR'); setDeviceAlias(target?.alias || device?.alias || data?.devices[0]?.alias || '');
    setLutID(lut?.sha256 || data?.luts[0]?.sha256 || ''); setModal('profile');
  };
  const editProfile = (p: Profile) => {
    setEditing(p); setName(p.profile.name); setLabel(p.profile.label); setLutID(p.profile.lut_sha256); setDeviceAlias(p.device.alias); setNotice(null); setModal('profile');
  };
  const replaceLUT = () => act(t("Importing…"), async () => {
    const result = await API.ImportLUT('');
    if (result) { const entry = JSON.parse(result).entry; setLutID(entry.sha256); if (!editing && !name.trim()) setName(entry.alias.slice(0,96)); }
  });
  const openDiagnostics = (parent: Modal) => { setDiagnosticParent(parent); setDiagnosticTab('connection'); setNotice(null); setModal('diagnostics'); };
  const closeModal = () => {
    if (modal === 'upload' && uploadPreview) { void API.DiscardProfileUpload(uploadPreview.token).catch(() => {}); setUploadPreview(null); }
    setNotice(null); setModal(modal === 'diagnostics' ? diagnosticParent : null);
  };
  const openUpload = (profile: string, target: Device) => act(t("Checking the file and converter…"), async () => {
    const preview: UploadPreview = JSON.parse(await API.PrepareProfileUpload(profile, target.serial));
    setUploadPreview(preview); setModal('upload');
  });
  const submit = (e: FormEvent) => {
    e.preventDefault(); const kind = modal;
    void act(t("Saving…"), async () => {
      if (kind === 'remember') await API.RememberDevice(serial.trim(), name.trim());
      if (kind === 'rename' && device) await API.RenameDevice(device.alias, name.trim());
      if (kind === 'profile') {
        if (editing) {
          await API.UpdateProfile(editing.profile.name, editing.profile.updated_at, name.trim(), label, deviceAlias, lutID);
          setChoices(old => Object.fromEntries(Object.entries(old).map(([serial, choice]) => [serial, choice === editing.profile.name ? name.trim() : choice])));
        } else await API.CreateProfile(name.trim(), label, deviceAlias, lutID);
      }
      setModal(null); if (kind === 'remember') await API.Refresh();
    }, t("Saved."));
  };
  const libraryView = page === 'library' || page === 'profiles';
  const visibleProfiles = data?.profiles.filter(p => (p.profile.name+' '+p.device.alias).toLowerCase().includes(query.toLowerCase())) || [];
  const usableProfiles = data?.profiles.filter(p => data.luts.some(l => l.sha256 === p.profile.lut_sha256)) || [];

  return <div className="app-shell">
    <header className="appbar">
      <div className="brand"><span className="brand-mark" aria-hidden="true"><i/><i/><i/></span><span>Blackmagic LUT Manager</span></div>
      <nav className="main-nav" aria-label={t("Main navigation")}>
        <button className={page === 'devices' ? 'active' : ''} aria-current={page === 'devices' ? 'page' : undefined} onClick={() => go('devices')}>{t("Converters")}</button>
        <button className={libraryView ? 'active' : ''} aria-current={libraryView ? 'page' : undefined} onClick={() => go('library')}>{t("Library")}</button>
      </nav>
      <div className="appbar-end">{data?.demo && <span className="demo-label" title={t("Simulated devices without USB access")}>{t("DEMO · no USB")}</span>}
        <button className={`icon-button ${page === 'settings' ? 'active' : ''}`} aria-label={t("Settings")} title={t("Settings")} onClick={() => go('settings')}><Icon name="settings"/></button>
      </div>
    </header>
    <main className={page === 'settings' ? 'settings-main' : ''}>
      {connectionError && <ErrorNotice t={t} text={t("Could not refresh data. {error}", {error: connectionError})}/>}
      {notice?.error && !modal && <ErrorNotice t={t} text={notice.text}/>}
      {busy && <div className="progress" role="status"><span/>{busy}</div>}
      {!data && !connectionError && <p className="loading">{t("Opening…")}</p>}
      {data && <>
        {page === 'devices' && <>
          <div className="page-heading compact-heading"><h1>{t("Converters")}</h1><button className="quiet-button" disabled={!!busy || Object.values(data.uploads || {}).some(j => j.running)} onClick={() => void act(t("Reading…"), () => API.RefreshReadings())}><Icon name="refresh"/>{t("Refresh")}</button></div>
          {!data.devices.length ? <Empty title={t("Connect a converter over USB")}/> : <div className="converter-list">{data.devices.map(d => {
            const state = statusOf(d);
            const deviceRead = data.reads[d.serial];
            const filename = state === 'online' ? deviceRead?.fields.find(f => f.name === 'LutName' && (f.status === 'read_from_device' || (data.demo && f.status === 'demo')))?.value : undefined;
            const observed = observedProfile(data.luts, data.profiles, d.serial, filename, t);
            const choice = selectedProfile(choices, d.serial, usableProfiles, observed.id);
            const job = data.uploads?.[d.serial];
            const uncertain = job?.result?.state === 'unverified';
            const choiceLUT = usableProfiles.find(p => p.profile.name === choice)?.profile.lut_sha256;
            return <section className="converter-row" aria-label={d.alias} key={d.serial}>
              <ConverterArt/>
              <div className="converter-info">
                <div className="converter-heading"><h2>{d.alias}</h2><Badge t={t} state={state}/></div>
                <div className="observed-profile"><span className="caption">{t("On the converter")}</span><FileName name={state === 'offline' ? t("Disconnected") : deviceLUTLabel(observed.name, job, data.demo, t)} path={job?.running || uncertain ? undefined : filename}/><button className="icon-button" aria-label={t("Read LUT for {alias}", {alias: d.alias})} title={t("Read LUT")} disabled={!!busy || state !== 'online' || !!job?.running} onClick={() => void act(t("Reading…"), () => API.ReadDevice(d.serial))}><Icon name="refresh"/></button></div>
                <div className="profile-choice">
                  <label><span className="caption">{t("Profile to upload")}</span><select aria-label={t("Profile for {alias}", {alias: d.alias})} value={choice} disabled={!usableProfiles.length || !!job?.running} onChange={e => setChoices(old => ({...old, [d.serial]:e.target.value}))}>
                    <option value="">{t("Select a profile…")}</option>{usableProfiles.map(p => <option key={p.profile.name} value={p.profile.name}>{p.profile.name}</option>)}
                  </select></label>
                  {!data.demo && <button className="primary upload-button" disabled={!!busy || !choice || state !== 'online' || !!job?.running} aria-label={t("Upload profile {profile} to {alias}", {profile: choice, alias: d.alias})} onClick={() => void openUpload(choice, d)}>{t("Upload")}</button>}
                  <button className="icon-button" aria-label={t("Add profile for {alias}", {alias: d.alias})} title={t("Add profile")} disabled={!!busy} onClick={() => { setSelected(d.serial); openProfile(undefined, d); }}><Icon name="plus"/></button>
                </div>
                {!data.demo && !job?.running && choice && choiceLUT !== observed.id && <span className="draft-profile">{t("The selected profile has not been uploaded")}</span>}
                {!data.demo && <div className="simulation-control upload-control">
                  {job?.running ? <><div className="simulation-progress"><span>{({queued:t("Waiting…"),opening:t("Opening…"),checking:t("Checking…"),uploading:t("Uploading…"),naming:t("Writing the LUT name…"),verifying:t("Reading back…")} as Record<string,string>)[job.progress.state] || t("Reading back…")}</span><div role="progressbar" aria-label={t("Upload progress for {alias}", {alias: d.alias})} aria-valuemin={0} aria-valuemax={100} aria-valuenow={job.progress.percent}><i style={{width:`${job.progress.percent}%`}}/></div></div><button className="quiet-button" onClick={() => void API.CancelProfileUpload(d.serial)}>{t("Stop upload")}</button></> : job && (job.profile === choice || uncertain) && <span className={`upload-result ${job.result?.state !== 'name_confirmed' || job.error ? 'failed' : ''}`} role="status">{uploadResultLabel(job, t)}</span>}
                </div>}
                {data.demo && <div className="simulation-control">
                  {job?.running ? <><div className="simulation-progress"><span>{({ queued:t("Waiting…"), opening:t("Opening…"), checking:t("Checking…"), uploading:t("Simulating the upload…"), naming:t("Writing the LUT name…"), verifying:t("Checking the LUT name…") } as Record<string,string>)[job.progress.state] || t("Finishing…")}</span><div role="progressbar" aria-label={t("Simulation progress for {alias}", {alias: d.alias})} aria-valuemin={0} aria-valuemax={100} aria-valuenow={job.progress.percent}><i style={{width:`${job.progress.percent}%`}}/></div></div><button className="quiet-button" disabled={!!busy} onClick={() => void act(t("Cancelling…"), () => API.CancelSimulation(d.serial))}>{t("Cancel")}</button></> : <><button disabled={!!busy || !choice || state !== 'online'} onClick={() => void act(t("Starting the simulation…"), () => API.StartSimulation(choice, d.serial))}>{t("Simulate upload")}</button>{job && <span className={`simulation-result ${job.error ? 'failed' : ''}`} role="status">{job.result?.state === 'name_confirmed' ? t("Simulation complete") : job.result?.state === 'unverified' ? t("Stopped · state unverified") : job.result?.state === 'cancelled' ? t("Simulation cancelled") : t("Simulation failed")}</span>}</>}
                </div>}
				<OutputControls t={t} alias={d.alias} state={state === 'online' ? deviceRead?.outputs : undefined} disabled={!!busy || state !== 'online' || !!job?.running} onChange={(output, enabled) => void act(t("Saving output…"), () => API.SetOutputLUT(d.serial, output, enabled))}/>
              </div>
              <button className="icon-button device-settings" aria-label={t("Settings for {alias}", {alias: d.alias})} title={t("Converter settings")} onClick={() => { setSelected(d.serial); setName(d.alias); setNotice(null); setModal('device'); }}><Icon name="gear"/></button>
            </section>;
          })}</div>}
        </>}
        {libraryView && <>
          <div className="page-heading"><h1>{t("Library")}</h1><button className="primary" disabled={!!busy} onClick={() => openProfile()}><Icon name="plus"/>{t("Add profile")}</button></div>
          <nav className="subnav" aria-label={t("Library view")}>{([['profiles',t("Profiles"),data.profiles.length],['files',t("LUT files"),data.luts.length],['trash',t("Trash"),data.trash?.length || 0]] as const).map(([tab,title,count]) => <button key={tab} className={libraryTab === tab ? 'active' : ''} aria-current={libraryTab === tab ? 'page' : undefined} onClick={() => { setLibraryTab(tab); setNotice(null); }}>{title}<span>{count}</span></button>)}</nav>
          {libraryTab === 'profiles' && <>
          {data.profiles.length > 1 && <input className="search" aria-label={t("Search profiles")} placeholder={t("Search profiles…")} value={query} onChange={e => setQuery(e.target.value)}/>}
          {!data.profiles.length ? <Empty title={t("Add your first profile")}/> : <div className="lut-list">{visibleProfiles.map(p => {
            const lut = data.luts.find(l => l.sha256 === p.profile.lut_sha256);
            return <article className="lut-row" key={p.profile.name}>
              <div className="lut-content"><h2><FileName name={p.profile.name} path={lut?.cube_path}/></h2>{!lut && <span className="file-unavailable">{data.trash?.some(t => t.entry.sha256 === p.profile.lut_sha256) ? t("LUT in trash") : t("LUT file missing")} · <button className="inline-action" onClick={() => editProfile(p)}>{t("Change LUT")}</button></span>}</div>
              <span className="profile-format">{p.profile.label}</span>
              <button className="icon-button" aria-label={t("Edit profile {name}", {name: p.profile.name})} title={t("Edit profile")} disabled={!!busy} onClick={() => editProfile(p)}><Icon name="edit"/></button>
              <button className="icon-button" aria-label={t("Delete profile {name}", {name: p.profile.name})} title={t("Delete profile")} disabled={!!busy} onClick={() => { setEditing(p); setNotice(null); setModal('delete-profile'); }}><Icon name="trash"/></button>
            </article>;
          })}{!visibleProfiles.length && <p className="no-results">{t("No results.")}</p>}</div>}</>}
          {libraryTab === 'files' && (!data.luts.length ? <Empty title={t("No LUT files")}/> : <div className="lut-list">{data.luts.map(l => <article className="lut-row" key={l.sha256}><div className="lut-content"><h2><FileName name={l.source_name} path={l.cube_path}/></h2></div><button className="icon-button" title={t("Create profile")} aria-label={t("Create a profile for {name}", {name: l.source_name})} onClick={() => openProfile(l)}><Icon name="plus"/></button><button className="icon-button" title={t("Move to trash")} aria-label={t("Move {name} to trash", {name: l.source_name})} disabled={!!busy} onClick={() => { setTrashTarget(l); setNotice(null); setModal('trash-lut'); }}><Icon name="trash"/></button></article>)}</div>)}
          {libraryTab === 'trash' && <><p className="section-note">{t("You can restore LUTs for 30 days. After that, the copies are permanently deleted.")}</p>{!data.trash?.length ? <Empty title={t("Trash is empty")}/> : <div className="lut-list">{data.trash.map(item => <article className="lut-row" key={item.entry.sha256}><div className="lut-content"><h2>{item.entry.source_name}</h2><p className="hint">{t("Deleted {deleted} · restore by {expires}", {deleted: date(item.deleted_at), expires: date(item.expires_at)})}</p></div><span className="retention">{days.format(daysLeft(item.expires_at))}</span><button disabled={!!busy || daysLeft(item.expires_at) === 0} onClick={() => void act(t("Restoring…"), () => API.RestoreLUT(item.entry.sha256), t("LUT restored."))}><Icon name="restore"/>{t("Restore")}</button></article>)}</div>}</>}
        </>}
        {page === 'settings' && <>
          <div className="page-heading"><h1>{t("Settings")}</h1></div>
          <section className="settings-group" aria-label={t("Language")}><div className="preferences">
            <label className="setting-row"><span>{t("Language")}</span>
              <select value={language} disabled={!!busy} onChange={e => { const value = e.target.value; void act(t("Saving…"), () => API.SetLanguage(value)); }}>
                <option value="en" lang="en">English</option>
                <option value="pl" lang="pl">Polski</option>
              </select>
            </label>
          </div></section>
          <section className="settings-group" aria-labelledby="behavior-title"><h2 id="behavior-title">{t("App behavior")}</h2><div className="preferences">
            <label className="setting-row"><span>{t("Refresh status automatically")}</span><input type="checkbox" checked={data.auto} disabled={!!busy} onChange={e => void act(t("Saving…"), () => API.SetAuto(e.target.checked))}/></label>
            <label className="setting-row"><span>{t("Hide in the system tray when the window closes")}</span><input type="checkbox" checked={data.close_to_tray} disabled={!!busy} onChange={e => void act(t("Saving…"), () => API.SetCloseToTray(e.target.checked))}/></label>
            <label className="setting-row"><span>{t("Start with Windows")}<small>{t("In the background after you sign in.")}</small></span><input type="checkbox" checked={data.startup.enabled} disabled={!!busy || !data.startup.available || !!data.startup.error} onChange={e => void act(t("Saving…"), () => API.SetAutostart(e.target.checked))}/></label>
            {!data.startup.available && <p className="hint">{t("Start with Windows is available with the default configuration in real mode.")}</p>}
            {data.startup.error && <ErrorNotice t={t} text={data.startup.error}/>}
          </div></section>
          <section className="settings-group"><h2>{t("Tools")}</h2><div className="settings-card"><button className="settings-link" onClick={() => openDiagnostics(null)}><span>{t("Diagnostics")}<small>{t("Connection, files and activity history")}</small></span><Icon name="arrow"/></button>
          <button className="settings-link" disabled={!!busy || data.demo} onClick={openRemember}><span>{t("Add converter manually")}<small>{t("Select by serial number")}</small></span><Icon name="plus"/></button></div></section>
          <section className="settings-group" aria-labelledby="about-title">
            <h2 id="about-title">{t("About")}</h2>
            <div className="preferences">
              <div className="setting-row"><span>{t("Author")}</span><span>Łukasz Oniszczuk</span></div>
            </div>
          </section>
          <button className="quiet-button hide-action" onClick={() => void act(t("Hiding…"), () => API.HideWindow())}><Icon name="tray"/>{t("Hide in system tray")}</button>
        </>}
      </>}
    </main>
    {notice && !notice.error && !modal && <div className="toast" role="status"><Icon name="check"/>{notice.text}<button className="icon-button" aria-label={t("Dismiss message")} onClick={() => setNotice(null)}><Icon name="close"/></button></div>}
    <dialog className={modal === 'diagnostics' ? 'diagnostic-dialog' : modal === 'device' ? 'device-dialog' : ''} ref={dialog} aria-labelledby="dialog-title" onCancel={e => { e.preventDefault(); if (!busy) closeModal(); }} onClose={() => { if (!busy) setModal(null); }}>
      {modal === 'upload' && uploadPreview ? <>
        <div className="modal-heading"><h2 id="dialog-title">{t("Upload profile")}</h2><button className="icon-button" aria-label={t("Close")} disabled={!!busy} onClick={closeModal}><Icon name="close"/></button></div>
        <dl className="data-rows upload-preview"><div><dt>{t("Profile")}</dt><dd>{uploadPreview.profile}</dd></div><div><dt>{t("Converter")}</dt><dd>{uploadPreview.alias}</dd></div><div><dt>{t("File")}</dt><dd>{uploadPreview.file}</dd></div></dl>
        <p className="hint upload-warning">{t("This replaces the current LUT on the converter.")}</p>
        {!uploadPreview.enabled && <p className="upload-warning">{t("This build has LUT uploading disabled.")}</p>}
        {notice?.error && <ErrorNotice t={t} text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={closeModal}>{t("Cancel")}</button><button className="primary" disabled={!!busy || !uploadPreview.enabled} onClick={() => void act(t("Starting the upload…"), async () => { await API.ConfirmProfileUpload(uploadPreview.token, true); setUploadPreview(null); setModal(null); })}>{t("Upload to converter")}</button></div>
      </> : modal === 'trash-lut' && trashTarget ? <>
        <div className="modal-heading"><h2 id="dialog-title">{t("Move LUT to trash")}</h2><button className="icon-button" aria-label={t("Close")} disabled={!!busy} onClick={closeModal}><Icon name="close"/></button></div>
        <p className="delete-message">{trashTarget.source_name}</p><p className="hint">{t("You can restore it for 30 days.")}</p>
        {data?.profiles.some(p => p.profile.lut_sha256 === trashTarget.sha256) && <p className="action-warning">{t("Profiles using this file will need it restored or assigned a different LUT.")}</p>}
        {notice?.error && <ErrorNotice t={t} text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={closeModal}>{t("Cancel")}</button><button className="danger-button" disabled={!!busy} onClick={() => void act(t("Moving…"), async () => { await API.TrashLUT(trashTarget.sha256); setModal(null); setTrashTarget(null); }, t("LUT moved to trash."))}>{t("Move to trash")}</button></div>
      </> : modal === 'delete-profile' && editing ? <>
        <div className="modal-heading"><h2 id="dialog-title">{t("Delete profile")}</h2><button className="icon-button" aria-label={t("Close")} disabled={!!busy} onClick={() => setModal(null)}><Icon name="close"/></button></div>
        <p className="delete-message">{t("Delete “{name}”?", {name: editing.profile.name})}</p><p className="hint">{t("The LUT file will stay in the library.")}</p>
        {notice?.error && <ErrorNotice t={t} text={notice.text}/>}
        <div className="modal-actions"><button disabled={!!busy} onClick={() => setModal(null)}>{t("Cancel")}</button><button className="danger-button" disabled={!!busy} onClick={() => void act(t("Deleting…"), async () => { await API.DeleteProfile(editing.profile.name, editing.profile.updated_at); setChoices(old => Object.fromEntries(Object.entries(old).filter(([, name]) => name !== editing.profile.name))); setModal(null); })}>{t("Delete profile")}</button></div>
      </> : modal === 'device' || modal === 'diagnostics' ? <>
        <div className="modal-heading"><div>{modal === 'diagnostics' && <button className="back-link" onClick={closeModal}><Icon name="back"/>{diagnosticParent === 'device' ? t("Converter settings") : t("Settings")}</button>}<h2 id="dialog-title">{modal === 'device' ? t("Converter settings") : t("Diagnostics")}</h2></div><button type="button" className="icon-button" aria-label={t("Close")} onClick={() => setModal(null)}><Icon name="close"/></button></div>
        {modal === 'device' && device && <>
          <div className="device-summary"><ConverterArt/><div><strong>{device.device_name || device.alias}</strong><Badge t={t} state={statusOf(device)}/><span className="hint">{t("Firmware")} {field('ReleaseVersion')}</span></div></div>
          <section className="settings-group"><h3>{t("Name in the app")}</h3><form className="alias-form" onSubmit={e => { e.preventDefault(); void act(t("Saving…"), () => API.RenameDevice(device.alias, name.trim()), t("Name saved.")); }}><label className="sr-only" htmlFor="device-alias">{t("Converter name")}</label><input id="device-alias" required maxLength={80} value={name} onChange={e => setName(e.target.value)}/><button disabled={!!busy || !name.trim() || name.trim() === device.alias}>{t("Save")}</button></form></section>
          <section className="settings-group"><h3>{t("Support")}</h3><div className="settings-card"><button className="settings-link" onClick={() => openDiagnostics('device')}><span>{t("Diagnostics")}<small>{t("USB connection, readouts and history")}</small></span><Icon name="arrow"/></button></div></section>
        </>}
        {modal === 'diagnostics' && data && <div className="diagnostic-layout">
          <nav className="diagnostic-nav" aria-label={t("Diagnostics sections")}>{([['connection',t("Connection"),'devices'],['files',t("Profile files"),'library'],['app',t("App"),'settings'],['history',t("History"),'restore']] as const).map(([tab,title,icon]) => <button key={tab} className={diagnosticTab === tab ? 'active' : ''} aria-current={diagnosticTab === tab ? 'page' : undefined} onClick={() => { setDiagnosticTab(tab); setNotice(null); }}><Icon name={icon}/>{title}</button>)}</nav>
          <div className="diagnostic-panel">
          {diagnosticTab === 'connection' && <><h3>{t("USB connection")}</h3>{device ? <>
            {data.devices.length > 1 ? <label className="diagnostic-picker">{t("Converter")}<select value={device.serial} onChange={e => setSelected(e.target.value)}>{data.devices.map(d => <option key={d.serial} value={d.serial}>{d.alias}</option>)}</select></label> : <p className="panel-subtitle">{device.alias}</p>}
            <div className="connection-state"><Badge t={t} state={statusOf(device)}/><button className="quiet-button" disabled={!!busy} onClick={() => void act(t("Refreshing…"), () => API.Refresh())}><Icon name="refresh"/>{t("Refresh")}</button></div>
            <dl className="data-rows"><div><dt>{t("USB serial number")}</dt><dd><code>{device.serial}</code></dd></div><div><dt>{t("Last checked")}</dt><dd>{time(currentStatus?.checked_at)}</dd></div><div><dt>{t("Device name")}</dt><dd>{field('DeviceName')}</dd></div><div><dt>{t("Firmware")}</dt><dd>{field('ReleaseVersion')}</dd></div></dl>
            {currentStatus?.error && <ErrorNotice t={t} text={currentStatus.error}/>}
            <div className="panel-section"><div className="section-heading"><h4>{t("Read from converter")}</h4><button disabled={!!busy || statusOf(device) !== 'online'} onClick={() => void act(t("Reading…"), () => API.ReadDevice(device.serial))}>{t("Read")}</button></div><dl className="data-rows"><div><dt>{t("LUT name")}</dt><dd>{field('LutName')}</dd></div><div><dt>{t("Last read")}</dt><dd>{time(read?.captured_at)}</dd></div></dl><p className="hint">{t("Reading the LUT name only confirms its label. Check the image on your monitor.")}</p></div>
          </> : <p className="hint">{t("No saved converters.")}</p>}{data.discovery_error && <ErrorNotice t={t} text={data.discovery_error}/>}</>}
          {diagnosticTab === 'files' && <><h3>{t("Profile files")}</h3><p className="panel-subtitle">{t("Check the local LUT files.")}</p><div className="diagnostic-files">{data.profiles.map(p => <div className="check-row" key={p.profile.name}><span>{p.profile.name}</span><button disabled={!!busy} onClick={() => void act(t("Checking…"), () => API.CheckProfile(p.profile.name), t("File validated."))}><Icon name="check"/>{t("Check")}</button></div>)}{!data.profiles.length && <p className="hint">{t("No profiles added.")}</p>}</div></>}
          {diagnosticTab === 'app' && <><h3>{t("App")}</h3><p className="panel-subtitle">{t("Version and data location")}</p><dl className="data-rows"><div><dt>{t("Version")}</dt><dd>{data.version}</dd></div><div className="stacked"><dt>{t("Configuration")}</dt><dd><code>{data.config_path}</code></dd></div></dl></>}
          {diagnosticTab === 'history' && <><h3>{t("Activity history")}</h3><p className="panel-subtitle">{t("Current app session")}</p>{data.activity.length ? <ol className="activity-list">{data.activity.map((a, i) => <li key={i} className={a.error ? 'activity-error' : ''}><time>{time(a.at)}</time><span>{a.message}</span></li>)}</ol> : <p className="hint">{t("No activity.")}</p>}</>}
          </div>
        </div>}
        {notice && <div className="dialog-notice" role="status">{notice.error ? <ErrorNotice t={t} text={notice.text}/> : notice.text}</div>}
      </> : <form onSubmit={submit}><div className="modal-heading"><h2 id="dialog-title">{modal === 'remember' ? t("Add converter") : modal === 'rename' ? t("Rename converter") : editing ? t("Edit profile") : t("Add profile")}</h2><button type="button" className="icon-button" aria-label={t("Close form")} disabled={!!busy} onClick={() => setModal(null)}><Icon name="close"/></button></div>
        <p className="hint">{modal === 'remember' ? t("Connect over USB. The app can read the name from the converter.") : modal === 'rename' ? t("The name appears only in this app.") : ''}</p>
        <label>{modal === 'profile' ? t("Profile name") : t("Alias")}<input autoFocus value={name} maxLength={96} required={modal !== 'remember'} placeholder={modal === 'profile' ? t("e.g. LG OLED · Rec.709 / HDR PQ") : modal === 'remember' ? t("Original device name") : ''} onChange={e => setName(e.target.value)}/></label>
        {modal === 'remember' && <details className="advanced-form"><summary>{t("Select by serial number")}</summary><label>{t("USB serial number")}<input value={serial} onChange={e => setSerial(e.target.value)} placeholder={t("When several converters are connected")}/></label></details>}
        {modal === 'profile' && <><div className="form-grid"><label>{t("Converter")}<select required value={deviceAlias} onChange={e => setDeviceAlias(e.target.value)}>{!data?.devices.length && <option value="">{t("Connect a converter…")}</option>}{data?.devices.map(d => <option key={d.serial} value={d.alias}>{d.alias}</option>)}</select></label><label>{t("Label")}<select value={label} onChange={e => setLabel(e.target.value)}><option>SDR</option><option>HDR</option></select></label></div><div className="profile-file-field"><label>{t("LUT file")}{data?.luts.length ? <select required value={lutID} onChange={e => setLutID(e.target.value)}>{!data.luts.some(l => l.sha256 === lutID) && <option value="">{t("Select a file…")}</option>}{data.luts.map(l => <option key={l.sha256} value={l.sha256}>{l.source_name}</option>)}</select> : <span className="file-empty">{t("No file selected")}</span>}</label><button className={data?.luts.length ? 'quiet-button file-import' : 'file-import choose-file'} type="button" disabled={!!busy} onClick={() => void replaceLUT()}><Icon name="import"/>{data?.luts.length ? t("Select another file…") : t("Select a LUT file…")}</button></div></>}
        {notice?.error && <ErrorNotice t={t} text={notice.text}/>}
        <div className="modal-actions"><button type="button" disabled={!!busy} onClick={() => setModal(null)}>{t("Cancel")}</button><button className="primary" disabled={!!busy || (modal === 'profile' && (!data?.luts.some(l => l.sha256 === lutID) || !deviceAlias))} type="submit">{busy || (modal === 'remember' ? t("Read and add") : editing ? t("Save changes") : modal === 'profile' ? t("Add profile") : t("Save"))}</button></div>
      </form>}
    </dialog>
  </div>;
}
