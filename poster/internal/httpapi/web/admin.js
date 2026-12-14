'use strict';

const $ = id => document.getElementById(id);
const clone = value => JSON.parse(JSON.stringify(value));
let csrf = '';
let section = 'slideshows';
let pages = [];
let slideshows = [];
let selectedPageIDs = [];
let editingSlideshow = null;
let editingPage = null;
let selectedElement = -1;
let dirty = false;
let uploadTarget = '';
let uploading = false;
let notificationTimer;
let assignedDevices = null;
let listRequest = 0;

function node(tag, attributes = {}, ...children) {
  const element = document.createElement(tag);
  for (const [key, value] of Object.entries(attributes)) {
    if (key === 'className') element.className = value;
    else element.setAttribute(key, value);
  }
  element.append(...children);
  return element;
}

function notify(message, error = false) {
  clearTimeout(notificationTimer);
  $('notification').textContent = message;
  $('notification').classList.toggle('error-toast', error);
  $('notification').hidden = false;
  notificationTimer = setTimeout(() => { $('notification').hidden = true; }, error ? 8000 : 3500);
}

async function api(path, options = {}) {
  const headers = { ...options.headers };
  if (options.body && !(options.body instanceof FormData)) headers['Content-Type'] = 'application/json';
  if (options.method && options.method !== 'GET') headers['X-CSRF-Token'] = csrf;
  let response;
  try {
    response = await fetch(path, { ...options, headers, credentials: 'same-origin' });
  } catch {
    throw new Error('Нет связи с сервером. Проверьте соединение и повторите действие.');
  }
  const data = await response.json().catch(() => ({}));
  if (!response.ok) { const error = new Error(data.error || `Сервер вернул ошибку ${response.status}`); error.status = response.status; throw error; }
  return data;
}

function send(path, method, input) {
  return api(path, { method, body: JSON.stringify(input) });
}

async function run(button, operation) {
  button.disabled = true;
  try {
    await operation();
  } catch (error) {
    notify(error.message, true);
  } finally {
    button.disabled = false;
  }
}

function button(label, operation, className = 'secondary', title = '') {
  const result = node('button', { type: 'button', className }, label);
  if (title) { result.title = title; result.setAttribute('aria-label', title); }
  result.addEventListener('click', () => run(result, operation));
  return result;
}

function pageByID(id) {
  return pages.find(page => Number(page.id) === Number(id));
}

function thumbnail(page) {
  const frame = node('div', { className: 'thumb' });
  if (!page) {
    frame.append(node('div', { className: 'thumb-fallback' }, 'Нет слайда'));
    return frame;
  }
  if (['image', 'video'].includes(page.background_type) && validMediaURL(page.background_value)) {
    const media = node(page.background_type === 'image' ? 'img' : 'video', {
      src: page.background_value, ...(page.background_type === 'image' ? { alt: '', loading: 'lazy' } : { muted: '', preload: 'metadata' })
    });
    media.addEventListener('error', () => {
      frame.replaceChildren(node('div', { className: 'thumb-fallback' }, 'Материал недоступен'));
    });
    frame.append(media);
  } else {
    const fallback = node('div', { className: 'thumb-fallback' }, page.title || page.name || 'Слайд');
    if (validColor(page.background_value)) fallback.style.backgroundColor = page.background_value;
    frame.append(fallback);
  }
  return frame;
}

function validMediaURL(value) {
  if (typeof value !== 'string' || !value) return false;
  try {
    const parsed = new URL(value, location.origin);
    return ['http:', 'https:'].includes(parsed.protocol) && !parsed.username && !parsed.password;
  } catch { return false; }
}

function validColor(value) {
  return typeof value === 'string' && /^#(?:[0-9a-f]{3}|[0-9a-f]{6}|[0-9a-f]{8})$/i.test(value);
}

async function loadData() {
  const request = ++listRequest;
  if (section === 'tablets') {
    const shows = await api('/api/admin/slideshows');
    if (request !== listRequest) return;
    slideshows = shows;
    await window.PosterTablets.load();
    return;
  }
  const result = await Promise.all([api('/api/admin/pages'), api('/api/admin/slideshows'), api('/api/admin/tablets').catch(() => null)]);
  if (request !== listRequest) return;
  [pages, slideshows] = result;
  assignedDevices = Array.isArray(result[2]?.devices) ? result[2].devices : null;
  $('load-error').hidden = true;
  renderList();
}

