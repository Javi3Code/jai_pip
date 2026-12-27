// Unit tests for the faust gadget connector client and its mount mapping
// (T4/S2 frontend). The client surfaces the frozen GET /api/gadgets envelope
// honestly — the server's error/exitCode verbatim (including the additive
// faustExitCode when present), never a fake empty list, unknown grant statuses
// passed through verbatim — and the mount mapping keeps the grant boundary:
// a connector pill is display only, never an enable/grant path, and a press
// performs no request of any kind (never a grant request).
import { test } from 'node:test';
import assert from 'node:assert/strict';

import {
  FAUST_CONNECTOR_ID_PREFIX,
  connectorLabel,
  connectorMountId,
  connectorToMount,
  listGadgetConnectors,
  mountConnectors,
  parseGadgetsResponse,
  type ConnectorSummary,
} from './connectors.ts';

const hookConnector: ConnectorSummary = {
  id: 'hook',
  kind: 'hook',
  name: 'hook',
  status: 'not_granted',
};
const apiConnector: ConnectorSummary = {
  id: 'service:api',
  kind: 'service',
  name: 'api',
  status: 'granted',
  capabilityId: 'services/api',
};

function jsonResponse(status: number, body: unknown): Response {
  return { status, json: async () => body } as unknown as Response;
}

function fakeFetch(status: number, body: unknown): typeof fetch {
  return (async () => jsonResponse(status, body)) as unknown as typeof fetch;
}

// ---------------------------------------------------------------------------
// Client decoding / envelope / error paths
// ---------------------------------------------------------------------------

test('parseGadgetsResponse decodes the success envelope and keeps the list verbatim', () => {
  const result = parseGadgetsResponse(
    { ok: true, gadgets: [hookConnector, apiConnector], exitCode: 0 },
    200,
  );
  assert.deepEqual(result, { ok: true, gadgets: [hookConnector, apiConnector], exitCode: 0 });
});

test('a bare manifest is the honest empty signal, never an error', () => {
  const result = parseGadgetsResponse({ ok: true, gadgets: [], exitCode: 0 }, 200);
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.gadgets, []);
  assert.equal(result.exitCode, 0);
});

test('a failure surfaces the server error and exitCode verbatim, with the additive faustExitCode when present', () => {
  const withFaust = parseGadgetsResponse(
    { ok: false, error: 'gadgets: faust show: exit 3: contract unreadable', exitCode: 2, faustExitCode: 3 },
    502,
  );
  assert.deepEqual(withFaust, {
    ok: false,
    error: 'gadgets: faust show: exit 3: contract unreadable',
    exitCode: 2,
    faustExitCode: 3,
  });
  const without = parseGadgetsResponse({ ok: false, error: 'gadgets: repo unreadable', exitCode: 2 }, 502);
  assert.deepEqual(without, { ok: false, error: 'gadgets: repo unreadable', exitCode: 2 });
  assert.ok(!('faustExitCode' in without), 'a local condition never masquerades as a faust exit code');
});

