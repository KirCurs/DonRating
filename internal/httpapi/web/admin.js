'use strict';
(() => {
  const $ = (id) => document.getElementById(id);
  const { json, storage, active, scores } = window.DonAPI;
  const cards = new Map();
  const picker = $('device-picker');
  let selectedDevice = storage.get('don-admin-device');
  let deviceSignature = '';
  picker.addEventListener('change', () => {
    selectedDevice = picker.value;
    storage.set('don-admin-device', selectedDevice);
    render();
  });
  const busyDevices = new Set();
  let token = storage.get('don-admin-token');
  let snapshot = null;
  let serverAtReceipt = 0;
  let receivedAt = 0;
  let connected = false;
  let authRequired = false;
  let generation = 0;
  let revision = 0;
  let pollTimer = null;
  let pollController = null;
  let polling = false;
  let stopped = false;
  let lastConnected = null;
  let enrolling = false;
  let choices = new Map();
  let defaultChoice;
  let catalogLoaded = false;
  let catalogController = null;
  let catalogUpdated = -Infinity;
  let catalogError = '';

  function connection(message, good = false) {
    $('admin-connection').textContent = message;
    $('admin-connection').classList.toggle('connected', good);
  }
  function showError(message) {
    $('admin-error').hidden = !message;
    $('admin-error').textContent = message;
  }
  function requireLogin(message = '') {
    generation += 1;
    pollController?.abort();
    snapshot = null;
    lastConnected = null;
    resetCatalog();
    showError('');
    $('enrollment-dialog').close();
    clearEnrollment();
    authRequired = true;
    connected = false;
    $('login-panel').hidden = false;
    $('login-error').hidden = !message;
    $('login-error').textContent = message;
    $('change-access').hidden = true;
    connection('Для управления планшетами нужен ключ доступа.');
    render();
  }
  function createCard(device) {
    const article = document.createElement('article');
    article.className = 'device-card';
    const top = document.createElement('div'); top.className = 'device-card-top';
    const title = document.createElement('h2');
    const badge = document.createElement('span'); badge.className = 'device-badge';
    top.append(title, badge);
    const details = document.createElement('p'); details.className = 'device-details';
    const request = document.createElement('div'); request.className = 'device-request';
    const requestTitle = document.createElement('p'); requestTitle.className = 'device-request-title';
    const requestNote = document.createElement('p'); requestNote.className = 'device-request-note';
    request.append(requestTitle, requestNote);
    const button = document.createElement('button'); button.className = 'button button-primary device-trigger'; button.type = 'button';
    button.addEventListener('click', () => trigger(device.id));
    const link = document.createElement('a'); link.className = 'text-button device-link';
    link.href = '/tablet?device_id=' + encodeURIComponent(device.id); link.target = '_blank'; link.rel = 'noopener noreferrer';
    link.textContent = 'Проверить экран в браузере ↗';
    const playback = document.createElement('div'); playback.className = 'device-playback';
    const label = document.createElement('label'); label.className = 'field-label'; label.textContent = 'Что показывать на планшете';
    const select = document.createElement('select'); label.append(select);
    const apply = document.createElement('button'); apply.className = 'button button-secondary'; apply.type = 'button'; apply.textContent = 'Применить';
    const note = document.createElement('p'); note.className = 'playback-note'; note.setAttribute('role', 'status');
    playback.append(label, apply, note);
    const settings = document.createElement('details'); settings.className = 'device-settings';
    const summary = document.createElement('summary'); summary.textContent = 'Настройки планшета';
    const identity = document.createElement('p'); identity.className = 'device-details'; identity.textContent = 'ID: ' + device.id;
    settings.append(summary, identity, playback, link);
    const currentShow = document.createElement('p'); currentShow.className = 'device-current-show';
    const showName = document.createElement('strong');
    const showState = document.createElement('span');
    currentShow.append(showName, showState);
    article.append(top, details, currentShow, request, button, settings);
    $('device-list').append(article);
    const card = { article, title, badge, details, currentShow, showName, showState, requestTitle, requestNote, button, link, playback, select, apply, note, dirty: false, saving: false, message: '' };
    select.addEventListener('change', () => {
      card.dirty = select.value !== (snapshot?.devices?.find((item) => item.id === device.id)?.slideshow_slug || '');
      card.message = ''; render();
    });
    apply.addEventListener('click', () => assignSlideshow(device.id));
    cards.set(device.id, card);
    return card;
  }
  function showStatus(assigned, choice) {
    if (!connected) return 'Нет связи с сервером. Назначение могло измениться.';
    if (!snapshot.slideshow_configured) return 'Показ слайдов не настроен на сервере.';
    if (!snapshot.slideshow_selection_available || catalogError) return 'Каталог DonPoster недоступен. Проверьте показ на планшете.';
    if (!catalogLoaded) return 'Загружаем каталог DonPoster…';
    if (!choices.size) return 'В DonPoster пока нет плейлистов. Создайте первый в разделе «Плейлисты».';
    if (!choice) return assigned ? 'Плейлист не найден. Выберите другой в настройках планшета.' : 'Плейлист по умолчанию не найден в каталоге. Проверьте настройки показа.';
    if (choice.page_count === 0) return 'Плейлист пуст. Добавьте слайды в DonPoster.';
    if (choice.is_playing === false) return 'Показ на паузе. Нажмите «Запустить» в DonPoster.';
    if (choice.is_playing !== true) return 'Источник не сообщает, включён ли показ.';
    return '';
  }
  function renderPlayback(card, device) {
    const assigned = device.slideshow_slug || '';
    const choice = assigned ? choices.get(assigned) : defaultChoice;
    const name = choice?.name || choice?.slug || assigned;
    card.showName.textContent = 'Плейлист · ' + (name || 'по умолчанию') + (!assigned && name ? ' (по умолчанию)' : '');
    const warning = showStatus(assigned, choice);
    card.currentShow.classList.toggle('warning', Boolean(warning) && !(catalogController && !catalogLoaded && !catalogError));
    const count = Number.isInteger(choice?.page_count) ? ' · Слайдов: ' + choice.page_count : '';
    card.showState.textContent = warning || 'Показ включён в DonPoster' + count;
    card.playback.hidden = !snapshot.slideshow_selection_available;
    if (card.assigned !== assigned || card.choices !== choices) {
      const pending = card.dirty ? card.select.value : assigned;
      const options = [new Option('Плейлист по умолчанию', '')];
      for (const item of choices.values()) {
        const state = item.page_count === 0 ? ' · пуст' : item.is_playing === false ? ' · на паузе' : '';
        options.push(new Option((item.name || item.slug) + state, item.slug));
      }
      for (const slug of new Set([assigned, pending])) {
        if (!slug || choices.has(slug)) continue;
        const option = new Option(slug + (catalogLoaded ? ' · нет в списке' : ''), slug);
        option.disabled = true;
        options.push(option);
      }
      card.select.replaceChildren(...options);
      card.select.value = pending;
      card.dirty = pending !== assigned;
      if (card.assigned !== assigned || card.dirty) card.message = '';
      card.assigned = assigned;
      card.choices = choices;
    }
    const missing = card.dirty && card.select.value && !choices.has(card.select.value);
    card.select.setAttribute('aria-label', 'Плейлист · ' + (device.name || device.id));
    card.select.disabled = !connected || authRequired || card.saving || !catalogLoaded;
    card.apply.disabled = card.select.disabled || !card.dirty || Boolean(missing);
    card.apply.textContent = card.saving ? 'Сохраняем…' : 'Сохранить показ';
    card.apply.setAttribute('aria-label', 'Сохранить показ · ' + (device.name || device.id));
    card.note.classList.toggle('catalog-error', Boolean(missing) && catalogLoaded);
    card.note.textContent = !catalogLoaded ? 'Дождитесь обновления каталога.' :
      missing ? 'Выбранного плейлиста больше нет. Выберите другой.' :
      card.message || (card.dirty ? 'Изменение ещё не сохранено.' : assigned ? 'Назначен отдельный плейлист.' : 'Назначен плейлист по умолчанию.');
  }
  function deviceStatus(device) {
    if (!connected || authRequired) return 'Связь не подтверждена';
    return device.online ? 'В сети' : 'Не в сети';
  }
  function render() {
    const devices = Array.isArray(snapshot?.devices) ? snapshot.devices : [];
    const now = serverAtReceipt + (performance.now() - receivedAt);
    const signature = JSON.stringify(devices.map(device => [device.id, device.name, deviceStatus(device)]));
    if (signature !== deviceSignature) {
      deviceSignature = signature;
      const all = new Option('Все планшеты', '');
      picker.replaceChildren(all, ...devices.map((device) => new Option(
        (device.name || device.id) + ' · ' + device.id + ' · ' + deviceStatus(device), device.id)));
      if (snapshot && selectedDevice && !devices.some((device) => device.id === selectedDevice)) {
        selectedDevice = ''; storage.set('don-admin-device', '');
      }
      picker.value = selectedDevice;
    }
    picker.disabled = !connected || authRequired || devices.length === 0;
    const current = new Set(devices.map((device) => device.id));
    for (const [id, card] of cards) if (!current.has(id)) { card.article.remove(); cards.delete(id); }
    for (const device of devices) {
      const card = cards.get(device.id) || createCard(device);
      card.article.hidden = Boolean(selectedDevice && selectedDevice !== device.id);
      const online = connected && !authRequired && device.online === true;
      const request = device.request;
      const waiting = active(request);
      const busy = busyDevices.has(device.id);
      card.title.textContent = device.name || device.id;
      card.badge.textContent = deviceStatus(device);
      card.badge.classList.toggle('online', online);
      const lastSeen = Date.parse(device.last_seen);
      const age = Math.max(0, Math.floor((now - lastSeen) / 1000));
      const lastContact = !Number.isFinite(age) ? 'Связь ещё не установлена' :
        age < 3 ? 'Последняя связь только что' : age < 60 ? 'Последняя связь ' + age + ' с назад' :
        'Последняя связь ' + new Date(lastSeen).toLocaleString('ru-RU', { day: 'numeric', month: 'short', hour: '2-digit', minute: '2-digit' });
      card.details.textContent = !connected ? 'Ждём ответа сервера оценок.' :
        lastContact + (online ? ' · Сервер оценок доступен' : '. Проверьте подключение планшета.');
      card.button.disabled = !online || waiting || busy || authRequired;
      card.button.textContent = busy ? 'Отправляем приглашение…' : waiting ? 'Ожидаем оценку гостя' : 'Запросить оценку';
      card.button.setAttribute('aria-label', card.button.textContent + ' · ' + (device.name || device.id));
      card.article.setAttribute('aria-busy', String(busy));
      renderPlayback(card, device);
      if (!connected) {
        card.requestTitle.textContent = 'Нет связи с сервером';
        card.requestNote.textContent = 'Статус приглашения обновится после подключения.';
      } else if (request?.status === 'answered' || Number.isInteger(request?.score)) {
        const score = Number(request.score);
        card.requestTitle.textContent = 'Последняя оценка: ' + (score >= 1 && score <= 5 ? score + ' / 5 · ' + scores[score - 1] : 'принята');
        card.requestNote.textContent = online ? 'Можно пригласить следующего гостя.' : 'Дождитесь подключения планшета.';
      } else if (waiting) {
        const seconds = Math.max(0, Math.ceil((Date.parse(request.expires_at) - now) / 1000));
        card.requestTitle.textContent = request.status === 'displayed' ? 'Планшет подтвердил открытие формы' : 'Приглашение отправлено';
        card.requestNote.textContent = seconds > 0 ? 'Осталось около ' + Math.min(seconds, snapshot?.request_ttl_seconds || 30) + ' с' : 'Завершаем приглашение…';
      } else if (request?.status === 'expired') {
        card.requestTitle.textContent = 'Время ответа истекло';
        card.requestNote.textContent = online ? 'При необходимости пригласите гостя ещё раз.' : 'Дождитесь подключения планшета.';
      } else {
        card.requestTitle.textContent = online ? 'Готов к следующему гостю' : 'Планшет не в сети';
        card.requestNote.textContent = online ? 'Одна оценка — одно приглашение.' : 'Запрос оценки станет доступен после восстановления связи.';
      }
    }
    $('empty-devices').hidden = !snapshot || devices.length !== 0;
    $('reception-workspace').hidden = !snapshot || authRequired;
    $('device-summary').textContent = connected && !authRequired ? `В сети: ${devices.filter(device => device.online).length} из ${devices.length} · состояние обновляется автоматически` : 'Связь потеряна. Данные могут быть устаревшими.';
    $('open-enrollment').disabled = !connected || authRequired;
    $('empty-enroll').disabled = !connected || authRequired;
    $('device-list').setAttribute('aria-busy', String(!snapshot && !authRequired));
    if (snapshot?.request_ttl_seconds) $('request-ttl').textContent = String(snapshot.request_ttl_seconds);
    $('change-access').hidden = !token || authRequired;
    $('enrollment-panel').hidden = authRequired;
    $('enroll-device').disabled = !connected || authRequired || enrolling;
    $('catalog-controls').hidden = !connected || authRequired || !snapshot?.slideshow_selection_available;
    $('refresh-slideshows').disabled = Boolean(catalogController);
    $('catalog-status').classList.toggle('catalog-error', Boolean(catalogError));
    $('catalog-status').textContent = catalogController ? 'Обновляем список…' : catalogError || 'Каталог DonPoster обновляется каждые 30 секунд.';
  }
  function resetCatalog() {
    catalogController?.abort();
    catalogController = null;
    catalogUpdated = -Infinity;
    catalogError = '';
    catalogLoaded = false;
    choices = new Map();
    defaultChoice = undefined;
  }
  async function loadCatalog() {
    if (catalogController || !connected || authRequired || !snapshot?.slideshow_selection_available) return;
    const controller = new AbortController();
    catalogController = controller;
    catalogUpdated = performance.now();
    render();
    try {
      const data = await json('/api/admin/slideshows', { token, signal: controller.signal });
      if (catalogController !== controller || stopped) return;
      if (!Array.isArray(data) || data.some(item => !item?.slug)) throw new Error('Не удалось прочитать список плейлистов.');
      choices = new Map(data.map(item => [item.slug, item]));
      defaultChoice = data.find(item => item.is_default === true);
      catalogLoaded = true; catalogError = '';
    } catch (error) {
      if (catalogController !== controller || stopped) return;
      if (error.status === 401) requireLogin('Ключ доступа не принят.');
      else {
        choices = new Map(); defaultChoice = undefined; catalogLoaded = false;
        catalogError = error.message + ' Нажмите «Обновить список плейлистов» для повтора.';
      }
    } finally {
      if (catalogController === controller) catalogController = null;
      if (!stopped) render();
    }
  }
  async function assignSlideshow(id) {
    const card = cards.get(id);
    if (!card || card.apply.disabled || card.playback.hidden) return;
    const attempt = generation, slug = card.select.value;
    card.saving = true; card.message = ''; render();
    try {
      const data = await json('/api/admin/devices/' + encodeURIComponent(id) + '/slideshow', { method: 'PUT', token, body: JSON.stringify({ slug }) });
      if (attempt !== generation || stopped) return;
      revision += 1;
      const device = snapshot?.devices?.find((item) => item.id === id);
      if (device) device.slideshow_slug = data.slideshow_slug;
      card.dirty = false; card.assigned = data.slideshow_slug;
      card.message = 'Назначение сохранено. Проверьте показ на планшете.';
    } catch (error) {
      if (attempt !== generation || stopped) return;
      if (error.status === 401) requireLogin('Ключ доступа не принят.');
      else {
        card.message = error.message;
        if (error.code === 'unknown_slideshow' || error.code === 'catalog_unavailable') void loadCatalog();
      }
    } finally { card.saving = false; if (!stopped) render(); }
  }
  $('refresh-slideshows').addEventListener('click', loadCatalog);
  async function trigger(deviceId) {
    const device = snapshot?.devices?.find((item) => item.id === deviceId);
    if (!connected || authRequired || !device?.online || active(device.request) || busyDevices.has(deviceId)) return;
    const attempt = generation;
    busyDevices.add(deviceId); showError(''); render();
    try {
      const request = await json('/request', { method: 'POST', token, body: JSON.stringify({ device_id: deviceId }) });
      if (attempt !== generation) return;
      revision += 1;
      const currentDevice = snapshot?.devices?.find((item) => item.id === deviceId);
      if (currentDevice) currentDevice.request = request;
      render();
    } catch (error) {
      if (attempt !== generation) return;
      if (error.status === 401) requireLogin('Ключ доступа не принят. Введите его ещё раз.');
      else {
        showError(error.message);
        if (!error.status) { connected = false; resetCatalog(); connection('Нет связи с сервером. Данные на экране могут быть устаревшими.'); }
      }
    } finally {
      busyDevices.delete(deviceId); render();
      if (!polling && !authRequired) schedule(0);
    }
  }
  function schedule(delay = 1000) {
    clearTimeout(pollTimer);
    if (!stopped && !authRequired) pollTimer = setTimeout(poll, delay);
  }
  async function poll() {
    if (polling || stopped || authRequired) return;
    polling = true;
    const attempt = generation;
    const readRevision = revision;
    const controller = new AbortController(); pollController = controller;
    try {
      const data = await json('/api/admin/state', { token, signal: controller.signal });
      if (attempt !== generation || readRevision !== revision || stopped) return;
      if (!Array.isArray(data.devices)) throw new Error('Не удалось прочитать список планшетов.');
      const assignedChanged = data.devices.some(device =>
        cards.has(device.id) && cards.get(device.id).assigned !== (device.slideshow_slug || ''));
      // Anchor every countdown to server time, including renders between polls.
      const serverTime = Date.parse(data.server_now);
      serverAtReceipt = Number.isFinite(serverTime) ? serverTime : Date.now();
      receivedAt = performance.now();
      snapshot = data; connected = true; lastConnected = new Date();
      if (!data.slideshow_selection_available && (catalogLoaded || catalogController || catalogError)) resetCatalog();
      $('login-panel').hidden = true;
      connection('Связь с сервером установлена · обновляем каждую секунду', true);
      if (data.slideshow_selection_available && !catalogController && (assignedChanged || performance.now() - catalogUpdated >= 30000)) void loadCatalog();
      else render();
    } catch (error) {
      if (attempt !== generation || readRevision !== revision || stopped || error.name === 'AbortError') return;
      if (error.status === 401) requireLogin();
      else {
        if (connected) resetCatalog();
        connected = false;
        const last = lastConnected ? ' Последнее обновление — ' + lastConnected.toLocaleTimeString('ru-RU', { hour: '2-digit', minute: '2-digit', second: '2-digit' }) + '.' : '';
        connection('Нет связи с сервером.' + last + ' Пробуем подключиться снова.');
        render();
      }
    } finally {
      if (pollController === controller) pollController = null;
      polling = false;
      schedule();
    }
  }
  function clearEnrollment() {
    $('tablet-link').value = ''; $('enrollment-result').hidden = true;
    $('tablet-qr').replaceChildren(); $('tablet-qr-panel').hidden = true; $('tablet-qr-error').hidden = true;
    $('enrollment-error').hidden = true; $('copy-status').textContent = '';
  }
  function openEnrollment() {
    if (!connected || authRequired) return;
    if (!$('enrollment-dialog').open) $('enrollment-dialog').showModal();
    $('device-name').focus();
  }
  $('open-enrollment').addEventListener('click', openEnrollment);
  $('empty-enroll').addEventListener('click', openEnrollment);
  $('close-enrollment').addEventListener('click', () => $('enrollment-dialog').close());
  $('enrollment-form').addEventListener('submit', async (event) => {
    event.preventDefault();
    if (!connected || authRequired || enrolling) return;
    const name = $('device-name').value.trim();
    if (!name) return;
    const attempt = generation;
    enrolling = true; clearEnrollment(); render();
    try {
      const data = await json('/api/admin/devices', { method: 'POST', token, body: JSON.stringify({ name }) });
      if (attempt !== generation || stopped) return;
      const url = new URL(data.tablet_url, location.origin);
      if (url.origin !== location.origin || url.pathname !== '/tablet') throw new Error('Некорректная ссылка планшета');
      $('tablet-link').value = url.href; $('enrollment-result').hidden = false;
      const qrReady = window.DonEnrollmentQR?.render($('tablet-qr'), url.href) === true;
      $('tablet-qr-panel').hidden = !qrReady;
      $('tablet-qr-error').hidden = qrReady;
      $('enrollment-local-note').hidden = !['localhost', '127.0.0.1', '[::1]'].includes(location.hostname);
      $('device-name').value = '';
      selectedDevice = data.id; storage.set('don-admin-device', selectedDevice);
      // Do not render against an older snapshot: that would reset the new selection.
      revision += 1;
      if (snapshot?.devices) snapshot.devices.push({ id: data.id, name: data.name, online: false, request: null });
    } catch (error) {
      if (attempt !== generation || stopped) return;
      if (error.status === 401) requireLogin('Ключ доступа не принят.');
      else { $('enrollment-error').textContent = error.message; $('enrollment-error').hidden = false; }
    } finally {
      enrolling = false; render(); if (!polling && !authRequired) schedule(0);
    }
  });
  $('copy-tablet-link').addEventListener('click', async () => {
    const value = $('tablet-link').value;
    if (!value) return;
    try {
      if (!navigator.clipboard) throw new Error('Clipboard unavailable');
      await navigator.clipboard.writeText(value);
      $('copy-status').textContent = 'Ссылка скопирована';
    } catch {
      $('tablet-link').focus(); $('tablet-link').select();
      $('copy-status').textContent = 'Скопируйте выделенную ссылку вручную';
    }
  });
  $('login-form').addEventListener('submit', (event) => {
    event.preventDefault();
    const value = $('admin-token').value.trim();
    if (!value) return;
    token = value; storage.set('don-admin-token', token); $('admin-token').value = '';
    generation += 1; revision += 1; authRequired = false;
    $('login-error').hidden = true; $('login-panel').hidden = true;
    connection('Проверяем ключ доступа…');
    pollController?.abort();
    schedule(0);
  });
  $('change-access').addEventListener('click', () => {
    clearTimeout(pollTimer);
    requireLogin(); $('admin-token').focus();
  });
  window.addEventListener('pageshow', (event) => { if (event.persisted) location.reload(); });
  window.addEventListener('pagehide', () => { stopped = true; clearTimeout(pollTimer); pollController?.abort(); catalogController?.abort(); });
  render(); schedule(0);
})();
