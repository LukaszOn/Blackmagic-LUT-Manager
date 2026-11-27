import test from 'node:test';
import assert from 'node:assert/strict';
import { profileName, observedProfile, selectedProfile, deviceLUTLabel, uploadResultLabel } from './profile-view.ts';
import { createTranslator } from './messages.ts';
const lut = { sha256: 'a', alias: 'Monitor', source_name: 'monitor.cube' };
const binding = (name, serial) => ({ profile: { name, device_serial: serial, lut_sha256: 'a' } });
test('friendly names respect each device and ambiguous bindings', () => {
  const profiles = [binding('OLED PQ', 'A'), binding('Projector SDR', 'B')];
  assert.equal(profileName(lut, profiles, 'A'), 'OLED PQ');
  assert.equal(profileName(lut, profiles, 'B'), 'Projector SDR');
  assert.equal(profileName(lut, profiles), 'Monitor');
  assert.equal(profileName(lut, [binding('OLED PQ', 'A')], 'B'), 'OLED PQ');
});

test('selected profile never replaces device readback; unknown counts do not hide a confirmed name', () => {
  const profiles = [binding('OLED PQ', 'A'), {...binding('TEST','A'), profile:{...binding('TEST','A').profile,lut_sha256:'b'}}];
  assert.equal(selectedProfile({A:'TEST'}, 'A', profiles, 'a'), 'TEST');
  assert.equal(deviceLUTLabel('OLED PQ'), 'OLED PQ');
  const result = {running:false,result:{state:'name_confirmed',name_confirmed:true}};
  assert.equal(deviceLUTLabel('TEST',result), 'TEST');
  assert.equal(uploadResultLabel(result), 'LUT name confirmed');
  assert.equal(deviceLUTLabel('Old',{running:true}), 'Uploading…');
  assert.equal(deviceLUTLabel('Old',{running:false,result:{state:'unverified',name_confirmed:false}}), 'Read the converter to check the LUT state');
  assert.equal(deviceLUTLabel('Old',{running:false,result:{state:'unverified',name_confirmed:true}}), 'Read the converter to check the LUT state');
  assert.equal(uploadResultLabel({running:false,result:{state:'unverified',name_confirmed:true}}), 'Upload needs verification');
  assert.equal(uploadResultLabel({...result,error:'Read failed'}), 'Name confirmed · readback unavailable');
});
test('read label match requires one exact source filename', () => {
  assert.equal(observedProfile([lut], [binding('OLED PQ', 'A')], 'A', 'monitor.cube').name, 'OLED PQ');
  assert.equal(observedProfile([lut, {...lut, sha256:'b'}], [], 'A', 'monitor.cube').id, '');
  assert.equal(observedProfile([lut], [], 'A', 'unknown.cube').id, '');
  assert.equal(observedProfile([lut], [], 'A', undefined).name, 'Not read');
});
test('Polish mode localizes labels and preserves user values', () => {
  const t = createTranslator('pl');
  assert.equal(deviceLUTLabel('Current', {running:true}, false, t), 'Wgrywanie…');
  assert.equal(observedProfile([lut], [], 'A', undefined, t).name, 'Nie odczytano');
  assert.equal(t('Upload profile {profile} to {alias}', {profile:'Custom {alias}', alias:'Monitor'}), 'Wgraj profil Custom {alias}: Monitor');
});
test('profile selections stay independent and deleted profiles are not selected', () => {
  const profiles = [binding('OLED PQ', 'A'), binding('SDR', 'B')];
  assert.equal(selectedProfile({A:'SDR'}, 'A', profiles, 'a'), 'SDR');
  assert.equal(selectedProfile({A:'SDR'}, 'B', profiles, 'a'), 'SDR');
  assert.equal(selectedProfile({A:'Deleted'}, 'A', profiles, 'a'), '');
  assert.equal(selectedProfile({}, 'A', profiles, 'a'), 'OLED PQ');
  assert.equal(selectedProfile({}, 'C', profiles, 'a'), '');
  assert.equal(selectedProfile({}, 'A', [], 'a'), '');
});
