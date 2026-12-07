(function () {
  'use strict';
  const panel = document.getElementById('banner-panel');
  if (!panel) return;
  const $ = id => document.getElementById('banner-' + id);
  const base = '/api/test-runs/' + encodeURIComponent(document.getElementById('report').dataset.runId) + '/banner-data';
  const states = { changed: '内容有变化', unchanged: '内容无变化', no_baseline: '首次收录 / 无前日基线', failed: '采集或存储失败', baseline_error: '前日基线异常' };
  let sequence = 0, selected = '', summarySequence = 0;
  function el(tag, text, cls) { const n = document.createElement(tag); if (text !== undefined) n.textContent = text; if (cls) n.className = cls; return n; }
  async function request(url) {
    const controller = new AbortController(), timeout = setTimeout(() => controller.abort(), 20000);
    try {
      const response = await fetch(url, { credentials: 'same-origin', signal: controller.signal });
      const data = await response.json();
      if (!response.ok) throw new Error(data.error || '版位读取失败');
      return data;
    } finally { clearTimeout(timeout); }
  }
  function errorText(error) { return error.name === 'AbortError' ? '版位数据加载超时，请重试。' : error.message; }
  function pill(text) { return el('span', text, 'banner-pill'); }
  function counts(data) {
    if (!data) return null;
    const dramas = (data.data || []).filter(b => !b.rank).flatMap(b => b.drama_alg || []);
    return { total: data.total, associations: dramas.length, unique_dramas: new Set(dramas.map(d => d.int_id)).size };
  }
  function stable(value) {
    if (value === null || typeof value !== 'object') return JSON.stringify(value);
    if (Array.isArray(value)) return '[' + value.map(stable).join(',') + ']';
    return '{' + Object.keys(value).sort().map(key => JSON.stringify(key) + ':' + stable(value[key])).join(',') + '}';
  }
  function dramaKey(drama) { return [drama.int_id || '', drama.title || '', drama.cn_title || ''].join('\u0000'); }
  function dramaStatuses(before, current) {
    const previous = new Map(), removed = new Set(before?.drama_alg || []);
    removed.forEach(drama => {
      const key = dramaKey(drama);
      if (!previous.has(key)) previous.set(key, []);
      previous.get(key).push(drama);
    });
    const statuses = new Map();
    (current?.drama_alg || []).forEach(drama => {
      const match = previous.get(dramaKey(drama))?.pop();
      if (match) removed.delete(match);
      else statuses.set(drama, 'added');
    });
    const previousById = new Map();
    removed.forEach(drama => {
      if (!previousById.has(drama.int_id)) previousById.set(drama.int_id, []);
      previousById.get(drama.int_id).push(drama);
    });
    statuses.forEach((status, drama) => {
      const match = previousById.get(drama.int_id)?.pop();
      if (match) {
        removed.delete(match);
        statuses.set(drama, 'modified');
      }
    });
    return { statuses, removed };
  }
  function placementChanges(before, current) {
    if (!before && current) return { all: true, title: true, type: true, label: true, dramaNum: true };
    if (!before || !current) return { all: false };
    return {
      all: false,
      title: before.title !== current.title,
      type: before.type !== current.type,
      label: stable(before.label) !== stable(current.label),
      dramaNum: stable(before.drama_num) !== stable(current.drama_num)
    };
  }
  function valueLine(name, value, changed, removed) {
    return el('div', name + '：' + value + (removed ? '（已移除）' : ''), 'banner-value' + (changed ? ' banner-delta' : removed ? ' banner-removed' : ''));
  }
  function placementColumn(b, title, options) {
    const { isCurrent, placementRemoved, changes, removedFields, dramaDiff } = options;
    const column = el('div', undefined, isCurrent ? 'banner-current' : placementRemoved ? 'banner-previous-removed' : 'banner-previous');
    column.append(el('h3', title + (!isCurrent && placementRemoved ? ' · 已移除版位' : '')));
    if (!b) { column.append(el('div', '此日期无该版位', 'banner-meta')); return column; }
    if (b.rank) { column.append(el('div', 'rank 版位：仅记录标记，跳过内容采集与比较。', 'banner-meta')); return column; }
    const format = key => Object.prototype.hasOwnProperty.call(b, key) ? JSON.stringify(b[key]) : '字段未返回';
    column.append(valueLine('标题', b.title || '未提供 title', isCurrent && changes.title, !isCurrent && removedFields.has('title')));
    column.append(valueLine('类型', b.type, isCurrent && changes.type));
    column.append(valueLine('配置剧集数', format('drama_num'), isCurrent && changes.dramaNum, !isCurrent && removedFields.has('drama_num')));
    column.append(valueLine('label', format('label'), isCurrent && changes.label, !isCurrent && removedFields.has('label')));
    (b.drama_alg || []).forEach(d => {
      const status = isCurrent ? dramaDiff?.statuses.get(d) : undefined;
      const removed = !isCurrent && dramaDiff?.removed.has(d);
      const row = el('div', undefined, 'banner-drama' + (status ? ' banner-delta' : removed ? ' banner-removed' : ''));
      if (status || removed) row.append(el('div', removed ? '已移除剧集' : status === 'added' ? '新增剧集' : '已调整剧集', 'banner-delta-tag'));
      row.append(document.createTextNode(d.int_id + ' · ' + (d.title || '未提供 title') + '\n' + (d.cn_title || '未提供 cn_title')));
      column.append(row);
    });
    if (!(b.drama_alg || []).length) column.append(el('div', 'drama_alg 为空', 'banner-meta'));
    return column;
  }
  function renderDetail(item, day) {
    const target = $('detail'); target.replaceChildren();
    const comparison = item.comparison || {}, c = item.counts || {};
    target.append(el('div', day + ' · ' + item.language + ' · ' + (states[comparison.status] || '未完成对比') + (item.captured_at ? ' · 采集于 ' + new Date(item.captured_at).toLocaleString('zh-CN', { timeZone: 'Asia/Shanghai' }) + '（北京时间）' : ''), 'banner-caption'));
    const metrics = el('div', undefined, 'banner-summary');
    metrics.append(pill('版位 ' + (c.total || 0)), pill('rank ' + (c.rank || 0)), pill('剧集关联 ' + (c.associations || 0)), pill('去重剧集 ' + (c.unique_dramas || 0)));
    const previousCounts = counts(item.previous);
    if (previousCounts) metrics.append(pill('较前日：版位 ' + signed(c.total - previousCounts.total) + ' / 剧集关联 ' + signed(c.associations - previousCounts.associations) + ' / 去重 ' + signed(c.unique_dramas - previousCounts.unique_dramas)));
    target.append(metrics);
    if (item.error) target.append(el('div', item.error, 'notice error'));
    if (comparison.status === 'no_baseline') target.append(el('div', '未找到前一天成功快照，今天仅作为基线，不判定有变化或无变化。', 'notice'));
    if (!item.data) { target.append(el('div', '本次归档未保存版位明细。', 'banner-empty')); return; }
    const old = new Map(((item.previous || {}).data || []).map(b => [b.id, b]));
    const current = new Map((item.data.data || []).map(b => [b.id, b]));
    const changedNames = new Set([...(comparison.added || []), ...(comparison.modified || [])]);
    const list = el('div');
    function addPlacement(b, before, removed) {
      const name = (b || before).title || 'rank 版位';
      const changed = removed || changedNames.has(name);
      const details = el('details', undefined, 'banner-placement' + (removed ? ' removed' : changed ? ' changed' : ''));
      details.append(el('summary', (removed ? '已移除 · ' : changed ? '有变化 · ' : '') + name + ' · ' + (b || before).type + (b && !b.rank ? ' · ' + (b.drama_alg || []).length + ' 条剧集关联' : '')));
      let mounted = false;
      details.addEventListener('toggle', () => {
        if (!details.open || mounted) return; mounted = true;
        const evidence = el('div', undefined, 'banner-evidence');
        if (changed) evidence.append(el('div', removed ? '此版位已从当天移除。' : '橙色：当天新增或变更；淡红色：前一天有、当天已移除。', 'banner-change-key' + (removed ? ' banner-change-key-removed' : '')));
        const columns = el('div', undefined, 'banner-columns');
        const removedFields = new Set(before && b && !b.rank ? ['title', 'drama_num', 'label'].filter(key => Object.hasOwn(before, key) && !Object.hasOwn(b, key)) : []);
        const options = {
          placementRemoved: removed,
          changes: item.previous ? placementChanges(before, b) : {},
          removedFields,
          dramaDiff: item.previous && b && !b.rank ? dramaStatuses(before, b) : null
        };
        if (item.previous) columns.append(placementColumn(before, '前一天', { ...options, isCurrent: false }));
        columns.append(placementColumn(b, '当天', { ...options, isCurrent: true })); evidence.append(columns); details.append(evidence);
      }); list.append(details);
    }
    (item.data.data || []).forEach(b => addPlacement(b, old.get(b.id), false));
    old.forEach((b, id) => { if (!current.has(id)) addPlacement(null, b, true); });
    if (!list.childNodes.length) list.append(el('div', '该语言当天没有版位。', 'banner-empty'));
    target.append(list);
  }
  function signed(n) { return n > 0 ? '+' + n : String(n); }
  async function select(lang) {
    selected = lang; const serial = ++sequence;
    $('languages').querySelectorAll('button').forEach(b => b.setAttribute('aria-pressed', String(b.dataset.lang === lang)));
    $('detail').replaceChildren(el('div', '正在按需加载 ' + lang + ' 版位明细…', 'banner-empty'));
    try { const data = await request(base + '?lang=' + encodeURIComponent(lang)); if (serial !== sequence) return; if (!data.available) throw new Error(data.message); renderDetail(data.item, data.day); }
    catch (error) { if (serial === sequence) $('detail').replaceChildren(el('div', errorText(error), 'notice error')); }
  }
  async function load() {
    const serial = ++summarySequence; ++sequence;
    $('refresh').disabled = true;
    $('overview').replaceChildren(); $('languages').replaceChildren(); $('week').hidden = true;
    $('detail').replaceChildren(el('div', '正在读取版位快照…', 'banner-empty'));
    try {
      const data = await request(base); if (serial !== summarySequence) return;
      if (!data.available) { $('detail').replaceChildren(el('div', data.message || '本报告未收录版位快照，不推定无变化。', 'banner-empty')); return; }
      const result = data.result, items = result.languages || [], count = state => items.filter(i => i.comparison.status === state).length;
      $('note').textContent = result.day + ' · ' + result.environment + ' · 同语言对比前一天，忽略排序变化';
      $('overview').append(pill(items.length + ' 种语言'), pill('有变化 ' + count('changed')), pill('无变化 ' + count('unchanged')), pill('无基线 ' + count('no_baseline')), pill('异常 ' + items.filter(i => i.error || ['failed', 'baseline_error'].includes(i.comparison.status)).length));
      items.forEach(item => {
        const button = el('button', item.language.toUpperCase(), 'banner-language ' + item.comparison.status);
        button.type = 'button'; button.dataset.lang = item.language; button.setAttribute('aria-pressed', 'false');
        button.append(el('small', (item.counts.total || 0) + ' 版位 · ' + (states[item.comparison.status] || '未知')));
        button.addEventListener('click', () => select(item.language)); $('languages').append(button);
      });
      if (result.weekly && result.weekly.length) { $('week').hidden = false; $('week-content').replaceChildren(); result.weekly.forEach(line => $('week-content').append(el('p', line.replace(/\*\*/g, '')))); }
      if (items.length) await select(items.some(i => i.language === selected) ? selected : items[0].language);
      else $('detail').replaceChildren(el('div', '没有成功收录的语言快照。', 'banner-empty'));
    } catch (error) { if (serial === summarySequence) $('detail').replaceChildren(el('div', errorText(error), 'notice error')); }
    finally { if (serial === summarySequence) $('refresh').disabled = false; }
  }
  $('refresh').addEventListener('click', load); load();
})();
