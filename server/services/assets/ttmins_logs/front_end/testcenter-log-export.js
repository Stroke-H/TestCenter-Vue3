const state = { menu: null, selected: '', busy: false };

function filename(kind) {
  const stamp = new Date().toLocaleString('sv-SE').replace(/[ :]/g, '-');
  return `TTmins-${kind}-${stamp}.log`;
}

async function chooseSaveTarget(name) {
  if (/Windows/i.test(navigator.userAgent) && typeof window.showSaveFilePicker === 'function' && window.isSecureContext) {
    try {
      return await window.showSaveFilePicker({
        suggestedName: name,
        startIn: 'desktop',
        types: [{ description: '日志文件', accept: { 'text/plain': ['.log', '.txt'] } }]
      });
    } catch (error) {
      if (error?.name === 'AbortError') return false;
    }
  }
  return null;
}

async function saveText(text, name, handle) {
  const blob = new Blob([text], { type: 'text/plain;charset=utf-8' });
  if (handle) {
    const stream = await handle.createWritable();
    await stream.write(blob);
    await stream.close();
    return;
  }
  const url = URL.createObjectURL(blob);
  const anchor = document.createElement('a');
  anchor.href = url;
  anchor.download = name;
  anchor.style.display = 'none';
  document.body.append(anchor);
  anchor.click();
  anchor.remove();
  setTimeout(() => URL.revokeObjectURL(url), 60000);
}

function tell(message, isError = false) {
  const notice = document.createElement('div');
  notice.className = 'tc-log-export-notice' + (isError ? ' is-error' : '');
  notice.textContent = message;
  document.body.append(notice);
  setTimeout(() => notice.remove(), 3500);
}

async function exportAll() {
  if (state.busy) return;
  state.busy = true;
  const button = document.querySelector('.tc-log-export-button');
  button.disabled = true;
  button.textContent = '正在整理日志…';
  try {
    const name = filename('全部日志');
    const handle = await chooseSaveTarget(name);
    if (handle === false) return;
    const consoleModule = await import('./panels/console/console.js');
    const view = consoleModule.ConsoleView.ConsoleView.instance();
    if (!Array.isArray(view.consoleMessages) || !view.consoleMessages.length) {
      tell('当前会话没有可导出的日志');
      return;
    }
    const messages = view.consoleMessages.slice();
    const lines = [];
    let partialCount = 0;
    for (let index = 0; index < messages.length; index += 4) {
      const batch = await Promise.all(messages.slice(index, index + 4).map(async message => {
        if (typeof message.toExportString !== 'function') throw new Error('日志格式不可用');
        const rendered = message.toExportString();
        const repeats = typeof message.repeatCount === 'function' ? message.repeatCount() : 1;
        const singleLength = (rendered.length - (repeats - 1)) / repeats;
        const mainText = repeats > 1 && Number.isInteger(singleLength) ? rendered.slice(0, singleLength) : rendered;
        const details = await expandableLogDetails(message);
        return { text: details.text ? mainText + '\n' + details.text : mainText, partial: details.partial };
      }));
      for (const item of batch) {
        if (item.partial) partialCount++;
        lines.push(item.text);
      }
      button.textContent = `正在整理日志… ${Math.min(index + batch.length, messages.length)}/${messages.length}`;
      if (index % 200 === 196) await new Promise(resolve => setTimeout(resolve, 0));
    }
    await saveText(lines.join('\n') + '\n', name, handle);
    if (partialCount) tell(`${partialCount} 条日志的对象详情不完整，已在文件中标注`, true);
  } catch {
    tell('导出失败，请确认设备已连接且日志已加载', true);
  } finally {
    state.busy = false;
    button.disabled = false;
    button.textContent = '一键导出所有日志';
  }
}

function closeMenu() {
  state.menu?.remove();
  state.menu = null;
  state.selected = '';
}

function selectedLogText(event) {
  const path = event.composedPath();
  const inConsole = path.some(node => node instanceof Element &&
    (node.classList.contains('console-message-wrapper') || node.classList.contains('console-messages')));
  if (!inConsole) return '';
  for (const node of path) {
    const root = node?.getRootNode?.();
    const selection = root?.getSelection?.();
    const value = selection?.toString();
    if (value?.trim()) return value;
  }
  return window.getSelection()?.toString() || '';
}

function install() {
  const button = document.createElement('button');
  button.type = 'button';
  button.className = 'tc-log-export-button';
  button.textContent = '一键导出所有日志';
  button.addEventListener('click', exportAll);
  document.body.append(button);

  document.addEventListener('contextmenu', event => {
    const selected = selectedLogText(event);
    closeMenu();
    if (!selected.trim()) return;
    event.preventDefault();
    event.stopImmediatePropagation();
    state.selected = selected;
    const menu = document.createElement('div');
    menu.className = 'tc-log-export-menu';
    menu.setAttribute('role', 'menu');
    const item = document.createElement('button');
    item.type = 'button';
    item.setAttribute('role', 'menuitem');
    item.textContent = '导出选中日志';
    item.addEventListener('click', async () => {
      const text = state.selected;
      closeMenu();
      const name = filename('选中日志');
      try {
        const handle = await chooseSaveTarget(name);
        if (handle !== false) await saveText(text, name, handle);
      } catch {
        tell('导出失败，请重试', true);
      }
    });
    menu.append(item);
    document.body.append(menu);
    menu.style.left = Math.max(4, Math.min(event.clientX, innerWidth - menu.offsetWidth - 4)) + 'px';
    menu.style.top = Math.max(4, Math.min(event.clientY, innerHeight - menu.offsetHeight - 4)) + 'px';
    state.menu = menu;
  }, true);
  document.addEventListener('pointerdown', event => {
    if (state.menu && !event.composedPath().includes(state.menu)) closeMenu();
  }, true);
  document.addEventListener('keydown', event => { if (event.key === 'Escape') closeMenu(); }, true);
}

if (document.readyState === 'loading') document.addEventListener('DOMContentLoaded', install, { once: true });
else install();
import { expandableLogDetails } from './testcenter-log-serialize.js';