test('an unknown grant status passes through verbatim, never relabelled', () => {
  const result = parseGadgetsResponse(
    { ok: true, gadgets: [{ id: 'service:x', kind: 'service', name: 'x', status: 'weird_status' }], exitCode: 0 },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal(result.gadgets[0].status, 'weird_status');
});

test('a missing grant status fails closed to unknown, never to granted', () => {
  const result = parseGadgetsResponse(
    { ok: true, gadgets: [{ id: 'service:x', kind: 'service', name: 'x' }], exitCode: 0 },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.equal(result.gadgets[0].status, 'unknown');
});

test('a malformed connector entry is dropped, the well-formed ones kept', () => {
  const result = parseGadgetsResponse(
    { ok: true, gadgets: [null, { id: 42 }, { kind: 'hook' }, hookConnector], exitCode: 0 },
    200,
  );
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.gadgets.map((g) => g.id), ['hook']);
});

test('a malformed body is an honest failure, never a fabricated empty list', () => {
  for (const body of [null, 'gadgets', 42, { ok: true }, { ok: true, gadgets: 'nope' }, { ok: false }]) {
    const result = parseGadgetsResponse(body, 200);
    assert.equal(result.ok, false, `body ${JSON.stringify(body)} must not parse as success`);
    if (result.ok) continue;
    assert.match(result.error, /\/api\/gadgets/);
    assert.ok(result.exitCode > 0, 'a malformed body is never exit code 0');
  }
});

test('listGadgetConnectors decodes a successful GET /api/gadgets', async () => {
  const result = await listGadgetConnectors(fakeFetch(200, { ok: true, gadgets: [hookConnector], exitCode: 0 }));
  assert.equal(result.ok, true);
  if (!result.ok) return;
  assert.deepEqual(result.gadgets.map((g) => g.id), ['hook']);
  assert.equal(result.exitCode, 0);
});

test('listGadgetConnectors reports a transport failure honestly', async () => {
  const result = await listGadgetConnectors(async () => {
    throw new Error('ECONNREFUSED');
  });
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /transport failure/);
  assert.match(result.error, /\/api\/gadgets/);
  assert.ok(result.exitCode > 0);
});

test('listGadgetConnectors reports an invalid response honestly', async () => {
  const broken: typeof fetch = (async () => ({
    status: 200,
    json: async () => {
      throw new Error('bad json');
    },
  })) as unknown as typeof fetch;
  const result = await listGadgetConnectors(broken);
  assert.equal(result.ok, false);
  if (result.ok) return;
  assert.match(result.error, /invalid response/);
  assert.match(result.error, /\/api\/gadgets/);
  assert.ok(result.exitCode > 0);
});

// ---------------------------------------------------------------------------
// Connector → mount mapping (ids, labels, status display)
// ---------------------------------------------------------------------------

test('connector ids are namespaced so they cannot collide with the base rack ids', () => {
  const baseIds = ['stt', 'tts', 'copy', 'new-session', 'sessions', 'progression', 'skins'];
  for (const baseId of baseIds) {
    assert.ok(
      !baseId.startsWith(FAUST_CONNECTOR_ID_PREFIX),
      `base id "${baseId}" must not live under the connector namespace`,
    );
    assert.notEqual(connectorMountId(baseId), baseId, 'the namespace prefix is always added');
  }
  assert.equal(connectorMountId('service:api'), 'faust:service:api');
});

test('the label reflects the connector and its honest grant status', () => {
  assert.equal(connectorLabel(apiConnector), 'api (granted)');
  assert.equal(connectorLabel(hookConnector), 'hook (not_granted)');
  const expired: ConnectorSummary = { id: 'service:api', kind: 'service', name: 'api', status: 'expired' };
  assert.equal(connectorLabel(expired), 'api (expired)');
  const weird: ConnectorSummary = { id: 'service:x', kind: 'service', name: 'x', status: 'weird_status' };
  assert.equal(connectorLabel(weird), 'x (weird_status)', 'unknown statuses pass through verbatim');
});

test('connectors map to namespaced mounts with the grant status visible', () => {
  const mounts = [apiConnector, hookConnector].map((connector) =>
    connectorToMount(connector, { reportFailure: () => {} }),
  );
  assert.deepEqual(mounts.map((mount) => mount.id), ['faust:service:api', 'faust:hook']);
  assert.equal(mounts[0].label, 'api (granted)');
  assert.equal(mounts[0].active, true, 'only a granted connector shows the active indicator');
  assert.equal(mounts[1].label, 'hook (not_granted)');
  assert.equal(mounts[1].active, false);
  const expired: ConnectorSummary = { id: 'service:api', kind: 'service', name: 'api', status: 'expired' };
  assert.equal(connectorToMount(expired, { reportFailure: () => {} }).active, false);
});

// ---------------------------------------------------------------------------
// Press of an ungranted connector: honest failure, never a grant path
// ---------------------------------------------------------------------------