function renderList() {
  if (section === 'tablets') { window.PosterTablets.render(); return; }
  const searching = $('search').value.trim().toLocaleLowerCase();
  const source = section === 'slideshows' ? slideshows : pages;
  const visible = source.filter(record => record.name.toLocaleLowerCase().includes(searching));
  $('record-count').textContent = `${visible.length} из ${source.length}`;
  $('list').className = section === 'slideshows' ? 'slideshow-list' : 'pages-grid';
  $('list').replaceChildren(...visible.map(section === 'slideshows' ? slideshowCard : pageCard));
  if (!visible.length) {
    const empty = node('div', { className: 'empty' },
      node('h2', {}, searching ? 'Ничего не найдено' : section === 'slideshows' ? 'Плейлистов пока нет' : 'Добавьте первый слайд'),
      node('p', {}, searching ? 'Попробуйте другое название или очистите поиск.' : section === 'slideshows' ? 'Сначала подготовьте слайды, затем объедините их в плейлист.' : 'Загрузите фото или видео. После сохранения его можно добавить в плейлист.'));
    if (!searching) empty.append(button(section === 'slideshows' && pages.length ? 'Создать плейлист' : 'Добавить слайд', () => section === 'slideshows' && pages.length ? openSlideshow() : openPage(), 'primary'));
    $('list').append(empty);
  }
}

function slideshowCard(slideshow) {
  const filmstrip = node('div', { className: 'filmstrip' });
  const previewPages = slideshow.page_ids.map(pageByID).filter(Boolean).slice(0, 4);
  for (const page of previewPages) filmstrip.append(thumbnail(page));
  if (!previewPages.length) filmstrip.append(node('div', { className: 'thumb-fallback' }, 'Нет доступных слайдов'));
  const playing = Boolean(slideshow.is_playing);
  const heading = node('div', { className: 'card-heading' },
    node('h2', {}, slideshow.name), node('span', { className: 'playback-state' + (playing ? '' : ' paused') }, playing ? 'Показ включён' : 'Показ на паузе'));
  const actions = node('div', { className: 'card-actions' },
    button('Редактировать', () => openSlideshow(slideshow)),
    button(playing ? 'Приостановить' : 'Запустить', async () => {
      await send(`/api/admin/slideshows/${slideshow.id}/${playing ? 'stop' : 'play'}`, 'POST', { version: slideshow.version });
      await loadData();
    }),
    node('a', { className: 'secondary preview-link', href: '/slideshow/' + encodeURIComponent(slideshow.slug), target: '_blank', rel: 'noopener' }, 'Предпросмотр'),
    button('Выбрать экраны', () => openSection('tablets', slideshow)),
    node('span', { className: 'spacer' }));
  const position = slideshows.findIndex(item => item.id === slideshow.id);
  const up = button('↑', () => reorderSlideshow(position, -1), 'icon-button', 'Поднять плейлист');
  const down = button('↓', () => reorderSlideshow(position, 1), 'icon-button', 'Опустить плейлист');
  up.disabled = position === 0;
  down.disabled = position === slideshows.length - 1;
  actions.append(up, down, button('×', async () => {
    if (!await confirmDelete(slideshow.name, 'Плейлист будет удалён. Сами слайды сохранятся.')) return;
    await send(`/api/admin/slideshows/${slideshow.id}`, 'DELETE', { version: slideshow.version });
    await loadData();
    notify('Плейлист удалён');
  }, 'icon-button', 'Удалить плейлист'));
  return node('article', { className: 'slideshow-card' }, filmstrip,
    node('div', { className: 'slideshow-info' }, heading,
      node('span', { className: 'card-meta' }, `Слайдов: ${slideshow.page_ids.length} · ${Number(slideshow.display_duration || 0) / 1000} сек. на слайд`),
      node('span', { className: 'card-meta assignment-meta' }, assignedDevices === null ? 'Назначение планшетам — в разделе «Экраны»' : 'Назначен отдельно: ' + (assignedDevices.filter(device => device.slideshow_slug === slideshow.slug).map(device => device.name || device.id).join(', ') || 'нет экранов (показ по умолчанию не учитывается)')), actions));
}

