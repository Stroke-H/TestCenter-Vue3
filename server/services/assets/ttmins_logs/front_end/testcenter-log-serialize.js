const MAX_DEPTH = 8;
const MAX_PROPERTIES = 500;
const PROPERTY_TIMEOUT_MS = 2500;

async function withTimeout(promise) {
  let timer;
  try {
    return await Promise.race([
      promise,
      new Promise((_, reject) => { timer = setTimeout(() => reject(new Error('timeout')), PROPERTY_TIMEOUT_MS); })
    ]);
  } finally {
    clearTimeout(timer);
  }
}

function primitiveText(value) {
  if (value?.subtype === 'null') return 'null';
  if (value?.type === 'undefined') return 'undefined';
  if (value?.type === 'string') return JSON.stringify(value.value ?? value.description ?? '');
  const unserializable = typeof value?.unserializableValue === 'function'
    ? value.unserializableValue() : value?.unserializableValue;
  if (unserializable !== undefined) return String(unserializable);
  if (value?.value !== undefined) return String(value.value);
  return value?.description ?? String(value);
}

function previewText(value) {
  const preview = value?.preview;
  if (!preview || !Array.isArray(preview.properties)) return value?.description || '[对象不可用]';
  const parts = preview.properties.map(property => `${property.name}: ${property.value ?? property.valuePreview?.description ?? property.type ?? '未知'}`);
  if (preview.overflow) parts.push('…');
  return `${value.description || '对象'} { ${parts.join(', ')} }`;
}

async function renderObject(object, context, ancestors, depth) {
  if (!object || typeof object !== 'object') return primitiveText(object);
  if (object.type !== 'object' || object.subtype === 'null') return primitiveText(object);
  const identity = object.objectId;
  if (identity && ancestors.has(identity)) return '[循环引用]';
  if (depth >= MAX_DEPTH) {
    context.partial = true;
    return `[嵌套超过 ${MAX_DEPTH} 层：${previewText(object)}]`;
  }
  if (context.remaining <= 0) {
    context.partial = true;
    return '[属性数量超过导出限制]';
  }
  if (typeof object.getOwnProperties !== 'function') {
    context.partial = true;
    return `[对象详情不可用：${previewText(object)}]`;
  }
  if (identity) ancestors.add(identity);
  try {
    const result = await withTimeout(object.getOwnProperties(false));
    if (!Array.isArray(result?.properties)) throw new Error('unavailable');
    const values = [];
    for (const property of result.properties) {
      if (property.name === '__proto__' || (object.subtype === 'array' && property.name === 'length')) continue;
      if (context.remaining-- <= 0) {
        context.partial = true;
        values.push('… 属性数量超过导出限制');
        break;
      }
      const name = property.symbol?.description || property.name || '[未命名属性]';
      const label = /^[A-Za-z_$][\w$]*$/.test(name) || /^\d+$/.test(name) ? name : JSON.stringify(name);
      const value = property.value === undefined
        ? '[访问器属性，未执行 getter]'
        : await renderObject(property.value, context, ancestors, depth + 1);
      values.push(`${label}: ${value}`);
    }
    const open = object.subtype === 'array' ? '[' : '{';
    const close = object.subtype === 'array' ? ']' : '}';
    return values.length ? `${open}\n${values.map(value => '  ' + value.replace(/\n/g, '\n  ')).join(',\n')}\n${close}` : open + close;
  } catch {
    context.partial = true;
    return `[对象详情读取失败或已失效：${previewText(object)}]`;
  } finally {
    if (identity) ancestors.delete(identity);
  }
}

export async function expandableLogDetails(viewMessage) {
  const message = viewMessage.consoleMessage?.();
  const parameters = message?.parameters;
  if (!Array.isArray(parameters)) return { text: '', partial: false };
  const runtime = message.runtimeModel?.();
  const context = { remaining: MAX_PROPERTIES, partial: false };
  const details = [];
  for (const [index, parameter] of parameters.entries()) {
    if (!parameter || typeof parameter !== 'object' || parameter.type !== 'object' || parameter.subtype === 'null') continue;
    let remote = parameter;
    try {
      if (typeof remote.getOwnProperties !== 'function' && runtime?.createRemoteObject) {
        remote = runtime.createRemoteObject(parameter);
      }
      const value = await renderObject(remote, context, new Set(), 0);
      details.push(`  对象参数 ${index + 1}: ${value}`);
    } catch {
      context.partial = true;
      details.push(`  对象参数 ${index + 1}: [对象详情读取失败或已失效：${previewText(parameter)}]`);
    }
  }
  return { text: details.join('\n'), partial: context.partial };
}
