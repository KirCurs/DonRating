'use strict';
(() => {
  const root = new URL('../', document.currentScript.src);
  const slug = document.body.dataset.slug;
  const pageID = Number(document.body.dataset.pageId);
  const single = pageID > 0;
  const container = document.getElementById('slideshow');
  const message = document.getElementById('player-message');
  const connection = document.getElementById('connection-status');
  const scenes = new Map();
  let content = null;
  let index = -1;
  let revision = '';
  let playing = false;
  let ratingPaused = Boolean(window.donRatingActive);
  let manualUntil = 0;
  let serverEpoch = Date.now();
  let clockAt = performance.now();
  let unavailable = false;
  let stopped = false;
  let controller;
  let pollTimer;
  let cleanupTimer;
  let controlsTimer;

  const endpoint = suffix => new URL('api/slideshow/slug/' + encodeURIComponent(slug) + suffix, root);
  function mediaURL(value) {
    if (typeof value !== 'string' || !value) return '';
    try {
      // Relative media follows the proxy prefix when embedded in RatingDon.
      const uploadPrefix = '/' + 'uploads/';
      const url = new URL(value.startsWith(uploadPrefix) ? value.slice(1) : value, root);
      return ['http:', 'https:'].includes(url.protocol) && !url.username && !url.password ? url.href : '';
    } catch { return ''; }
  }
  function color(value, fallback) {
    return typeof value === 'string' && /^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(value) ? value : fallback;
  }
  function finite(value, fallback) {
    const number = Number(value);
    return Number.isFinite(number) ? number : fallback;
  }
  function media(kind, source, background, element = {}, retryDelay = 3000) {
    const node = document.createElement(kind === 'video' ? 'video' : 'img');
    if (background) node.className = 'background';
    if (kind === 'video') {
      node.muted = true;
      node.playsInline = true;
      node.loop = element.loop !== false;
      node.preload = 'metadata';
      node.dataset.autoplay = String(element.autoplay !== false);
    } else node.alt = '';
    node.addEventListener('error', () => {
      if (stopped || !node.isConnected) return;
      const warning = document.createElement('span');
      warning.className = 'media-error';
      warning.textContent = 'Материал недоступен';
      node.replaceWith(warning);
      // A one-slide playlist may never change revision. Retry just the failed
      // file while its scene is still mounted, respecting the rating overlay.
      setTimeout(() => {
        if (stopped || !warning.isConnected) return;
        warning.replaceWith(media(kind, source, background, element, Math.min(30000, retryDelay * 2)));
        resumeVideos();
      }, retryDelay);
    }, { once: true });
    node.src = mediaURL(source);
    return node;
  }
  function buildScene(position) {
    const data = content.pages[position];
    const scene = document.createElement('section');
    scene.className = 'slide entering ' + content.slideshow.transition_type + '-transition';
    scene.dataset.pageId = String(data.id);
    scene.dataset.index = String(position);
    scene.style.backgroundColor = color(data.background_value, '#26382e');
    if (['image', 'video'].includes(data.background_type)) scene.append(media(data.background_type, data.background_value, true));
    for (const element of data.elements || []) {
      const item = document.createElement('div');
      item.className = 'slide-element';
      item.style.left = finite(element.x, 0) + '%';
      item.style.top = finite(element.y, 0) + '%';
      item.style.width = finite(element.width, 40) + '%';
      item.style.height = finite(element.height, 20) + '%';
      item.style.zIndex = String(finite(element.zIndex, 1));
      if (element.type === 'text') {
        item.textContent = element.content || '';
        item.style.color = color(element.color, '#ffffff');
        item.style.fontSize = finite(element.fontSize, 24) / 19.2 + 'cqw';
        item.style.fontWeight = element.fontWeight || 'normal';
        item.style.fontStyle = element.fontStyle || 'normal';
        item.style.textDecoration = element.textDecoration || 'none';
        item.style.textAlign = element.textAlign || 'left';
      } else if (['image', 'video'].includes(element.type)) item.append(media(element.type, element.src, false, element));
      scene.append(item);
    }
    scenes.set(position, scene);
    container.append(scene);
    return scene;
  }
  function pauseVideos() {
    container.querySelectorAll('video').forEach(video => video.pause());
  }
  function resumeVideos() {
    if (!playing || ratingPaused || window.donRatingActive || unavailable) return;
    container.querySelectorAll('.slide.active video[data-autoplay="true"]').forEach(video => video.play().catch(() => {}));
  }
  container.addEventListener('play', event => {
    if ((!playing || ratingPaused || window.donRatingActive) && event.target instanceof HTMLMediaElement) event.target.pause();
  }, true);
  function showSlide(next) {
    if (!content?.pages.length || next === index) return;
    const scene = scenes.get(next) || buildScene(next);
    pauseVideos();
    for (const [position, previous] of scenes) {
      if (position !== next) previous.classList.remove('active');
    }
    void scene.offsetWidth;
    scene.classList.remove('entering');
    scene.classList.add('active');
    index = next;
    document.body.dataset.index = String(index);
    document.getElementById('position').textContent = `${index + 1} / ${content.pages.length}`;
    resumeVideos();
    clearTimeout(cleanupTimer);
    cleanupTimer = setTimeout(() => {
      for (const [position, old] of scenes) {
        if (position !== index) { old.querySelectorAll('video').forEach(video => video.pause()); old.remove(); scenes.delete(position); }
      }
    }, finite(content.slideshow.transition_duration, 1000) + 100);
  }
  function renderStatus() {
    let text = '';
    if (unavailable) text = 'Подборка временно недоступна';
    else if (!content) text = 'Загружаем слайды…';
    else if (!content.pages.length) text = 'В подборке нет доступных страниц';
    else if (!playing) text = 'Показ приостановлен';
    document.getElementById('message-text').textContent = text;
    message.hidden = !text;
  }
  function tick() {
    ratingPaused = Boolean(ratingPaused || window.donRatingActive);
    if (!playing || ratingPaused || unavailable || !content?.pages.length) return;
    if (single || performance.now() < manualUntil) { if (index < 0) showSlide(0); return; }
    const cycle = Math.max(1000, finite(content.slideshow.display_duration, 10000)) + Math.max(0, finite(content.slideshow.transition_duration, 1000));
    const now = serverEpoch + performance.now() - clockAt;
    showSlide(Math.floor(now / cycle) % content.pages.length);
  }
  function applyContent(data) {
    const oldPageID = content?.pages[index]?.id;
    content = data;
    playing = Boolean(data.slideshow.is_playing);
    serverEpoch = data.server_now;
    clockAt = performance.now();
    if (data.content_revision !== revision) {
      revision = data.content_revision;
      pauseVideos();
      scenes.clear();
      container.replaceChildren();
      index = -1;
      container.style.setProperty('--transition', Math.max(0, finite(data.slideshow.transition_duration, 1000)) + 'ms');
      if (data.pages.length) {
        const previous = data.pages.findIndex(page => page.id === oldPageID);
        showSlide(previous >= 0 ? previous : 0);
      }
    }
    unavailable = false;
    if (!playing || ratingPaused) pauseVideos();
    else resumeVideos();
    renderStatus();
    tick();
  }
  async function readJSON(url) {
    controller = new AbortController();
    const timeout = setTimeout(() => controller?.abort(), 8000);
    try {
      const response = await fetch(url, { cache: 'no-store', signal: controller.signal });
      if (!response.ok) { const error = new Error('HTTP ' + response.status); error.status = response.status; throw error; }
      return await response.json();
    } finally { clearTimeout(timeout); controller = null; }
  }
  async function poll() {
    if (stopped) return;
    try {
      if (single) {
        const page = await readJSON(new URL('api/page/' + pageID, root));
        applyContent({ pages: [page], slideshow: { is_playing: 1, transition_type: 'none', transition_duration: 0, display_duration: 10000 }, content_revision: JSON.stringify(page), server_now: Date.now() });
      } else {
        const status = await readJSON(endpoint('/status'));
        if (!content || unavailable || status.content_revision !== revision) applyContent(await readJSON(endpoint('/content')));
        else {
          playing = Boolean(status.is_playing);
          serverEpoch = status.server_now;
          clockAt = performance.now();
          if (playing) resumeVideos(); else pauseVideos();
          renderStatus();
        }
      }
      connection.hidden = true;
    } catch (error) {
      if (stopped) return;
      if (error.status === 404) { unavailable = true; pauseVideos(); }
      connection.textContent = 'Восстанавливаем соединение…';
      connection.hidden = false;
      renderStatus();
    } finally {
      if (!stopped) pollTimer = setTimeout(poll, 3000);
    }
  }
  function setRatingPause(paused) {
    ratingPaused = paused;
    document.body.dataset.ratingPaused = String(paused);
    if (paused) pauseVideos(); else { resumeVideos(); tick(); }
  }
  window.addEventListener('message', event => {
    if (event.source !== parent || event.origin !== location.origin || !event.data) return;
    if (event.data.type === 'don:pause') setRatingPause(true);
    if (event.data.type === 'don:resume') setRatingPause(false);
  });
  document.addEventListener('don:resume', () => setRatingPause(false));
  function controls() {
    document.body.classList.add('controls-visible');
    clearTimeout(controlsTimer);
    controlsTimer = setTimeout(() => document.body.classList.remove('controls-visible'), 5000);
  }
  function move(direction) {
    if (!content?.pages.length || ratingPaused || window.donRatingActive || !playing || single) return;
    manualUntil = performance.now() + 15000;
    showSlide((index + direction + content.pages.length) % content.pages.length);
    controls();
  }
  document.getElementById('previous').addEventListener('click', () => move(-1));
  document.getElementById('next').addEventListener('click', () => move(1));
  document.getElementById('previous').hidden = single;
  document.getElementById('next').hidden = single;
  document.getElementById('fullscreen').hidden = parent !== window || !document.fullscreenEnabled;
  document.getElementById('fullscreen').addEventListener('click', () => {
    if (document.fullscreenElement) document.exitFullscreen().catch(() => {});
    else document.documentElement.requestFullscreen().catch(() => {});
  });
  document.addEventListener('pointermove', controls);
  document.addEventListener('pointerdown', controls);
  document.addEventListener('keydown', event => {
    if (event.key === 'ArrowRight') move(1);
    if (event.key === 'ArrowLeft') move(-1);
  });
  let touch;
  document.addEventListener('touchstart', event => { touch = event.touches[0]; }, { passive: true });
  document.addEventListener('touchend', event => {
    if (!touch || !event.changedTouches.length) return;
    const end = event.changedTouches[0];
    const dx = end.clientX - touch.clientX;
    if (Math.abs(dx) > 45 && Math.abs(dx) > Math.abs(end.clientY - touch.clientY)) move(dx < 0 ? 1 : -1);
    touch = null;
  }, { passive: true });
  const clock = setInterval(tick, 200);
  window.addEventListener('pagehide', () => {
    stopped = true;
    clearInterval(clock); clearTimeout(pollTimer); clearTimeout(cleanupTimer); clearTimeout(controlsTimer);
    controller?.abort(); pauseVideos();
  });
  window.addEventListener('pageshow', event => { if (event.persisted) location.reload(); });
  controls(); poll();
})();