function pageCard(page) {
  const actions = node('div', { className: 'card-actions' },
    button('Редактировать', () => openPage(page.id)),
    node('a', { className: 'secondary preview-link', href: '/page/' + page.id, target: '_blank', rel: 'noopener' }, 'Просмотр'),
    button('⧉', async () => {
      await send(`/api/admin/pages/${page.id}/duplicate`, 'POST', { version: page.version });
      await loadData();
      notify('Копия слайда создана');
    }, 'icon-button', 'Создать копию слайда'),
    button('×', async () => {
      const used = slideshows.filter(item => item.page_ids.some(id => Number(id) === Number(page.id))).length;
      const message = used ? `Слайд также будет убран из плейлистов (${used}). Остальные слайды сохранятся.` : 'Слайд будет удалён из библиотеки.';
      if (!await confirmDelete(page.name, message)) return;
      await send(`/api/admin/pages/${page.id}`, 'DELETE', { version: page.version });
      await loadData();
      notify('Слайд удалён');
    }, 'icon-button', 'Удалить слайд'));
  return node('article', { className: 'page-card' }, thumbnail(page),
    node('div', { className: 'page-card-body' }, node('h2', {}, page.name),
      node('span', { className: 'card-meta' }, ({ color: 'Цветной фон', image: 'Изображение', video: 'Видео' })[page.background_type] || 'Слайд'), actions));
}

async function reorderSlideshow(index, direction) {
  const ordered = [...slideshows];
  [ordered[index], ordered[index + direction]] = [ordered[index + direction], ordered[index]];
  await send('/api/admin/slideshows/reorder', 'POST', { items: ordered.map(item => ({ id: item.id, version: item.version })) });
  await loadData();
}

function confirmDelete(name, message) {
  $('confirm-title').textContent = `Удалить «${name}»?`;
  $('confirm-message').textContent = message;
  const dialog = $('confirm-dialog');
  dialog.returnValue = '';
  dialog.showModal();
  return new Promise(resolve => dialog.addEventListener('close', () => resolve(dialog.returnValue === 'confirm'), { once: true }));
}

function openSlideshow(slideshow = null) {
  editingSlideshow = slideshow ? clone(slideshow) : null;
  selectedPageIDs = (slideshow?.page_ids || []).map(Number);
  $('slideshow-form').reset();
  $('slideshow-form').querySelector('.advanced-options').open = false;
  $('slideshow-title').textContent = slideshow ? 'Редактировать плейлист' : 'Новый плейлист';
  $('slideshow-name').value = slideshow?.name || '';
  $('slideshow-slug').value = slideshow?.slug || '';
  $('slideshow-slug').required = Boolean(slideshow);
  $('slideshow-transition').value = slideshow?.transition_type || 'fade';
  $('slideshow-duration').value = (slideshow?.display_duration || 10000) / 1000;
  $('slideshow-transition-duration').value = (slideshow?.transition_duration ?? 1000) / 1000;
  $('slideshow-error').textContent = '';
  $('available-pages').replaceChildren(...pages.map(page => node('option', { value: page.id }, page.name)));
  $('add-page').disabled = !pages.length;
  $('no-library-pages').hidden = pages.length > 0;
  renderSelectedPages();
  dirty = false;
  $('slideshow-dialog').showModal();
  $('slideshow-dialog').querySelector('.dialog-body').scrollTop = 0;
  $('selected-pages').scrollTop = 0;
}

