'use strict';

const test = require('node:test');
const assert = require('node:assert/strict');
const fs = require('node:fs');
const path = require('node:path');
const vm = require('node:vm');

const location = new URL('https://tablet.test/tablet');
const settle = () => new Promise(resolve => setImmediate(resolve));
const source = name => fs.readFileSync(path.join(__dirname, '..', name), 'utf8');

function element() {
  const events = {};
  return {
    addEventListener(name, fn) { events[name] = fn; },
    emit(name, event) { events[name](event); },
    querySelector: element, querySelectorAll: () => [], setAttribute() {}, reset() {}, focus() {},
  };
}

async function tablet() {
  let now = 0, poll;
  const state = { slideshow_url: '/slideshow/?show=reception' };
  const dom = {}, navigations = [], messages = [];
  const get = id => dom[id] ??= element();
  const window = element(), frame = get('slideshow-player');
  frame.contentWindow = { postMessage: data => messages.push(data.type) };
  Object.defineProperty(frame, 'src', { set: value => navigations.push(value) });
  window.DonAPI = { json: async () => state, storage: { get: () => '' }, active: Boolean };
  vm.runInNewContext(source('internal/httpapi/web/tablet.js'), {
    window, document: { ...element(), getElementById: get }, location, URL, URLSearchParams, AbortController,
    performance: { now: () => now }, setInterval() {}, setTimeout(fn) { poll = fn; }, clearTimeout() {},
  });
  await settle();
  return {
    frame, state, navigations, messages,
    async advance(ms) { now += ms; await poll(); },
    ready(url = navigations.at(-1), origin = location.origin, sender = frame.contentWindow) {
      window.emit('message', { source: sender, origin, data: { type: 'don:ready', url } });
    },
  };
}

test('error documents retry with backoff, only the current player can acknowledge startup', async () => {
  const t = await tablet();
  t.frame.emit('load');
  t.ready(undefined, 'https://other.test');
  t.ready(undefined, location.origin, {});
  assert.equal(t.frame.hidden, true);
  await t.advance(2000);
  assert.equal(t.navigations.length, 2);
  t.frame.emit('load');
  await t.advance(2000);
  assert.equal(t.navigations.length, 2);
  await t.advance(2000);
  assert.equal(t.navigations.length, 3);

  t.state.slideshow_url = '/slideshow/?show=next';
  await t.advance(1000);
  t.ready(t.navigations[0]);
  assert.equal(t.frame.hidden, true);
  t.ready();
  t.frame.emit('load');
  assert.equal(t.frame.hidden, false);
  await t.advance(90000);
  assert.equal(t.navigations.length, 4);
});

test('a hung startup recovers and an invitation defers further navigation', async () => {
  const t = await tablet();
  await t.advance(26000);
  assert.equal(t.navigations.length, 2);
  t.state.server_now = new Date().toISOString();
  t.state.request = { id: 'guest', expires_at: new Date(Date.now() + 30000).toISOString() };
  await t.advance(26000);
  t.ready();
  assert.equal(t.messages.at(-1), 'don:pause');
  t.state.slideshow_url = '/slideshow/?show=other';
  await t.advance(1000);
  assert.equal(t.navigations.length, 2);
  t.state.request = null;
  await t.advance(1000);
  assert.equal(t.messages.at(-1), 'don:resume');
  await t.advance(1000);
  assert.equal(t.navigations.length, 3);
});

test('failed media on a single-slide display retries without changing content revision', async () => {
  const media = [], timers = [], window = element();
  const dom = {}, get = id => dom[id] ??= element();
  const data = {
    content_revision: 'v1', server_now: 0, slideshow: { is_playing: 1 },
    pages: [{ id: 1, background_type: 'video', background_value: '/uploads/clip.mp4' }],
  };
  function createElement(tag) {
    const node = {
      ...element(), dataset: {}, style: {}, classList: { add() {}, remove() {} },
      append(child) { child.isConnected = true; },
      replaceWith(child) { this.isConnected = false; child.isConnected = true; },
      play() { this.played = true; return Promise.resolve(); }, pause() { this.played = false; },
    };
    if (tag === 'video') media.push(node);
    return node;
  }
  Object.assign(get('slideshow'), {
    append() {}, replaceChildren() {}, style: { setProperty() {} },
    querySelectorAll: () => media.filter(node => node.isConnected),
  });
  const document = { ...element(), getElementById: get, createElement,
    body: { dataset: { slug: 'reception' }, classList: { add() {} } },
    currentScript: { src: 'https://tablet.test/slideshow/assets/player.js' } };
  const parent = {};
  vm.runInNewContext(source('poster/internal/httpapi/web/player.js'), {
    document, window, parent, location, URL, AbortController, performance: { now: () => 0 },
    setTimeout(fn, delay) { timers.push({ fn, delay }); }, clearTimeout() {}, setInterval() {},
    fetch: async () => ({ ok: true, json: async () => data }),
  });
  await settle();
  assert.equal(media[0].played, true);
  window.emit('message', { source: parent, origin: location.origin, data: { type: 'don:pause' } });
  media[0].emit('error');
  const retry = timers.pop();
  assert.equal(retry.delay, 3000);
  retry.fn();
  assert.equal(media[1].src, 'https://tablet.test/slideshow/uploads/clip.mp4');
  assert.ok(!media[1].played);
  window.emit('message', { source: parent, origin: location.origin, data: { type: 'don:resume' } });
  assert.equal(media[1].played, true);
});
