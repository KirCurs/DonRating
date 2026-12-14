'use strict';

window.PosterTablets = (() => {
  const cards = new Map();
  let devices = [], connected = false, available = false, loaded = false;
  let timer = null, loading = null, generation = 0, revision = 0;
  let selection = null;
  const activeSection = () => section === 'tablets' && !$('workspace').hidden;
  function stop() {
    generation += 1;
    clearTimeout(timer);
    loading?.abort();
    loading = null;
    devices = [];
    cards.clear();
    connected = available = loaded = false;
    selection = null;
    $('assignment').hidden = true;
    $('section-hint').hidden = false;
  }
  function choose(show) {
    selection = show;
    $('assignment').hidden = !show;
    $('section-hint').hidden = !!show;
    render();
    (show ? $('assignment') : $('search')).focus();
  }
  $('clear-assignment').addEventListener('click', () => choose(null));
  function schedule() {
    clearTimeout(timer);
    if (activeSection()) timer = setTimeout(load, 5000);
  }
  function error(message) { $('load-error').textContent = message; $('load-error').hidden = !message; }
  async function load() {
    if (loading || !activeSection()) return;
    const attempt = generation, readRevision = revision;
    const controller = new AbortController();
    loading = controller;
    const deadline = setTimeout(() => controller.abort(), 9000);
    try {
      const state = await api('/api/admin/tablets', {signal: controller.signal});
      if (attempt !== generation || readRevision !== revision || !activeSection()) return;
      if (!Array.isArray(state.devices)) throw new Error('Не удалось прочитать список планшетов');
      devices = state.devices; available = state.slideshow_selection_available === true;
      connected = true; loaded = true;
      error(available ? '' : 'В RatingDon не настроен источник плейлистов. Выбор показа пока недоступен.');
    } catch (failure) {
      if (attempt !== generation || !activeSection()) return;
      connected = false;
      if (failure.status === 401) { showLogin(); return; }
      error(failure.message);
    } finally {
      clearTimeout(deadline);
      if (loading === controller) {
        loading = null;
        if (activeSection()) { render(); schedule(); }
      }
    }
  }
  function cardFor(device) {
    let card = cards.get(device.id);
    if (card) return card;
    const title = node('h2', {}, device.name || device.id);
    const badge = node('span', {className:'tablet-presence'});
    const identity = node('details', {className:'tablet-identity'}, node('summary', {}, 'Данные устройства'), node('p', {className:'tablet-id'}, device.id));
    const current = node('p', {className:'tablet-current'});
    const select = node('select', {'aria-label':'Плейлист · ' + (device.name || device.id)});
    const label = node('label', {}, 'Что показывать на планшете', select);
    const target = node('strong', {className:'tablet-target'});
    const apply = node('button', {className:'primary',type:'button'});
    const note = node('p', {className:'tablet-note',role:'status'});
    const article = node('article', {className:'tablet-card'},
      node('div', {className:'tablet-heading'}, title, badge), current,
      node('div', {className:'tablet-controls'}, label, target, apply), note, identity);
    card = {article,title,badge,identity,current,label,select,target,apply,note,dirty:false,saving:false,message:'',signature:''};
    select.addEventListener('change', () => {
      card.dirty = select.value !== (devices.find(item => item.id === device.id)?.slideshow_slug || '');
      card.message = ''; render();
    });
    apply.addEventListener('click', () => assign(device.id, card));
    cards.set(device.id, card);
    return card;
  }
  function render() {
    if (!activeSection()) return;
    const chosen = selection && slideshows.find(show => show.id === selection.id && show.slug === selection.slug);
    if (selection) {
      $('assignment-name').textContent = 'Выбран плейлист «' + (chosen || selection).name + '»';
      $('assignment-hint').textContent = !chosen ? 'Плейлист изменён или удалён. Вернитесь в «Плейлисты» и выберите его заново.'
        : 'Нажмите «Назначить на этот экран» в карточке нужного планшета.' + (chosen.is_playing ? '' : ' Показ на паузе. Запустите его в разделе «Плейлисты».');
    }
    const search = $('search').value.trim().toLocaleLowerCase();
    const visible = devices.filter(device => (device.name + ' ' + device.id).toLocaleLowerCase().includes(search));
    $('record-count').textContent = loaded ? `${visible.length} из ${devices.length} · статус обновляется каждые 5 секунд` : 'Подключаемся к планшетам…';
    $('list').className = 'tablet-list';
    const known = new Set(devices.map(device => device.id));
    for (const [id,card] of cards) if (!known.has(id)) { card.article.remove(); cards.delete(id); }
    const children = [];
    for (const device of visible) {
      const card = cardFor(device), slug = device.slideshow_slug || '';
      const online = connected && device.online;
      card.title.textContent = device.name || device.id;
      card.badge.textContent = !connected ? 'Нет связи' : online ? 'В сети' : 'Не в сети';
      card.badge.classList.toggle('online', online);
      const assigned = slideshows.find(show => show.slug === slug);
      card.current.textContent = 'Сейчас назначено: ' + (slug ? assigned?.name || slug + ' · нет в списке' : 'Плейлист по умолчанию');
      const signature = JSON.stringify([slideshows.map(show => [show.slug,show.name]), slug]);
      if (signature !== card.signature) {
        const pending = card.dirty ? card.select.value : slug;
        const options = [new Option('Плейлист по умолчанию', ''), ...slideshows.map(show => new Option(show.name, show.slug))];
        for (const missing of [slug,pending]) if (missing && !options.some(option => option.value === missing)) options.push(new Option(missing + ' · нет в списке',missing));
        card.select.replaceChildren(...options); card.select.value = pending; card.signature = signature;
      }
      if (!card.dirty) card.select.value = slug;
      const assignedHere = chosen && chosen.slug === slug;
      card.label.hidden = !!selection;
      card.target.hidden = !chosen || assignedHere;
      card.target.textContent = chosen ? 'Выбрано для назначения · ' + chosen.name : '';
      card.select.disabled = !!selection || card.saving || !connected || !available;
      card.apply.disabled = card.saving || !connected || !available || (selection ? !chosen || assignedHere : !card.dirty);
      card.apply.textContent = card.saving ? 'Сохраняем…' : assignedHere ? 'Уже назначен' : selection ? 'Назначить на этот экран' : 'Сохранить показ';
      card.apply.setAttribute('aria-label', card.apply.textContent + ' · ' + card.title.textContent);
      card.note.textContent = card.message || (card.dirty ? 'Изменение ещё не применено.' : online ? 'Изменение показа дождётся завершения открытой формы оценки.' : 'Настройка сохранится и появится на планшете при подключении.');
      children.push(card.article);
    }
    if (!children.length) children.push(node('div',{className:'empty'}, !loaded ? 'Ожидаем список планшетов…' : search ? 'Ничего не найдено' : 'Нет подключённых планшетов. Добавьте устройство в админке RatingDon.'));
    const existing = Array.from($('list').children);
    if (existing.length !== children.length || children.some((child,index) => child !== existing[index])) $('list').replaceChildren(...children);
  }
  async function assign(id, card) {
    if (!activeSection() || card !== cards.get(id) || card.apply.disabled || !card.article.isConnected) return;
    const attempt = generation, slug = selection ? selection.slug : card.select.value;
    card.saving = true; card.message = ''; render();
    try {
      const result = await send('/api/admin/tablets/' + encodeURIComponent(id) + '/slideshow','PUT',{slug});
      if (attempt !== generation || card !== cards.get(id)) return;
      if (result.device_id !== id || result.slideshow_slug !== slug) throw new Error('Сервер не подтвердил назначение. Обновите список экранов.');
      revision += 1;
      const device = devices.find(item => item.id === id);
      if (device) device.slideshow_slug = result.slideshow_slug;
      card.dirty = false;
      card.message = device?.online ? 'Сохранено. Планшет применит плейлист автоматически.' : 'Сохранено. Плейлист появится при подключении планшета.';
      notify('Показ сохранён для «' + card.title.textContent + '»');
    } catch (failure) {
      if (attempt !== generation) return;
      if (failure.status === 401) showLogin();
      else { card.message = failure.message; notify(failure.message, true); }
    } finally { card.saving = false; if (attempt === generation && activeSection()) render(); }
  }
  window.addEventListener('pagehide', stop);
  window.addEventListener('pageshow', event => { if (event.persisted && activeSection()) { render(); load(); } });
  return {choose,load,render,stop};
})();