function renderSelectedPages() {
  $('selected-count').textContent = `Добавлено: ${selectedPageIDs.length}`;
  $('selected-pages').replaceChildren(...selectedPageIDs.map((id, index) => {
    const page = pageByID(id);
    const row = node('div', { className: 'selected-row' + (page ? '' : ' missing') },
      node('span', { className: 'position' }, String(index + 1)),
      node('span', { className: 'page-label' }, page?.name || `Слайд ${id} недоступен`));
    const up = button('↑', () => moveSelectedPage(index, -1), 'icon-button', 'Поднять слайд');
    const down = button('↓', () => moveSelectedPage(index, 1), 'icon-button', 'Опустить слайд');
    up.disabled = index === 0;
    down.disabled = index === selectedPageIDs.length - 1;
    row.append(up, down, button('×', () => { selectedPageIDs.splice(index, 1); dirty = true; renderSelectedPages(); }, 'icon-button', 'Убрать слайд из плейлиста'));
    return row;
  }));
  if (!selectedPageIDs.length) $('selected-pages').append(node('p', { className: 'subtle' }, 'Пока пусто. Выберите слайд выше и нажмите «Добавить».'));
}

function moveSelectedPage(index, direction) {
  [selectedPageIDs[index], selectedPageIDs[index + direction]] = [selectedPageIDs[index + direction], selectedPageIDs[index]];
  dirty = true;
  renderSelectedPages();
}

async function openPage(id = null) {
  editingPage = id ? await api(`/api/admin/pages/${id}`) : {
    name: '', title: '', background_type: 'color', background_value: '#e7e8df',
    elements: [], transition_type: 'fade', transition_duration: 1000, display_duration: 10000
  };
  $('page-form').reset();
  $('page-form').querySelectorAll('details').forEach(details => { details.open = false; });
  $('page-title').textContent = id ? 'Редактировать слайд' : 'Новый слайд';
  $('page-name').value = editingPage.name;
  $('page-heading').value = editingPage.title || '';
  $('page-background-type').value = editingPage.background_type || 'color';
  $('page-color').value = /^#[0-9a-f]{6}$/i.test(editingPage.background_value) ? editingPage.background_value : '#e7e8df';
  $('page-background-url').value = editingPage.background_type !== 'color' ? editingPage.background_value || '' : '';
  $('page-error').textContent = '';
  $('page-save-status').textContent = id ? 'Изменения появятся после сохранения' : '';
  selectedElement = -1;
  dirty = false;
  updateBackgroundControls();
  selectElement(-1);
  $('page-dialog').showModal();
  renderCanvas();
}

function updateBackgroundControls() {
  const color = $('page-background-type').value === 'color';
  $('color-label').hidden = !color;
  $('background-url-label').hidden = color;
  const value = $('page-background-url').value;
  $('background-file-status').textContent = color ? 'Для показа ролика или фотографии загрузите файл выше.' : value ? 'Файл выбран. Сохраните слайд, чтобы применить изменения.' : 'Выберите файл кнопкой «Загрузить фото или видео».';
  $('upload-background').textContent = !color && value ? 'Заменить фото или видео' : 'Загрузить фото или видео';
}

function updatePageDraft() {
  editingPage.name = $('page-name').value;
  editingPage.title = $('page-heading').value;
  editingPage.background_type = $('page-background-type').value;
  editingPage.background_value = editingPage.background_type === 'color' ? $('page-color').value : $('page-background-url').value.trim();
}

function renderCanvas() {
  const canvas = $('canvas');
  canvas.replaceChildren();
  canvas.style.backgroundColor = validColor(editingPage.background_value) ? editingPage.background_value : '#e7e8df';
  if (['image', 'video'].includes(editingPage.background_type) && validMediaURL(editingPage.background_value)) {
    const media = node(editingPage.background_type === 'image' ? 'img' : 'video', { className: 'background-media', src: editingPage.background_value });
    if (media.tagName === 'VIDEO') { media.muted = true; media.loop = true; media.autoplay = true; media.playsInline = true; }
    canvas.append(media);
  }
  for (const [index, element] of editingPage.elements.entries()) {
    const item = node('div', { className: 'canvas-element' + (index === selectedElement ? ' selected' : ''), tabindex: '0', role: 'button', 'aria-label': `Выбрать элемент ${index + 1}` });
    item.style.left = `${Number(element.x) || 0}%`;
    item.style.top = `${Number(element.y) || 0}%`;
    item.style.width = `${Number(element.width) || 40}%`;
    item.style.height = `${Number(element.height) || 20}%`;
    item.style.zIndex = String(Number(element.zIndex) || index + 1);
    if (element.type === 'text') {
      item.textContent = element.content || '';
      item.style.fontSize = `${(Number(element.fontSize) || 32) / 19.2}cqw`;
      item.style.color = validColor(element.color) ? element.color : '#ffffff';
      item.style.fontWeight = element.fontWeight || 'normal';
      item.style.fontStyle = element.fontStyle || 'normal';
      item.style.textDecoration = element.textDecoration || 'none';
      item.style.textAlign = element.textAlign || 'left';
    } else if (validMediaURL(element.src)) {
      const media = node(element.type === 'video' ? 'video' : 'img', { src: element.src });
      if (media.tagName === 'VIDEO') { media.muted = true; media.loop = true; media.autoplay = true; media.playsInline = true; }
      item.append(media);
    }
    item.addEventListener('click', () => selectElement(index));
    item.addEventListener('keydown', event => { if (event.key === 'Enter' || event.key === ' ') { event.preventDefault(); selectElement(index); } });
    canvas.append(item);
  }
}

