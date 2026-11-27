import { createTranslator, type Translate } from './messages.ts';

const english = createTranslator('en');

export type LUT = { sha256: string; alias: string; size: number; cube_path: string; source_name: string };
export type Profile = { profile: { updated_at: string; name: string; label: string; device_serial: string; lut_sha256: string }; device: { alias: string; serial: string; model: string; device_name: string } };
export type UploadView = { running: boolean; result?: { state: string; name_confirmed?: boolean }; error?: string };

export function deviceLUTLabel(observed: string, job?: UploadView, demo = false, t: Translate = english) {
  if (job?.running) return demo ? t('Simulation in progress') : t('Uploading…');
  if (job?.result?.state === 'unverified') return t('Read the converter to check the LUT state');
  return observed;
}

export function uploadResultLabel(job?: UploadView, t: Translate = english) {
  if (!job?.result) return '';
  if (job.result.state === 'name_confirmed' && job.result.name_confirmed) return job.error ? t('Name confirmed · readback unavailable') : t('LUT name confirmed');
  if (job.result.state === 'unverified') return t('Upload needs verification');
  if (job.result.state === 'cancelled') return t('Cancelled before writing');
  return t('Upload failed');
}

// One selectable item per LUT. Prefer a device-specific label, then a unique
// shared label. Never arbitrarily choose between differently named bindings.
export function profileName(lut: LUT, profiles: Profile[], serial?: string): string {
  const all = profiles.filter(p => p.profile.lut_sha256 === lut.sha256);
  const local = serial ? all.filter(p => p.profile.device_serial === serial) : [];
  const names = [...new Set((local.length ? local : all).map(p => p.profile.name))];
  return names.length === 1 ? names[0] : lut.alias;
}

// This is a label match only, not verification of the LUT data or video output.
// Same filenames on two different imports are ambiguous and must not match.
export function observedProfile(luts: LUT[], profiles: Profile[], serial: string, filename?: string, t: Translate = english) {
  if (!filename) return { name: t('Not read'), id: '' };
  const matches = luts.filter(l => l.source_name === filename);
  if (matches.length !== 1) return { name: t('Unrecognized profile'), id: '' };
  return { name: profileName(matches[0], profiles, serial), id: matches[0].sha256 };
}

export function selectedProfile(choices: Record<string, string>, serial: string, profiles: Profile[], observedID: string) {
  const chosen = choices[serial];
  if (chosen !== undefined) return profiles.some(p => p.profile.name === chosen) ? chosen : '';
  const matches = profiles.filter(p => p.profile.lut_sha256 === observedID);
  const local = matches.filter(p => p.profile.device_serial === serial);
  const candidates = local.length ? local : matches;
  return candidates.length === 1 ? candidates[0].profile.name : '';
}