test('press of an ungranted connector reports an honest failure, never a grant request', async () => {
  const failures: string[] = [];
  const mount = connectorToMount(hookConnector, { reportFailure: (error) => failures.push(error) });
  await mount.onPress();
  assert.equal(failures.length, 1, 'the press reports exactly one honest outcome');
  assert.match(failures[0], /hook/);
  assert.match(failures[0], /not_granted/);
  assert.match(failures[0], /never grants/i);
});

test('press of an expired connector reports an honest failure, never a grant request', async () => {
  const failures: string[] = [];
  const expired: ConnectorSummary = { id: 'service:api', kind: 'service', name: 'api', status: 'expired' };
  const mount = connectorToMount(expired, { reportFailure: (error) => failures.push(error) });
  await mount.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /expired/);
  assert.match(failures[0], /never grants/i);
});

test('press of a granted connector is honest too: declared surface only, nothing executed', async () => {
  const failures: string[] = [];
  const mount = connectorToMount(apiConnector, { reportFailure: (error) => failures.push(error) });
  await mount.onPress();
  assert.equal(failures.length, 1);
  assert.match(failures[0], /granted/);
  assert.match(failures[0], /never executes|never spawns/, 'PIP never runs a declared connector');
});

test('a press never performs a request of any kind (no grant request, no fetch)', async () => {
  let fetchCalls = 0;
  const countingFetch: typeof fetch = async () => {
    fetchCalls += 1;
    return jsonResponse(200, { ok: true, gadgets: [hookConnector, apiConnector], exitCode: 0 });
  };
  const failures: string[] = [];
  const result = await listGadgetConnectors(countingFetch);
  const mounts = mountConnectors(result, (error) => failures.push(error));
  assert.equal(mounts.length, 2);
  const callsAfterMount = fetchCalls;
  await mounts[0].onPress();
  await mounts[1].onPress();
  assert.equal(fetchCalls, callsAfterMount, 'pressing performs no request — never a grant request');
  assert.equal(failures.length, 2, 'every press reports its honest outcome');
});

// ---------------------------------------------------------------------------
// mountConnectors: bare manifest none, fetch failure honest
// ---------------------------------------------------------------------------

test('a bare manifest mounts nothing, never an error', () => {
  const failures: string[] = [];
  const mounts = mountConnectors({ ok: true, gadgets: [], exitCode: 0 }, (error) => failures.push(error));
  assert.deepEqual(mounts, []);
  assert.deepEqual(failures, [], 'an empty list is the honest empty signal, not a failure');
});

test('a fetch failure mounts nothing and reports honestly, with the faust exit code when present', () => {
  const failures: string[] = [];
  const mounts = mountConnectors(
    { ok: false, error: 'gadgets: faust show: exit 3: contract unreadable', exitCode: 2, faustExitCode: 3 },
    (error) => failures.push(error),
  );
  assert.deepEqual(mounts, []);
  assert.equal(failures.length, 1);
  assert.match(failures[0], /gadgets: faust show: exit 3: contract unreadable/);
  assert.match(failures[0], /faust exit code 3/);
  assert.match(failures[0], /no connectors mounted/);
});

test('a fetch failure without a faust exit code reports honestly, without inventing one', () => {
  const failures: string[] = [];
  const mounts = mountConnectors(
    { ok: false, error: 'gadgets: repo unreadable', exitCode: 2 },
    (error) => failures.push(error),
  );
  assert.deepEqual(mounts, []);
  assert.equal(failures.length, 1);
  assert.match(failures[0], /gadgets: repo unreadable/);
  assert.ok(!/faust exit code/.test(failures[0]), 'a local condition never masquerades as a faust exit code');
});

test('each returned connector mounts exactly once, in dock order', () => {
  const budget: ConnectorSummary = { id: 'budget', kind: 'budget', name: 'budget', status: 'not_granted' };
  const mounts = mountConnectors(
    { ok: true, gadgets: [hookConnector, budget, apiConnector], exitCode: 0 },
    () => {},
  );
  assert.deepEqual(mounts.map((mount) => mount.id), ['faust:hook', 'faust:budget', 'faust:service:api']);
});