function renderElementList() {
  $('elements-list').replaceChildren(...editingPage.elements.map((element, index) => {
    const label = element.type === 'text' ? element.content || 'Текст' : element.type === 'video' ? 'Видео' : 'Изображение';
    return button(`${index + 1}. ${label.slice(0, 50)}`, () => selectElement(index), 'element-button' + (selectedElement === index ? ' selected' : ''));
  }));
}

function selectElement(index) {
  selectedElement = index;
  const element = editingPage.elements[index];
  $('element-fields').hidden = !element;
  if (element) {
    $('layout-options').open = true;
    const text = element.type === 'text';
    $('element-title').textContent = `Элемент ${index + 1}`;
    $('element-text-label').hidden = !text;
    $('element-type-fields').hidden = !text;
    $('element-url-label').hidden = text;
    $('element-as-background').hidden = text;
    $('element-layout-note').hidden = text;
    $('element-text').value = element.content || '';
    $('element-font-size').value = Number(element.fontSize) || 32;
    $('element-color').value = /^#[0-9a-f]{6}$/i.test(element.color) ? element.color : '#ffffff';
    $('element-url').value = element.src || '';
    for (const field of ['x', 'y', 'width', 'height']) $('element-' + field).value = element[field] ?? (field === 'width' ? 40 : field === 'height' ? 20 : 0);
  }
  renderElementList();
  renderCanvas();
}

function addElement(element) {
  editingPage.elements.push({ id: Date.now() + '-' + Math.random().toString(16).slice(2), x: 10, y: 10, width: 40, height: 20, zIndex: editingPage.elements.length + 1, ...element });
  dirty = true;
  selectElement(editingPage.elements.length - 1);
}

function showLogin() {
  listRequest++;
  window.PosterTablets?.stop();
  $('list').replaceChildren();
  $('workspace').hidden = true;
  $('login-screen').hidden = false;
  $('password').focus();
}

async function showWorkspace() {
  $('login-screen').hidden = true;
  $('workspace').hidden = false;
  try { await loadData(); } catch (error) { $('load-error').textContent = error.message; $('load-error').hidden = false; }
}

$('login-form').addEventListener('submit', async event => {
  event.preventDefault();
  const submit = event.submitter;
  submit.disabled = true;
  $('login-error').textContent = '';
  try {
    const result = await send('/admin/login', 'POST', { password: $('password').value });
    csrf = result.csrf_token;
    $('password').value = '';
    await showWorkspace();
  } catch (error) { $('login-error').textContent = error.message; }
  finally { submit.disabled = false; }
});

$('logout').addEventListener('click', () => run($('logout'), async () => {
  if (dirty && !window.confirm('Выйти без сохранения изменений?')) return;
  await send('/admin/logout', 'POST', {});
  document.querySelectorAll('dialog[open]').forEach(dialog => dialog.close());
  csrf = '';
  dirty = false;
  showLogin();
}));

for (const target of ['slideshows', 'pages', 'tablets']) {
  $('nav-' + target).addEventListener('click', () => openSection(target));
}

async function openSection(target, selected = null) {
  window.PosterTablets?.stop();
  section = target;
  $('list').replaceChildren();
  $('record-count').textContent = 'Загрузка…';
  $('load-error').hidden = true;
  $('search').value = '';
  $('section-title').textContent = ({slideshows:'Плейлисты', pages:'Слайды', tablets:'Экраны'})[target];
  $('section-description').textContent = ({slideshows:'Объедините слайды в последовательность для показа', pages:'Фото, видео и готовые макеты для ваших плейлистов', tablets:'Назначьте каждому планшету свой плейлист'})[target];
  $('section-hint').textContent = ({slideshows:'Сохранить плейлист недостаточно: запустите его и назначьте экранам. На карточке виден статус показа.', pages:'Слайд — один экран с фото, видео или текстом. Изменения в нём появятся во всех плейлистах, где он используется.', tablets:'Выберите плейлист и нажмите «Сохранить показ». Новые планшеты подключаются в админке ресепшена RatingDon.'})[target];
  $('create').textContent = ({slideshows:'+ Новый плейлист', pages:'+ Новый слайд', tablets:'Обновить'})[target];
  for (const nav of ['slideshows', 'pages', 'tablets']) {
    $('nav-' + nav).classList.toggle('active', nav === target);
    if (nav === target) $('nav-' + nav).setAttribute('aria-current', 'page');
    else $('nav-' + nav).removeAttribute('aria-current');
  }
  document.querySelectorAll('[data-section]').forEach(step => {
    step.classList.toggle('current', step.dataset.section === target);
    if (step.dataset.section === target) step.setAttribute('aria-current', 'step');
    else step.removeAttribute('aria-current');
  });
  if (selected) window.PosterTablets.choose(selected);
  try { await loadData(); } catch (error) { notify(error.message, true); }
}
document.querySelectorAll('[data-section]').forEach(step => step.addEventListener('click', () => $('nav-' + step.dataset.section).click()));
$('search').addEventListener('input', renderList);
$('create').addEventListener('click', () => run($('create'), () => section === 'tablets' ? loadData() : section === 'slideshows' ? openSlideshow() : openPage()));

function closeEditor(dialog) {
  if (uploading) { notify('Дождитесь завершения загрузки материала'); return; }
  if (dirty && !window.confirm('Закрыть без сохранения изменений?')) return;
  dirty = false;
  dialog.close();
  $('canvas').replaceChildren();
}
document.querySelectorAll('.close-dialog').forEach(control => control.addEventListener('click', () => closeEditor(control.closest('dialog'))));
for (const id of ['page-dialog', 'slideshow-dialog']) {
  $(id).addEventListener('cancel', event => { event.preventDefault(); closeEditor($(id)); });
}
window.addEventListener('beforeunload', event => { if (dirty || uploading) { event.preventDefault(); event.returnValue = ''; } });
$('slideshow-form').addEventListener('input', () => { dirty = true; });
$('add-page').addEventListener('click', () => {
  selectedPageIDs.push(Number($('available-pages').value));
  dirty = true;
  renderSelectedPages();
  $('selected-pages').scrollTop = $('selected-pages').scrollHeight;
  notify('Слайд добавлен. Сохраните плейлист, чтобы применить изменение.');
});

$('slideshow-form').addEventListener('submit', async event => {
  event.preventDefault();
  const submit = event.submitter;
  submit.disabled = true;
  $('slideshow-error').textContent = '';
  try {
    const input = {
      name: $('slideshow-name').value, slug: $('slideshow-slug').value.trim(), page_ids: selectedPageIDs,
      transition_type: $('slideshow-transition').value,
      display_duration: Math.round(Number($('slideshow-duration').value) * 1000),
      transition_duration: Math.round(Number($('slideshow-transition-duration').value) * 1000), version: editingSlideshow?.version || 0
    };
    await send('/api/admin/slideshows' + (editingSlideshow ? '/' + editingSlideshow.id : ''), editingSlideshow ? 'PUT' : 'POST', input);
    dirty = false;
    $('slideshow-dialog').close();
    await loadData();
    notify('Плейлист сохранён. Проверьте запуск и назначьте его в разделе «Экраны».');
  } catch (error) { $('slideshow-error').textContent = error.message; }
  finally { submit.disabled = false; }
});

$('page-form').addEventListener('input', event => {
  dirty = true;
  const element = editingPage.elements[selectedElement];
  if (event.target.id.startsWith('element-') && element) {
    if (element.type === 'text') {
      element.content = $('element-text').value;
      element.fontSize = Number($('element-font-size').value);
      element.color = $('element-color').value;
    } else element.src = $('element-url').value.trim();
    for (const field of ['x', 'y', 'width', 'height']) element[field] = Number($('element-' + field).value);
    renderElementList();
  } else updatePageDraft();
  updateBackgroundControls();
  renderCanvas();
});
$('add-text').addEventListener('click', () => addElement({ type: 'text', content: 'Новый текст', fontSize: 48, color: '#26382e', fontWeight: 'normal', fontStyle: 'normal', textDecoration: 'none', textAlign: 'left' }));
$('remove-element').addEventListener('click', () => { editingPage.elements.splice(selectedElement, 1); dirty = true; selectElement(-1); });
$('element-as-background').addEventListener('click', () => {
  const element = editingPage?.elements[selectedElement];
  if (!element || !['image', 'video'].includes(element.type) || !validMediaURL(element.src)) return;
  updatePageDraft();
  editingPage.background_type = element.type;
  editingPage.background_value = element.src;
  editingPage.elements.splice(selectedElement, 1);
  $('page-background-type').value = editingPage.background_type;
  $('page-background-url').value = editingPage.background_value;
  dirty = true;
  updateBackgroundControls();
  selectElement(-1);
});
for (const [id, target] of [['upload-background', 'background'], ['add-image', 'element']]) {
  $(id).addEventListener('click', () => { uploadTarget = target; $('upload-file').value = ''; $('upload-file').click(); });
}
$('upload-file').addEventListener('change', async () => {
  const file = $('upload-file').files[0];
  if (!file) return;
  if (file.size > 200 * 1024 * 1024) { notify('Максимальный размер файла — 200 МБ', true); return; }
  uploading = true;
  const target = uploadTarget;
  $('upload-background').disabled = true;
  $('add-image').disabled = true;
  try {
    notify('Загружаем материал…');
    const body = new FormData();
    body.append('file', file);
    const result = await api('/api/admin/upload', { method: 'POST', body });
    if (target === 'background') {
      if (!$('page-name').value.trim()) $('page-name').value = file.name.replace(/\.[^.]+$/, '');
      $('page-background-type').value = result.type;
      $('page-background-url').value = result.url;
      updatePageDraft();
      updateBackgroundControls();
      renderCanvas();
      dirty = true;
    } else addElement({ type: result.type, src: result.url, width: 60, height: 60, autoplay: true, loop: true, muted: true, playsinline: true });
    notify('Материал загружен. Сохраните слайд, чтобы применить изменения.');
  } catch (error) { notify(error.message, true); }
  finally { uploading = false; $('upload-background').disabled = false; $('add-image').disabled = false; }
});

$('page-form').addEventListener('submit', async event => {
  event.preventDefault();
  if (uploading) { notify('Дождитесь завершения загрузки материала'); return; }
  const submit = event.submitter;
  submit.disabled = true;
  $('page-error').textContent = '';
  try {
    updatePageDraft();
    const input = {};
    for (const field of ['name', 'title', 'background_type', 'background_value', 'elements', 'transition_type', 'transition_duration', 'display_duration']) input[field] = editingPage[field];
    input.transition_type ||= 'fade';
    input.transition_duration ??= 1000;
    input.display_duration ||= 10000;
    input.version = editingPage.version || 0;
    await send('/api/admin/pages' + (editingPage.id ? '/' + editingPage.id : ''), editingPage.id ? 'PUT' : 'POST', input);
    dirty = false;
    $('page-dialog').close();
    $('canvas').replaceChildren();
    await loadData();
    notify('Слайд сохранён');
  } catch (error) { $('page-error').textContent = error.message; }
  finally { submit.disabled = false; }
});

(async () => {
  try {
    const current = await api('/api/admin/session');
    csrf = current.csrf_token;
    await showWorkspace();
  } catch { showLogin(); }
})();
